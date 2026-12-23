// Package apply turns a plan into the commands that install what is missing,
// and runs them.
package apply

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/Codenburg/cdots/internal/config"
	"github.com/Codenburg/cdots/internal/dotfiles"
	"github.com/Codenburg/cdots/internal/plan"
)

// Step is one unit of work. Its commands run in order and the step stops at
// the first failing one. Check, when set, must succeed after the commands.
// Link, when set, links a dotfile in-process instead, and File writes a
// generated file in-process; Do, when set, is any other in-process action
// (cdots rollback's). Retry, when set, holds
// one step per name of a batch install: they run only when the batch's last
// command (the install itself) fails. Items are the plan items the step
// installs, links or writes; an unlink and a plain -Syu have none.
type Step struct {
	Name     string
	Items    []plan.Item
	Commands [][]string
	Check    []string
	Link     *dotfiles.Op
	Retry    []Step
	File     *File
	Do       func(w io.Writer) error
}

// File is a generated file to write at $HOME/Rel.
type File struct {
	Home    string
	Rel     string // slash-separated, relative to Home
	Content string
}

// Run writes the file (see dotfiles.WriteFile).
func (f File) Run(w io.Writer) error {
	fmt.Fprintf(w, "==> write ~/%s\n", f.Rel)
	return dotfiles.WriteFile(filepath.Join(f.Home, filepath.FromSlash(f.Rel)), f.Content, 0o644)
}

// keep keeps what is at the target in the backup dir too, and reports whether
// there was anything. A hard link: the target is never missing.
func (f File) keep(backupDir string) (bool, error) {
	target := filepath.Join(f.Home, filepath.FromSlash(f.Rel))
	if _, err := os.Lstat(target); errors.Is(err, fs.ErrNotExist) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	backup := filepath.Join(backupDir, filepath.FromSlash(f.Rel))
	if err := os.MkdirAll(filepath.Dir(backup), 0o755); err != nil {
		return false, fmt.Errorf("create backup dir: %w", err)
	}
	if err := os.Link(target, backup); err != nil {
		return false, fmt.Errorf("back up %s (left untouched): %w", target, err)
	}
	return true, nil
}

// Dotfiles is what link steps need: the repo's home dir, the repo files, $HOME, this run's
// backup dir for replaced targets, and what Inspect saw at each target. File
// steps take their content from Files.
type Dotfiles struct {
	RepoHome string // <repo>/home: unlink removes only symlinks into it
	Links    []dotfiles.Link
	Home     string
	Backup   string
	States   map[string]dotfiles.State // by Link.Rel
	Files    map[string]string         // generated file content by item Name (~/...)
}

// installCommand returns the command that installs names of a batched kind.
// Only the system package managers run through sudo; paru runs as the user.
// The batch install refreshes the package metadata first: pacman syncs and
// upgrades the whole system (-Syu, never a partial -Sy) and dnf uses
// --refresh. A retry runs right after its failed batch, so it does not
// refresh again: pacman uses -Su (upgrade against the database the batch
// just synced, so a single-name install is never a partial upgrade).
func installCommand(kind string, names []string, retry bool) []string {
	var argv []string
	switch kind {
	case "pacman":
		argv = []string{"sudo", "pacman", "-Syu", "--needed", "--noconfirm"}
		if retry {
			argv[2] = "-Su"
		}
	case "dnf":
		argv = []string{"sudo", "dnf", "install", "-y"}
		if !retry {
			argv = append(argv, "--refresh")
		}
	case "apt":
		argv = []string{"sudo", "env", "DEBIAN_FRONTEND=noninteractive", "apt-get", "install", "-y"}
	case "aur":
		argv = []string{"paru", "-S", "--needed", "--noconfirm"}
	default: // flatpak
		argv = []string{"flatpak", "install", "--user", "-y", "--noninteractive", "flathub"}
	}
	return append(argv, names...)
}

// batchStep installs all names of a kind in one command (apt refreshes its
// index first). With more than one name, a failed install is retried one
// name at a time so one bad name does not block the rest. A pacman batch
// with no names is the plain -Syu that precedes AUR installs.
func batchStep(kind string, names []string) Step {
	s := Step{Name: kind + " " + strings.Join(names, " "), Commands: [][]string{installCommand(kind, names, false)}}
	for _, n := range names {
		s.Items = append(s.Items, plan.Item{Kind: kind, Name: n, Status: plan.StatusInstall})
	}
	if kind == "pacman" && len(names) == 0 {
		s.Name = "pacman -Syu"
	}
	if kind == "apt" {
		s.Commands = append([][]string{{"sudo", "apt-get", "update"}}, s.Commands...)
	}
	if len(names) > 1 {
		for i, n := range names {
			s.Retry = append(s.Retry, Step{Name: kind + " " + n, Items: s.Items[i : i+1], Commands: [][]string{installCommand(kind, []string{n}, true)}})
		}
	}
	return s
}

// Steps returns the steps for the plan's install items. Native, AUR and
// Flatpak names are batched into one step per kind, placed where the kind's
// first missing item is; each script, each link, replace or unlink and each
// file to write is its own step. Missing AUR items also need the pacman step (its -Syu runs before
// paru), even when no native package is missing. Items that are ok produce
// nothing.
func Steps(p plan.Plan, scripts []config.Script, dots Dotfiles) ([]Step, error) {
	paths := map[string]string{}
	for _, s := range scripts {
		paths[s.Name] = s.Path
	}

	sources := map[string]dotfiles.Link{}
	for _, l := range dots.Links {
		sources[l.Name()] = l
	}

	var steps []Step
	batch := map[string]int{}      // kind -> index of its step
	names := map[string][]string{} // kind -> missing names
	for _, it := range p.Items {
		if it.Status == plan.StatusOK {
			continue
		}
		switch it.Kind {
		case "pacman", "dnf", "apt", "aur", "flatpak":
			if _, seen := batch["pacman"]; it.Kind == "aur" && !seen {
				batch["pacman"] = len(steps)
				steps = append(steps, Step{})
			}
			if _, seen := batch[it.Kind]; !seen {
				batch[it.Kind] = len(steps)
				steps = append(steps, Step{})
			}
			names[it.Kind] = append(names[it.Kind], it.Name)
		case "remote":
			steps = append(steps, Step{Name: "remote " + it.Name, Items: []plan.Item{it}, Commands: [][]string{
				{"flatpak", "remote-add", "--user", "--if-not-exists", "flathub", "https://dl.flathub.org/repo/flathub.flatpakrepo"},
			}})
		case "script":
			path, ok := paths[it.Name]
			if !ok {
				return nil, fmt.Errorf("script %q: no resolved path", it.Name)
			}
			// install runs outside any conditional so errexit and pipefail apply.
			steps = append(steps, Step{
				Name:     "script " + it.Name,
				Items:    []plan.Item{it},
				Commands: [][]string{{"bash", "-euo", "pipefail", "-c", `source "$0"; install`, path}},
				Check:    []string{"bash", "-euo", "pipefail", "-c", `source "$0"; installed`, path},
			})
		case "link":
			if it.Status == plan.StatusUnlink {
				op := &dotfiles.Op{Home: dots.Home, Rel: strings.TrimPrefix(it.Name, "~/"), Source: dots.RepoHome, Unlink: true}
				steps = append(steps, Step{Name: it.Status + " " + it.Name, Link: op})
				continue
			}
			l, ok := sources[it.Name]
			if !ok {
				return nil, fmt.Errorf("link %q: no file under home/", it.Name)
			}
			op := &dotfiles.Op{Home: dots.Home, Rel: l.Rel, Source: l.Source, Err: dots.States[l.Rel].Err}
			if it.Status == plan.StatusReplace {
				op.Backup = dots.Backup
			}
			steps = append(steps, Step{Name: it.Status + " " + it.Name, Items: []plan.Item{it}, Link: op})
		case "file":
			content, ok := dots.Files[it.Name]
			if !ok {
				return nil, fmt.Errorf("file %q: no content to write", it.Name)
			}
			f := &File{Home: dots.Home, Rel: strings.TrimPrefix(it.Name, "~/"), Content: content}
			steps = append(steps, Step{Name: it.Status + " " + it.Name, Items: []plan.Item{it}, File: f})
		default:
			return nil, fmt.Errorf("unknown item kind %q for %q", it.Kind, it.Name)
		}
	}
	for kind, i := range batch {
		steps[i] = batchStep(kind, names[kind])
	}
	return steps, nil
}

// Run executes the steps in order, streaming each command's stdin, stdout and
// stderr. A failed step is reported on stderr and the run goes on; a failed
// batch install with Retry steps is retried name by name instead. It returns
// the names of the failed steps (for a retried batch, of the failed names).
// Before the first step that uses sudo, it runs `sudo -v` once; if that fails,
// every sudo step is skipped (and not retried) while the others still run.
// On Ctrl-C (or SIGTERM, SIGHUP) the running step ends and the rest do not run;
// those count as failed. rec records what each executed step installed.
func Run(steps []Step, rec *Recorder, stdin io.Reader, stdout, stderr io.Writer) []string {
	return RunEach(steps, rec.step, stdin, stdout, stderr)
}

// RunEach is Run with each around every executed step (batch and each retry
// alike; a step skipped for sudo never reaches it) instead of the recorder.
// each calls run with the step, or a changed one, and returns what it does;
// retry asks for the original step's Retry steps.
func RunEach(steps []Step, each func(s Step, run func(Step) (retry bool, err error)) (retry bool, err error), stdin io.Reader, stdout, stderr io.Writer) []string {
	// A signal does not kill cdots here: the running command gets Ctrl-C from
	// the terminal too, and what it did is recorded before stopping.
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer signal.Stop(signals)
	stopped := false
	interrupted := func() bool {
		if !stopped {
			select {
			case <-signals:
				stopped = true
			case <-time.After(50 * time.Millisecond): // the command may end before the signal arrives here
			}
		}
		return stopped
	}
	r := &runner{
		auth: func() error {
			_, err := runStep(Step{Commands: [][]string{{"sudo", "-v"}}}, stdin, stdout, stderr)
			return err
		},
		step: func(s Step) (bool, error) {
			return each(s, func(s Step) (bool, error) { return runStep(s, stdin, stdout, stderr) })
		},
		interrupted: interrupted,
		stderr:      stderr,
	}
	return r.run(steps)
}

// runner holds the run's decisions; auth and step do the actual work.
type runner struct {
	auth        func() error             // validates sudo credentials
	step        func(Step) (bool, error) // like runStep
	interrupted func() bool              // a signal arrived; nil never
	stderr      io.Writer
	sudoChecked bool
	sudoFailed  bool
}

func (r *runner) run(steps []Step) []string {
	var failed []string
	stop := func() bool { return r.interrupted != nil && r.interrupted() }
	for i, s := range steps {
		if i > 0 && stop() {
			var names, quoted []string
			for _, rest := range steps[i:] {
				names, quoted = append(names, rest.Name), append(quoted, strconv.Quote(rest.Name))
			}
			fmt.Fprintf(r.stderr, "cdots: interrupted; not run: %s\n", strings.Join(quoted, ", "))
			return append(failed, names...)
		}
		if needsSudo(s) {
			if !r.sudoChecked {
				r.sudoChecked = true
				if err := r.auth(); err != nil {
					r.sudoFailed = true
					var skipped []string
					for _, rest := range steps[i:] {
						if needsSudo(rest) {
							skipped = append(skipped, strconv.Quote(rest.Name))
						}
					}
					fmt.Fprintf(r.stderr, "cdots: sudo authentication failed (%v); skipped: %s\n", err, strings.Join(skipped, ", "))
				}
			}
			if r.sudoFailed {
				failed = append(failed, s.Name)
				continue
			}
		}
		retry, err := r.step(s)
		if err == nil {
			continue
		}
		if retry && !stop() {
			fmt.Fprintf(r.stderr, "cdots: step %q failed: %v; retrying each name on its own\n", s.Name, err)
			failed = append(failed, r.run(s.Retry)...)
			continue
		}
		fmt.Fprintf(r.stderr, "cdots: step %q failed: %v\n", s.Name, err)
		failed = append(failed, s.Name)
	}
	return failed
}

// needsSudo reports whether any of the step's commands runs through sudo.
func needsSudo(s Step) bool {
	for _, argv := range s.Commands {
		if len(argv) > 0 && argv[0] == "sudo" {
			return true
		}
	}
	return false
}

// runStep runs one step. retry reports that the step's last command failed
// and the step has Retry steps to run instead.
func runStep(s Step, stdin io.Reader, stdout, stderr io.Writer) (retry bool, err error) {
	if s.Link != nil {
		return false, s.Link.Run(stdout)
	}
	if s.File != nil {
		return false, s.File.Run(stdout)
	}
	if s.Do != nil {
		return false, s.Do(stdout)
	}
	for i, argv := range s.Commands {
		fmt.Fprintf(stdout, "==> %s\n", shellJoin(argv))
		cmd := exec.Command(argv[0], argv[1:]...)
		cmd.Stdin, cmd.Stdout, cmd.Stderr = stdin, stdout, stderr
		if err := cmd.Run(); err != nil {
			return i == len(s.Commands)-1 && len(s.Retry) > 0, fmt.Errorf("%s: %w", argv[0], err)
		}
	}
	if s.Check != nil {
		check := exec.Command(s.Check[0], s.Check[1:]...)
		check.Stderr = stderr
		if err := check.Run(); err != nil {
			return false, fmt.Errorf("install finished but the installed check still fails: %w", err)
		}
	}
	return false, nil
}

// shellJoin renders argv as a shell command line, quoting where needed.
func shellJoin(argv []string) string {
	parts := make([]string, len(argv))
	for i, a := range argv {
		if a != "" && strings.Trim(a, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-_./=:+,@%") == "" {
			parts[i] = a
		} else {
			parts[i] = "'" + strings.ReplaceAll(a, "'", `'\''`) + "'"
		}
	}
	return strings.Join(parts, " ")
}
