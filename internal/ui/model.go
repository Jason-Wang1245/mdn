// Package ui implements the mdn terminal editor.
package ui

import (
	"context"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"charm.land/bubbles/v2/help"
	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/textarea"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"mdn/internal/copilot"
	"mdn/internal/doc"
)

type mode int

const (
	modeEdit mode = iota
	modeRead
	modeSplit
	modeQuad // the prompt's four sections in a grid
)

func (m mode) String() string {
	return [...]string{"EDIT", "READ", "SPLIT", "QUAD"}[m]
}

type promptKind int

const (
	promptNone promptKind = iota
	promptConfirmQuit
	promptConfirmClear
)

type clearStatusMsg struct{ seq int }

// Options configures optional editor features.
type Options struct {
	// StartCopilot launches the GitHub Copilot language server. Nil
	// disables Copilot suggestions.
	StartCopilot func(ctx context.Context, opts copilot.Options) (*copilot.Client, error)
	// Send delivers a message to the running program (tea.Program.Send);
	// required with StartCopilot.
	Send func(tea.Msg)
	// Logger receives Copilot diagnostics; nil discards them.
	Logger *log.Logger
	// Root is the directory the "@" file menu lists; empty means the
	// working directory.
	Root string
	// PromptDir holds the prompt editor's section files; empty means
	// doc.DefaultPromptDir.
	PromptDir string
	// StartInPrompt opens the prompt editor instead of the sandbox.
	StartInPrompt bool
}

// Model is the root Bubble Tea model.
type Model struct {
	opts    Options
	editor  textarea.Model
	preview viewport.Model
	help    help.Model
	keys    keyMap
	st      styles
	rend    renderer

	space   space                 // sandbox or prompt
	sandbox buffer                // the free-form note
	parts   [len(sections)]buffer // the prompt's sections
	section int                   // the prompt section shown

	dark          bool
	mode          mode
	lastSoloMode  mode // mode to return to when leaving split
	quadLater     bool // left the prompt in quad view; restore it on return
	width, height int
	showHelp      bool
	prompt        promptKind
	quitAfterSave bool
	dragging      bool // a mouse selection is in progress

	status    string
	statusErr bool
	statusSeq int

	renderSeq    int
	renderedText string // the source the preview currently shows
	renderedW    int
	renderedDark bool

	menu  popupMenu
	files fileIndex
	cp    copilotState
	now   func() time.Time
}

// New creates the editor for the document at path.
func New(path string, opts Options) (Model, error) {
	d, content, err := doc.Load(path)
	if err != nil {
		return Model{}, err
	}
	promptDir := opts.PromptDir
	if promptDir == "" {
		if promptDir, err = doc.DefaultPromptDir(); err != nil {
			return Model{}, err
		}
	}
	parts, err := loadPrompt(promptDir)
	if err != nil {
		return Model{}, err
	}

	ed := textarea.New()
	ed.KeyMap = editorKeys()
	ed.Prompt = ""
	ed.ShowLineNumbers = true
	ed.CharLimit = 0
	// MaxHeight caps the visible rows (not the document length) and sizes
	// the line-number gutter; 999 gives a stable 3-digit gutter.
	ed.MaxHeight = 999
	ed.MaxWidth = 0
	// Use the terminal's cursor so it sits in front of Copilot ghost text
	// instead of covering it.
	ed.SetVirtualCursor(false)
	ed.Focus()

	m := Model{
		opts:    opts,
		sandbox: buffer{doc: d, value: content, placeholder: sandboxPlaceholder},
		parts:   parts,
		editor:  ed,
		preview: viewport.New(),
		help:    help.New(),
		keys:    defaultKeys(),
		dark:    true,
		now:     time.Now,
	}
	m.files.root = opts.Root
	if m.files.root == "" {
		m.files.root, _ = os.Getwd()
	}
	if opts.StartInPrompt {
		m.space = spacePrompt
	}
	b := m.buf()
	m.editor.Placeholder = b.placeholder
	m.editor.SetValue(b.value)
	m.editor.MoveToBegin()
	m.applyTheme()
	return m, nil
}

func (m Model) Init() tea.Cmd {
	return tea.Batch(tea.RequestBackgroundColor, m.startCopilot())
}

func (m *Model) applyTheme() {
	m.st = newStyles(m.dark)
	m.editor.SetStyles(textarea.DefaultStyles(m.dark))
	m.help.Styles = help.DefaultStyles(m.dark)
}

// ---------------------------------------------------------------- layout

func (m Model) bodyHeight() int { return max(m.height-2, 1) }

// paneWidths returns editor and preview widths for the current mode.
func (m Model) paneWidths() (ed, pv int) {
	switch m.mode {
	case modeSplit:
		ed = max((m.width-1)/2, 1)
		return ed, max(m.width-ed-1, 1)
	case modeRead:
		return m.width, m.width
	default:
		return m.width, m.width
	}
}

func (m *Model) resize() {
	_, pvW := m.paneWidths()
	_, _, edW, edH := m.editorRect()
	h := m.bodyHeight()
	// Quad panes are narrow; leave the line-number gutter out.
	m.editor.ShowLineNumbers = m.mode != modeQuad
	m.editor.SetWidth(max(edW, 1))
	m.editor.SetHeight(edH)
	m.preview.SetWidth(pvW)
	m.preview.SetHeight(h)
	m.help.SetWidth(m.width)
	m.refreshPreview(true)
}

// refreshPreview re-renders the preview if it is visible and stale.
func (m *Model) refreshPreview(force bool) {
	if m.mode == modeEdit || m.mode == modeQuad || m.width == 0 {
		return
	}
	_, w := m.paneWidths()
	src := m.previewSource()
	if !force && src == m.renderedText && w == m.renderedW && m.dark == m.renderedDark {
		return
	}
	off := m.preview.YOffset()
	m.preview.SetContent(m.rend.render(src, w, m.dark))
	m.preview.SetYOffset(off)
	m.renderedText, m.renderedW, m.renderedDark = src, w, m.dark
	if m.mode == modeSplit {
		m.syncScroll()
	}
}

// syncScroll keeps the preview roughly aligned with the editor cursor.
func (m *Model) syncScroll() {
	lines := m.editor.LineCount()
	if lines <= 1 {
		m.preview.GotoTop()
		return
	}
	frac := float64(m.editor.Line()) / float64(lines-1)
	maxOff := max(m.preview.TotalLineCount()-m.preview.Height(), 0)
	m.preview.SetYOffset(int(frac * float64(maxOff)))
}

func (m *Model) setMode(md mode) {
	if md == modeQuad && m.space != spacePrompt {
		md = modeEdit // quad view is the prompt's alone
	}
	m.menu = popupMenu{} // the editor may move
	if md != modeSplit {
		m.lastSoloMode = md
	}
	if md == modeRead {
		m.clearGhosts()
		m.cancelCompletion()
	}
	m.mode = md
	m.resize()
	if md == modeRead {
		m.syncScroll()
	}
}

// ---------------------------------------------------------------- status

func (m *Model) setStatus(s string, isErr bool) tea.Cmd {
	m.status, m.statusErr = s, isErr
	m.statusSeq++
	seq := m.statusSeq
	return tea.Tick(3*time.Second, func(time.Time) tea.Msg { return clearStatusMsg{seq} })
}

// ---------------------------------------------------------------- update

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if nm, cmd, ok := m.updateCopilot(msg); ok {
		return nm, cmd
	}
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.resize()
		return m, nil

	case tea.BackgroundColorMsg:
		m.dark = msg.IsDark()
		m.applyTheme()
		m.refreshPreview(true)
		return m, nil

	case clearStatusMsg:
		if msg.seq == m.statusSeq {
			m.status = ""
		}
		return m, nil

	case fileScanMsg:
		if msg.seq == m.files.seq {
			m.files.entries, m.files.loaded, m.files.loading = msg.entries, true, false
			if m.menu.active && m.menu.trigger == '@' {
				m.refilter(true)
			}
		}
		return m, nil

	case renderTickMsg:
		if msg.seq == m.renderSeq {
			m.refreshPreview(false)
		}
		return m, nil

	case tea.MouseWheelMsg:
		m.menu = popupMenu{}
		return m.handleWheel(msg)

	case tea.MouseClickMsg, tea.MouseMotionMsg, tea.MouseReleaseMsg:
		return m.handleMouse(msg.(tea.MouseMsg))

	case tea.PasteMsg:
		m.menu = popupMenu{}
		if m.mode == modeRead {
			return m, nil
		}
		return m.updateEditor(msg)

	case tea.KeyPressMsg:
		return m.handleKey(msg)
	}

	// Anything else (cursor blink, clipboard results, …) goes to the
	// focused components.
	var cmds []tea.Cmd
	var cmd tea.Cmd
	before := m.editor.Value()
	m.editor, cmd = m.editor.Update(msg)
	cmds = append(cmds, cmd)
	if m.editor.Value() != before { // e.g. a clipboard paste arriving
		cmds = append(cmds, m.contentChanged())
	}
	return m, tea.Batch(cmds...)
}

func (m Model) handleWheel(msg tea.MouseWheelMsg) (tea.Model, tea.Cmd) {
	m.clearGhosts()
	m.cancelCompletion()
	edW, _ := m.paneWidths()
	toPreview := m.mode == modeRead || (m.mode == modeSplit && msg.X > edW)
	if toPreview {
		var cmd tea.Cmd
		m.preview, cmd = m.preview.Update(msg)
		return m, cmd
	}
	for range 3 {
		switch msg.Button {
		case tea.MouseWheelUp:
			m.editor.CursorUp()
		case tea.MouseWheelDown:
			m.editor.CursorDown()
		}
	}
	if m.mode == modeSplit {
		m.syncScroll()
	}
	return m, nil
}

func (m Model) handleKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch m.prompt {
	case promptConfirmQuit:
		switch {
		case key.Matches(msg, m.keys.Quit):
			return m, tea.Quit
		case key.Matches(msg, m.keys.Save):
			m.prompt = promptNone
			m.quitAfterSave = true
			return m.save()
		default:
			m.prompt = promptNone
			return m, m.setStatus("Quit cancelled", false)
		}
	case promptConfirmClear:
		m.prompt = promptNone
		if key.Matches(msg, m.keys.ClearAll) {
			return m, m.clearAll()
		}
		return m, m.setStatus("Clear cancelled", false)
	}

	if m.cp.signIn != nil {
		if key.Matches(msg, m.keys.Quit) {
			return m, tea.Quit
		}
		return m.handleSignInKey(msg)
	}

	if m.showHelp {
		// Any key dismisses help; quit still works.
		m.showHelp = false
		if !key.Matches(msg, m.keys.Quit) {
			return m, nil
		}
	}

	switch {
	case key.Matches(msg, m.keys.Quit):
		if m.dirty() {
			m.menu = popupMenu{}
			m.prompt = promptConfirmQuit
			return m, nil
		}
		return m, tea.Quit
	case key.Matches(msg, m.keys.Save):
		return m.save()
	case key.Matches(msg, m.keys.Help):
		m.showHelp = true
		return m, nil
	case key.Matches(msg, m.keys.SignIn):
		return m, m.startSignIn()
	case key.Matches(msg, m.keys.ToggleRead):
		next := modeRead
		if m.mode == modeRead {
			next = modeEdit
		}
		m.setMode(next)
		return m, nil
	case key.Matches(msg, m.keys.Split):
		if m.mode == modeSplit {
			m.setMode(m.lastSoloMode)
		} else {
			m.setMode(modeSplit)
		}
		return m, nil
	case key.Matches(msg, m.keys.ToggleSpace):
		m.toggleSpace()
		return m, nil
	case key.Matches(msg, m.keys.CopyAll):
		return m, m.copyAll()
	case key.Matches(msg, m.keys.ClearAll):
		if m.spaceEmpty() {
			return m, m.setStatus("Nothing to clear: the "+m.spaceName()+" is empty", false)
		}
		m.menu = popupMenu{}
		m.prompt = promptConfirmClear
		return m, nil
	case key.Matches(msg, m.keys.Quad):
		m.toggleQuad()
		return m, nil
	case key.Matches(msg, m.keys.NextSection):
		if m.space == spacePrompt {
			m.nextSection()
		}
		return m, nil
	}
	for i, k := range m.keys.Sections {
		if key.Matches(msg, k) {
			m.switchTo(spacePrompt, i)
			return m, nil
		}
	}

	if m.mode == modeRead {
		var cmd tea.Cmd
		m.preview, cmd = m.preview.Update(msg)
		return m, cmd
	}

	if m.menu.active {
		switch msg.String() {
		case "up", "ctrl+p":
			if n := m.menu.count(); n > 0 {
				m.menu.sel = (m.menu.sel - 1 + n) % n
			}
			return m, nil
		case "down", "ctrl+n":
			if n := m.menu.count(); n > 0 {
				m.menu.sel = (m.menu.sel + 1) % n
			}
			return m, nil
		case "esc":
			m.menu = popupMenu{}
			return m, nil
		case "enter", "tab":
			if m.menu.count() > 0 {
				if m.menu.trigger == '@' {
					return m, m.applyFile(msg.String() == "tab")
				}
				return m, m.applySlash()
			}
			m.menu = popupMenu{} // no match: behave normally
		}
	}

	if g, ok := m.ghost(); ok {
		switch {
		case key.Matches(msg, m.keys.Accept):
			return m, m.acceptGhost(g)
		case key.Matches(msg, m.keys.AcceptWord):
			return m, m.acceptWord(g)
		case key.Matches(msg, m.keys.Dismiss):
			m.clearGhosts()
			return m, nil
		case key.Matches(msg, m.keys.NextSuggestion):
			m.cycleGhost(1)
			return m, nil
		case key.Matches(msg, m.keys.PrevSuggestion):
			m.cycleGhost(-1)
			return m, nil
		}
	}

	if move, ok := m.selectionMove(msg); ok {
		m.menu = popupMenu{}
		m.selectTo(move)
		// Moving the cursor invalidates suggestions.
		m.clearGhosts()
		m.cancelCompletion()
		if m.mode == modeSplit {
			m.syncScroll()
		}
		return m, nil
	}

	switch {
	case key.Matches(msg, m.keys.Suggest):
		m.menu = popupMenu{}
		m.clearGhosts()
		return m, m.requestCompletion(true)
	case key.Matches(msg, m.keys.Copy):
		return m, m.copySelection()
	case key.Matches(msg, m.keys.Cut):
		if m.editor.HasSelection() {
			m.menu = popupMenu{}
			cmd := m.copySelection()
			m.editor.DeleteSelection()
			return m, tea.Batch(cmd, m.contentChanged())
		}
		return m, nil
	case key.Matches(msg, m.keys.Indent):
		m.menu = popupMenu{}
		if m.editor.HasSelection() {
			m.editor.DeleteSelection()
		}
		m.editor.InsertString("  ")
		return m, m.contentChanged()
	case msg.String() == "enter":
		if m.continueList() {
			return m, m.contentChanged()
		}
	}
	return m.updateEditor(msg)
}

// updateEditor forwards msg to the textarea and reacts to content changes.
func (m Model) updateEditor(msg tea.Msg) (tea.Model, tea.Cmd) {
	before := m.editor.Value()
	row, col := m.editor.Line(), m.editor.Column()
	var cmd tea.Cmd
	m.editor, cmd = m.editor.Update(msg)
	cmd = tea.Batch(cmd, m.syncMenu(msg))
	if m.editor.Value() != before {
		if m.advanceGhost(before, row, col) {
			return m, tea.Batch(cmd, m.previewChanged())
		}
		return m, tea.Batch(cmd, m.contentChanged())
	}
	if m.editor.Line() != row || m.editor.Column() != col {
		// Moving the cursor invalidates suggestions.
		m.clearGhosts()
		m.cancelCompletion()
	}
	if m.mode == modeSplit {
		m.syncScroll()
	}
	return m, cmd
}

// ---------------------------------------------------------------- slash menu

// currentLine returns the cursor's logical line as runes.
func (m Model) currentLine() []rune {
	lines := strings.Split(m.editor.Value(), "\n")
	if r := m.editor.Line(); r >= 0 && r < len(lines) {
		return []rune(lines[r])
	}
	return nil
}

// syncMenu opens the "/" or "@" menu when the trigger is typed at a word
// boundary and keeps its query in step with the text after the trigger. It
// returns a command that rescans files when the "@" menu opens.
func (m *Model) syncMenu(msg tea.Msg) tea.Cmd {
	line := m.currentLine()
	col := m.editor.Column()
	var cmd tea.Cmd
	if !m.menu.active {
		kp, ok := msg.(tea.KeyPressMsg)
		if !ok || (kp.Text != "/" && kp.Text != "@") || col < 1 || col > len(line) ||
			string(line[col-1]) != kp.Text {
			return nil
		}
		if col >= 2 && line[col-2] != ' ' && line[col-2] != '\t' {
			return nil
		}
		trigger := line[col-1]
		m.menu = popupMenu{active: true, trigger: trigger, row: m.editor.Line(), startCol: col - 1, query: "\x00"}
		if trigger == '@' {
			cmd = m.startScan()
		}
	}

	s := &m.menu
	if m.editor.Line() != s.row || col <= s.startCol || col > len(line) || line[s.startCol] != s.trigger {
		*s = popupMenu{}
		return cmd
	}
	q := string(line[s.startCol+1 : col])
	stop := " \t/"
	if s.trigger == '@' {
		stop = " \t"
	}
	if strings.ContainsAny(q, stop) {
		*s = popupMenu{}
		return cmd
	}
	if q != s.query {
		s.query = q
		m.refilter(false)
	}
	return cmd
}

// refilter recomputes the menu's matches for its query. keepSel holds on to
// the selected row (for a file list that refreshed underneath the menu).
func (m *Model) refilter(keepSel bool) {
	s := &m.menu
	if s.trigger == '@' {
		var cur string
		if keepSel && s.sel < len(s.files) {
			cur = s.files[s.sel].path
		}
		s.files, s.sel = filterFiles(m.files.entries, s.query), 0
		for i, f := range s.files {
			if f.path == cur {
				s.sel = i
			}
		}
		return
	}
	s.matches, s.sel = filterCommands(s.query), 0
}

// applyFile replaces the typed "@query" with "@path" for the selected
// entry. With descend, a selected directory ("@internal/") keeps the menu
// open on its contents.
func (m *Model) applyFile(descend bool) tea.Cmd {
	s := m.menu
	e := s.files[s.sel]
	ins := fileMention(e)

	lines := strings.Split(m.editor.Value(), "\n")
	line := []rune(lines[s.row])
	end := min(m.editor.Column(), len(line))
	lines[s.row] = string(line[:s.startCol]) + ins + string(line[end:])
	col := s.startCol + len([]rune(ins))
	m.setValueAt(strings.Join(lines, "\n"), s.row, col)

	if descend && e.dir {
		m.menu.query = e.display()
		m.refilter(false)
	} else {
		m.menu = popupMenu{}
	}
	return m.contentChanged()
}

// applySlash removes the typed "/query" and runs the selected command.
func (m *Model) applySlash() tea.Cmd {
	s := m.menu
	m.menu = popupMenu{}
	c := s.matches[s.sel]

	lines := strings.Split(m.editor.Value(), "\n")
	line := []rune(lines[s.row])
	end := min(m.editor.Column(), len(line))
	rest := append(append([]rune{}, line[:s.startCol]...), line[end:]...)
	col := s.startCol
	if c.isBlock && col == len(rest) {
		// "some text /h1" → "# some text", without the trailing space.
		for col > 0 && rest[col-1] == ' ' {
			col--
		}
		rest = rest[:col]
	}
	lines[s.row] = string(rest)

	row := s.row
	if c.isBlock {
		lines[row], col = applyBlock(lines[row], c.prefix, col)
	} else {
		lines, row, col = applyInsert(lines, row, col, c.insert(m.now()), c.ownLines)
	}
	m.setValueAt(strings.Join(lines, "\n"), row, col)
	return m.contentChanged()
}

// setValueAt replaces the buffer and puts the cursor at a logical (row,
// col). The textarea only moves by wrapped visual lines, so step down one
// logical line at a time from the end of each line's last wrapped segment.
func (m *Model) setValueAt(value string, row, col int) {
	m.editor.SetValue(value)
	m.editor.MoveToBegin()
	lines := strings.Split(value, "\n")
	for r := 0; r < row && r < len(lines)-1; r++ {
		m.editor.SetCursorColumn(len([]rune(lines[r])))
		m.editor.CursorDown()
	}
	m.editor.SetCursorColumn(col)
}

// contentChanged reacts to a buffer edit: it drops stale Copilot
// suggestions, syncs the document, and schedules a new suggestion and a
// preview render.
func (m *Model) contentChanged() tea.Cmd {
	m.clearGhosts()
	m.syncCopilot()
	return tea.Batch(m.previewChanged(), m.scheduleCompletion())
}

// previewChanged schedules a debounced preview render in split mode.
func (m *Model) previewChanged() tea.Cmd {
	if m.mode != modeSplit {
		return nil
	}
	m.renderSeq++
	return scheduleRender(m.renderSeq)
}

// ---------------------------------------------------------------- lists

// listRe matches a Markdown list marker: indent, bullet or number, spacing,
// optional task checkbox.
var listRe = regexp.MustCompile(`^(\s*)([-*+]|\d+[.)])(\s+)(\[[ xX]\]\s+)?`)

// continueList handles Enter on a list item. It returns false when the
// regular newline behaviour should apply.
func (m *Model) continueList() bool {
	if m.editor.HasSelection() {
		return false
	}
	lines := strings.Split(m.editor.Value(), "\n")
	row := m.editor.Line()
	if row < 0 || row >= len(lines) {
		return false
	}
	line := []rune(lines[row])
	loc := listRe.FindStringSubmatchIndex(string(line))
	if loc == nil {
		return false
	}
	markerRunes := len([]rune(string(line)[:loc[1]]))
	col := m.editor.Column()
	if col < markerRunes {
		return false
	}

	// Empty item: Enter ends the list by clearing the marker.
	if strings.TrimSpace(string(line[markerRunes:])) == "" && col == len(line) {
		for range len(line) {
			m.editor, _ = m.editor.Update(tea.KeyPressMsg{Code: tea.KeyBackspace})
		}
		return true
	}

	s := string(line)
	indent, bullet, gap := s[loc[2]:loc[3]], s[loc[4]:loc[5]], s[loc[6]:loc[7]]
	if n, err := strconv.Atoi(strings.TrimRight(bullet, ".)")); err == nil {
		bullet = strconv.Itoa(n+1) + bullet[len(bullet)-1:]
	}
	next := indent + bullet + gap
	if loc[8] >= 0 {
		next += "[ ] "
	}
	m.editor.InsertString("\n" + next)
	return true
}

// ---------------------------------------------------------------- saving

// save writes the current buffer, and every other buffer with unsaved
// changes, in both spaces.
func (m Model) save() (tea.Model, tea.Cmd) {
	m.menu = popupMenu{}
	var sandbox, prompt bool
	for _, b := range m.buffers() {
		text := m.textOf(b)
		if b != m.buf() && !b.doc.Dirty(text) {
			continue
		}
		if err := b.doc.Save(text); err != nil {
			m.quitAfterSave = false
			return m, m.setStatus("Save failed: "+err.Error(), true)
		}
		if b == &m.sandbox {
			sandbox = true
		} else {
			prompt = true
		}
	}
	if m.quitAfterSave {
		return m, tea.Quit
	}
	var saved []string
	if sandbox {
		saved = append(saved, m.sandbox.doc.Path)
	}
	if prompt {
		saved = append(saved, "prompt ("+filepath.Dir(m.parts[0].doc.Path)+")")
	}
	if m.space == spacePrompt && len(saved) == 2 {
		saved[0], saved[1] = saved[1], saved[0]
	}
	return m, m.setStatus("Saved "+strings.Join(saved, " and "), false)
}

// ---------------------------------------------------------------- view

func (m Model) View() tea.View {
	v := tea.NewView("")
	v.AltScreen = true
	v.MouseMode = tea.MouseModeCellMotion
	v.WindowTitle = m.curDoc().Name() + " — mdn"
	if m.space == spacePrompt {
		v.WindowTitle = "prompt — mdn"
	}
	if m.width == 0 {
		return v
	}

	var body string
	editorView := m.spliceGhost(m.editor.View())
	switch {
	case m.cp.signIn != nil:
		body = lipgloss.Place(m.width, m.bodyHeight(), lipgloss.Center, lipgloss.Center, m.signInView())
	case m.showHelp:
		box := m.st.helpBox.Render(
			lipgloss.NewStyle().Bold(true).Render("mdn — keyboard shortcuts") + "\n\n" +
				m.help.FullHelpView(m.keys.FullHelp()) + "\n\n" +
				m.help.Styles.FullKey.Render("/") + " " +
				m.help.Styles.FullDesc.Render("type / for commands (/h2, /todo, /code, /table…)") + "\n" +
				m.help.Styles.FullKey.Render("@") + " " +
				m.help.Styles.FullDesc.Render("type @ to mention a file from the working directory") + "\n\n" +
				lipgloss.NewStyle().Bold(true).Render("Prompt editor") + "\n" +
				m.help.FullHelpView(m.keys.PromptHelp()) + "\n\n" +
				lipgloss.NewStyle().Bold(true).Render("GitHub Copilot") + "\n" +
				m.help.FullHelpView(m.keys.CopilotHelp()) + "\n" +
				m.help.Styles.ShortDesc.Render("press any key to close"))
		body = lipgloss.Place(m.width, m.bodyHeight(), lipgloss.Center, lipgloss.Center, box)
	case m.mode == modeEdit:
		body = editorView
	case m.mode == modeRead:
		body = m.preview.View()
	case m.mode == modeQuad:
		body = m.quadView(editorView)
	default:
		edW, pvW := m.paneWidths()
		h := m.bodyHeight()
		div := m.st.divider.Render(strings.TrimSuffix(strings.Repeat("│\n", h), "\n"))
		left := lipgloss.NewStyle().Width(edW).Height(h).MaxHeight(h).Render(editorView)
		right := lipgloss.NewStyle().Width(pvW).Height(h).MaxHeight(h).Render(m.preview.View())
		body = lipgloss.JoinHorizontal(lipgloss.Top, left, div, right)
	}
	body = lipgloss.NewStyle().Height(m.bodyHeight()).MaxHeight(m.bodyHeight()).Render(body)

	content := lipgloss.JoinVertical(lipgloss.Left, m.titleBar(), body, m.statusBar())
	if m.menu.active && !m.showHelp && m.prompt == promptNone && m.mode != modeRead {
		content = m.overlayMenu(content)
	}
	// Components have minimum sizes; never draw past the window.
	v.Content = lipgloss.NewStyle().MaxWidth(m.width).MaxHeight(m.height).Render(content)
	if c := m.editor.Cursor(); c != nil && m.mode != modeRead && !m.showHelp &&
		m.cp.signIn == nil {
		x, y, _, _ := m.editorRect()
		c.X += x
		c.Y += y
		v.Cursor = c
	}
	return v
}

// overlayMenu draws the popup menu just below its trigger (or above it when
// there's no room), clamped to the editor pane.
func (m Model) overlayMenu(content string) string {
	cur := m.editor.Cursor()
	if cur == nil {
		return content
	}
	ex, ey, edW, _ := m.editorRect()
	x := ex + cur.Position.X - (m.editor.Column() - m.menu.startCol)
	y := ey + cur.Position.Y

	// Rows between the title bar (row 0) and status bar (row height-1).
	below := m.height - 1 - (y + 1)
	above := y - 1
	empty := "No matching commands"
	if m.menu.trigger == '@' {
		empty = "No matching files"
		if !m.files.loaded {
			empty = "Scanning files…"
		}
	}
	box := renderMenu(m.st, m.menu, edW, max(below, above), empty)
	bw, bh := lipgloss.Width(box), lipgloss.Height(box)
	py := y + 1
	if bh > below && above > below {
		py = max(y-bh, 1)
	}
	px := max(min(x, ex+edW-bw), 0)
	return lipgloss.NewCompositor(
		lipgloss.NewLayer(content),
		lipgloss.NewLayer(box).X(px).Y(py).Z(1),
	).Render()
}

// fill lays out left and right on one bar-styled line of the full width.
func (m Model) fill(left, right string) string {
	gap := m.width - lipgloss.Width(left) - lipgloss.Width(right)
	if gap < 0 {
		right = ""
		gap = max(m.width-lipgloss.Width(left), 0)
	}
	line := left + m.st.bar.Render(strings.Repeat(" ", gap)) + right
	return lipgloss.NewStyle().MaxWidth(m.width).Render(line)
}

func (m Model) statusBar() string {
	hint := m.st.hint.Render("cmd+g help")
	switch m.prompt {
	case promptConfirmQuit:
		return m.fill(m.st.statusErr.Render("Unsaved changes!"),
			m.st.hint.Render("cmd+s save & quit · cmd+q discard · any key cancel"))
	case promptConfirmClear:
		return m.fill(m.st.statusErr.Render("Clear the whole "+m.spaceName()+"?"),
			m.st.hint.Render("cmd+k again to clear · any key cancel"))
	}
	if m.menu.active && m.mode != modeRead {
		hint := "↑↓ select · enter apply · esc close"
		if m.menu.trigger == '@' {
			hint = "↑↓ select · tab open folder · enter insert · esc close"
		}
		return m.fill(m.st.status.Render(string(m.menu.trigger)+m.menu.query), m.st.hint.Render(hint))
	}
	// The longer hint names the prompt keys; it gives way to the short one
	// when the line is full.
	long := m.st.hint.Render("cmd+t prompt · cmd+g help")
	if m.space == spacePrompt {
		long = m.st.hint.Render("⇧tab next · cmd+y copy · cmd+g help")
	}
	cp := m.copilotIndicator()
	withHint := func(left string) string {
		if lipgloss.Width(left)+lipgloss.Width(cp+long) <= m.width {
			return m.fill(left, cp+long)
		}
		return m.fill(left, cp+hint)
	}
	if m.status != "" {
		st := m.st.statusMsg
		if m.statusErr {
			st = m.st.statusErr
		}
		return withHint(st.Render(m.status))
	}

	var info string
	if m.mode == modeRead {
		info = fmt.Sprintf("%3.0f%%", m.preview.ScrollPercent()*100)
	} else {
		info = fmt.Sprintf("Ln %d, Col %d", m.editor.Line()+1, m.editor.Column()+1)
	}
	words := len(strings.Fields(m.editor.Value()))
	info += fmt.Sprintf(" · %d words", words)
	if m.space == spacePrompt && m.mode != modeRead {
		info += fmt.Sprintf(" (%d total)", len(strings.Fields(m.promptText())))
	} else if m.space == spacePrompt {
		info = fmt.Sprintf("%3.0f%% · %d words", m.preview.ScrollPercent()*100, len(strings.Fields(m.promptText())))
	}
	return withHint(m.st.status.Render(info))
}
