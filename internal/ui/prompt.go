package ui

import (
	"fmt"
	"path/filepath"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/atotto/clipboard"

	"mdn/internal/doc"
)

// space is the workspace the editor shows: the free-form sandbox note or the
// structured prompt. Each keeps its own files.
type space int

const (
	spaceSandbox space = iota
	spacePrompt
)

// section is one part of the structured prompt.
type section struct {
	name, file, placeholder string
}

var sections = [...]section{
	{"Task", "task.md", "What should the AI do? State the task in a sentence or two…"},
	{"Context", "context.md", "Background the AI needs: audience, inputs, relevant details… (type @ to mention a file)"},
	{"Rules", "rules.md", "Constraints, tone and style, things to avoid…"},
	{"Output", "output.md", "The end goal: what a good result looks like and the format to return it in…"},
}

const sandboxPlaceholder = "Start writing…"

// buffer is one document the editor can show. The textarea holds the active
// buffer's text; the others keep their text and cursor here.
type buffer struct {
	doc         *doc.Doc
	placeholder string
	value       string
	row, col    int
}

// loadPrompt loads every prompt section from dir.
func loadPrompt(dir string) ([len(sections)]buffer, error) {
	var bs [len(sections)]buffer
	for i, s := range sections {
		d, content, err := doc.Load(filepath.Join(dir, s.file))
		if err != nil {
			return bs, err
		}
		bs[i] = buffer{doc: d, value: content, placeholder: s.placeholder}
	}
	return bs, nil
}

// buf is the buffer shown in the editor.
func (m *Model) buf() *buffer {
	if m.space == spacePrompt {
		return &m.parts[m.section]
	}
	return &m.sandbox
}

// curDoc is the document shown in the editor.
func (m Model) curDoc() *doc.Doc { return m.buf().doc }

// buffers lists every buffer: the sandbox, then the prompt sections.
func (m *Model) buffers() []*buffer {
	bs := []*buffer{&m.sandbox}
	for i := range m.parts {
		bs = append(bs, &m.parts[i])
	}
	return bs
}

// textOf is b's current text, which for the active buffer is the editor's.
func (m *Model) textOf(b *buffer) string {
	if b == m.buf() {
		return m.editor.Value()
	}
	return b.value
}

// dirty reports whether any buffer, in either space, has unsaved changes.
func (m Model) dirty() bool {
	for _, b := range m.buffers() {
		if b.doc.Dirty(m.textOf(b)) {
			return true
		}
	}
	return false
}

// sectionDirty reports whether prompt section i has unsaved changes.
func (m Model) sectionDirty(i int) bool {
	b := &m.parts[i]
	return b.doc.Dirty(m.textOf(b))
}

// switchTo shows space sp in the editor; sec picks the prompt section.
func (m *Model) switchTo(sp space, sec int) {
	if sp == m.space && (sp == spaceSandbox || sec == m.section) {
		return
	}
	b := m.buf()
	b.value, b.row, b.col = m.editor.Value(), m.editor.Line(), m.editor.Column()
	// Quad view belongs to the prompt: leaving it there brings it back.
	switch {
	case sp == spaceSandbox && m.mode == modeQuad:
		m.mode, m.lastSoloMode, m.quadLater = modeEdit, modeEdit, true
	case sp == spacePrompt && m.space == spaceSandbox && m.quadLater:
		m.quadLater = false
		if m.mode == modeEdit {
			m.mode, m.lastSoloMode = modeQuad, modeQuad
		}
	}
	m.space = sp
	if sp == spacePrompt {
		m.section = sec
	}
	m.loadBuffer()
}

// loadBuffer puts the active buffer into the editor, cursor and all.
func (m *Model) loadBuffer() {
	b := m.buf()
	m.menu = popupMenu{}
	m.dragging = false
	m.clearGhosts()
	m.cancelCompletion()
	m.editor.ClearSelection()
	m.editor.Placeholder = b.placeholder
	m.setValueAt(b.value, b.row, b.col)
	m.editor, _ = m.editor.Update(repositionMsg{}) // scroll the cursor into view
	m.reopenCopilot()
	m.resize() // quad panes differ in size; also refreshes the preview
	if m.mode == modeSplit {
		m.syncScroll()
	}
}

// nextSection cycles to the next prompt section.
func (m *Model) nextSection() {
	m.switchTo(spacePrompt, (m.section+1)%len(sections))
}

// toggleSpace switches between the sandbox and the prompt.
func (m *Model) toggleSpace() {
	if m.space == spacePrompt {
		m.switchTo(spaceSandbox, 0)
	} else {
		m.switchTo(spacePrompt, m.section)
	}
}

// promptText assembles the prompt from its sections: a "## Name" heading
// over each section that has text, empty sections left out.
func (m Model) promptText() string {
	var parts []string
	for i, s := range sections {
		b := &m.parts[i]
		text := strings.TrimRight(strings.TrimLeft(m.textOf(b), "\n"), " \t\n")
		if strings.TrimSpace(text) == "" {
			continue
		}
		parts = append(parts, "## "+s.name+"\n\n"+text)
	}
	return strings.Join(parts, "\n\n")
}

// copyAll copies the whole prompt (or, in the sandbox, the whole note) to
// the system clipboard and, by OSC 52, the terminal's.
func (m *Model) copyAll() tea.Cmd {
	text, what := m.editor.Value(), m.curDoc().Name()
	if m.space == spacePrompt {
		text, what = m.promptText(), "prompt"
	}
	if strings.TrimSpace(text) == "" {
		return m.setStatus("Nothing to copy: the "+what+" is empty", true)
	}
	status := fmt.Sprintf("Copied %s (%d words)", what, len(strings.Fields(text)))
	return tea.Batch(
		func() tea.Msg { _ = clipboard.WriteAll(text); return nil },
		tea.SetClipboard(text),
		m.setStatus(status, false),
	)
}

// spaceBuffers lists the buffers of the space shown: the sandbox, or every
// prompt section.
func (m *Model) spaceBuffers() []*buffer {
	if m.space == spaceSandbox {
		return []*buffer{&m.sandbox}
	}
	return m.buffers()[1:]
}

// spaceName names the space shown, for status messages.
func (m Model) spaceName() string {
	if m.space == spacePrompt {
		return "prompt"
	}
	return "note"
}

// spaceEmpty reports whether every buffer of the space shown is empty.
func (m Model) spaceEmpty() bool {
	for _, b := range m.spaceBuffers() {
		if m.textOf(b) != "" {
			return false
		}
	}
	return true
}

// clearAll empties the space shown: the sandbox note, or all the prompt
// sections. The other space is left alone. Nothing changes on disk until
// the next save.
func (m *Model) clearAll() tea.Cmd {
	for _, b := range m.spaceBuffers() {
		b.value, b.row, b.col = "", 0, 0
	}
	m.clearGhosts()
	m.cancelCompletion()
	m.editor.ClearSelection()
	m.setValueAt("", 0, 0)
	m.refreshPreview(true)
	return tea.Batch(m.contentChanged(),
		m.setStatus("Cleared the "+m.spaceName()+"; cmd+s to save", false))
}

// previewSource is the Markdown the preview shows: the current buffer, or
// the whole assembled prompt in the prompt's read view.
func (m Model) previewSource() string {
	if m.space == spacePrompt && m.mode == modeRead {
		return m.promptText()
	}
	return m.editor.Value()
}

// ---------------------------------------------------------------- title bar

// titleTarget is a clickable span of the title bar.
type titleTarget struct {
	x0, x1  int // screen columns [x0, x1)
	section int // prompt section, or copyTarget / quadTarget
}

const (
	copyTarget = -1
	quadTarget = -2
)

// titleParts builds the title bar's left and right halves and the clickable
// spans in them: the section tabs and the quad and copy buttons.
func (m Model) titleParts() (left, right string, targets []titleTarget) {
	left = m.st.badge[m.mode].Render(m.mode.String())
	if m.space == spaceSandbox {
		left += m.st.spaceTag.Render("sandbox") + m.st.title.Render(m.curDoc().Name())
		if m.curDoc().Dirty(m.editor.Value()) {
			left += m.st.dirty.Render("● ")
		}
		if dir := filepath.Dir(m.curDoc().Path); dir != "." {
			right = m.st.status.Render(dir)
		}
		return left, right, nil
	}

	left += m.st.bar.Render(" ")
	for i, s := range sections {
		label := fmt.Sprintf(" %d %s ", i+1, s.name)
		if m.sectionDirty(i) {
			label = fmt.Sprintf(" %d %s● ", i+1, s.name)
		}
		st := m.st.tab
		if i == m.section {
			st = m.st.tabActive
		}
		x := lipgloss.Width(left)
		left += st.Render(label)
		targets = append(targets, titleTarget{x, lipgloss.Width(left), i})
	}
	quad := m.st.quadBtn
	if m.mode == modeQuad {
		quad = m.st.quadBtnOn
	}
	buttons := []struct {
		text   string
		target int
	}{
		{quad.Render("⊞ quad"), quadTarget},
		{m.st.copyBtn.Render("⧉ copy prompt"), copyTarget},
	}
	var spans []titleTarget
	for _, b := range buttons {
		x := lipgloss.Width(right)
		right += b.text + m.st.bar.Render(" ")
		spans = append(spans, titleTarget{x, x + lipgloss.Width(b.text), b.target})
	}
	if lipgloss.Width(left)+lipgloss.Width(right) <= m.width { // fill keeps it
		off := m.width - lipgloss.Width(right)
		for _, t := range spans {
			targets = append(targets, titleTarget{t.x0 + off, t.x1 + off, t.section})
		}
	}
	return left, right, targets
}

func (m Model) titleBar() string {
	left, right, _ := m.titleParts()
	return m.fill(left, right)
}

// clickTitle handles a click on the title bar at column x.
func (m Model) clickTitle(x int) (tea.Model, tea.Cmd) {
	_, _, targets := m.titleParts()
	for _, t := range targets {
		if x < t.x0 || x >= t.x1 {
			continue
		}
		switch t.section {
		case copyTarget:
			return m, m.copyAll()
		case quadTarget:
			m.toggleQuad()
			return m, nil
		}
		m.switchTo(spacePrompt, t.section)
		return m, nil
	}
	return m, nil
}
