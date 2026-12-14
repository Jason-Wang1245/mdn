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

func TestClearAllPromptLeavesSandbox(t *testing.T) {
	m, notes, dir := newPromptModel(t, map[string]string{"task.md": "task", "rules.md": "rules"})
	m = send(m, cmdKey('t'))
	m = send(m, typeText("scratch")...)
	m = send(m, cmdKey('t'), altDigit('2'))
	m = send(m, typeText("ctx")...)

	// The first press asks; any other key cancels.
	m = send(m, cmdKey('k'))
	if m.prompt != promptConfirmClear || !strings.Contains(plain(m), "Clear the whole prompt?") {
		t.Fatalf("expected clear confirmation, prompt=%v", m.prompt)
	}
	m = send(m, tea.KeyPressMsg{Code: tea.KeyEscape})
	if m.prompt != promptNone || m.editor.Value() != "ctx" {
		t.Fatalf("esc should cancel: prompt=%v value=%q", m.prompt, m.editor.Value())
	}

	// Confirming (here with the ctrl+j fallback) empties every section.
	m = send(m, ctrl('j'), ctrl('j'))
	for i := range sections {
		if got := m.textOf(&m.parts[i]); got != "" {
			t.Fatalf("section %d not cleared: %q", i, got)
		}
	}
	if m.editor.Value() != "" {
		t.Fatalf("editor not cleared: %q", m.editor.Value())
	}

	// The sandbox keeps its text, and switching back to a section shows it empty.
	m = send(m, cmdKey('t'))
	if m.editor.Value() != "scratch" {
		t.Fatalf("sandbox changed: %q", m.editor.Value())
	}
	m = send(m, altDigit('1'))
	if m.editor.Value() != "" {
		t.Fatalf("task section after clear: %q", m.editor.Value())
	}

	// Nothing touches disk until save.
	if b, _ := os.ReadFile(filepath.Join(dir, "task.md")); string(b) != "task" {
		t.Fatalf("task.md changed before save: %q", b)
	}
	m = send(m, cmdKey('s'))
	if b, _ := os.ReadFile(filepath.Join(dir, "rules.md")); string(b) != "" {
		t.Fatalf("rules.md after save: %q", b)
	}
	if b, _ := os.ReadFile(notes); string(b) != "scratch" {
		t.Fatalf("notes after save: %q", b)
	}
}

func TestClearAllSandboxLeavesPrompt(t *testing.T) {
	m, _, _ := newPromptModel(t, map[string]string{"task.md": "task"})
	m = send(m, cmdKey('t'))
	m = send(m, typeText("scratch")...)
	m = send(m, cmdKey('k'))
	if !strings.Contains(plain(m), "Clear the whole note?") {
		t.Fatal("expected clear confirmation for the note")
	}
	m = send(m, cmdKey('k'))
	if m.editor.Value() != "" || m.sandbox.value != "" {
		t.Fatalf("sandbox not cleared: %q", m.editor.Value())
	}
	if got := m.textOf(&m.parts[0]); got != "task" {
		t.Fatalf("prompt changed: %q", got)
	}

	// With nothing left, the key just says so.
	m = send(m, cmdKey('k'))
	if m.prompt != promptNone || !strings.Contains(m.status, "Nothing to clear") {
		t.Fatalf("empty clear: prompt=%v status=%q", m.prompt, m.status)
	}
}

func TestCtrlKStillDeletesToLineEnd(t *testing.T) {
	m, _ := newTestModel(t, "keep this")
	m = send(m, tea.KeyPressMsg{Code: tea.KeyRight}, tea.KeyPressMsg{Code: tea.KeyRight},
		tea.KeyPressMsg{Code: tea.KeyRight}, tea.KeyPressMsg{Code: tea.KeyRight}, ctrl('k'))
	if m.prompt != promptNone || m.editor.Value() != "keep" {
		t.Fatalf("ctrl+k: prompt=%v value=%q", m.prompt, m.editor.Value())
	}
}

var f5 = tea.KeyPressMsg{Code: tea.KeyF5}

func TestQuadViewShowsAllSections(t *testing.T) {
	m, _, _ := newPromptModel(t, map[string]string{
		"task.md": "alpha", "context.md": "beta", "rules.md": "gamma", "output.md": "delta",
	})
	m = send(m, f5)
	if m.mode != modeQuad {
		t.Fatalf("f5: mode %v", m.mode)
	}
	out := plain(m)
	for _, s := range []string{"QUAD", "F1 Task", "F2 Context", "F3 Rules", "F4 Output", "alpha", "beta", "gamma", "delta", "┼"} {
		if !strings.Contains(out, s) {
			t.Fatalf("quad view missing %q:\n%s", s, out)
		}
	}
	// Typing goes to the active pane only; the others keep showing theirs.
	m = send(m, tea.KeyPressMsg{Code: tea.KeyF3})
	m = send(m, typeText("x")...)
	if m.editor.Value() != "xgamma" || !strings.Contains(plain(m), "alpha") {
		t.Fatalf("edit in rules pane: %q\n%s", m.editor.Value(), plain(m))
	}
	// The terminal cursor sits in the bottom-left pane, below its header.
	x, y, w, h := m.quadRect(2)
	c := m.View().Cursor
	if c == nil || c.X != x+2 || c.Y != y+1 || w > 40 || h > 11 {
		t.Fatalf("cursor %+v, pane %d,%d %dx%d", c, x, y, w, h)
	}

	m = send(m, f5)
	if m.mode != modeEdit || m.section != 2 {
		t.Fatalf("f5 again: mode %v section %d", m.mode, m.section)
	}
}

func TestQuadClickActivatesPane(t *testing.T) {
	m, _, _ := newPromptModel(t, map[string]string{"output.md": "hello world"})
	m = send(m, f5)
	x, y, _, _ := m.quadRect(3)
	m = send(m, click(x+7, y+1), release(x+7, y+1))
	if m.section != 3 || m.editor.Line() != 0 || m.editor.Column() != 6 {
		t.Fatalf("click in Output pane: section %d cursor %d:%d", m.section, m.editor.Line(), m.editor.Column())
	}
}

func TestQuadSurvivesSandboxTrip(t *testing.T) {
	m, _, _ := newPromptModel(t, nil)
	m = send(m, f5, cmdKey('t'))
	if m.space != spaceSandbox || m.mode != modeEdit {
		t.Fatalf("sandbox: space %v mode %v", m.space, m.mode)
	}
	m = send(m, cmdKey('t'))
	if m.space != spacePrompt || m.mode != modeQuad {
		t.Fatalf("back in prompt: space %v mode %v", m.space, m.mode)
	}
	// F5 from the sandbox opens the prompt in quad view.
	m = send(m, f5, cmdKey('t'), f5)
	if m.space != spacePrompt || m.mode != modeQuad {
		t.Fatalf("f5 from sandbox: space %v mode %v", m.space, m.mode)
	}
}

func TestQuadViewFitsWindow(t *testing.T) {
	for _, sz := range [][2]int{{80, 24}, {121, 41}, {30, 6}, {10, 4}, {3, 2}} {
		m, _, _ := newPromptModel(t, map[string]string{"task.md": strings.Repeat("long line of words ", 30) + "\n\tb"})
		m = send(m, tea.WindowSizeMsg{Width: sz[0], Height: sz[1]}, f5)
		for _, k := range []tea.Msg{nil, shiftTab, shiftTab} {
			if k != nil {
				m = send(m, k)
			}
			content := m.View().Content
			if h := lipgloss.Height(content); h != sz[1] {
				t.Errorf("%v section %d: height %d != %d", sz, m.section, h, sz[1])
			}
			if w := lipgloss.Width(content); w > sz[0] {
				t.Errorf("%v section %d: width %d > %d", sz, m.section, w, sz[0])
			}
		}
	}
}

func TestQuadButton(t *testing.T) {
	m, _, _ := newPromptModel(t, nil)
	line := strings.SplitN(plain(m), "\n", 2)[0]
	i := strings.Index(line, "quad")
	if i < 0 || i > strings.Index(line, "copy prompt") {
		t.Fatalf("quad button should sit left of copy prompt: %q", line)
	}
	x := lipgloss.Width(line[:i])
	m = send(m, click(x, 0), release(x, 0))
	if m.mode != modeQuad {
		t.Fatalf("click on quad button: mode %v", m.mode)
	}
	m = send(m, click(x, 0), release(x, 0))
	if m.mode != modeEdit {
		t.Fatalf("second click: mode %v", m.mode)
	}
}
