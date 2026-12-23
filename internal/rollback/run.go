package rollback

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Codenburg/cdots/internal/apply"
	"github.com/Codenburg/cdots/internal/config"
	"github.com/Codenburg/cdots/internal/plan"
	"github.com/Codenburg/cdots/internal/probe"
	"github.com/Codenburg/cdots/internal/record"
)

// Run undoes what p lists, with apply's runner: a failed step is reported,
// the rest run, and it returns the names of the failed ones. rec is the
// recorder p's record comes from; apps lists the installed Flatpak apps. What
// a step undid leaves the record right after it, so another run takes up what
// is left. An error means nothing was undone.
func Run(p Plan, rec *apply.Recorder, apps func() ([]probe.App, error), stdin io.Reader, stdout, stderr io.Writer) ([]string, error) {
	// Saves the record before anything changes, bootstrap.sh's list included.
	if err := rec.Start(nil); err != nil {
		return nil, err
	}
	r := &runner{p: p, rec: rec, apps: apps, stderr: stderr}
	for _, k := range p.gone {
		rec.Record.Remove(k.Kind, k.Name)
	}
	if err := r.settle(); err != nil {
		return nil, err
	}
	return apply.RunEach(p.steps(), r.step, stdin, stdout, stderr), nil
}

// steps returns p's steps in order. The packages go after what needs them to
// be undone, and the host file last.
func (p Plan) steps() []apply.Step {
	var steps []apply.Step
	add := func(kind, item, name string, argv []string, do func(io.Writer) error) {
		s := apply.Step{Name: name, Items: []plan.Item{{Kind: kind, Name: item}}, Do: do}
		if argv != nil {
			s.Commands = [][]string{argv}
		}
		steps = append(steps, s)
	}
	for _, e := range p.targets {
		verb := "remove "
		if e.Backup != "" {
			verb = "restore "
		}
		add(e.Kind, e.Name, verb+e.Name, nil, func(w io.Writer) error { return p.undoTarget(e, w) })
	}
	if p.shell != "" {
		argv := []string{"sudo", "chsh", "-s", p.oldShell, p.facts.User}
		if !p.facts.Chsh {
			argv[1] = "usermod"
		}
		add(kindShell, p.shell, "restore login shell "+p.oldShell, argv, nil)
	}
	if len(p.apps) > 0 {
		steps = append(steps, p.removal(record.KindFlatpak, p.apps))
	}
	if p.runtimes {
		add(record.KindRuntimes, "runtimes", "remove unused Flatpak runtimes", []string{"flatpak", "uninstall", "--user", "-y", "--noninteractive", "--unused"}, nil)
	}
	if p.remote {
		add(record.KindRemote, "flathub", "remove remote flathub", []string{"flatpak", "remote-delete", "--user", "flathub"}, nil)
	}
	for _, s := range p.paths {
		var home, system []string
		for _, path := range s.paths {
			if inside(p.facts.Home, path) {
				home = append(home, path)
			} else {
				system = append(system, path)
			}
		}
		if len(home) > 0 {
			add(kindPath, s.script, "remove what "+s.script+" created", nil, func(w io.Writer) error { return p.removePaths(home, w) })
		}
		if len(system) > 0 {
			add(kindPath, s.script, "remove what "+s.script+" created outside ~", append([]string{"sudo", "rm", "-rf", "--"}, system...), nil)
		}
	}
	if len(p.packages) > 0 {
		steps = append(steps, p.removal(record.KindPackage, p.packages))
	}
	if p.after != nil {
		add(kindRole, p.Role, "update the host file", nil, p.updateHostFile)
	}
	return steps
}

// removal is the step that removes packages or Flatpak apps in one command,
// then name by name when it fails. None of the commands takes anything else
// along or deletes data: each refuses a package something else needs, and
// keeps changed config files.
func (p Plan) removal(kind string, names []string) apply.Step {
	var argv []string
	switch {
	case kind == record.KindFlatpak:
		argv = []string{"flatpak", "uninstall", "--user", "-y", "--noninteractive"}
	case p.facts.Distro == "fedora":
		argv = []string{"sudo", "rpm", "-e"}
	case p.facts.Distro == "mint":
		argv = []string{"sudo", "env", "DEBIAN_FRONTEND=noninteractive", "dpkg", "-r"}
	default:
		argv = []string{"sudo", "pacman", "-R", "--noconfirm"}
	}
	s := apply.Step{Name: "remove " + kind + " " + strings.Join(names, " "), Commands: [][]string{append(argv, names...)}}
	for _, name := range names {
		s.Items = append(s.Items, plan.Item{Kind: kind, Name: name})
		if len(names) > 1 {
			s.Retry = append(s.Retry, p.removal(kind, []string{name}))
		}
	}
	return s
}

var errChanged = errors.New("changed since the plan, left untouched")

// undoTarget copies e's original back, or removes what cdots made when nothing
// was there, only while the target is as planned.
func (p Plan) undoTarget(e record.Entry, w io.Writer) error {
	path := p.facts.targetPath(e)
	if p.facts.inspectTarget(e) != p.facts.Targets[e.Name] {
		return fmt.Errorf("%s: %w", path, errChanged)
	}
	if e.Backup == "" {
		fmt.Fprintf(w, "==> remove %s\n", e.Name)
		return os.Remove(path)
	}
	fmt.Fprintf(w, "==> restore %s from %s\n", e.Name, p.facts.original(e))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("create parent dir: %w", err)
	}
	return copyBack(p.facts.original(e), path)
}

// copyBack replaces what is at path with a copy of original, a file or a
// symlink, with its mode and date. The original stays where it is.
func copyBack(original, path string) error {
	info, err := os.Lstat(original)
	if err != nil {
		return err
	}
	dir, err := os.MkdirTemp(filepath.Dir(path), "."+filepath.Base(path)+"-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	tmp := filepath.Join(dir, "copy")
	switch {
	case info.Mode().IsRegular():
		data, err := os.ReadFile(original)
		if err != nil {
			return err
		}
		if err := os.WriteFile(tmp, data, 0o600); err != nil {
			return err
		}
		if err := errors.Join(os.Chmod(tmp, info.Mode().Perm()), os.Chtimes(tmp, info.ModTime(), info.ModTime())); err != nil {
			return err
		}
	case info.Mode()&fs.ModeSymlink != 0:
		dest, err := os.Readlink(original)
		if err != nil {
			return err
		}
		if err := os.Symlink(dest, tmp); err != nil {
			return err
		}
	default:
		return fmt.Errorf("%s is neither a file nor a symlink; copy it back by hand", original)
	}
	return os.Rename(tmp, path)
}

// removePaths removes what a script created under $HOME, unless one of the
// symlinks was repointed since the plan.
func (p Plan) removePaths(paths []string, w io.Writer) error {
	for _, path := range paths {
		if now := inspectPath(path); now.Exists && now.Dest != p.facts.Paths[path].Dest {
			return fmt.Errorf("%s: %w", path, errChanged)
		}
	}
	var errs []error
	for _, path := range paths {
		fmt.Fprintf(w, "==> remove %s\n", path)
		errs = append(errs, os.RemoveAll(path))
	}
	return errors.Join(errs...)
}

// updateHostFile writes the roles that stay, while the host file picks the
// planned ones and would load after it.
func (p Plan) updateHostFile(w io.Writer) error {
	f := p.facts
	cfg, err := config.Load(f.Dir, f.Distro, f.Host)
	if err != nil {
		return err
	}
	path := config.HostFile(f.Dir, f.Host)
	if !slices.Equal(cfg.Roles, p.roles) {
		return fmt.Errorf("%s: %w", path, errChanged)
	}
	if _, err := config.LoadRoles(f.Dir, f.Distro, f.Host, p.after); err != nil {
		return fmt.Errorf("it would not load, left untouched: %w", err)
	}
	fmt.Fprintf(w, "==> set roles = [%s] in %s\n", strings.Join(p.after, ", "), path)
	return config.WriteRoles(path, f.Host, p.after)
}

// runner runs p's steps, keeping the record in step with what is gone.
type runner struct {
	p      Plan
	rec    *apply.Recorder
	apps   func() ([]probe.App, error)
	stderr io.Writer
	held   []string // packages that stay in this run: something still needs them
	noApps bool     // the Flatpak apps or runtimes were not all removed
}

// step runs s, less what is gone or held by now, and drops from the record
// what it undid.
func (r *runner) step(s apply.Step, run func(apply.Step) (bool, error)) (bool, error) {
	kind := s.Items[0].Kind
	switch kind {
	case record.KindPackage, record.KindFlatpak:
		names, err := r.left(kind, s.Items)
		if err != nil {
			return false, fmt.Errorf("not run: %w", err)
		}
		if len(names) == 0 {
			return false, r.drop(s)
		}
		s = r.p.removal(kind, names)
	case record.KindRemote:
		if r.noApps {
			fmt.Fprintln(r.stderr, "cdots: remote flathub stays for now: not all it brought was removed")
			return false, nil
		}
	}
	retry, err := run(s)
	if err != nil && !retry {
		r.hold(kind)
		if kind != record.KindPackage && kind != record.KindFlatpak && kind != kindPath {
			return false, err // not undone: its entry stays
		}
	}
	if dropErr := r.drop(s); dropErr != nil {
		return retry, errors.Join(err, fmt.Errorf("update the record: %w", dropErr))
	}
	return retry, err
}

// left returns the packages or apps among items to remove: still installed,
// and neither held nor needed by a held one, or brought by it.
func (r *runner) left(kind string, items []plan.Item) ([]string, error) {
	installed, err := r.installed(kind)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, it := range items {
		needs := func(held string) bool {
			e := r.rec.Record.Get(kind, it.Name)
			return held == it.Name || slices.Contains(r.p.facts.Dependents[it.Name], held) || e != nil && slices.Contains(e.For, held)
		}
		if installed[it.Name] && !(kind == record.KindPackage && slices.ContainsFunc(r.held, needs)) {
			names = append(names, it.Name)
		}
	}
	return names, nil
}

// installed returns the packages or the user's Flatpak apps on the machine.
func (r *runner) installed(kind string) (map[string]bool, error) {
	set := map[string]bool{}
	if kind == record.KindFlatpak {
		apps, err := r.apps()
		for _, a := range apps {
			set[a.ID] = set[a.ID] || a.User
		}
		return set, err
	}
	names, err := r.rec.Installed()
	for _, name := range names {
		set[name] = true
	}
	return set, err
}

// hold keeps the package that a failed step of kind still needs: the login
// shell's, or flatpak.
func (r *runner) hold(kind string) {
	name, why := "", ""
	switch kind {
	case kindShell:
		name, why = filepath.Base(r.p.facts.Shell), "it is still your login shell"
	case record.KindFlatpak, record.KindRuntimes, record.KindRemote:
		name, why = "flatpak", "not all it installed was removed"
		r.noApps = true
	}
	if slices.Contains(r.p.packages, name) && !slices.Contains(r.held, name) {
		r.held = append(r.held, name)
		fmt.Fprintf(r.stderr, "cdots: package %s stays for now: %s\n", name, why)
	}
}

// drop removes from the record what s undid: the packages and apps that are
// gone now, or its item.
func (r *runner) drop(s apply.Step) error {
	kind := s.Items[0].Kind
	switch kind {
	case record.KindPackage, record.KindFlatpak:
		installed, err := r.installed(kind)
		if err != nil {
			return err
		}
		for _, it := range s.Items {
			if !installed[it.Name] {
				r.rec.Record.Remove(kind, it.Name)
			}
		}
	case record.KindRuntimes:
		// While an app of the user is there, later runtimes may be cdots' too.
		apps, err := r.installed(record.KindFlatpak)
		if err != nil {
			return err
		}
		if !slices.Contains(slices.Collect(maps.Values(apps)), true) {
			r.rec.Record.Remove(kind, s.Items[0].Name)
		}
	case kindShell:
		r.rec.Record.Get(record.KindScript, s.Items[0].Name).Shell = ""
	default: // a path or a role has no entry of its own
		r.rec.Record.Remove(kind, s.Items[0].Name)
	}
	return r.settle()
}

// settle drops the script paths that are gone, a login shell that is back,
// and the scripts nothing is left of, then saves the record.
func (r *runner) settle() error {
	rec := r.rec.Record
	for _, name := range r.p.scripts {
		e := rec.Get(record.KindScript, name)
		if e == nil {
			continue
		}
		e.Paths = slices.DeleteFunc(e.Paths, func(path string) bool {
			_, err := os.Lstat(path)
			return errors.Is(err, fs.ErrNotExist)
		})
		if e.Shell == r.p.facts.Shell {
			e.Shell = ""
		}
		brought := slices.ContainsFunc(rec.Entries, func(p record.Entry) bool { return slices.Contains(p.For, name) })
		if len(e.Paths) == 0 && e.Shell == "" && !brought {
			rec.Remove(record.KindScript, name)
		}
	}
	return rec.Save(r.rec.StateHome)
}
