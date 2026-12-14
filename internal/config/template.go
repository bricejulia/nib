package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/bricejulia/nib/internal/theme"
)

// Template renders a starting-point config file: every default
// keybinding, commented out, grouped by scope, so the user can see
// exactly what's bindable and uncomment/edit a line to override it, plus
// worked examples of the "lsp" directive.
func Template(scopes []Scope) string {
	var b strings.Builder
	b.WriteString(`# nib config
#
# Uncomment and edit a line below to override that keybinding, or add a
# new "keybind" line entirely. Format:
#
#   keybind = <scope>:<trigger> = <action>
#
# "global" is the default scope and its ":" prefix may be omitted, e.g.
#
#   keybind = ctrl+p = open_finder
#
# A trigger is a "+"-joined combination of modifiers (ctrl, alt, super,
# shift) and a key — either a single character (x, ], ?) or a named key
# (up, down, left, right, enter, tab, esc, pageup, pagedown, home, end,
# backspace, space). Modifier names and named keys are case-insensitive; a
# single-character key is not (x and X are different keys).
#
# Press Ctrl+l (the "reload_config" binding below) to apply changes to
# this file without restarting nib — or just close the editor Ctrl+o
# opened it in, which reloads automatically. The one exception: a
# language server already running for an "lsp" line you just changed
# keeps using its old command until nib restarts.


# --- language servers ---
#
# Register a language server for a language:
#
#   lsp = <language> = <command args...>
#
# The language name is the one nib's grammar detection reports, shown in
# the status bar next to the file's LSP indicator:
#
#   go ●   server running
#   go ○   server configured, but not running (binary missing? see Ctrl+D)
#   go     no server configured for this language
#
# The command must be on your PATH and speak LSP over stdin/stdout. These
# merge over nib's built-in defaults, so a line here wins.
#
# PHP — pick one (nib defaults to intelephense; uncomment to change):
#   lsp = php = intelephense --stdio         # npm i -g intelephense
#   lsp = php = phpactor language-server     # fully open source alternative
#
# TypeScript/JavaScript/JSX/TSX — pick one (nib defaults to
# typescript-language-server; uncomment to change). The same command covers
# all four; set it once per language name if you want different servers:
#   lsp = typescript = typescript-language-server --stdio   # npm i -g typescript-language-server typescript
#   lsp = typescript = vtsls --stdio                        # alternative wrapper around VS Code's tsserver
#
# JSON (nib defaults to vscode-json-language-server, which also formats
# with "F"; typescript-language-server doesn't handle .json files):
#   lsp = json = vscode-json-language-server --stdio   # npm i -g vscode-langservers-extracted
#
# Some other common servers:
#   lsp = python = pyright-langserver --stdio
#   lsp = rust   = rust-analyzer
#   lsp = c      = clangd


# --- theme ---
#
# Pick a built-in color theme:
#
#   theme = <name>
#
`)
	fmt.Fprintf(&b, "# Built-in themes: %s. Falls back to\n", strings.Join(theme.BuiltinNames, ", "))
	fmt.Fprintf(&b, "# %q if this line is omitted or misspells a theme name — check the\n", theme.DefaultName)
	b.WriteString(`# debug log (Ctrl+D) for a warning if so. Colors are restricted to the 16
# standard ANSI colors nib ever draws with, so every theme renders
# reasonably on any terminal regardless of its own color scheme.
#
# Override any individual color, on top of whichever theme is active:
#
#   color = <role> = <color>
#
# <color> is one of: default black red green yellow blue magenta cyan
# white brightblack brightred brightgreen brightyellow brightblue
# brightmagenta brightcyan brightwhite (bright colors may also be spelled
# with a hyphen, e.g. bright-red).
#
# Roles, grouped by where they show up:
#   git_modified git_added git_deleted git_renamed git_conflicted git_header
#     — file tree/finder status markers, the editor gutter, diff +/- lines
#       and hunk headers, and the blame/hunk popups (B/H)
#   syntax_comment syntax_string syntax_constant syntax_keyword
#   syntax_function syntax_type
#     — source code highlighting
#   diagnostic_error diagnostic_warning diagnostic_info
#     — language-server/parse-error markers in the editor gutter
#   debug_warn debug_error
#     — the debug log (Ctrl+D)
#   filetree_prompt_error
#     — inline error text in the file tree's create/rename/copy/delete prompt
#   filetree_symlink_broken
#     — a symlink in the file tree whose target is missing
#   filetree_icon
#     — folder and generic-file icons when "icons = true" is set
#   editor_selection
#     — the mouse-selection highlight
#   editor_whitespace
#     — the space/tab glyphs drawn when "whitespace = true" is set
#   conflict_left conflict_base conflict_right
#     — a merge conflict's marker lines and gutter bar, per side
#   ui_focus_border
#     — the focused pane's border and title
#
# Example — keep "default" but make added/deleted git markers brighter:
#   theme = default
#   color = git_added = brightgreen
#   color = git_deleted = brightred


# --- tabs & whitespace ---
#
# Pick whether Tab inserts spaces or a literal tab character, and the
# indent width, per language:
#
#   tabmode = <language|default> = <spaces|tabs>[:<width>]
#
# "default" is the fallback for any language without its own line. The
# language name is the same one the "lsp" directive above and the status
# bar's language indicator use. The ":<width>" suffix is optional.
#
# nib ships per-language defaults, and a tabmode line replaces the one for
# its language. The built-ins: spaces:2 for json, yaml, toml, html, css,
# scss, javascript, typescript, tsx, ruby, lua, xml, twig, markdown;
# spaces:4 for php, python, rust, java, kotlin, swift, sql, dockerfile;
# tabs:4 for go, make, and everything else (default).
#
#   tabmode = default = tabs:4
#   tabmode = yaml     = spaces:2
#
# Toggle spaces/tabs for just the current file with Ctrl+Alt+t, without
# touching this config.
#
# Show spaces and tab-fill as visible glyphs in the editor:
#
#   whitespace = true
#
# Any other value (or omitting the line) leaves it off. Its color is the
# "editor_whitespace" role, overridable like any other color = line above.


# --- soft wrap ---
#
# Start every editor pane with long lines wrapped onto the next rows,
# instead of scrolling sideways:
#
#   wrap = true
#
# Any other value (or omitting the line) leaves it off. Toggle it for every
# pane at once with Alt+w, without touching this config.


# --- Option key (macOS) ---
#
# Some terminals (e.g. Rex) report Option either as a modifier OR as the
# character it composes ({ is Option+( on a French layout), never both.
#
#   option_as_alt = false   # Option types characters like { } [ ] | ~
#   option_as_alt = true    # Option acts as Alt for Alt+<key> bindings
#
# false also disables the double-Shift finder shortcut (use Ctrl+P).
# Unset, it defaults to false on macOS and true elsewhere. Needs a restart.


# --- file icons ---
#
# Show Nerd Font file-type icons in the file tree (needs a Nerd Font
# patched terminal font, e.g. from https://www.nerdfonts.com):
#
#   icons = true
#
# Any other value (or omitting the line) leaves them off. Folders and
# unrecognised files use the "filetree_icon" role; known file types have
# their own color.


# --- memory ---
#
# Change the heap size (in MiB) that triggers the prompt offering to
# close a file to free memory. Defaults to 500 when omitted.
#
#   memwatch = 500
`)

	for _, s := range scopes {
		b.WriteString("\n# --- ")
		b.WriteString(s.Name)
		b.WriteString(" ---\n")
		prefix := s.Name + ":"
		if s.Name == "global" {
			prefix = ""
		}
		for _, act := range s.Actions {
			// The description on its own line, so uncommenting a keybind
			// line below it leaves nothing trailing on that line.
			fmt.Fprintf(&b, "# %s\n", act.Desc)
			for _, key := range act.Keys {
				fmt.Fprintf(&b, "# keybind = %s%s = %s\n", prefix, key, act.ID)
			}
		}
	}

	return b.String()
}

// EnsureFile writes Template(scopes) to path if no file exists there yet
// (creating any missing parent directories); it leaves an existing file
// untouched. Returns the (possibly newly created) path.
func EnsureFile(path string, scopes []Scope) error {
	if _, err := os.Stat(path); err == nil {
		return nil
	} else if !os.IsNotExist(err) {
		return err
	}

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(Template(scopes)), 0o644)
}
