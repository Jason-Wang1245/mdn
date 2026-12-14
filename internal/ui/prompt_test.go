package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

// newPromptModel opens the editor in the prompt space with the given section
// files already on disk (by file name, e.g. "task.md").
func newPromptModel(t *testing.T, files map[string]string) (Model, string, string) {
	t.Helper()
	notes := filepath.Join(t.TempDir(), "notes.md")
	dir := t.TempDir()
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	m, err := New(notes, Options{PromptDir: dir, StartInPrompt: true})
	if err != nil {
		t.Fatal(err)
	}
	return send(m, tea.WindowSizeMsg{Width: 80, Height: 24}), notes, dir
}

var shiftTab = tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift}

func altDigit(n rune) tea.KeyPressMsg { return tea.KeyPressMsg{Code: n, Mod: tea.ModAlt} }

func TestPromptSectionsKeepTheirText(t *testing.T) {
	m, _, _ := newPromptModel(t, map[string]string{"context.md": "ctx"})
	if m.space != spacePrompt || m.section != 0 {
		t.Fatalf("want prompt task section, got space %v section %d", m.space, m.section)
	}
	m = send(m, typeText("write a poem")...)

	m = send(m, shiftTab)
	if m.section != 1 || m.editor.Value() != "ctx" {
		t.Fatalf("shift+tab: section %d value %q", m.section, m.editor.Value())
	}
	m = send(m, typeText(" more")...)

	m = send(m, altDigit('1'))
	if m.section != 0 || m.editor.Value() != "write a poem" {
		t.Fatalf("alt+1: section %d value %q", m.section, m.editor.Value())
	}
	if m.editor.Column() != len("write a poem") {
		t.Fatalf("cursor not restored: col %d", m.editor.Column())
	}

	// Cycling wraps around after the last section.
	m = send(m, tea.KeyPressMsg{Code: tea.KeyF4}, shiftTab)
	if m.section != 0 {
		t.Fatalf("shift+tab from the last section: section %d", m.section)
	}
}

func TestSandboxAndPromptAreSeparate(t *testing.T) {
	m, notes, dir := newPromptModel(t, nil)
	m = send(m, typeText("the task")...)
	m = send(m, cmdKey('t'))
	if m.space != spaceSandbox || m.editor.Value() != "" {
		t.Fatalf("cmd+t: space %v value %q", m.space, m.editor.Value())
	}
	m = send(m, typeText("scratch")...)

	// Unsaved work in the other space still counts as dirty.
	if !m.dirty() {
		t.Fatal("expected dirty")
	}
	m = send(m, cmdKey('s'))
	if b, _ := os.ReadFile(notes); string(b) != "scratch" {
		t.Fatalf("notes file: %q", b)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "task.md")); string(b) != "the task" {
		t.Fatalf("task file: %q", b)
	}
	if m.dirty() {
		t.Fatal("save should clear every buffer")
	}

	m = send(m, cmdKey('t'))
	if m.space != spacePrompt || m.editor.Value() != "the task" {
		t.Fatalf("back to prompt: space %v value %q", m.space, m.editor.Value())
	}
	// cmd+N jumps from the sandbox straight to a section.
	m = send(m, cmdKey('t'), cmdKey('3'))
	if m.space != spacePrompt || m.section != 2 {
		t.Fatalf("cmd+3 from sandbox: space %v section %d", m.space, m.section)
	}
	for i, k := range []tea.KeyPressMsg{{Code: tea.KeyF2}, {Code: tea.KeyF1}, {Code: tea.KeyF4}, {Code: tea.KeyF3}} {
		want := []int{1, 0, 3, 2}[i]
		m = send(m, cmdKey('t'), k) // from the sandbox each time
		if m.space != spacePrompt || m.section != want {
			t.Fatalf("%s from sandbox: space %v section %d, want %d", k, m.space, m.section, want)
		}
	}
}

func TestQuitAsksWhenOtherSpaceIsDirty(t *testing.T) {
	m, _, _ := newPromptModel(t, nil)
	m = send(m, typeText("x")...)
	m = send(m, cmdKey('t'))
	m = send(m, cmdKey('q'))
	if m.prompt != promptConfirmQuit {
		t.Fatal("quit should ask about the unsaved prompt")
	}
}

func TestPromptText(t *testing.T) {
	m, _, _ := newPromptModel(t, map[string]string{
		"task.md":   "\nSummarise the report.\n\n",
		"rules.md":  "- be brief\n- no jargon\n",
		"output.md": "   \n",
	})
	want := "## Task\n\nSummarise the report.\n\n## Rules\n\n- be brief\n- no jargon"
	if got := m.promptText(); got != want {
		t.Fatalf("got %q\nwant %q", got, want)
	}
	// Unsaved edits are included.
	m = send(m, cmdKey('2'))
	m = send(m, typeText("Q3 numbers")...)
	if !strings.Contains(m.promptText(), "## Context\n\nQ3 numbers\n\n## Rules") {
		t.Fatalf("edit missing: %q", m.promptText())
	}
}

func TestCopyPrompt(t *testing.T) {
	m, _, _ := newPromptModel(t, nil)
	nm, cmd := m.Update(cmdKey('y'))
	m = nm.(Model)
	if cmd == nil || !m.statusErr || !strings.Contains(m.status, "empty") {
		t.Fatalf("empty prompt: status %q err %v", m.status, m.statusErr)
	}
	m = send(m, typeText("do it")...)
	nm, cmd = m.Update(cmdKey('y'))
	m = nm.(Model)
	if cmd == nil || m.statusErr || !strings.Contains(m.status, "Copied prompt") {
		t.Fatalf("copy: status %q err %v", m.status, m.statusErr)
	}
}

func TestTitleBarClicks(t *testing.T) {
	m, _, _ := newPromptModel(t, nil)
	line := strings.SplitN(plain(m), "\n", 2)[0]
	for i, s := range sections {
		if !strings.Contains(line, s.name) {
			t.Fatalf("tab %d %q missing from %q", i, s.name, line)
		}
	}
	x := lipgloss.Width(line[:strings.Index(line, "Rules")])
	m = send(m, click(x, 0), release(x, 0))
	if m.section != 2 {
		t.Fatalf("click on Rules tab: section %d", m.section)
	}

	m = send(m, typeText("rule")...)
	x = lipgloss.Width(line[:strings.Index(line, "copy prompt")])
	nm, cmd := m.Update(click(x, 0))
	if cmd == nil || !strings.Contains(nm.(Model).status, "Copied prompt") {
		t.Fatalf("copy button: status %q", nm.(Model).status)
	}
}

func TestPromptReadViewShowsWholePrompt(t *testing.T) {
	m, _, _ := newPromptModel(t, map[string]string{"task.md": "alpha", "output.md": "omega"})
	m = send(m, ctrl('r'))
	out := plain(m)
	if !strings.Contains(out, "alpha") || !strings.Contains(out, "omega") || !strings.Contains(out, "Output") {
		t.Fatalf("read view should render the whole prompt:\n%s", out)
	}
}

func TestPromptViewFitsWindow(t *testing.T) {
	for _, sz := range [][2]int{{80, 24}, {30, 6}, {3, 2}} {
		m, _, _ := newPromptModel(t, map[string]string{"task.md": "# t\n\n- a"})
		m = send(m, tea.WindowSizeMsg{Width: sz[0], Height: sz[1]})
		for _, md := range []tea.Msg{nil, ctrl('r'), ctrl('\\'), shiftTab} {
			if md != nil {
				m = send(m, md)
			}
			content := m.View().Content
			if h := lipgloss.Height(content); h > sz[1] {
				t.Errorf("%v mode %v: height %d > %d", sz, m.mode, h, sz[1])
			}
			if w := lipgloss.Width(content); w > sz[0] {
				t.Errorf("%v mode %v: width %d > %d", sz, m.mode, w, sz[0])
			}
		}
	}
}
