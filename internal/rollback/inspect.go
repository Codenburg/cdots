package rollback

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Codenburg/cdots/internal/display"
	"github.com/Codenburg/cdots/internal/dotfiles"
	"github.com/Codenburg/cdots/internal/record"
)

// Target is what is where cdots made a link or file.
type Target struct {
	Missing  bool
	Ours     bool   // still what cdots made
	Original bool   // the recorded original is in the backup dir
	Dest     string // the symlink's destination; empty when it is not one
	Err      string // why it could not be inspected
}

// Path is what is at a path a script created.
type Path struct {
	Exists   bool
	Dangling bool
	Dest     string // the symlink's absolute destination; empty when it is not one
	Real     string // where it leads in the end; empty when it dangles
}

// Inspect looks at the links, files, script paths and login shells of the
// entries on disk.
func (f *Facts) Inspect(entries []record.Entry) {
	f.Targets, f.Paths, f.Shells = map[string]Target{}, map[string]Path{}, map[string]bool{}
	for _, e := range entries {
		switch e.Kind {
		case record.KindLink, record.KindFile:
			f.Targets[e.Name] = f.inspectTarget(e)
		case record.KindScript:
			for _, path := range e.Paths {
				f.Paths[path] = inspectPath(path)
			}
			if info, err := os.Stat(e.Shell); err == nil && info.Mode().IsRegular() && info.Mode()&0o111 != 0 {
				f.Shells[e.Shell] = true
			}
		}
	}
}

// targetPath is where e's link or file is.
func (f *Facts) targetPath(e record.Entry) string {
	return filepath.Join(f.Home, filepath.FromSlash(strings.TrimPrefix(e.Name, "~/")))
}

// original is where e's original was kept.
func (f *Facts) original(e record.Entry) string {
	return filepath.Join(f.StateHome, "cdots", "backup", e.Backup, filepath.FromSlash(strings.TrimPrefix(e.Name, "~/")))
}

func (f *Facts) inspectTarget(e record.Entry) Target {
	var t Target
	if e.Backup != "" {
		_, err := os.Lstat(f.original(e))
		t.Original = err == nil
	}
	path := f.targetPath(e)
	info, err := os.Lstat(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		t.Missing = true
	case err != nil:
		t.Err = err.Error()
	case info.Mode()&fs.ModeSymlink != 0:
		if t.Dest, err = os.Readlink(path); err != nil {
			t.Err = err.Error()
		}
		t.Ours = e.Kind == record.KindLink && dotfiles.Ours(f.Dir, path, t.Dest, strings.TrimPrefix(e.Name, "~/"))
	case info.Mode().IsRegular() && e.Kind == record.KindFile:
		data, err := os.ReadFile(path)
		if err != nil {
			t.Err = err.Error()
		}
		t.Ours = slices.ContainsFunc(display.Sizes, func(s display.Size) bool { return display.Alacritty(s) == string(data) })
	}
	return t
}

func inspectPath(path string) Path {
	info, err := os.Lstat(path)
	if err != nil {
		return Path{Exists: !errors.Is(err, fs.ErrNotExist)}
	}
	p := Path{Exists: true}
	if info.Mode()&fs.ModeSymlink == 0 {
		return p
	}
	p.Dest, _ = os.Readlink(path) // it was a symlink just now
	if !filepath.IsAbs(p.Dest) {
		p.Dest = filepath.Join(filepath.Dir(path), p.Dest)
	}
	p.Real, err = filepath.EvalSymlinks(path)
	p.Dangling = errors.Is(err, fs.ErrNotExist)
	return p
}
