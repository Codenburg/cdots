// Package probe observes what is already installed on this machine. It only
// runs read-only queries: never sudo and never a script's install().
package probe

import (
	"bytes"
	"errors"
	"fmt"
	"os/exec"
	"slices"
	"strings"

	"github.com/Codenburg/cdots/internal/config"
	"github.com/Codenburg/cdots/internal/plan"
)

// queryTools maps each distro to the binary that checks native packages.
var queryTools = map[string]string{
	"cachyos": "pacman",
	"fedora":  "rpm",
	"mint":    "dpkg-query",
}

// Run probes every item of cfg on this machine.
func Run(cfg *config.Config) (*plan.Facts, error) {
	facts := &plan.Facts{Native: map[string]bool{}, Flatpaks: map[string]bool{}, Scripts: map[string]bool{}}

	names := append(slices.Clone(cfg.Packages), cfg.AUR...)
	if tool := queryTools[cfg.Distro]; tool != "" && hasBinary(tool) {
		facts.NativeManager = true
		if err := native(tool, names, facts.Native); err != nil {
			return nil, err
		}
	}

	if hasBinary("flatpak") {
		facts.Flatpak = true
		out, err := exec.Command("flatpak", "remotes", "--user", "--columns=name").Output()
		if err != nil {
			return nil, cmdError("flatpak remotes", err)
		}
		facts.Flathub = slices.Contains(strings.Fields(string(out)), "flathub")
		for _, id := range cfg.Flatpaks {
			// flatpak info exits non-zero when the app is not installed.
			facts.Flatpaks[id] = exec.Command("flatpak", "info", id).Run() == nil
		}
	}

	for _, s := range cfg.Scripts {
		cmd := exec.Command("bash", "-euo", "pipefail", "-c", `source "$0"; installed`, s.Path)
		facts.Scripts[s.Name] = cmd.Run() == nil
	}
	return facts, nil
}

// native marks the installed names in one batched query.
func native(tool string, names []string, installed map[string]bool) error {
	if len(names) == 0 {
		return nil
	}
	switch tool {
	case "pacman":
		// pacman -T prints the unsatisfied names and exits 127 when any is missing.
		out, err := exec.Command("pacman", append([]string{"-T"}, names...)...).Output()
		if err != nil && exitCode(err) != 127 {
			return cmdError("pacman -T", err)
		}
		missing := strings.Fields(string(out))
		for _, n := range names {
			installed[n] = !slices.Contains(missing, n)
		}
	case "rpm":
		// rpm -q exits with the number of missing packages; installed ones print their name.
		out, err := exec.Command("rpm", append([]string{"-q", "--queryformat", "%{NAME}\n"}, names...)...).Output()
		if err != nil && exitCode(err) < 1 {
			return cmdError("rpm -q", err)
		}
		for _, line := range strings.Split(string(out), "\n") {
			if slices.Contains(names, line) {
				installed[line] = true
			}
		}
	case "dpkg-query":
		// dpkg-query exits 1 when some names are unknown; it still lists the known ones.
		out, err := exec.Command("dpkg-query", append([]string{"-W", "-f=${Package}\t${Status}\n"}, names...)...).Output()
		if err != nil && exitCode(err) != 1 {
			return cmdError("dpkg-query", err)
		}
		for _, line := range strings.Split(string(out), "\n") {
			name, status, _ := strings.Cut(line, "\t")
			if status == "install ok installed" && slices.Contains(names, name) {
				installed[name] = true
			}
		}
	}
	return nil
}

// exitCode returns the exit status of a command that ran, or -1.
func exitCode(err error) int {
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return exitErr.ExitCode()
	}
	return -1
}

func hasBinary(name string) bool {
	_, err := exec.LookPath(name)
	return err == nil
}

// cmdError adds the command's stderr, when any, to its error.
func cmdError(what string, err error) error {
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) && len(bytes.TrimSpace(exitErr.Stderr)) > 0 {
		return fmt.Errorf("%s: %w: %s", what, err, bytes.TrimSpace(exitErr.Stderr))
	}
	return fmt.Errorf("%s: %w", what, err)
}
