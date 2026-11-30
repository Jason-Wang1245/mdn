package ui

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os/exec"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
)

// fileEntry is one file or directory offered by the "@" menu. path is
// relative to the start directory and uses forward slashes; directories
// have no trailing slash.
type fileEntry struct {
	path string
	dir  bool
}

// display is how the entry appears in the menu and in a completed query.
func (e fileEntry) display() string {
	if e.dir {
		return e.path + "/"
	}
	return e.path
}

// fileIndex caches the files under the start directory. It is refreshed in
// the background each time the "@" menu opens.
type fileIndex struct {
	root    string
	entries []fileEntry
	loaded  bool // entries holds a finished scan
	loading bool
	seq     int
}

type fileScanMsg struct {
	seq     int
	entries []fileEntry
}

const (
	maxScanEntries = 20000
	maxFileMatches = 200
	scanTimeout    = 5 * time.Second
)

// skipDirs are never descended into by the fallback directory walk.
var skipDirs = map[string]bool{"node_modules": true, "vendor": true, "__pycache__": true, "target": true}

// startScan kicks off a background scan unless one is already running.
func (m *Model) startScan() tea.Cmd {
	if m.files.loading || m.files.root == "" {
		return nil
	}
	m.files.loading = true
	m.files.seq++
	seq, root := m.files.seq, m.files.root
	return func() tea.Msg { return fileScanMsg{seq, scanFiles(root)} }
}

// scanFiles lists files and directories under root. Inside a git work tree
// it asks git, which honours .gitignore; otherwise it walks the tree,
// skipping hidden entries and common dependency directories.
func scanFiles(root string) []fileEntry {
	ctx, cancel := context.WithTimeout(context.Background(), scanTimeout)
	defer cancel()
	if files, err := gitFiles(ctx, root); err == nil {
		return withDirs(files)
	}
	return walkFiles(ctx, root)
}

func gitFiles(ctx context.Context, root string) ([]string, error) {
	cmd := exec.CommandContext(ctx, "git", "-C", root, "ls-files", "-z",
		"--cached", "--others", "--exclude-standard")
	out, err := cmd.Output()
	if err != nil {
		return nil, err
	}
	var files []string
	seen := map[string]bool{}
	for _, f := range bytes.Split(out, []byte{0}) {
		// Unmerged files are listed once per stage.
		if s := string(f); s != "" && !seen[s] {
			seen[s] = true
			files = append(files, s)
		}
		if len(files) >= maxScanEntries {
			break
		}
	}
	return files, nil
}

// withDirs returns entries for files plus every directory that holds them.
func withDirs(files []string) []fileEntry {
	dirs := map[string]bool{}
	out := make([]fileEntry, 0, len(files))
	for _, f := range files {
		out = append(out, fileEntry{path: f})
		for d := path.Dir(f); d != "." && !dirs[d]; d = path.Dir(d) {
			dirs[d] = true
			out = append(out, fileEntry{path: d, dir: true})
		}
	}
	return out
}

var errScanLimit = errors.New("scan limit")

func walkFiles(ctx context.Context, root string) []fileEntry {
	var out []fileEntry
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if p == root {
			return err
		}
		if err != nil || ctx.Err() != nil {
			return fs.SkipDir
		}
		name := d.Name()
		if strings.HasPrefix(name, ".") || (d.IsDir() && skipDirs[name]) {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return nil
		}
		out = append(out, fileEntry{path: filepath.ToSlash(rel), dir: d.IsDir()})
		if len(out) >= maxScanEntries {
			return errScanLimit
		}
		return nil
	})
	return out
}

// filterFiles ranks entries for query: exact basename or path, then
// basename prefix, path prefix, basename substring, path substring and
// finally subsequence matches. Ties go to shorter, then alphabetical paths.
// An empty query lists the shallowest entries first.
func filterFiles(entries []fileEntry, query string) []fileEntry {
	q := strings.ToLower(query)
	type ranked struct {
		e     fileEntry
		score int
	}
	var out []ranked
	for _, e := range entries {
		p := strings.ToLower(e.display())
		base := strings.ToLower(path.Base(e.path))
		score := -1
		switch {
		case q == "":
			score = strings.Count(e.path, "/")
		case base == q || p == q:
			score = 0
		case strings.HasPrefix(base, q):
			score = 1
		case strings.HasPrefix(p, q):
			score = 2
		case strings.Contains(base, q):
			score = 3
		case strings.Contains(p, q):
			score = 4
		case subsequence(q, p):
			score = 5
		}
		if score >= 0 {
			out = append(out, ranked{e, score})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.score != b.score {
			return a.score < b.score
		}
		if len(a.e.path) != len(b.e.path) {
			return len(a.e.path) < len(b.e.path)
		}
		return a.e.path < b.e.path
	})
	n := min(len(out), maxFileMatches)
	res := make([]fileEntry, n)
	for i := range n {
		res[i] = out[i].e
	}
	return res
}

// fileMention is the text inserted for a chosen entry: "@" and its path.
func fileMention(e fileEntry) string { return "@" + e.display() }
