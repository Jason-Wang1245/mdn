# mdn

A terminal editor for AI prompts. Write a prompt in four sections (task,
context, rules and output), hop between them with one key, and copy the
assembled prompt with another. A free-form Markdown sandbox sits alongside
it, with a live rendered preview, a `/` command menu for inserting blocks,
and optional GitHub Copilot suggestions as ghost text.

Built with [Bubble Tea](https://github.com/charmbracelet/bubbletea),
[Lip Gloss](https://github.com/charmbracelet/lipgloss) and
[Glamour](https://github.com/charmbracelet/glamour).

## Features

- **Prompt editor**: a structured prompt in four sections, **Task**,
  **Context**, **Rules** and **Output**, each shown as a tab. Switch with
  `shift+tab`, `F1`…`F4` or `cmd+1`…`cmd+4`, or click a tab. `F5` (or the
  **⊞ quad** button) shows all four at once in a grid. Press `cmd+y` (or click
  **⧉ copy prompt**) to copy the whole prompt to the clipboard.
- **Sandbox**: a free-form Markdown note, as before. `cmd+t` switches between
  the sandbox and the prompt editor; each keeps its own files.
- **Three views**: edit, read (rendered Markdown), and side-by-side split.
- **Slash commands**: type `/` to insert headings, lists, to-dos, quotes,
  callouts, code blocks, tables, links, images, math blocks, collapsible
  sections, dividers, and date/time stamps.
- **File mentions**: type `@` to fuzzy-find a file under the working
  directory and insert its path, like `@docs/guide.md`.
- **Copilot ghost text**: inline suggestions from the GitHub Copilot language
  server, accepted whole or word by word.
- **Safe saves**: files are written atomically (temp file + rename) and keep
  their existing permissions. You are asked before quitting with unsaved changes.
- **Light/dark aware**: the preview follows your terminal's background color.

## Requirements

- Go **1.27.3** or newer (see `go.mod`)
- Optional, for Copilot: Node.js plus the Copilot language server
  ```sh
  npm i -g @github/copilot-language-server
  ```
  If it isn't installed globally, mdn falls back to `npx @github/copilot-language-server`.

mdn runs on macOS, Linux and Windows. It is pure Go with no cgo.

## Install

```sh
git clone <repo-url> mdn
cd mdn
go build -o mdn .
```

To cross-compile, for example for Linux from a Mac:

```sh
GOOS=linux GOARCH=amd64 go build -o mdn-linux .   # or GOARCH=arm64
```

## Usage

```sh
mdn                 # open the prompt editor
mdn --sandbox       # open the sandbox (mdn's global notes file)
mdn todo.md         # open the sandbox on todo.md (created on first save)
mdn --no-copilot    # run without Copilot
```

mdn has two modes, and `cmd+t` switches between them at any time:

- **Prompt editor**: the prompt's four sections. mdn starts here when you
  don't name a file.
- **Sandbox**: a single free-form Markdown file: the one you name, or else
  the global notes file.

The two keep separate global storage, under `mdn` in your user config
directory. Each prompt section is its own Markdown file in `prompt/`
(`task.md`, `context.md`, `rules.md`, `output.md`):

| OS | Sandbox notes | Prompt sections |
| --- | --- | --- |
| macOS | `~/Library/Application Support/mdn/notes.md` | `~/Library/Application Support/mdn/prompt/` |
| Linux | `$XDG_CONFIG_HOME/mdn/notes.md` (default `~/.config/mdn/notes.md`) | `$XDG_CONFIG_HOME/mdn/prompt/` |
| Windows | `%AppData%\mdn\notes.md` | `%AppData%\mdn\prompt\` |

Set `$MDN_FILE` to use a different notes file, and `$MDN_PROMPT_DIR` to use
a different prompt directory. Missing directories are created on first save.

`cmd+s` saves the file you are editing plus anything else with unsaved
changes, in either mode, and quitting asks first if anything is unsaved.

### The copied prompt

`cmd+y` copies the sections as one Markdown document, each under a `##`
heading. Empty sections are left out:

```markdown
## Task

Summarise the attached report for the leadership team.

## Rules

- Keep it under 200 words.
- No jargon.
```

The prompt editor's read view (`cmd+r`) shows the whole prompt as it will be
copied; split view (`cmd+\`) previews the section you are editing. In the
sandbox, `cmd+y` copies the whole note.

### Flags

| Flag | Description |
| --- | --- |
| `--sandbox` | Open the sandbox instead of the prompt editor. |
| `--server PATH` | Path to `copilot-language-server` (a binary or `language-server.js`). Overrides `$COPILOT_LANGUAGE_SERVER`. |
| `--log PATH` | Copilot log file (default: `$TMPDIR/mdn.log`). |
| `--no-copilot` | Disable GitHub Copilot suggestions. |
| `--login` | Sign in to GitHub Copilot and exit. |
| `--logout` | Sign out of GitHub Copilot and exit. |

## Keys

Shortcuts are listed as `cmd+…`. Terminals that support the kitty keyboard
protocol (Ghostty, kitty, WezTerm) pass Cmd through. In terminals that keep
Cmd for themselves (Terminal.app, or iTerm2 by default), and on Linux and
Windows, use `ctrl+…` instead. The exceptions are `cmd+a`, whose
Ctrl form is `ctrl+o`, because many terminals send `ctrl+a` and `ctrl+e` for
`home` / `end`, and `cmd+k`, whose Ctrl form is `ctrl+j`, because `ctrl+k`
deletes to the end of the line.

### General

| Key | Action |
| --- | --- |
| `cmd+s` | Save |
| `cmd+q` | Quit |
| `cmd+g` | Toggle help |
| `cmd+r` | Toggle edit / read view (`cmd+e` also works) |
| `cmd+\` | Toggle split view |
| `cmd+t` | Switch between the sandbox and the prompt editor |
| `pgup` / `pgdn` | Scroll |

### Prompt editor

| Key | Action |
| --- | --- |
| `shift+tab` | Next section (Task → Context → Rules → Output → Task) |
| `F1` … `F4` | Go to Task / Context / Rules / Output (from the sandbox too) |
| `F5` / click **⊞ quad** | Toggle quad view: all four sections at once, in a 2×2 grid |
| `cmd+1` … `cmd+4` | Same as `F1` … `F4` |
| `cmd+y` | Copy the whole prompt (in the sandbox, the whole note) |
| Click a tab / **⧉ copy prompt** | Go to that section / copy the prompt |

In **quad view** the sections are laid out as Task and Context on top, Rules
and Output below. One pane is active and holds the cursor; the others show
their text as it stands. Make another pane active with `F1` … `F4`,
`shift+tab` or a click. `cmd+r` and `cmd+\` still switch to the read and
split views, and quad view comes back when you return to the prompt from the
sandbox.

Many terminals keep `cmd+t` (new tab) and `cmd+1` … `cmd+9` (go to tab) for
themselves, even ones that pass other Cmd keys through. There, use `ctrl+t`,
and `F1` … `F4`, `alt+1` … `alt+4` (on macOS, set Option to act as Meta) or, in terminals
that speak the kitty keyboard protocol, `ctrl+1` … `ctrl+4`.

### Editing

| Key | Action |
| --- | --- |
| Click / drag | Place the cursor / select text (drag past the top or bottom edge to scroll) |
| `cmd+c` / `cmd+x` / `cmd+v` | Copy / cut / paste |
| `cmd+a` / `ctrl+o` | Select all |
| `cmd+k` / `ctrl+j` | Clear everything in the current space: all four prompt sections, or the sandbox note. Press it twice to confirm; the other space is untouched, and nothing is written until you save |
| `tab` | Indent (or accept a Copilot suggestion) |
| `home` / `end`, `ctrl+a` / `ctrl+e`, `cmd+←` / `cmd+→` | Line start / end |
| `ctrl+home` / `ctrl+end`, `cmd+↑` / `cmd+↓` | Document start / end |
| `shift+←` / `shift+→`, `shift+↑` / `shift+↓` | Extend the selection by a character / line |
| `shift+home` / `shift+end`, `cmd+shift+←` / `cmd+shift+→` | Select to line start / end |
| `ctrl+shift+home` / `ctrl+shift+end`, `cmd+shift+↑` / `cmd+shift+↓` | Select to document start / end |

On a Mac keyboard without Home/End keys, `fn+shift+←` / `fn+shift+→` is
`shift+home` / `shift+end`; use it in terminals that keep Cmd for themselves.

### Copilot

| Key | Action |
| --- | --- |
| `tab` | Accept suggestion |
| `ctrl+→` / `alt+→` | Accept next word |
| `esc` | Dismiss suggestion |
| `alt+]` / `alt+[` | Next / previous suggestion |
| `ctrl+/` | Request a suggestion now |
| `cmd+l` | Sign in to Copilot |

### Slash commands

Type `/` at the start of a word to open the menu. Keep typing to filter it,
use `↑`/`↓` to pick a command, `enter` to apply it, and `esc` to close the menu.

| Command | Inserts |
| --- | --- |
| `/h1` … `/h6` | Heading (replaces the current line's prefix) |
| `/text` | Plain paragraph (removes the prefix) |
| `/bullet`, `/numbered`, `/todo` | `- `, `1. `, `- [ ] ` |
| `/quote`, `/callout` | `> `, `> [!note] ` |
| `/code` | Fenced code block |
| `/table` | 3-column table |
| `/divider` | `---` |
| `/link`, `/image` | `[](url)`, `![](url)` |
| `/math` | `$$ … $$` block |
| `/details` | `<details>` collapsible section |
| `/date`, `/time`, `/now` | Current date, time, or both |

Most commands also match aliases, such as `/ul`, `/task`, `/hr` and `/today`.

### File mentions

Type `@` at the start of a word to search the files under the directory you
started mdn in. Keep typing to fuzzy-filter by name or path, use `↑`/`↓` to
pick one, and:

| Key | Action |
| --- | --- |
| `enter` | Insert the path, e.g. `@docs/guide.md` |
| `tab` | On a folder, open it (`@docs/`) to narrow the list; on a file, same as `enter` |
| `esc` | Close the menu and keep the typed text |

Paths are relative to the working directory. Inside a git repository the list
comes from git, so ignored files are left out; elsewhere hidden files and
`node_modules` are skipped.

## GitHub Copilot

Suggestions need a GitHub account with Copilot access. To sign in, either
press `cmd+l` inside the editor or run:

```sh
mdn --login
```

mdn shows a one-time code and opens `https://github.com/login/device` in your
browser. The code is also copied to the clipboard, if your terminal supports
OSC 52. On a headless machine or over SSH, open the URL yourself and enter the
code.

The language server is found in this order:

1. `--server`
2. `$COPILOT_LANGUAGE_SERVER`
3. `copilot-language-server` on `PATH`
4. `npx --yes @github/copilot-language-server`

A path ending in `.js` is run with `node`. Diagnostics are written to the log
file (see `--log`).

## Development

```sh
go test ./...
```

The live Copilot test talks to the real language server. It needs an account
that is already signed in:

```sh
MDN_LIVE=1 go test ./internal/copilot -run TestLive
```

### Layout

```
main.go              CLI flags, headless login/logout, program startup
internal/ui          Bubble Tea model: editor, prompt sections, preview, / and @ menus, ghost text
internal/copilot     Copilot language-server client and server discovery
internal/lsp         JSON-RPC / LSP connection over stdio
internal/doc         Loading and atomic saving of documents, default storage paths
internal/textpos     Rune column / byte offset / LSP UTF-16 position conversions
```
