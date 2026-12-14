package ui

import (
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func writeTree(t *testing.T, root string, files ...string) {
	t.Helper()
	for _, f := range files {
		p := filepath.Join(root, filepath.FromSlash(f))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(f), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func paths(es []fileEntry) []string {
	out := make([]string, len(es))
	for i, e := range es {
		out[i] = e.display()
	}
	return out
}

func TestScanFilesWalk(t *testing.T) {
	root := t.TempDir()
	writeTree(t, root, "a.md", "docs/guide.md", ".hidden/x.md", ".env", "node_modules/pkg/index.js")
	got := paths(scanFiles(root))
	sort.Strings(got)
	want := []string{"a.md", "docs/", "docs/guide.md"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestScanFilesGit(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	root := t.TempDir()
	writeTree(t, root, ".gitignore", "notes.md", "build/out.bin", "src/main.go")
	if err := os.WriteFile(filepath.Join(root, ".gitignore"), []byte("build/\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("git", "-C", root, "init", "-q").CombinedOutput(); err != nil {
		t.Skipf("git init: %v %s", err, out)
	}
	got := paths(scanFiles(root))
	sort.Strings(got)
	want := []string{".gitignore", "notes.md", "src/", "src/main.go"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestFilterFiles(t *testing.T) {
	entries := withDirs([]string{"README.md", "internal/ui/model.go", "internal/ui/model_test.go", "main.go", "docs/readme-old.md"})
	first := func(q string) string {
		got := filterFiles(entries, q)
		if len(got) == 0 {
			return ""
		}
		return got[0].display()
	}
	for q, want := range map[string]string{
		"":              "docs/", // shallowest first
		"readme":        "README.md",
		"model":         "internal/ui/model.go",
		"internal/":     "internal/",
		"internal/ui/m": "internal/ui/model.go",
		"mgo":           "main.go",
		"iumt":          "internal/ui/model_test.go",
	} {
		if got := first(q); got != want {
			t.Errorf("filter %q: first = %q, want %q", q, got, want)
		}
	}
	if got := filterFiles(entries, "zzz"); len(got) != 0 {
		t.Errorf("zzz matched %v", paths(got))
	}
}

func TestFileMention(t *testing.T) {
	for _, c := range []struct {
		e    fileEntry
		want string
	}{
		{fileEntry{path: "docs/guide.md"}, "@docs/guide.md"},
		{fileEntry{path: "docs", dir: true}, "@docs/"},
		{fileEntry{path: "my notes/a (1).md"}, "@my notes/a (1).md"},
	} {
		if got := fileMention(c.e); got != c.want {
			t.Errorf("fileMention(%v) = %q, want %q", c.e, got, c.want)
		}
	}
}

// fileModel returns an editor whose "@" menu lists root.
func fileModel(t *testing.T, root, initial string) Model {
	t.Helper()
	p := filepath.Join(t.TempDir(), "note.md")
	if err := os.WriteFile(p, []byte(initial), 0o644); err != nil {
		t.Fatal(err)
	}
	m, err := New(p, Options{Root: root, PromptDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	m = send(m, tea.WindowSizeMsg{Width: 80, Height: 24})
	m.editor.MoveToEnd()
	return m
}

// scanned completes the background scan the "@" menu started.
func scanned(m Model) Model {
	return send(m, fileScanMsg{m.files.seq, scanFiles(m.files.root)})
}

func TestFileMenuEndToEnd(t *testing.T) {
	root := t.TempDir()
	writeTree(t, root, "todo.md", "docs/guide.md", "docs/api.md", "img/logo.png")
	keyTab := tea.KeyPressMsg{Code: tea.KeyTab}

	cases := []struct {
		name    string
		initial string
		msgs    []tea.Msg
		want    string
	}{
		{"mention file", "see ", seq("guide", keyEnter, " ok"), "see @docs/guide.md ok"},
		{"image", "", seq("logo", keyEnter), "@img/logo.png"},
		{"tab descends", "", seq("doc", keyTab, "api", keyEnter), "@docs/api.md"},
		{"tab on file", "", seq("todo", keyTab, " x"), "@todo.md x"},
		{"enter on dir", "", seq("docs", keyEnter), "@docs/"},
		{"esc keeps text", "", seq("todo", keyEsc, keyEnter), "@todo\n"},
		{"space closes", "", seq("todo x", keyEnter), "@todo x\n"},
		{"no match is newline", "", seq("zzz", keyEnter), "@zzz\n"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			m := fileModel(t, root, c.initial)
			m = scanned(send(m, typeText("@")...))
			m = send(m, c.msgs...)
			if got := m.editor.Value(); got != c.want {
				t.Errorf("got  %q\nwant %q", got, c.want)
			}
			if m.menu.active {
				t.Error("menu should be closed")
			}
		})
	}
}

func TestFileMenuState(t *testing.T) {
	root := t.TempDir()
	writeTree(t, root, "a.md", "docs/guide.md")

	m := fileModel(t, root, "mail me@x")
	m = send(m, typeText("y")...)
	if m.menu.active {
		t.Fatal("mid-word @ should not open the menu")
	}

	m = fileModel(t, root, "")
	m = send(m, typeText("@")...)
	if !m.menu.active || m.menu.trigger != '@' || !m.files.loading {
		t.Fatalf("menu should open and start a scan: %+v", m.menu)
	}
	if !strings.Contains(plain(m), "Scanning files") {
		t.Errorf("expected scanning placeholder:\n%s", plain(m))
	}
	m = scanned(m)
	if m.menu.count() != 3 || !strings.Contains(plain(m), "docs/guide.md") {
		t.Fatalf("matches = %v\n%s", paths(m.menu.files), plain(m))
	}
	if strings.Contains(plain(m), "@") && !strings.Contains(plain(m), "tab open folder") {
		t.Errorf("status bar should show @ hints:\n%s", plain(m))
	}
	m = send(m, tea.KeyPressMsg{Code: tea.KeyBackspace})
	if m.menu.active {
		t.Fatal("deleting the @ should close the menu")
	}

	// A stale scan result is ignored.
	m = fileModel(t, root, "")
	m = send(m, typeText("@")...)
	m = send(m, fileScanMsg{m.files.seq - 1, nil})
	if m.files.loaded {
		t.Fatal("stale scan should be ignored")
	}
}
