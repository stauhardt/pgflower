package tui

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// browserMode selects what the file browser returns.
type browserMode int

const (
	browseDir  browserMode = iota // pick a directory
	browseFile                    // pick a file
)

// fileBrowser is a file-manager-style directory browser. Directories are
// listed first, then files (optionally filtered by extension). Hidden
// entries (dotfiles) are skipped.
type fileBrowser struct {
	title   string
	dir     string // current directory
	entries []os.DirEntry
	cursor  int
	mode    browserMode
	filter  string // file extension filter for browseFile, e.g. ".dump" ("" = all)
	err     string
}

func homeDir() string {
	home, _ := os.UserHomeDir()
	return home
}

// newFileBrowser creates a browser rooted at startDir. If startDir is
// empty or unreadable, it falls back to the user's home directory.
func newFileBrowser(title, startDir string, mode browserMode, filter string) *fileBrowser {
	b := &fileBrowser{title: title, mode: mode, filter: filter}
	b.dir = startDir
	if b.dir == "" {
		b.dir = homeDir()
	}
	b.reload()
	if b.err != "" {
		b.dir = homeDir()
		b.reload()
	}
	return b
}

// reload re-reads the current directory: directories first (sorted by
// name), then files matching the filter (sorted by name).
func (b *fileBrowser) reload() {
	entries, err := os.ReadDir(b.dir)
	if err != nil {
		b.err = err.Error()
		b.entries = nil
		return
	}
	b.err = ""
	var dirs, files []os.DirEntry
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".") {
			continue
		}
		if e.IsDir() {
			dirs = append(dirs, e)
		} else if b.mode == browseFile && (b.filter == "" || strings.HasSuffix(e.Name(), b.filter)) {
			files = append(files, e)
		}
	}
	sort.Slice(dirs, func(i, j int) bool { return dirs[i].Name() < dirs[j].Name() })
	sort.Slice(files, func(i, j int) bool { return files[i].Name() < files[j].Name() })
	b.entries = append(dirs, files...)
	if b.cursor >= len(b.entries) {
		b.cursor = len(b.entries) - 1
	}
	if b.cursor < 0 {
		b.cursor = 0
	}
}

// move moves the cursor by d, wrapping around.
func (b *fileBrowser) move(d int) {
	n := len(b.entries)
	if n == 0 {
		return
	}
	b.cursor = (b.cursor + d + n) % n
}

// current returns the selected entry, or nil when the directory is empty.
func (b *fileBrowser) current() os.DirEntry {
	if b.cursor < 0 || b.cursor >= len(b.entries) {
		return nil
	}
	return b.entries[b.cursor]
}

// up goes to the parent directory. It is a no-op at a filesystem root.
func (b *fileBrowser) up() {
	parent := filepath.Dir(b.dir)
	if parent == b.dir {
		return
	}
	b.dir = parent
	b.cursor = 0
	b.reload()
}

// enter descends into the selected directory, or — for browseFile mode on a
// file — returns the picked path with done=true.
func (b *fileBrowser) enter() (picked string, done bool) {
	e := b.current()
	if e == nil {
		return "", false
	}
	if e.IsDir() {
		b.dir = filepath.Join(b.dir, e.Name())
		b.cursor = 0
		b.reload()
		return "", false
	}
	if b.mode == browseFile {
		return filepath.Join(b.dir, e.Name()), true
	}
	return "", false
}
