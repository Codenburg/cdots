// Package apply turns a plan into the commands that install what is missing,
// and runs them.
package apply

import (
	"fmt"
	"io"
	"os/exec"
	"strings"

	"github.com/Codenburg/cdots/internal/config"
	"github.com/Codenburg/cdots/internal/dotfiles"
	"github.com/Codenburg/cdots/internal/plan"
)

// Step is one unit of work. Its commands run in order and the step stops at
// the first failing one. Check, when set, must succeed after the commands.
// Link, when set, links a dotfile in-process instead.
type Step struct {
	Name     string
	Commands [][]string
	Check    []string
	Link     *dotfiles.Op
}

// Dotfiles is what link steps need: the repo files, $HOME, and this run's
// backup dir for replaced targets.
type Dotfiles struct {
	Links  []dotfiles.Link
	Home   string
	Backup string
}

// batchCommands returns the commands that install names of a batched kind.
// Only the system package managers run through sudo; paru runs as the user.
func batchCommands(kind string, names []string) [][]string {
	switch kind {
	case "pacman":
		return [][]string{append([]string{"sudo", "pacman", "-S", "--needed", "--noconfirm"}, names...)}
	case "dnf":
		return [][]string{append([]string{"sudo", "dnf", "install", "-y"}, names...)}
	case "apt":
		return [][]string{
			{"sudo", "apt-get", "update"},
			append([]string{"sudo", "env", "DEBIAN_FRONTEND=noninteractive", "apt-get", "install", "-y"}, names...),
		}
	case "aur":
		return [][]string{append([]string{"paru", "-S", "--needed", "--noconfirm"}, names...)}
	default: // flatpak
		return [][]string{append([]string{"flatpak", "install", "--user", "-y", "--noninteractive", "flathub"}, names...)}
	}
}

// Steps returns the steps for the plan's install items. Native, AUR and
// Flatpak names are batched into one step per kind, placed where the kind's
// first missing item is; each script and each link or replace is its own
// step. Items that are ok produce nothing.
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
			if _, seen := batch[it.Kind]; !seen {
				batch[it.Kind] = len(steps)
				steps = append(steps, Step{})
			}
			names[it.Kind] = append(names[it.Kind], it.Name)
		case "remote":
			steps = append(steps, Step{Name: "remote " + it.Name, Commands: [][]string{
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
				Commands: [][]string{{"bash", "-euo", "pipefail", "-c", `source "$0"; install`, path}},
				Check:    []string{"bash", "-euo", "pipefail", "-c", `source "$0"; installed`, path},
			})
		case "link":
			l, ok := sources[it.Name]
			if !ok {
				return nil, fmt.Errorf("link %q: no file under home/", it.Name)
			}
			op := &dotfiles.Op{Home: dots.Home, Rel: l.Rel, Source: l.Source}
			if it.Status == plan.StatusReplace {
				op.Backup = dots.Backup
			}
			steps = append(steps, Step{Name: it.Status + " " + it.Name, Link: op})
		default:
			return nil, fmt.Errorf("unknown item kind %q for %q", it.Kind, it.Name)
		}
	}
	for kind, i := range batch {
		steps[i] = Step{Name: kind + " " + strings.Join(names[kind], " "), Commands: batchCommands(kind, names[kind])}
	}
	return steps, nil
}

// Run executes the steps in order, streaming each command's stdin, stdout and
// stderr. A failed step is reported on stderr and the run goes on. It returns
// the names of the failed steps.
func Run(steps []Step, stdin io.Reader, stdout, stderr io.Writer) []string {
	var failed []string
	for _, s := range steps {
		if err := runStep(s, stdin, stdout, stderr); err != nil {
			fmt.Fprintf(stderr, "cdots: step %q failed: %v\n", s.Name, err)
			failed = append(failed, s.Name)
		}
	}
	return failed
}

func runStep(s Step, stdin io.Reader, stdout, stderr io.Writer) error {
	if s.Link != nil {
		return s.Link.Run(stdout)
	}
	for _, argv := range s.Commands {
		fmt.Fprintf(stdout, "==> %s\n", shellJoin(argv))
		cmd := exec.Command(argv[0], argv[1:]...)
		cmd.Stdin, cmd.Stdout, cmd.Stderr = stdin, stdout, stderr
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("%s: %w", argv[0], err)
		}
	}
	if s.Check != nil {
		if err := exec.Command(s.Check[0], s.Check[1:]...).Run(); err != nil {
			return fmt.Errorf("install finished but the installed check still fails: %w", err)
		}
	}
	return nil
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
