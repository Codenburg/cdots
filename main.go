// Command cdots sets up a machine: it installs software and links dotfiles,
// adapting to the distro and the host.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/Codenburg/cdots/internal/apply"
	"github.com/Codenburg/cdots/internal/config"
	"github.com/Codenburg/cdots/internal/display"
	"github.com/Codenburg/cdots/internal/dotfiles"
	"github.com/Codenburg/cdots/internal/plan"
	"github.com/Codenburg/cdots/internal/probe"
	"github.com/Codenburg/cdots/internal/record"
	"github.com/Codenburg/cdots/internal/system"
	"github.com/Codenburg/cdots/internal/tui"
)

const usage = `cdots sets up this machine: installs software and links dotfiles.

Usage:
  cdots
        In a terminal, open the interactive TUI: detected system, Review
        installation (the plan; Start installation runs cdots apply in the
        normal terminal), Profiles (tick roles; pending changes come first,
        o toggles details for items already in place; Enter saves roles
        in the host file and runs any pending work, Esc discards),
        Display (the terminal font size and padding for this screen; enter
        saves it in the host file and writes Alacritty's local.toml right
        away) and Rollback (what undoing one role or everything removes,
        restores and keeps; y runs cdots rollback in the normal terminal).
        A host with no host file yet starts on Profiles.
  cdots info [--dir DIR]
        Show the detected distro, host, profile, roles, repo dir and merged
        lists.
  cdots apply [--dry-run] [--distro cachyos|fedora|mint] [--skip A,B] [--dir DIR]
        Install what is missing and link dotfiles. Run it as your normal
        user: it calls sudo only for the system package manager. A failed
        step is reported, the rest still run, and the run exits 1 at the end;
        a failed batch package install is retried one name at a time.
        Every file under home/base/ and home/<role>/ (roles from the host
        file) is symlinked to the same path under $HOME;
        whatever is already there first moves to
        ${XDG_STATE_HOME:-~/.local/state}/cdots/backup/<time>/.
        What it installs, and what was already there, is recorded in
        ${XDG_STATE_HOME:-~/.local/state}/cdots/installed.json.
        Symlinks left at the paths of files of roles the host no longer
        picks (pointing into the repo's home/) are removed.
        Where ~/.config/alacritty/alacritty.toml is linked,
        ~/.config/alacritty/local.toml is written for the host file's
        display size, else the size suggested from the monitor, else medium
        (only when its content differs).
        --dry-run prints the plan
        (ok / install / link / replace / unlink / write per item) and
        changes nothing.
        --distro only works with --dry-run: it previews another distro's
        plan from this machine, probes nothing and shows every item as
        install (dotfiles as link).
        --skip leaves out the named items (comma-separated, as the plan
        names them, e.g. vim,~/.bashrc; repeating --skip adds more) for
        this run; each must be an item that is not ok. To skip one for good, add it to the host file's
        skip key.
  cdots rollback [ROLE] [--dry-run] [--yes] [--dir DIR]
        Undo what cdots installed and configured, going by its record: one
        role, or everything without ROLE. It prints what it removes, restores
        (your original dotfiles and login shell) and keeps, each with the
        reason, then asks once; only y or yes goes on. What was there before
        cdots, what you changed since and what something else needs is kept.
        The role leaves the host file's roles.
        --dry-run only prints the plan. --yes does not ask.
        A failed step is reported, the rest still run, and the run exits 1 at
        the end; running it again retries what is left.

--dir defaults to the executable's directory when it holds config/base.toml,
else the current directory.
`

func main() {
	if err := run(os.Args[1:], os.Stdout, os.Stderr); err != nil {
		if path := os.Getenv(tui.ReportEnv); path != "" { // run by the TUI
			_ = reportOf(err).Write(path) // best effort: the TUI also has the exit status
		}
		fmt.Fprintf(os.Stderr, "cdots: %v\n", err)
		os.Exit(1)
	}
}

func run(args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		if isTerminal(os.Stdin) && isTerminal(os.Stdout) {
			return runTUI()
		}
		return errors.New("missing command\n\n" + usage)
	}
	switch args[0] {
	case "help", "-h", "-help", "--help":
		fmt.Fprint(stdout, usage)
		return nil
	case "info":
		return runInfo(args[1:], stdout)
	case "apply":
		return runApply(args[1:], stdout, stderr)
	case "rollback":
		return runRollback(args[1:], os.Stdin, stdout, stderr)
	default:
		return fmt.Errorf("unknown command %q (run 'cdots help')", args[0])
	}
}

func runInfo(args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("info", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	dirFlag := fs.String("dir", "", "repo dir")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			fmt.Fprint(stdout, usage)
			return nil
		}
		return fmt.Errorf("info: %w", err)
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("info: unexpected argument %q", fs.Arg(0))
	}

	cfg, _, err := loadConfig(*dirFlag, "")
	if err != nil {
		return err
	}

	fmt.Fprintf(stdout, "distro:   %s\nhost:     %s\nprofile:  %s\nroles:    %s\nrepo dir: %s\n",
		cfg.Distro, cfg.Host, profileName(cfg), plan.RolesText(cfg.Profile != "", cfg.Host, cfg.Roles), cfg.Dir)
	printList(stdout, "packages", cfg.Packages)
	printList(stdout, "flatpaks", cfg.Flatpaks)
	printList(stdout, "aur", cfg.AUR)
	fmt.Fprintf(stdout, "\nscripts (%d):\n", len(cfg.Scripts))
	for _, s := range cfg.Scripts {
		fmt.Fprintf(stdout, "  %-16s %s\n", s.Name, rel(cfg.Dir, s.Path))
	}
	return nil
}

func runApply(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("apply", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	dryRun := fs.Bool("dry-run", false, "print the plan")
	distroFlag := fs.String("distro", "", "preview distro")
	dirFlag := fs.String("dir", "", "repo dir")
	var skipFlag listFlag
	fs.Var(&skipFlag, "skip", "items to leave out")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			fmt.Fprint(stdout, usage)
			return nil
		}
		return fmt.Errorf("apply: %w", err)
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("apply: unexpected argument %q", fs.Arg(0))
	}
	if *distroFlag != "" && !*dryRun {
		return errors.New("apply: --distro only works with --dry-run (it previews another distro's plan)")
	}
	switch *distroFlag {
	case "", "cachyos", "fedora", "mint":
	default:
		return fmt.Errorf("apply: unsupported --distro %q (supported: cachyos, fedora, mint)", *distroFlag)
	}
	if !*dryRun && os.Geteuid() == 0 {
		return errors.New("apply: do not run cdots as root; run it as your normal user (it calls sudo itself for the system package manager)")
	}

	st, err := prepare(*dirFlag, *distroFlag, stderr)
	if err != nil {
		return err
	}
	cfg, home, links, facts, files := st.cfg, st.home, st.links, st.facts, st.files
	p, err := plan.Skip(st.plan, skipFlag)
	if err != nil {
		return fmt.Errorf("apply: %w", err)
	}
	if err := plan.Render(stdout, p); err != nil {
		return err
	}
	if *dryRun {
		return nil
	}
	// Only a --distro preview has nil facts, and that is always a dry run.
	if facts == nil {
		return errors.New("apply: nothing was probed on this machine; refusing to install")
	}

	rec, err := newRecorder(cfg, home)
	if err != nil {
		return fmt.Errorf("apply: %w", err)
	}
	steps, err := apply.Steps(p, cfg.Scripts, apply.Dotfiles{
		RepoHome: filepath.Join(cfg.Dir, "home"),
		Links:    links,
		Home:     home,
		Backup:   rec.Backup,
		States:   facts.Links,
		Files:    files,
	})
	if err != nil {
		return err
	}
	if err := rec.Start(p.Items); err != nil {
		return fmt.Errorf("apply: %w", err)
	}
	if len(steps) == 0 {
		fmt.Fprintln(stdout, "nothing to do")
		return nil
	}
	fmt.Fprintln(stdout)
	failed := apply.Run(steps, rec, os.Stdin, stdout, stderr)
	if len(failed) > 0 {
		listFailed(stderr, failed)
		return withFailures(fmt.Errorf("apply: %d failed (listed above)", len(failed)), cfg.Dir, failed)
	}
	fmt.Fprintf(stdout, "\nall %d steps succeeded\n", len(steps))
	return nil
}

// listFailed prints the failed steps. A retried batch lists each failed name,
// so there can be more than steps.
func listFailed(stderr io.Writer, failed []apply.Step) {
	fmt.Fprintf(stderr, "\nfailed (%d):\n", len(failed))
	for _, s := range failed {
		fmt.Fprintf(stderr, "  %s\n", s.Name)
	}
}

// failedRun is a run's error with what failed, for the TUI.
type failedRun struct {
	error
	failed []tui.Failure
}

// withFailures adds the failed steps to err, named as in dir's config/apps.toml
// (when it cannot be read, by their raw names).
func withFailures(err error, dir string, steps []apply.Step) error {
	apps, _ := config.Apps(dir)
	return &failedRun{err, failures(steps, apps)}
}

// reportOf is what the TUI is told about err: what failed, or the error when
// no step ran.
func reportOf(err error) tui.Report {
	var run *failedRun
	if errors.As(err, &run) {
		return tui.Report{Failed: run.failed}
	}
	return tui.Report{Error: err.Error()}
}

// failures says what the failed steps of an apply or a rollback were to do,
// each once, one per item, with the names of apps. Only apply's items have a
// status.
func failures(steps []apply.Step, apps []config.App) []tui.Failure {
	var failed []tui.Failure
	add := func(verb, name string) {
		if f := (tui.Failure{Verb: verb, Name: name}); !slices.Contains(failed, f) {
			failed = append(failed, f)
		}
	}
	for _, s := range steps {
		verb, rest, _ := strings.Cut(s.Name, " ") // e.g. "restore", "login shell /bin/bash"
		if s.Name == "pacman -Syu" {
			verb, rest = "upgrade", "the system"
		}
		if len(s.Items) == 0 {
			add(verb, rest)
		}
		for _, it := range s.Items {
			name, applying := it.Name, it.Status != ""
			if i := slices.IndexFunc(apps, func(a config.App) bool { return a.ID == it.Name }); i >= 0 {
				name = apps[i].Name
				if it.Kind == "link" || it.Kind == "file" {
					name += " settings"
				}
			}
			switch {
			case it.Kind == "link" && applying: // the step may say replace
				add("link", name)
			case it.Kind == "link" || it.Kind == "file":
				add(verb, name)
			case it.Kind == "remote" && applying:
				add("add", "Flathub")
			case applying:
				add("install", name)
			case it.Kind == record.KindPackage || it.Kind == record.KindFlatpak:
				add(verb, name)
			default:
				add(verb, rest)
			}
		}
	}
	return failed
}

// newRecorder loads the install record of this machine and returns the
// recorder of a run started now, with its backup dir. cfg must be for the
// detected distro.
func newRecorder(cfg *config.Config, home string) (*apply.Recorder, error) {
	state := dotfiles.StateHome(home, os.Getenv("XDG_STATE_HOME"))
	rec, err := record.Load(state, cfg.Dir, cfg.Host)
	if err != nil {
		return nil, err
	}
	return &apply.Recorder{
		Record:     rec,
		StateHome:  state,
		Upgrades:   cfg.Distro == "cachyos",
		Backup:     dotfiles.BackupDir(state, time.Now()),
		Installed:  func() ([]string, error) { return probe.Installed(cfg.Distro) },
		Explicit:   func() ([]string, error) { return probe.Explicit(cfg.Distro) },
		Dependents: func(name string) ([]string, error) { return probe.Dependents(cfg.Distro, name) },
		Probe:      func(items []plan.Item) (*plan.Facts, error) { return probe.Items(cfg, items) },
		Runtimes:   probe.Runtimes,
		Paths:      func(script string) ([]string, error) { return probe.ScriptPaths(cfg, script) },
		Packages:   func(script string) ([]string, error) { return probe.ScriptPackages(cfg, script) },
		Shell:      probe.Shell,
	}, nil
}

// prepared is what cdots apply needs once the machine has been probed.
type prepared struct {
	cfg   *config.Config
	home  string
	links []dotfiles.Link
	facts *plan.Facts // nil when previewing another distro
	plan  plan.Plan
	files map[string]string // generatedFiles for the effective display size
}

// prepare loads the config, probes this machine (unless distro previews
// another one; probe warnings go to warn) and builds the plan.
func prepare(dirFlag, distro string, warn io.Writer) (*prepared, error) {
	cfg, detected, err := loadConfig(dirFlag, distro)
	if err != nil {
		return nil, err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	links, err := homeLinks(cfg)
	if err != nil {
		return nil, err
	}
	size, _ := display.Effective(cfg.Display, display.Monitors("/sys"))
	files := generatedFiles(size)
	var facts *plan.Facts // nil previews another distro: nothing is probed
	if cfg.Distro == detected {
		if facts, err = probe.Run(cfg, warn); err != nil {
			return nil, err
		}
		facts.Links = dotfiles.Inspect(home, links)
		facts.Stale = dotfiles.Stale(cfg.Dir, home, links)
		data, err := os.ReadFile(filepath.Join(home, display.Target))
		facts.DisplayOK = err == nil && string(data) == files["~/"+display.Target]
	}
	p, err := plan.Build(cfg, links, facts)
	if err != nil {
		return nil, err
	}
	p.Profile = profileName(cfg) // same as cdots info
	return &prepared{cfg: cfg, home: home, links: links, facts: facts, plan: p, files: files}, nil
}

// generatedFiles is the content of the files apply may write, by plan item
// name: Alacritty's local.toml for size (the plan has it only where
// alacritty.toml is linked).
func generatedFiles(size display.Size) map[string]string {
	return map[string]string{"~/" + display.Target: display.Alacritty(size)}
}

// homeLinks lists the dotfiles of base and the host's roles, minus the ones
// the host file skips.
func homeLinks(cfg *config.Config) ([]dotfiles.Link, error) {
	links, err := dotfiles.List(cfg.Dir, append([]string{"base"}, cfg.Roles...))
	if err != nil {
		return nil, err
	}
	return withoutSkipped(cfg, links), nil
}

// withoutSkipped drops the links the host file skips.
func withoutSkipped(cfg *config.Config, links []dotfiles.Link) []dotfiles.Link {
	return slices.DeleteFunc(links, func(l dotfiles.Link) bool { return slices.Contains(cfg.SkipLinks, l.Name()) })
}

// listFlag is a comma-separated flag; repeating it adds to the list.
type listFlag []string

func (l *listFlag) String() string { return strings.Join(*l, ",") }

func (l *listFlag) Set(v string) error {
	*l = append(*l, splitList(v)...)
	return nil
}

// splitList splits a comma-separated flag value, trimming each name and
// dropping empty ones.
func splitList(s string) []string {
	var names []string
	for _, name := range strings.Split(s, ",") {
		if name = strings.TrimSpace(name); name != "" {
			names = append(names, name)
		}
	}
	return names
}

// profileName shows the host profile file relative to the repo dir, or "none".
func profileName(cfg *config.Config) string {
	if cfg.Profile == "" {
		return "none"
	}
	return rel(cfg.Dir, cfg.Profile)
}

// loadConfig finds the repo dir, detects distro and host, and loads the merged
// config for distro (the detected one when empty). It also returns the detected distro.
func loadConfig(flagDir, distro string) (*config.Config, string, error) {
	exe, err := os.Executable()
	if err != nil {
		exe = "" // fall back to the current directory
	}
	cwd, err := os.Getwd()
	if err != nil {
		return nil, "", fmt.Errorf("current directory: %w", err)
	}
	dir, err := config.FindDir(flagDir, exe, cwd)
	if err != nil {
		return nil, "", err
	}
	detected, err := system.DetectDistro()
	if err != nil {
		return nil, "", err
	}
	if distro == "" {
		distro = detected
	}
	host, err := system.Hostname()
	if err != nil {
		return nil, "", err
	}
	cfg, err := config.Load(dir, distro, host)
	return cfg, detected, err
}

func printList(w io.Writer, name string, items []string) {
	fmt.Fprintf(w, "\n%s (%d):\n", name, len(items))
	for _, item := range items {
		fmt.Fprintf(w, "  %s\n", item)
	}
}

// rel shows path relative to the repo dir when possible.
func rel(dir, path string) string {
	if r, err := filepath.Rel(dir, path); err == nil {
		return r
	}
	return path
}
