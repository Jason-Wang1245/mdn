package ui

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// Quad view shows the four prompt sections at once in a 2×2 grid:
//
//	Task  │ Context
//	──────┼────────
//	Rules │ Output
//
// One pane, the current section, is active: it holds the editor. The others
// show their text as it stands. Each pane has a one-row header, and its text
// is inset one column from the left.

// quadRect is the screen rectangle of section i's pane, header included.
func (m Model) quadRect(i int) (x, y, w, h int) {
	bh := m.bodyHeight()
	lw := max((m.width-1)/2, 1)
	rw := max(m.width-lw-1, 1)
	th := max((bh-1)/2, 1)
	bth := max(bh-th-1, 1)
	x, w = 0, lw
	if i%2 == 1 {
		x, w = lw+1, rw
	}
	y, h = editorTop, th
	if i >= 2 {
		y, h = editorTop+th+1, bth
	}
	return x, y, w, h
}

// quadAt is the section whose pane holds screen cell (x, y), or -1.
func (m Model) quadAt(x, y int) int {
	for i := range sections {
		px, py, pw, ph := m.quadRect(i)
		if x >= px && x < px+pw && y >= py && y < py+ph {
			return i
		}
	}
	return -1
}

// editorRect is the screen rectangle the editor occupies.
func (m Model) editorRect() (x, y, w, h int) {
	if m.mode == modeQuad {
		x, y, w, h = m.quadRect(m.section)
		return x + 1, y + 1, max(w-1, 1), max(h-1, 1) // below the header, inset
	}
	edW, _ := m.paneWidths()
	return 0, editorTop, edW, m.bodyHeight()
}

// toggleQuad turns quad view on or off, switching to the prompt first if
// the sandbox is shown.
func (m *Model) toggleQuad() {
	on := m.space == spacePrompt && m.mode == modeQuad
	m.switchTo(spacePrompt, m.section)
	if on {
		m.setMode(modeEdit)
	} else {
		m.setMode(modeQuad)
	}
}

// quadView renders the grid.
func (m Model) quadView(editorView string) string {
	pane := func(i int) string {
		_, _, w, h := m.quadRect(i)
		label := fmt.Sprintf(" F%d %s ", i+1, sections[i].name)
		if m.sectionDirty(i) {
			label = fmt.Sprintf(" F%d %s● ", i+1, sections[i].name)
		}
		var header, body string
		if i == m.section {
			header = m.st.tabActive.Render(label)
			body = editorView
		} else {
			header = m.st.paneHeader.Render(label)
			b := &m.parts[i]
			body = staticPane(b.value, b.placeholder, b.row, max(w-1, 1), max(h-1, 1), m.st)
		}
		box := lipgloss.NewStyle().Width(w).MaxWidth(w)
		return lipgloss.NewStyle().Height(h).MaxHeight(h).Render(
			box.Render(header) + "\n" + box.Height(max(h-1, 1)).MaxHeight(max(h-1, 1)).PaddingLeft(min(1, w-1)).Render(body))
	}
	vdiv := func(h int) string {
		return m.st.divider.Render(strings.TrimSuffix(strings.Repeat("│\n", h), "\n"))
	}
	_, _, lw, th := m.quadRect(0)
	_, _, rw, bth := m.quadRect(3)
	top := lipgloss.JoinHorizontal(lipgloss.Top, pane(0), vdiv(th), pane(1))
	mid := m.st.divider.Render(strings.Repeat("─", lw) + "┼" + strings.Repeat("─", rw))
	bottom := lipgloss.JoinHorizontal(lipgloss.Top, pane(2), vdiv(bth), pane(3))
	return lipgloss.JoinVertical(lipgloss.Left, top, mid, bottom)
}

// staticPane lays out text, wrapped to w columns, in h rows, scrolled so
// that logical line row is in view. Empty text shows the placeholder.
func staticPane(text, placeholder string, row, w, h int, st styles) string {
	if text == "" {
		return st.ghost.Render(ansi.Wrap(placeholder, w, ""))
	}
	var rows []string
	top := 0 // first visual row of logical line row
	for i, line := range strings.Split(text, "\n") {
		if i == row {
			top = len(rows)
		}
		line = strings.ReplaceAll(line, "\t", strings.Repeat(" ", tabSize))
		rows = append(rows, strings.Split(ansi.Wrap(line, w, ""), "\n")...)
	}
	off := 0
	if top >= h {
		off = top - h + 1
	}
	rows = rows[off:min(off+h, len(rows))]
	return strings.Join(rows, "\n")
}
