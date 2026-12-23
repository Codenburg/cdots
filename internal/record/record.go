// Package record keeps what cdots installed and what was there before it, in
// installed.json in the state dir, so a rollback only touches the former.
package record

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Codenburg/cdots/internal/dotfiles"
)

// Entry kinds. Native and AUR packages are both KindPackage; the others are
// the plan's kinds, plus KindRuntimes: the Flatpak runtimes as a whole.
const (
	KindPackage  = "package"
	KindRemote   = "remote"
	KindFlatpak  = "flatpak"
	KindRuntimes = "runtimes"
	KindScript   = "script"
	KindLink     = "link"
	KindFile     = "file"
)

// Entry is one thing cdots installed, or (Had) found already there the first
// time it saw it.
type Entry struct {
	Kind     string   `json:"kind"`
	Name     string   `json:"name"`               // as in the plan; "runtimes" for KindRuntimes
	Had      bool     `json:"had,omitempty"`      // there before cdots: never touched
	For      []string `json:"for,omitempty"`      // a package that came with these items instead of being one
	Explicit bool     `json:"explicit,omitempty"` // such a package that its script asked for by name
	Paths    []string `json:"paths,omitempty"`    // what a script created
	Backup   string   `json:"backup,omitempty"`   // name of the backup dir with a link's or file's original; empty: nothing was there
	Shell    string   `json:"shell,omitempty"`    // login shell before a script changed it
}

// Pending is the machine right before a step whose result is not recorded
// yet. It is only on disk while the step runs, or when cdots died in it.
type Pending struct {
	Kind      string   `json:"kind"` // of the plan
	Names     []string `json:"names"`
	Added     []Entry  `json:"added,omitempty"`     // the entries made for the step
	Installed []string `json:"installed,omitempty"` // package names
	Paths     []string `json:"paths,omitempty"`     // the script's paths that already existed
	Shell     string   `json:"shell,omitempty"`     // login shell
}

// Record is the content of installed.json, one entry per kind and name.
type Record struct {
	Applied string   `json:"applied,omitempty"` // only in config/installed/: the backup dir name of the host's first apply
	Pending *Pending `json:"pending,omitempty"`
	Entries []Entry  `json:"entries"`
}

// Kind returns the entry kind of a plan item kind.
func Kind(planKind string) string {
	switch planKind {
	case "pacman", "dnf", "apt", "aur":
		return KindPackage
	default:
		return planKind
	}
}

// Get returns the entry of kind and name, nil when there is none. The
// pointer is valid until the next Add or Remove.
func (r *Record) Get(kind, name string) *Entry {
	i := slices.IndexFunc(r.Entries, func(e Entry) bool { return e.Kind == kind && e.Name == name })
	if i < 0 {
		return nil
	}
	return &r.Entries[i]
}

// Add adds e and reports whether it did: an entry of the same kind and name
// already there is kept, so what cdots saw first decides.
func (r *Record) Add(e Entry) bool {
	if r.Get(e.Kind, e.Name) != nil {
		return false
	}
	r.Entries = append(r.Entries, e)
	return true
}

// Remove drops the entry of kind and name, if any.
func (r *Record) Remove(kind, name string) {
	r.Entries = slices.DeleteFunc(r.Entries, func(e Entry) bool { return e.Kind == kind && e.Name == name })
}

// path is the record file in stateHome (dotfiles.StateHome).
func path(stateHome string) string { return filepath.Join(stateHome, "cdots", "installed.json") }

// Load reads the record in stateHome. When there is none yet it is the one
// the repo at dir commits for host (see seed), else empty. A file that cannot
// be read or parsed is an error.
func Load(stateHome, dir, host string) (*Record, error) {
	rec, err := read(path(stateHome))
	if errors.Is(err, fs.ErrNotExist) {
		if rec, err = seed(stateHome, dir, host); rec == nil && err == nil {
			rec = &Record{}
		}
	}
	return rec, err
}

// seed reads config/installed/<host>.json (the full, then the short hostname)
// in the repo at dir: what a host had when cdots did not keep a record yet.
// It returns nil when there is none, or when the backup dir of the apply it
// describes is gone: that is another installation with the same hostname.
func seed(stateHome, dir, host string) (*Record, error) {
	short, _, _ := strings.Cut(host, ".")
	for _, name := range []string{host, short} {
		rec, err := read(filepath.Join(dir, "config", "installed", name+".json"))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if rec.Applied == "" {
			return nil, nil
		}
		_, err = os.Stat(filepath.Join(stateHome, "cdots", "backup", rec.Applied))
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		if err != nil {
			return nil, fmt.Errorf("check the first apply's backup dir: %w", err)
		}
		return rec, nil
	}
	return nil, nil
}

func read(path string) (*Record, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read install record: %w", err)
	}
	var rec Record
	if err := json.Unmarshal(data, &rec); err != nil {
		return nil, fmt.Errorf("read install record %s: %w", path, err)
	}
	return &rec, nil
}

// Save replaces the record in stateHome atomically.
func (r *Record) Save(stateHome string) error {
	data, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return fmt.Errorf("write install record: %w", err)
	}
	if err := dotfiles.WriteFile(path(stateHome), string(data)+"\n", 0o600); err != nil {
		return fmt.Errorf("write install record: %w", err)
	}
	return nil
}
