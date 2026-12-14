// Package dotfiles maps the repo's home/<layer>/ trees onto $HOME: every
// regular file under home/base/ and under home/<role>/ for each chosen role
// becomes a symlink at the same path under $HOME. Whatever is
// already at a target is moved into a backup dir first; nothing is deleted.
package dotfiles

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Link is one file under one of the repo's home/<layer>/ dirs.
type Link struct {
	Rel    string // slash path relative to home/<layer>/ and to $HOME
	Source string // absolute path of the repo file
}

// Name is the link's target as shown to the user.
func (l Link) Name() string { return "~/" + l.Rel }

// State is what lstat saw at a link's target. The zero value means missing.
type State struct {
	Exists bool   // something is at the target (lstat succeeded)
	Dest   string // the symlink's destination; empty when the target is not a symlink
	Same   bool   // the target resolves to the repo file itself
	Err    error  // the target could not be inspected (e.g. a parent is a file); it plans as replace
}

// Op links one file, moving whatever is at the target into Backup first.
// With Unlink set it instead removes a stale symlink at the target.
type Op struct {
	Home   string // $HOME
	Rel    string // path under home/ and $HOME
	Source string // absolute repo file
	Backup string // this run's backup dir when the target must move; empty otherwise
	Err    error  // why the target could not be inspected; Run fails with it and touches nothing
	Unlink bool   // remove the symlink at the target (see Stale); Source is then the repo's home dir
}

// List returns the regular files under dir/home/<layer> for each layer in
// order ("base", then the chosen roles), each layer in WalkDir's lexical path
// order. dir must be absolute. A missing layer dir means no links from it; the
// same file in two layers is an error.
func List(dir string, layers []string) ([]Link, error) {
	// A relative source would make a dangling symlink relative to the target's dir.
	if !filepath.IsAbs(dir) {
		return nil, fmt.Errorf("list dotfiles: repo dir %q is not absolute", dir)
	}
	var links []Link
	from := map[string]string{} // Rel -> layer
	for _, layer := range layers {
		root := filepath.Join(dir, "home", layer)
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				if path == root && errors.Is(err, fs.ErrNotExist) {
					return filepath.SkipDir
				}
				return err
			}
			if !d.Type().IsRegular() {
				return nil
			}
			rel, err := filepath.Rel(root, path)
			if err != nil {
				return err
			}
			l := Link{Rel: filepath.ToSlash(rel), Source: path}
			if other, ok := from[l.Rel]; ok {
				return fmt.Errorf("%s is in both home/%s and home/%s", l.Name(), other, layer)
			}
			from[l.Rel] = layer
			links = append(links, l)
			return nil
		})
		if err != nil {
			return nil, fmt.Errorf("list dotfiles: %w", err)
		}
	}
	return links, nil
}

// Inspect lstats every link's target under home, keyed by Rel. A target that
// cannot be inspected gets its error in State.Err; the other targets are
// unaffected.
func Inspect(home string, links []Link) map[string]State {
	states := map[string]State{}
	for _, l := range links {
		target := filepath.Join(home, l.Rel)
		info, err := os.Lstat(target)
		if errors.Is(err, fs.ErrNotExist) {
			continue // missing: the zero State
		}
		if err != nil {
			states[l.Rel] = State{Err: err}
			continue
		}
		st := State{Exists: true}
		if info.Mode()&fs.ModeSymlink != 0 {
			if st.Dest, err = os.Readlink(target); err != nil {
				states[l.Rel] = State{Exists: true, Err: err}
				continue
			}
		}
		// A target reached through a linked parent dir can be the repo file
		// itself; moving it would move the repo file.
		if ti, err := os.Stat(target); err == nil {
			if si, err := os.Stat(l.Source); err == nil {
				st.Same = os.SameFile(ti, si)
			}
		}
		states[l.Rel] = st
	}
	return states
}

// Stale returns the targets, as slash paths relative to home, of symlinks
// that point into dir/home/ but are not in links: left behind by a role the
// host no longer picks, or by a file removed or moved in the repo. It looks
// only in the dirs under $HOME that match a dir of any home/<layer>/ tree
// (chosen or not), without descending, and skips what it cannot read.
// Symlinks to directories are never stale. The result is sorted.
func Stale(dir, home string, links []Link) []string {
	repoHome := filepath.Join(dir, "home") + string(filepath.Separator)
	current := map[string]bool{}
	for _, l := range links {
		current[l.Rel] = true
	}
	dirs := map[string]bool{}
	layers, _ := os.ReadDir(filepath.Join(dir, "home"))
	for _, layer := range layers {
		if !layer.IsDir() {
			continue
		}
		root := filepath.Join(dir, "home", layer.Name())
		_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil || !d.IsDir() {
				return nil
			}
			if rel, err := filepath.Rel(root, path); err == nil {
				dirs[filepath.ToSlash(rel)] = true
			}
			return nil
		})
	}
	var stale []string
	for rel := range dirs {
		entries, err := os.ReadDir(filepath.Join(home, rel))
		if err != nil {
			continue
		}
		for _, e := range entries {
			if e.Type()&fs.ModeSymlink == 0 {
				continue
			}
			target := path.Join(rel, e.Name())
			if rel == "." {
				target = e.Name()
			}
			dest, err := os.Readlink(filepath.Join(home, target))
			if err != nil || current[target] || !strings.HasPrefix(dest, repoHome) {
				continue
			}
			// A link to a whole dir (stow style) is the user's; leave it.
			if info, err := os.Stat(dest); err == nil && info.IsDir() {
				continue
			}
			stale = append(stale, target)
		}
	}
	sort.Strings(stale)
	return stale
}

// StateHome returns $XDG_STATE_HOME, or home/.local/state when it is unset
// or relative (the XDG spec ignores relative paths).
func StateHome(home, xdg string) string {
	if filepath.IsAbs(xdg) {
		return xdg
	}
	return filepath.Join(home, ".local", "state")
}

// BackupDir returns the backup dir of a run started at now.
func BackupDir(stateHome string, now time.Time) string {
	return filepath.Join(stateHome, "cdots", "backup", now.Format("20060102-150405"))
}

// Run, for an Unlink op, removes the symlink at the target and nothing else,
// and only while it still points into Source (a missing target is done).
// Otherwise it creates the target's parent dirs, moves an existing target into the
// backup dir when Backup is set, and creates the symlink. It never deletes or
// overwrites anything: an existing backup path or a failed move stops it with
// the original left in place.
func (o Op) Run(w io.Writer) error {
	target := filepath.Join(o.Home, o.Rel)
	if o.Unlink {
		dest, err := os.Readlink(target)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			fmt.Fprintf(w, "==> unlink %s (already gone)\n", o.short(target))
			return nil
		case err != nil:
			return fmt.Errorf("%s is no longer a symlink, left untouched: %w", target, err)
		case !strings.HasPrefix(dest, o.Source+string(filepath.Separator)):
			return fmt.Errorf("%s now points to %s, outside %s; left untouched", target, dest, o.Source)
		}
		fmt.Fprintf(w, "==> unlink %s\n", o.short(target))
		return os.Remove(target)
	}
	if o.Err != nil {
		return fmt.Errorf("cannot inspect %s, left untouched: %w", target, o.Err)
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return fmt.Errorf("create parent dir: %w", err)
	}
	backup := ""
	if o.Backup != "" {
		backup = filepath.Join(o.Backup, o.Rel)
		fmt.Fprintf(w, "==> backup %s -> %s\n", o.short(target), o.short(backup))
		if _, err := os.Lstat(backup); err == nil {
			return fmt.Errorf("backup %s already exists; nothing was moved", backup)
		} else if !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("check backup path: %w", err)
		}
		if err := os.MkdirAll(filepath.Dir(backup), 0o755); err != nil {
			return fmt.Errorf("create backup dir: %w", err)
		}
		if err := os.Rename(target, backup); err != nil {
			return fmt.Errorf("move %s to the backup dir (it stays in place): %w", target, err)
		}
	}
	fmt.Fprintf(w, "==> link %s -> %s\n", o.short(target), o.Source)
	if err := os.Symlink(o.Source, target); err != nil {
		if backup != "" {
			return fmt.Errorf("create symlink %s (the original is now at %s): %w", target, backup, err)
		}
		return fmt.Errorf("create symlink %s: %w", target, err)
	}
	return nil
}

// short shows a path under $HOME as ~/...
func (o Op) short(path string) string {
	if rel, ok := strings.CutPrefix(path, o.Home+string(filepath.Separator)); ok {
		return "~/" + rel
	}
	return path
}
