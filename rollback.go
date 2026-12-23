package main

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/user"
	"slices"
	"strings"

	"github.com/Codenburg/cdots/internal/apply"
	"github.com/Codenburg/cdots/internal/config"
	"github.com/Codenburg/cdots/internal/dotfiles"
	"github.com/Codenburg/cdots/internal/probe"
	"github.com/Codenburg/cdots/internal/record"
	"github.com/Codenburg/cdots/internal/rollback"
)

// rollbackOptions are the arguments of cdots rollback.
type rollbackOptions struct {
	role        string // empty: everything
	dir         string
	dryRun, yes bool
}

func runRollback(args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	o, err := parseRollback(args)
	if errors.Is(err, flag.ErrHelp) {
		fmt.Fprint(stdout, usage)
		return nil
	}
	if err != nil {
		return fmt.Errorf("rollback: %w", err)
	}
	if !o.dryRun && os.Geteuid() == 0 {
		return errors.New("rollback: do not run cdots as root; run it as your normal user (it calls sudo itself where it needs it)")
	}
	r, err := loadRollbacks(o.dir)
	if err != nil {
		return fmt.Errorf("rollback: %w", err)
	}
	return r.run(o, stdin, stdout, stderr)
}

// parseRollback reads the flags before and after the optional ROLE.
func parseRollback(args []string) (rollbackOptions, error) {
	var o rollbackOptions
	fs := flag.NewFlagSet("rollback", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.BoolVar(&o.dryRun, "dry-run", false, "print the plan")
	fs.BoolVar(&o.yes, "yes", false, "do not ask")
	fs.StringVar(&o.dir, "dir", "", "repo dir")
	if err := fs.Parse(args); err != nil {
		return o, err
	}
	if fs.NArg() == 0 {
		return o, nil
	}
	// An unset variable in a script must not mean everything.
	if o.role = fs.Arg(0); o.role == "" {
		return o, errors.New("empty role name (leave it out to roll back everything)")
	}
	if err := fs.Parse(fs.Args()[1:]); err != nil {
		return o, err
	}
	if fs.NArg() > 0 {
		return o, fmt.Errorf("unexpected argument %q", fs.Arg(0))
	}
	return o, nil
}

// rollbacks is the record, config and machine facts read once: plan then
// works out any scope without I/O.
type rollbacks struct {
	cfg      *config.Config
	in       *config.Inputs // with every role the repo defines
	roles    []string       // those roles
	layers   dotfiles.Layers
	layerErr map[string]error
	rec      *apply.Recorder
	facts    rollback.Facts
	apps     func() ([]probe.App, error)
}

// loadRollbacks reads all a rollback needs from the repo (found as for apply)
// and this machine. It changes nothing.
func loadRollbacks(dirFlag string) (*rollbacks, error) {
	cfg, _, err := loadConfig(dirFlag, "")
	if err != nil {
		return nil, err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	r, err := newRollbacks(cfg, home)
	if err != nil {
		return nil, err
	}
	return r, r.probe()
}

// newRollbacks reads the config, the dotfile layers and the record, with
// bootstrap.sh's list in memory.
func newRollbacks(cfg *config.Config, home string) (*rollbacks, error) {
	roles, err := config.Roles(cfg.Dir)
	if err != nil {
		return nil, err
	}
	in, err := config.ReadInputs(cfg.Dir, cfg.Distro, cfg.Host, roles)
	if err != nil {
		return nil, err
	}
	rec, err := newRecorder(cfg, home)
	if err != nil {
		return nil, err
	}
	if _, err := rec.Import(); err != nil {
		return nil, err
	}
	r := &rollbacks{cfg: cfg, in: in, roles: roles, rec: rec, apps: probe.Apps}
	r.layers, r.layerErr = dotfiles.ReadLayers(cfg.Dir, append([]string{"base"}, roles...))
	r.facts = rollback.Facts{Distro: cfg.Distro, Host: cfg.Host, Dir: cfg.Dir, Home: home, StateHome: rec.StateHome}
	return r, nil
}

// probe fills the facts with read-only queries.
func (r *rollbacks) probe() error {
	f := &r.facts
	me, err := user.Current()
	if err != nil {
		return err
	}
	f.User = me.Username
	if f.Shell, err = r.rec.Shell(); err != nil {
		return err
	}
	if f.Shell == "" {
		return errors.New("could not tell your login shell")
	}
	_, err = exec.LookPath("chsh")
	f.Chsh = err == nil

	installed, err := r.rec.Installed()
	if err != nil {
		return err
	}
	explicit, err := r.rec.Explicit()
	if err != nil {
		return err
	}
	f.Installed, f.Explicit, f.Dependents = nameSet(installed), nameSet(explicit), map[string][]string{}
	for _, e := range r.rec.Record.Entries {
		if e.Kind == record.KindPackage && !e.Had && f.Installed[e.Name] {
			if f.Dependents[e.Name], err = r.rec.Dependents(e.Name); err != nil {
				return err
			}
		}
	}

	seen, err := probe.Run(&config.Config{Distro: r.cfg.Distro, Scripts: r.in.ProbeConfig().Scripts}, io.Discard)
	if err != nil {
		return err
	}
	f.Flatpak, f.Flathub, f.Scripts = seen.Flatpak, seen.Flathub, seen.Scripts
	if f.Apps, err = r.apps(); err != nil {
		return err
	}
	if f.Runtimes, err = r.rec.Runtimes(); err != nil {
		return err
	}
	f.Inspect(r.inspected())
	return nil
}

func nameSet(names []string) map[string]bool {
	set := map[string]bool{}
	for _, name := range names {
		set[name] = true
	}
	return set
}

// inspected returns the recorded entries, and one for each dotfile and
// local.toml without one: those are only looked at to say they are kept.
func (r *rollbacks) inspected() []record.Entry {
	all := record.Record{Entries: slices.Clone(r.rec.Record.Entries)}
	for _, links := range r.layers {
		for _, k := range rollback.Keys(config.Items{}, links) {
			all.Add(record.Entry{Kind: k.Kind, Name: k.Name})
		}
	}
	return all.Entries
}

// scope returns the scope of role, or of everything when it is empty.
func (r *rollbacks) scope(role string) (rollback.Scope, error) {
	s := rollback.Scope{Role: role, Roles: r.cfg.Roles}
	if role != "" && !slices.Contains(r.roles, role) {
		return s, fmt.Errorf("unknown role %q (roles: %s)", role, strings.Join(r.roles, ", "))
	}
	// What this host gets, without role.
	rest := append([]string{"base"}, slices.DeleteFunc(slices.Clone(r.cfg.Roles), func(name string) bool { return name == role })...)
	for _, layer := range append(slices.Clone(rest), role) {
		if err := r.layerErr[layer]; err != nil {
			return s, err
		}
	}
	links, err := r.layers.Links(rest)
	if err != nil {
		return s, err
	}
	if role == "" {
		items := config.Items{Packages: slices.Concat(r.cfg.Packages, r.cfg.AUR), Flatpaks: r.cfg.Flatpaks}
		for _, script := range r.cfg.Scripts {
			items.Scripts = append(items.Scripts, script.Name)
		}
		s.Items = rollback.Keys(items, withoutSkipped(r.cfg, links))
	} else {
		own, others, err := r.in.RoleItems(role)
		if err != nil {
			return s, err
		}
		s.Items, s.Stays = rollback.Keys(own, r.layers[role]), rollback.Keys(others, links)
	}
	_, s.HostErr = r.in.Config(s.After())
	return s, nil
}

// plan returns what rolling back role, or everything when it is empty, would
// do.
func (r *rollbacks) plan(role string) (rollback.Plan, error) {
	s, err := r.scope(role)
	if err != nil {
		return rollback.Plan{}, err
	}
	return rollback.Build(r.rec.Record, s, r.facts), nil
}

// recorded returns the roles cdots recorded something of.
func (r *rollbacks) recorded() []string {
	return slices.DeleteFunc(slices.Clone(r.roles), func(role string) bool {
		s, err := r.scope(role)
		return err != nil || !s.Recorded(r.rec.Record)
	})
}

// plans returns the plan of everything, then of each recorded role, for the
// TUI.
func (r *rollbacks) plans() ([]rollback.Plan, error) {
	var plans []rollback.Plan
	for _, role := range append([]string{""}, r.recorded()...) {
		p, err := r.plan(role)
		if err != nil {
			return nil, err
		}
		plans = append(plans, p)
	}
	return plans, nil
}

// rollbackArgv is the command the TUI runs once role, or everything when it
// is empty, was confirmed there.
func rollbackArgv(exe, dir, role string) []string {
	argv := []string{exe, "rollback"}
	if role != "" {
		argv = append(argv, role)
	}
	return append(argv, "--yes", "--dir", dir)
}

// run prints the plan, asks once and rolls back.
func (r *rollbacks) run(o rollbackOptions, stdin io.Reader, stdout, stderr io.Writer) error {
	p, err := r.plan(o.role)
	if err != nil {
		return fmt.Errorf("rollback: %w", err)
	}
	if err := rollback.Render(stdout, p); err != nil {
		return err
	}
	if p.Empty() {
		fmt.Fprintln(stdout, "\nnothing to undo")
		return nil
	}
	if o.dryRun {
		return nil
	}
	if !o.yes {
		fmt.Fprint(stdout, "\nRoll back? [y/N] ")
		answer, err := bufio.NewReader(stdin).ReadString('\n')
		if err != nil && !errors.Is(err, io.EOF) {
			return fmt.Errorf("read the answer: %w", err)
		}
		if answer = strings.ToLower(strings.TrimSpace(answer)); answer != "y" && answer != "yes" {
			return errors.New("cancelled, nothing changed")
		}
	}
	failed, err := rollback.Run(p, r.rec, r.apps, stdin, stdout, stderr)
	if err != nil {
		return fmt.Errorf("rollback: nothing changed: %w", err)
	}
	if len(failed) > 0 {
		listFailed(stderr, failed)
		err := fmt.Errorf("rollback: %d failed (listed above); run it again to retry what is left", len(failed))
		return withFailures(err, r.cfg.Dir, failed)
	}
	fmt.Fprintln(stdout, "\nrollback finished")
	return nil
}
