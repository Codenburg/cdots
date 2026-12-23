package apply

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Codenburg/cdots/internal/dotfiles"
	"github.com/Codenburg/cdots/internal/plan"
	"github.com/Codenburg/cdots/internal/record"
)

// bootstrapNames are the packages bootstrap.sh asks for (git and go, by each
// distro's name). Its list also holds what the system upgrade it runs brought.
var bootstrapNames = []string{"git", "go", "golang", "golang-go"}

// Recorder records what each executed step installs, for cdots rollback. The
// function fields query this machine.
type Recorder struct {
	Record    *record.Record
	StateHome string // where Record is saved (dotfiles.StateHome)
	Backup    string // this run's backup dir

	Installed  func() ([]string, error)                     // installed package names
	Explicit   func() ([]string, error)                     // the ones marked explicitly installed
	Dependents func(name string) ([]string, error)          // installed packages that need name, transitively
	Probe      func(items []plan.Item) (*plan.Facts, error) // what the plan would see for remote, flatpak and script items
	Runtimes   func() (bool, error)                         // a user Flatpak runtime is installed
	Paths      func(script string) ([]string, error)        // what the script's install() creates
	Packages   func(script string) ([]string, error)        // the packages it asks the package manager for
	Shell      func() (string, error)                       // the login shell
}

// Start imports bootstrap.sh's list, records what the plan found already
// there as had, and saves the record. Links and files are left out: an ok one
// without an entry was made before cdots kept a record.
func (r *Recorder) Start(items []plan.Item) error {
	imported, err := r.Import()
	if err != nil {
		return err
	}
	for _, it := range items {
		if it.Status == plan.StatusOK && it.Kind != "link" && it.Kind != "file" {
			r.Record.Add(record.Entry{Kind: record.Kind(it.Kind), Name: it.Name, Had: true})
		}
	}
	if err := r.Record.Save(r.StateHome); err != nil {
		return err
	}
	if imported {
		if err := os.Remove(r.bootstrapList()); err != nil {
			return fmt.Errorf("remove the imported list: %w", err)
		}
	}
	return nil
}

// bootstrapList is where bootstrap.sh leaves the packages it installed.
func (r *Recorder) bootstrapList() string {
	return filepath.Join(r.StateHome, "cdots", "bootstrap-packages")
}

// Import adds bootstrap.sh's list, when there is one, to the record in
// memory: Start saves it and removes the list.
func (r *Recorder) Import() (imported bool, err error) {
	data, err := os.ReadFile(r.bootstrapList())
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("read bootstrap.sh's packages: %w", err)
	}
	if err := r.importBootstrap(strings.Fields(string(data))); err != nil {
		return false, fmt.Errorf("import %s: %w", r.bootstrapList(), err)
	}
	return true, nil
}

// importBootstrap records the packages bootstrap.sh installed: the ones it
// asked for as owned, what those need with them.
func (r *Recorder) importBootstrap(listed []string) error {
	installed, err := r.Installed()
	if err != nil {
		return err
	}
	explicit, err := r.Explicit()
	if err != nil {
		return err
	}
	var asked, others []string
	for _, name := range listed {
		switch {
		case slices.Contains(bootstrapNames, name) && slices.Contains(explicit, name):
			r.Record.Add(record.Entry{Kind: record.KindPackage, Name: name})
			asked = append(asked, name)
		case slices.Contains(installed, name):
			others = append(others, name)
		}
	}
	return r.attribute(others, asked, true)
}

// WriteFile writes f as apply's write step does, recording it.
func (r *Recorder) WriteFile(f File, w io.Writer) error {
	item := plan.Item{Kind: "file", Name: "~/" + f.Rel, Status: plan.StatusWrite}
	_, err := r.step(Step{Items: []plan.Item{item}, File: &f}, func(s Step) (bool, error) { return false, s.File.Run(w) })
	return err
}

// seen is the machine right before a step, and the entries added for it.
type seen struct {
	added     []record.Entry
	installed []string
	paths     []string // the script's paths that already existed
	shell     string
}

// step runs s and records what it installed. The missing items are saved
// first, so an interrupted run is still known; when that fails, s does not
// run. Existing entries keep what they say: first sight decides.
func (r *Recorder) step(s Step, run func(Step) (retry bool, err error)) (bool, error) {
	if len(s.Items) == 0 {
		return run(s)
	}
	was, err := r.before(s)
	if err != nil {
		for _, e := range was.added {
			r.Record.Remove(e.Kind, e.Name)
		}
		return false, fmt.Errorf("not run, it could not be recorded: %w", err)
	}
	retry, stepErr := run(s)
	if err := r.after(s, was, stepErr); err != nil {
		return retry, errors.Join(stepErr, fmt.Errorf("record what it installed: %w", err))
	}
	return retry, stepErr
}

// before notes what the step may change and saves an entry for each of its
// items that has none, after keeping the file it replaces for the first time.
func (r *Recorder) before(s Step) (seen, error) {
	var was seen
	var err error
	add := func(e record.Entry) {
		if r.Record.Add(e) {
			was.added = append(was.added, e)
		}
	}
	for _, it := range s.Items {
		e := record.Entry{Kind: record.Kind(it.Kind), Name: it.Name}
		switch {
		case it.From != "":
			continue // another checkout's link: cdots made it before it kept a record
		case it.Status == plan.StatusReplace:
			e.Backup = filepath.Base(r.Backup)
			if old := r.Record.Get(e.Kind, e.Name); old != nil && old.Backup != "" && r.neverMoved(old.Backup, s.Link) {
				old.Backup = e.Backup
			}
		case s.File != nil && r.Record.Get(e.Kind, e.Name) == nil:
			// Kept before the entry says so: an interrupted run never leaves an
			// entry whose original is only at the target.
			kept, err := s.File.keep(r.Backup)
			if err != nil {
				return was, err
			}
			if kept {
				e.Backup = filepath.Base(r.Backup)
			}
		}
		add(e)
	}
	switch kind := record.Kind(s.Items[0].Kind); kind {
	case record.KindFlatpak:
		if r.Record.Get(record.KindRuntimes, "runtimes") == nil {
			had, err := r.Runtimes()
			if err != nil {
				return was, err
			}
			add(record.Entry{Kind: record.KindRuntimes, Name: "runtimes", Had: had})
		}
	case record.KindScript:
		paths, err := r.Paths(s.Items[0].Name)
		if err != nil {
			return was, err
		}
		was.paths = existing(paths)
		if was.shell, err = r.Shell(); err != nil {
			return was, err
		}
		fallthrough
	case record.KindPackage:
		if was.installed, err = r.Installed(); err != nil {
			return was, err
		}
	}
	return was, r.Record.Save(r.StateHome)
}

// neverMoved reports whether op is about to move a file whose entry names a
// backup that is not there: the run that made the entry was interrupted
// before moving it.
func (r *Recorder) neverMoved(backup string, op *dotfiles.Op) bool {
	info, err := os.Lstat(filepath.Join(op.Home, op.Rel))
	if err != nil || !info.Mode().IsRegular() {
		return false
	}
	_, err = os.Lstat(filepath.Join(r.StateHome, "cdots", "backup", backup, op.Rel))
	return errors.Is(err, fs.ErrNotExist)
}

// after records what the step brought besides its items, then drops the
// entries added for items that are still absent, except a script's that left
// something behind. What cannot be told stays as before saved it.
func (r *Recorder) after(s Step, was seen, stepErr error) error {
	kind := record.Kind(s.Items[0].Kind)
	var installed []string
	if kind == record.KindPackage || kind == record.KindScript {
		var err error
		if installed, err = r.Installed(); err != nil {
			return err
		}
	}
	present, err := r.present(s, installed, stepErr)
	if err != nil {
		return err
	}

	var added []string
	for _, name := range installed {
		if !slices.Contains(was.installed, name) {
			added = append(added, name)
		}
	}
	var errs []error
	switch kind {
	case record.KindPackage:
		var names []string
		for _, it := range s.Items {
			names = append(names, it.Name)
			if e := r.Record.Get(kind, it.Name); e != nil && slices.Contains(installed, it.Name) {
				e.For, e.Explicit = nil, false
			}
		}
		errs = append(errs, r.attribute(added, names, s.Items[0].Kind == "pacman"))
	case record.KindScript:
		errs = append(errs, r.script(s.Items[0].Name, added, was))
	}
	// Last, so what a failed step left behind is recorded: a retry finds it there.
	for _, e := range was.added {
		if !present(e) && !r.leftovers(e) {
			r.Record.Remove(e.Kind, e.Name)
		}
	}
	errs = append(errs, r.Record.Save(r.StateHome))
	return errors.Join(errs...)
}

// leftovers reports whether a script that is not installed created something.
func (r *Recorder) leftovers(added record.Entry) bool {
	e := r.Record.Get(added.Kind, added.Name)
	return e.Kind == record.KindScript && (len(e.Paths) > 0 || e.Shell != "" ||
		slices.ContainsFunc(r.Record.Entries, func(p record.Entry) bool { return slices.Contains(p.For, e.Name) }))
}

// present returns what tells whether an entry added for s is there now.
// Packages are looked up in installed; the other kinds are only checked when
// the step failed.
func (r *Recorder) present(s Step, installed []string, stepErr error) (func(record.Entry) bool, error) {
	kind := record.Kind(s.Items[0].Kind)
	switch {
	case kind == record.KindPackage:
		return func(e record.Entry) bool { return slices.Contains(installed, e.Name) }, nil
	case stepErr == nil:
		return func(record.Entry) bool { return true }, nil
	case kind == record.KindLink || kind == record.KindFile:
		// A failed replace may have moved the original already: the entry says where.
		return func(e record.Entry) bool {
			_, err := os.Lstat(filepath.Join(r.Backup, strings.TrimPrefix(e.Name, "~/")))
			return e.Kind == record.KindLink && e.Backup != "" && err == nil
		}, nil
	}
	facts, err := r.Probe(s.Items)
	if err != nil {
		return nil, err
	}
	runtimes := false
	if kind == record.KindFlatpak {
		if runtimes, err = r.Runtimes(); err != nil {
			return nil, err
		}
	}
	return func(e record.Entry) bool {
		switch e.Kind {
		case record.KindRemote:
			return facts.Flathub
		case record.KindFlatpak:
			return facts.Flatpaks[e.Name]
		case record.KindRuntimes:
			return runtimes
		default:
			return facts.Scripts[e.Name]
		}
	}, nil
}

// attribute records the new packages a package step brought besides its
// items, for the owned items that need them. One that only items there before
// cdots need is not recorded. One that no item needs came with the system
// upgrade when the step ran one, else with the step's owned items.
func (r *Recorder) attribute(names, items []string, upgrade bool) error {
	owned := slices.DeleteFunc(slices.Clone(items), func(name string) bool {
		e := r.Record.Get(record.KindPackage, name)
		return e == nil || e.Had
	})
	if len(owned) == 0 {
		return nil
	}
	var errs []error
	for _, name := range names {
		if slices.Contains(items, name) || r.Record.Get(record.KindPackage, name) != nil {
			continue
		}
		dependents, err := r.Dependents(name)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		notUser := func(item string) bool { return !slices.Contains(dependents, item) }
		users := slices.DeleteFunc(slices.Clone(items), notUser)
		owners := slices.DeleteFunc(slices.Clone(owned), notUser)
		if len(users) == 0 && !upgrade {
			owners = owned
		}
		if len(owners) > 0 {
			r.Record.Add(record.Entry{Kind: record.KindPackage, Name: name, For: owners})
		}
	}
	return errors.Join(errs...)
}

// script records, when cdots installed the script, the new packages it asked
// for with what those need, and in its entry the new paths and the login
// shell it replaced.
func (r *Recorder) script(name string, added []string, was seen) error {
	if e := r.Record.Get(record.KindScript, name); e == nil || e.Had {
		return nil
	}
	asked, err := r.Packages(name)
	errs := []error{err}
	for _, p := range added {
		e := record.Entry{Kind: record.KindPackage, Name: p, For: []string{name}, Explicit: slices.Contains(asked, p)}
		if !e.Explicit {
			dependents, err := r.Dependents(p)
			errs = append(errs, err)
			if !slices.ContainsFunc(dependents, func(d string) bool { return slices.Contains(asked, d) }) {
				continue // installed meanwhile from another terminal
			}
		}
		r.Record.Add(e)
	}
	e := r.Record.Get(record.KindScript, name)
	paths, err := r.Paths(name)
	errs = append(errs, err)
	for _, p := range existing(paths) {
		if !slices.Contains(was.paths, p) && !slices.Contains(e.Paths, p) {
			e.Paths = append(e.Paths, p)
		}
	}
	shell, err := r.Shell()
	errs = append(errs, err)
	if err == nil && shell != was.shell && e.Shell == "" {
		e.Shell = was.shell
	}
	return errors.Join(errs...)
}

// existing returns the paths something is at, or that cannot be looked at.
func existing(paths []string) []string {
	return slices.DeleteFunc(slices.Clone(paths), func(p string) bool {
		_, err := os.Lstat(p)
		return errors.Is(err, fs.ErrNotExist)
	})
}
