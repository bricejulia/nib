package filetree

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/bricejulia/nib/internal/config"
	"github.com/bricejulia/nib/internal/layout"
	"github.com/bricejulia/nib/internal/textwidth"
	"github.com/bricejulia/nib/internal/theme"
	"github.com/bricejulia/nib/internal/ui/fileicon"
	"github.com/bricejulia/nib/internal/ui/gitstyle"
	"github.com/bricejulia/nib/internal/ui/textfield"
	"github.com/bricejulia/nib/internal/vcs/gitstatus"
)

// Scope is the file tree pane's actions and their default keys,
// overridable via the user config's "filetree" scope (see
// internal/config).
//
// These are only consulted in the pane's normal browsing state: while a
// create/rename/delete prompt is open, keys go to handlePromptKey, which
// never looks at this map. That's what keeps "a"/"r"/"d" — or any other
// plain letter bound here — typeable in a filename.
var Scope = config.Scope{Name: "filetree", Title: "File Tree", Actions: config.Actions{
	{ID: "move_down", Keys: []string{"Down", "j"}, Desc: "Move down"},
	{ID: "move_up", Keys: []string{"Up", "k"}, Desc: "Move up"},
	{ID: "open_or_expand", Keys: []string{"Enter", "Right", "l"}, Desc: "Open file / expand directory"},
	{ID: "collapse", Keys: []string{"Left", "h"}, Desc: "Collapse directory (or its parent)"},
	{ID: "peek_right", Keys: []string{"Shift+Right"}, Desc: "Peek further into a long name"},
	{ID: "peek_left", Keys: []string{"Shift+Left"}, Desc: "Peek back along a long name"},
	{ID: "create", Keys: []string{"a"}, Desc: "New file (end with \"/\" for a directory)"},
	{ID: "rename", Keys: []string{"r"}, Desc: "Rename / move: edit the path, Enter"},
	{ID: "copy", Keys: []string{"c"}, Desc: "Copy: prefilled with a sibling name, edit the path, Enter"},
	{ID: "delete", Keys: []string{"d"}, Desc: "Delete (confirm y/N)"},
	// "L" ("log"), the same key the editor uses for the file's history.
	{ID: "show_history", Keys: []string{"L"}, Desc: "Show the selected file's git history"},
	{ID: "open_external", Keys: []string{"o"}, Desc: "Open in the system default app (e.g. HTML in the browser)"},
	{ID: "next_view", Keys: []string{"]"}, Desc: "Next view: files / changed files, then the finder's"},
	{ID: "prev_view", Keys: []string{"["}, Desc: "Previous view (wraps around through the finder's)"},
}}

// Mode selects which tree the pane displays. ModeFiles is the full,
// disk-backed project tree; ModeChanges is the same tree shape pruned down
// to only the paths git reports as dirty (see ApplyChanges). Cycled with
// the next_view/prev_view keybinds ("]"/"[" by default) — the same pattern
// the editor uses to cycle open tabs.
type Mode int

const (
	ModeFiles Mode = iota
	ModeChanges
)

// modeCount is how many Modes exist, for NextView/PrevView's wraparound. A
// plain int, not a Mode itself — it's not a real display mode, so it must
// stay out of the Mode enum or the exhaustive-switch lint would demand a
// case for it everywhere a Mode is switched on.
const modeCount = 2

// paneState is the cursor/scroll position for one Mode, stashed on
// SetMode so flipping back to a mode restores where it was left, the same
// way each editor tab keeps its own cursor.
type paneState struct {
	cursor    int
	scrollTop int
	hScroll   int
}

// hScrollStep is how many display columns Shift+Left/Shift+Right shift the
// view of a row that's wider than the pane. Plain Left/Right are already
// collapse/expand, so peeking at a long name needs a modifier here — the
// finder, where arrows are otherwise unused, just uses Left/Right directly.
const hScrollStep = 10

// View is the file-tree pane: a layout.View backed by a lazily-loaded Node
// tree, flattened to a row cache that Render and HandleKey index into
// directly. Render never walks the *Node tree — only the cached []Row
// slice — so its cost is bounded by what's visible, not by project size.
type View struct {
	root      *Node
	rows      []Row
	cursor    int
	scrollTop int
	hScroll   int // display columns; how far the selected row is peeked right
	dirty     bool

	// mode selects which of root/changesRoot is flattened into rows — see
	// activeRoot. changesRoot is the synthetic, git-status-derived tree for
	// ModeChanges, rebuilt wholesale by ApplyChanges; filesState/changesState
	// remember each mode's own cursor/scroll across a SetMode switch.
	mode         Mode
	changesRoot  *Node
	filesState   paneState
	changesState paneState

	// Prompt state for the file operations — see prompt.go. The pending
	// operation's target is kept as an absolute PATH, never as a *Node:
	// the watcher's debounced Refresh can land between two keystrokes, and
	// EnsureLoaded rebuilds child Nodes from scratch on a reload, so a
	// *Node captured when the prompt opened could be an orphan by the time
	// Enter is pressed.
	prompt          promptMode
	promptField     textfield.TextField
	promptErr       string // refusal shown inline, cleared by the next edit
	promptTarget    string // absolute path the pending rename/copy/delete acts on
	promptIsSymlink bool   // promptTarget is a symlink — see beginDelete/beginCopy/promptLabel
	promptSrcIsDir  bool   // promptTarget is a directory — see beginCopy/commitCopy
	promptCount     int    // entries inside promptTarget, for a recursive delete
	promptScroll    int    // display columns the prompt row is scrolled by

	// lastHeight is the pane height at the last Render, so CursorPosition
	// knows which row the prompt was drawn on. Safe to rely on: ui.App
	// renders a pane immediately before asking it for its cursor.
	lastHeight int

	// OnOpen is called with the absolute path when the cursor activates a
	// file row. Set by the caller (cmd/nib/main.go) to wire in the
	// editor pane.
	OnOpen func(path string)
	// OnViewOverflow, if set, is called with +1 when next_view is pressed
	// on the last view or -1 when prev_view is pressed on the first,
	// instead of wrapping around — see cycleView.
	OnViewOverflow func(dir int)

	// OnPathMoved is called after a successful rename or move, before the
	// tree itself is updated, so the caller can retarget anything holding
	// the old path (an open editor buffer's tab, its language-server
	// registration). Called ONCE with the renamed entry's own old and new
	// paths — for a directory, the caller handles what's underneath it by
	// prefix.
	OnPathMoved func(oldPath, newPath string)

	// OnPathDeleted is called after a successful delete, with the absolute
	// path that was removed — once, and again by prefix on the caller's
	// side for anything that was inside a deleted directory.
	OnPathDeleted func(path string)

	// OnShowHistory is called with the absolute path of the selected file
	// when "L" fires, so the caller can open its git history (see
	// internal/ui/historyview). Never called for a directory.
	OnShowHistory func(path string)

	// OnMutated is called after any successful create/rename/delete, and
	// never after a cancel or a refusal, so the caller can re-run the
	// refresh (git status, per-line diffs) it would otherwise only do when
	// the debounced fsnotify signal arrives a fifth of a second later.
	OnMutated func()

	// OnDirExpanded is called the first time a directory node is loaded
	// from disk (never again on a later collapse/re-expand, which just
	// reuses what's already loaded), with its real path — n.Path for an
	// ordinary directory, or the resolved target for a followed symlink
	// (see Node.realPath). It exists for a host that seeds its filesystem
	// watcher from a startup walk: that walk doesn't follow symlinks, so a
	// directory reachable only through one is otherwise never watched.
	// Firing it for every directory, not only symlinked ones, keeps this
	// one general "make sure this is watched" hook rather than two.
	OnDirExpanded func(realPath string)

	// CopyFunc puts text on the system clipboard, for the context menu's
	// "Copy Path" items. Set by cmd/nib/main.go to App.CopyToClipboard, the
	// same arrangement as editor.View.CopyFunc; nil (as in tests) makes
	// those items no-ops.
	CopyFunc func(string)

	// OpenFunc opens a path in the OS's default app for it, for the
	// open_external key and the context menu's "Open in Default App". Set
	// by cmd/nib/main.go to App.OpenExternal; nil (as in tests) makes both
	// no-ops.
	OpenFunc func(path string) error

	// menu is the right-click context menu, nil when closed — see menu.go.
	menu *menuState

	// showIcons is true when the user config has "icons = true" — see
	// SetShowIcons and rowSegments.
	showIcons bool

	// notice is a one-shot status-bar message: why activate() refused to
	// expand/open a broken or not-followed symlink, or what the context
	// menu just copied — see Notice. Cleared at the top of the next
	// HandleKey call, the same one-render lifetime editor.View's
	// "-- RELOADED --" notice uses, so it's visible without lingering
	// forever.
	notice string

	keymap map[string]string
}

// New creates a View rooted at absPath. The root's immediate children are
// not loaded from disk until the first Render or HandleKey call.
func New(absPath string) *View {
	return &View{
		root: NewRoot(absPath),
		// An empty tree until the first ApplyChanges call, so switching to
		// ModeChanges before any git status has been computed renders an
		// empty pane rather than a nil-pointer panic.
		changesRoot: &Node{Name: filepath.Base(absPath), Path: absPath, IsDir: true, Expanded: true, Loaded: true},
		dirty:       true,
		keymap:      Scope.Actions.Resolve(nil),
	}
}

// SetKeymap merges the user config's "filetree" scope overrides on top
// of Scope, replacing the pane's active keymap.
func (v *View) SetKeymap(overrides map[string]string) {
	v.keymap = Scope.Actions.Resolve(overrides)
}

func (v *View) Title() string {
	if v.mode == ModeChanges {
		return "Changes"
	}
	return "Files"
}

// activeRoot is the tree root the current mode renders: the disk-backed
// root in ModeFiles, the synthetic git-status tree in ModeChanges.
func (v *View) activeRoot() *Node {
	if v.mode == ModeChanges {
		return v.changesRoot
	}
	return v.root
}

// ApplyChanges rebuilds the ModeChanges tree from git's per-file status, so
// it mirrors the project's directory structure but pruned to only the
// paths that are actually dirty. Rebuilt wholesale on every call — direct
// is small enough that this is simpler than diffing it against the
// previous tree — but a directory the user collapsed stays collapsed (a
// newly dirty one comes up expanded), and when ModeChanges is showing, the
// cursor stays on the same path rather than the same row index. Always
// marks the pane dirty, mirroring ApplyStatus, so the tree is current the
// moment the user switches to ModeChanges even if it was rebuilt while
// ModeFiles was active.
func (v *View) ApplyChanges(direct map[string]gitstatus.Status) {
	collapsed := map[string]bool{}
	var walk func(n *Node)
	walk = func(n *Node) {
		for _, c := range n.Children {
			if c.IsDir {
				if !c.Expanded {
					collapsed[c.Path] = true
				}
				walk(c)
			}
		}
	}
	walk(v.changesRoot)

	selected := ""
	if v.mode == ModeChanges && v.cursor >= 0 && v.cursor < len(v.rows) {
		selected = v.rows[v.cursor].Node.Path
	}

	v.changesRoot = buildChangesTree(v.root.Path, direct, collapsed)
	v.dirty = true

	if selected != "" {
		v.ensureFresh()
		for i, row := range v.rows {
			if row.Node.Path == selected {
				v.cursor = i
				break
			}
		}
	}
}

// SetMode switches which tree the pane displays, restoring that mode's own
// cursor/scroll position from the last time it was active (or the top, the
// first time). A no-op if m is already the active mode.
func (v *View) SetMode(m Mode) {
	if m == v.mode {
		return
	}
	saved := paneState{cursor: v.cursor, scrollTop: v.scrollTop, hScroll: v.hScroll}
	switch v.mode {
	case ModeFiles:
		v.filesState = saved
	case ModeChanges:
		v.changesState = saved
	}

	v.mode = m
	var restore paneState
	switch m {
	case ModeFiles:
		restore = v.filesState
	case ModeChanges:
		restore = v.changesState
	}
	v.cursor = restore.cursor
	v.scrollTop = restore.scrollTop
	v.hScroll = restore.hScroll
	v.dirty = true
}

// NextView and PrevView cycle through the available modes — bound to "]"
// and "[" by default, the same keys the editor uses to cycle tabs. Past
// either end they call OnViewOverflow when it's set (the files panel
// continues into the finder's views), and wrap around otherwise.
func (v *View) NextView() { v.cycleView(1) }
func (v *View) PrevView() { v.cycleView(-1) }

func (v *View) cycleView(dir int) {
	next := int(v.mode) + dir
	if next < 0 || next >= modeCount {
		if v.OnViewOverflow != nil {
			v.OnViewOverflow(dir)
			return
		}
		next = (next + modeCount) % modeCount
	}
	v.SetMode(Mode(next))
}

// CurrentMode is the view the tree is showing.
func (v *View) CurrentMode() Mode { return v.mode }

// Refresh invalidates every currently expanded directory so the next
// Render/HandleKey re-reads it from disk, then marks the tree dirty.
//
// fsnotify's debounced signal only says "something under the project
// changed", not which path — so rather than tracking per-path dirtiness,
// every expanded (i.e. currently visible) directory is treated as
// possibly stale and re-scanned. Collapsed directories are left alone,
// preserving the lazy-load contract: only what's visible gets re-read.
func (v *View) Refresh() {
	// The root itself first: it has no row of its own, so invalidateExpanded
	// — which only looks at a node's children — would never reach it, and a
	// file created at the top level of the project would never appear.
	v.root.Loaded = false
	invalidateExpanded(v.root)
	v.dirty = true
}

// invalidateExpanded resets Loaded on every expanded directory so the next
// reloadExpanded call re-reads it from disk.
func invalidateExpanded(n *Node) {
	for _, c := range n.Children {
		if c.IsDir && c.Expanded && c.Loaded {
			c.Loaded = false
			invalidateExpanded(c)
		}
	}
}

// reloadExpanded calls EnsureLoaded on n and, recursively, on every
// expanded child directory — a no-op for anything not invalidated by
// Refresh, since EnsureLoaded itself is idempotent once Loaded.
func reloadExpanded(n *Node) {
	_ = n.EnsureLoaded()
	if !n.IsDir {
		return
	}
	for _, c := range n.Children {
		if c.IsDir && c.Expanded {
			reloadExpanded(c)
		}
	}
}

// ApplyStatus attaches rolled-up git statuses to the currently loaded
// nodes and marks the view dirty so status markers repaint.
func (v *View) ApplyStatus(rolled map[string]gitstatus.Status) {
	var walk func(n *Node)
	walk = func(n *Node) {
		for _, c := range n.Children {
			if rel, ok := relPath(v.root.Path, c.Path); ok {
				c.Status = rolled[rel]
			}
			if c.Loaded {
				walk(c)
			}
		}
	}
	walk(v.root)
	v.dirty = true
}

func (v *View) ensureFresh() {
	if !v.dirty {
		return
	}
	// The synthetic changes tree has nothing on disk to re-read — it's
	// rebuilt wholesale by ApplyChanges instead — so the re-scan only
	// applies in ModeFiles.
	if v.mode == ModeFiles {
		reloadExpanded(v.root)
	}
	v.rows = Flatten(v.activeRoot())
	v.dirty = false
	if v.cursor >= len(v.rows) {
		v.cursor = len(v.rows) - 1
	}
	if v.cursor < 0 {
		v.cursor = 0
	}
}

func (v *View) Render(w layout.Window) {
	v.ensureFresh()

	cols, rows := w.Size()
	w.Clear()
	v.lastHeight = rows

	// A prompt takes the pane's bottom row, so the tree gets one row less
	// to work with — and the scroll clamp below has to agree, or the cursor
	// could sit on the row the prompt is drawn over.
	treeRows := rows
	if v.prompt != promptNone {
		treeRows--
	}
	if treeRows < 0 {
		treeRows = 0
	}

	if v.cursor < v.scrollTop {
		v.scrollTop = v.cursor
	}
	if v.cursor >= v.scrollTop+treeRows {
		v.scrollTop = v.cursor - treeRows + 1
	}
	if v.scrollTop < 0 {
		v.scrollTop = 0
	}

	// hScroll is a manual "peek right" offset (Shift+Left/Right), clamped
	// each frame against the SELECTED row's actual width — so it never
	// scrolls past the end of the very entry you're looking at.
	if v.cursor >= 0 && v.cursor < len(v.rows) {
		selected := segmentsWidth(rowSegments(v.rows[v.cursor], true, v.showIcons))
		v.hScroll = textwidth.ClampScroll(v.hScroll, selected, cols)
	}

	for i := 0; i < treeRows; i++ {
		idx := v.scrollTop + i
		if idx >= len(v.rows) {
			break
		}
		segs := rowSegments(v.rows[idx], idx == v.cursor, v.showIcons)
		w.Println(i, textwidth.SliceSegmentsByDisplayColumn(segs, v.hScroll, cols)...)
	}

	if v.prompt != promptNone && rows > 0 {
		v.renderPrompt(w, rows-1, cols)
	}
	if v.menu != nil {
		v.renderMenu(w, cols, treeRows)
	}
}

// styleForRow colors a row by its git status (see gitstyle), bolds
// directories, marks a broken symlink with FiletreeSymlinkBroken, dims a
// symlink that isn't followed (outside root, or would loop — see
// LinkBlocked), and reverses the currently selected row on top of all of
// that.
func styleForRow(r Row, isCursor bool) layout.Style {
	style := gitstyle.Style(r.Node.Status)
	if r.Node.IsDir {
		style.Attr |= layout.AttrBold
	}
	if r.Node.IsSymlink {
		switch r.Node.LinkState {
		case LinkBroken:
			style.Foreground = theme.Get(theme.FiletreeSymlinkBroken)
		case LinkBlocked:
			style.Attr |= layout.AttrDim
		default:
			// LinkOK: a followed symlink needs no extra styling beyond
			// its glyph. LinkNone is unreachable here — the IsSymlink
			// guard already excludes it.
		}
	}
	if isCursor {
		style.Attr |= layout.AttrReverse
	}
	return style
}

// formatRow renders one tree row as plain text, without icons: the git
// marker, indent, an expand arrow for a directory, a "->" glyph for a
// symlink, the name, and — only for the focused row, to avoid cluttering a
// deep tree — the symlink's own immediate target, so "what does this point
// at" is available without a separate lookup.
func formatRow(r Row, isCursor bool) string {
	prefix, name := rowParts(r, isCursor)
	return prefix + name
}

// rowParts splits formatRow's text into everything before the name (where
// an icon goes, when enabled) and the name with its symlink suffix.
func rowParts(r Row, isCursor bool) (prefix, name string) {
	indent := strings.Repeat("  ", r.Depth)
	arrow := " "
	if r.Node.IsDir {
		if r.Node.Expanded {
			arrow = " ▼"
		} else {
			arrow = " ▶"
		}
		if r.Node.IsSymlink {
			arrow += "→"
		} else {
			arrow += " "
		}
	} else if r.Node.IsSymlink {
		arrow = " →"
	}

	suffix := ""
	if r.Node.IsSymlink && isCursor && r.Node.LinkTarget != "" {
		suffix = " -> " + r.Node.LinkTarget
	}

	return gitstyle.Marker(r.Node.Status) + " " + indent + arrow, r.Node.Name + suffix
}

// rowSegments is one tree row as styled segments. With icons off it's a
// single segment, exactly formatRow's text in styleForRow's style. With
// icons on, a file-type glyph and a space go between the prefix and the
// name: the glyph has its own color unless the row is git-colored (a
// modified or untracked file keeps that signal on its icon too), the row's
// reverse/dim attributes apply to every segment, and a directory's bold
// applies only to its name.
func rowSegments(r Row, isCursor, showIcons bool) []layout.Segment {
	style := styleForRow(r, isCursor)
	prefix, name := rowParts(r, isCursor)
	if !showIcons {
		return []layout.Segment{{Text: prefix + name, Style: style}}
	}

	plain := style
	plain.Attr &^= layout.AttrBold
	icon := iconFor(r.Node)
	iconStyle := plain
	if gitstyle.Style(r.Node.Status) == (layout.Style{}) {
		iconStyle.Foreground = icon.Foreground()
	}
	return []layout.Segment{
		{Text: prefix, Style: plain},
		{Text: icon.Glyph, Style: iconStyle},
		{Text: " ", Style: plain},
		{Text: name, Style: style},
	}
}

// iconFor picks n's glyph. A symlink shows the type of what it resolves
// to — IsDir is already the target's, and a file link is looked up by its
// target's name — or the broken-link glyph when the target is missing.
func iconFor(n *Node) fileicon.Icon {
	switch {
	case n.IsSymlink && n.LinkState == LinkBroken:
		return fileicon.BrokenLink()
	case n.IsDir:
		return fileicon.ForDir(n.Expanded)
	case n.IsSymlink && n.LinkReal != "":
		return fileicon.ForFile(filepath.Base(n.LinkReal))
	default:
		return fileicon.ForFile(n.Name)
	}
}

// segmentsWidth is the total display width of segs.
func segmentsWidth(segs []layout.Segment) int {
	w := 0
	for _, s := range segs {
		w += textwidth.DisplayWidth(s.Text)
	}
	return w
}

// SetShowIcons turns the Nerd Font file-type icons before each name on or
// off — the user config's "icons = true".
func (v *View) SetShowIcons(show bool) {
	v.showIcons = show
}

// treeRows is how many rows the tree itself gets to render into — the
// pane's full height, minus one if a create/rename/delete prompt is
// currently occupying the bottom row. Shared by Render's own clamp and by
// ScrollState/ScrollTo, so a scrollbar interaction while a prompt is open
// can't disagree with what's actually on screen.
func (v *View) treeRows() int {
	rows := v.lastHeight
	if v.prompt != promptNone {
		rows--
	}
	if rows < 0 {
		rows = 0
	}
	return rows
}

// ScrollState implements layout.Scrollable.
func (v *View) ScrollState() layout.ScrollState {
	return layout.ScrollState{Top: v.scrollTop, Viewport: v.treeRows(), Total: len(v.rows)}
}

// ScrollTo implements layout.ScrollTarget. Like the editor's ScrollTo, this
// also has to move the cursor: Render re-derives scrollTop from cursor on
// every frame ("if v.cursor < v.scrollTop ...", "if v.cursor >=
// v.scrollTop+treeRows ..."), so a bare assignment to scrollTop would be
// undone on the very next frame if the cursor were left outside it.
func (v *View) ScrollTo(top int) {
	viewport := v.treeRows()
	maxTop := len(v.rows) - viewport
	if maxTop < 0 {
		maxTop = 0
	}
	if top < 0 {
		top = 0
	}
	if top > maxTop {
		top = maxTop
	}
	v.scrollTop = top

	if viewport > 0 {
		if v.cursor < top {
			v.cursor = top
		} else if v.cursor >= top+viewport {
			v.cursor = top + viewport - 1
		}
	}
	if v.cursor < 0 {
		v.cursor = 0
	}
	if v.cursor >= len(v.rows) {
		v.cursor = len(v.rows) - 1
	}
	v.hScroll = 0 // peeking is per-row: start from the left on the new selection, same as moveCursor
}

func (v *View) HandleKey(k layout.Key) bool {
	if k.EventType == layout.EventRelease {
		return false
	}
	// Before ensureFresh, and before any keymap lookup: a prompt keystroke
	// must not re-read every expanded directory from disk, and must never
	// be matched against a binding — see handlePromptKey.
	if v.menu != nil {
		return v.handleMenuKey(k)
	}
	if v.prompt != promptNone {
		return v.handlePromptKey(k)
	}
	// One-shot, like editor.View's "-- RELOADED --" notice: shown for
	// exactly the render(s) between the keypress that set it and the next
	// keypress, then cleared here before this key is even dispatched.
	v.notice = ""
	v.ensureFresh()
	if v.keymap == nil {
		// A View built via a bare struct literal (as some tests do, to
		// set up a fixture root directly) skips New's initialization —
		// fall back to the defaults rather than consuming no keys.
		v.keymap = Scope.Actions.Resolve(nil)
	}

	switch v.keymap[k.String()] {
	case "peek_right":
		v.scrollRight()
	case "peek_left":
		v.scrollLeft()
	case "move_down":
		v.moveCursor(1)
	case "move_up":
		v.moveCursor(-1)
	case "open_or_expand":
		v.activate()
	case "collapse":
		v.collapse()
	case "create":
		v.beginCreate()
	case "rename":
		v.beginRename()
	case "copy":
		v.beginCopy()
	case "delete":
		v.beginDelete()
	case "show_history":
		v.showHistory()
	case "open_external":
		v.openExternal()
	case "next_view":
		v.NextView()
	case "prev_view":
		v.PrevView()
	default:
		return false
	}
	return true
}

func (v *View) scrollRight() {
	v.hScroll += hScrollStep // clamped against the selected row's width in Render
}

func (v *View) scrollLeft() {
	v.hScroll -= hScrollStep
	if v.hScroll < 0 {
		v.hScroll = 0
	}
}

func (v *View) moveCursor(delta int) {
	v.cursor += delta
	if v.cursor < 0 {
		v.cursor = 0
	}
	if v.cursor >= len(v.rows) {
		v.cursor = len(v.rows) - 1
	}
	v.hScroll = 0 // peeking is per-row: start from the left on the new selection
}

func (v *View) activate() {
	if v.cursor < 0 || v.cursor >= len(v.rows) {
		return
	}
	n := v.rows[v.cursor].Node
	// A symlink that isn't LinkOK is never expandable or openable — IsDir
	// is already false for it (see EnsureLoaded) — but it would otherwise
	// fall through to OnOpen below and try to open a missing or
	// out-of-project file. Refuse explicitly, with a reason, instead.
	if n.IsSymlink && n.LinkState != LinkOK {
		v.reportBlocked(n)
		return
	}
	if n.IsDir {
		wasLoaded := n.Loaded
		_ = n.EnsureLoaded()
		if !wasLoaded && v.OnDirExpanded != nil {
			v.OnDirExpanded(n.realPath())
		}
		if n.Expanded {
			collapseTree(n)
		} else {
			n.Expanded = true
		}
		v.dirty = true
		return
	}
	if v.OnOpen != nil {
		v.OnOpen(n.Path)
	}
}

// showHistory hands the selected file to OnShowHistory. A directory has no
// single-file history to show, so it's ignored rather than opening an
// overlay that would only say "no history".
func (v *View) showHistory() {
	if v.cursor < 0 || v.cursor >= len(v.rows) || v.OnShowHistory == nil {
		return
	}
	if n := v.rows[v.cursor].Node; !n.IsDir {
		v.OnShowHistory(n.Path)
	}
}

// openExternal hands the selected entry — file or directory — to
// OpenFunc, so an .html file opens in the browser and a directory in the
// file manager. A broken or not-followed symlink is refused with the same
// reason activate gives, rather than handed to an OS that would fail
// somewhere nib can't report.
func (v *View) openExternal() {
	if v.cursor < 0 || v.cursor >= len(v.rows) || v.OpenFunc == nil {
		return
	}
	n := v.rows[v.cursor].Node
	if n.IsSymlink && n.LinkState != LinkOK {
		v.reportBlocked(n)
		return
	}
	name := n.Name
	if rel, ok := relPath(v.root.Path, n.Path); ok {
		name = rel
	}
	if err := v.OpenFunc(n.Path); err != nil {
		v.notice = "open failed: " + err.Error()
		return
	}
	v.notice = "opened " + name
}

// reportBlocked sets the one-shot status-bar message shown after activate
// refuses a broken or not-followed symlink — see notice.
func (v *View) reportBlocked(n *Node) {
	switch n.LinkState {
	case LinkBroken:
		v.notice = fmt.Sprintf("%s: symlink target is missing", n.Name)
	case LinkBlocked:
		v.notice = fmt.Sprintf("%s: symlink not followed (outside the project, or a loop)", n.Name)
	default:
		// LinkOK/LinkNone: activate's caller only reaches reportBlocked
		// when LinkState is already known to be Broken or Blocked.
	}
}

// Notice is the current one-shot status message — why a symlink didn't
// open, or what the context menu copied — for a host to surface in its
// status bar. Empty outside the render(s) right after it was set.
func (v *View) Notice() string {
	return v.notice
}

// HandleMouse implements layout.MouseHandler: a right-click on a row opens
// the context menu for it (see menu.go), which is then modal to the pane's
// mouse input until dismissed. Everything else is left unconsumed so App's
// generic handling — focus on click, wheel scrolling — still applies.
func (v *View) HandleMouse(m layout.Mouse) bool {
	if v.menu != nil {
		return v.handleMenuMouse(m)
	}
	if m.EventType != layout.EventPress || m.Button != layout.MouseRight {
		return false
	}
	v.ensureFresh()
	if m.Row < 0 || m.Row >= v.treeRows() {
		return false
	}
	idx := v.scrollTop + m.Row
	if idx >= len(v.rows) {
		return false
	}
	v.openMenu(idx, m.Col, m.Row)
	return true
}

// collapse handles Left/h. On an expanded directory it just closes that
// directory. Otherwise — a file, or an already-collapsed directory — it
// walks up to the parent directory, closes that instead, and moves the
// cursor onto the parent's row, so collapsing works from anywhere inside a
// folder, not just from the folder's own row. There's nothing to do if the
// node is a top-level entry: its parent is the root, which has no row of
// its own to collapse onto.
func (v *View) collapse() {
	if v.cursor < 0 || v.cursor >= len(v.rows) {
		return
	}
	n := v.rows[v.cursor].Node
	if n.IsDir && n.Expanded {
		collapseTree(n)
		v.dirty = true
		return
	}

	parent := n.Parent
	if parent == nil || parent == v.activeRoot() {
		return
	}
	collapseTree(parent)
	v.dirty = true
	v.ensureFresh()
	v.selectNode(parent)
}

// collapseTree closes n and every directory beneath it, so re-expanding n
// later shows only its direct children rather than resurrecting whatever
// subfolders happened to be open before the collapse.
func collapseTree(n *Node) {
	n.Expanded = false
	for _, c := range n.Children {
		if c.IsDir && c.Expanded {
			collapseTree(c)
		}
	}
}

// selectNode puts the cursor on n's row, if n has one.
func (v *View) selectNode(n *Node) bool {
	for i, row := range v.rows {
		if row.Node == n {
			v.cursor = i
			v.hScroll = 0 // peeking is per-row: start from the left on the new selection
			return true
		}
	}
	return false
}

// loadedDirNode returns the in-memory node for absDir if the tree has
// already read that far, or nil. It never touches the disk: a directory the
// tree hasn't loaded has nothing to invalidate, since it will be read fresh
// whenever it's first expanded.
func (v *View) loadedDirNode(absDir string) *Node {
	if absDir == v.root.Path {
		return v.root
	}
	rel, ok := relPath(v.root.Path, absDir)
	if !ok {
		return nil
	}
	n := v.root
	for _, name := range strings.Split(rel, "/") {
		if !n.Loaded {
			return nil
		}
		c := n.child(name)
		if c == nil || !c.IsDir {
			return nil
		}
		n = c
	}
	return n
}

// childOrReload returns n's child named name, re-reading n from disk once if
// it isn't there yet. That second read is what makes revealing a
// just-created path work at any depth: a create can bring whole
// intermediate directories into existence (os.MkdirAll), and their parents
// were last read before any of it was there. The re-read carries existing
// children's state over by name, so nothing already open collapses.
func childOrReload(n *Node, name string) *Node {
	if err := n.EnsureLoaded(); err != nil {
		return nil
	}
	if c := n.child(name); c != nil {
		return c
	}
	n.Loaded = false
	if err := n.EnsureLoaded(); err != nil {
		return nil
	}
	return n.child(name)
}

// revealPath expands (loading from disk as it goes) every directory between
// the root and abs, then leaves the cursor on abs's own row. Reports false
// if abs is the root, sits outside it, or isn't in the tree — e.g. because
// it was created inside a directory the tree can't read.
func (v *View) revealPath(abs string) bool {
	rel, ok := relPath(v.root.Path, abs)
	if !ok {
		return false
	}
	names := strings.Split(rel, "/")

	n := v.root
	for _, name := range names[:len(names)-1] {
		c := childOrReload(n, name)
		if c == nil || !c.IsDir {
			return false
		}
		c.Expanded = true
		n = c
	}
	target := childOrReload(n, names[len(names)-1])
	if target == nil {
		return false
	}

	// Expanding an ancestor changes which rows exist, so re-flatten before
	// looking the target's row up. ensureFresh also re-runs EnsureLoaded on
	// everything expanded, which is a no-op for what was just loaded above.
	v.dirty = true
	v.ensureFresh()
	return v.selectNode(target)
}

// Reveal expands every ancestor directory of abs and puts the cursor on
// its own row. Reports false if abs is the root, sits outside it, or
// isn't reachable in the tree. Exported for hosts that want to locate a
// file opened elsewhere (e.g. from the finder) — see revealPath, which
// does the same thing for the tree's own create/rename flows.
func (v *View) Reveal(abs string) bool {
	return v.revealPath(abs)
}

// syncAfter brings the tree back in step with the disk after a mutation:
// it invalidates the specific directories that changed, re-flattens, and
// leaves the cursor on selectPath (pass "" when there's nothing to select,
// e.g. after a delete).
//
// Refresh would not do: it only invalidates directories that are currently
// EXPANDED, which misses a create or move destination inside a
// collapsed-but-already-loaded folder — the tree would keep showing its
// stale children until something else happened to re-read it.
func (v *View) syncAfter(selectPath string, dirs ...string) {
	for _, d := range dirs {
		if n := v.loadedDirNode(d); n != nil {
			n.Loaded = false
		}
	}
	v.dirty = true
	if selectPath != "" && v.revealPath(selectPath) {
		return
	}
	v.ensureFresh()
}

// moveNodeInTree relocates the node at src to dst within the tree,
// preserving its identity so a renamed or moved directory keeps its
// Expanded/Loaded/Children state and its subtree stays where it was.
//
// Reports false when either end isn't loaded in memory, in which case the
// caller falls back to invalidating both directories and letting
// EnsureLoaded rebuild them — correct, but a renamed directory collapses,
// because EnsureLoaded carries state over by NAME and so reads a rename as
// a delete plus a create.
func (v *View) moveNodeInTree(src, dst string) bool {
	srcParent := v.loadedDirNode(filepath.Dir(src))
	dstParent := v.loadedDirNode(filepath.Dir(dst))
	if srcParent == nil || dstParent == nil {
		return false
	}
	n := srcParent.child(filepath.Base(src))
	if n == nil {
		return false
	}
	if dstParent.child(filepath.Base(dst)) != nil {
		return false // something is already there in the tree; re-read instead
	}

	for i, c := range srcParent.Children {
		if c == n {
			srcParent.Children = append(srcParent.Children[:i], srcParent.Children[i+1:]...)
			break
		}
	}
	n.Parent = dstParent
	n.Retarget(dstParent.Path, filepath.Base(dst))
	dstParent.Children = append(dstParent.Children, n)
	sortChildren(dstParent.Children)
	return true
}
