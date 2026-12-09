// Package probe observes what is already installed on this machine. It only
// runs read-only queries: never sudo and never a script's install().
package probe

import (
	"bytes"
	"errors"
	"fmt"
	"io"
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

// Run probes every item of cfg on this machine. A script whose installed()
// fails and writes to stderr gets that stderr printed to warn.
func Run(cfg *config.Config, warn io.Writer) (*plan.Facts, error) {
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
		var stderr bytes.Buffer
		cmd := exec.Command("bash", "-euo", "pipefail", "-c", `source "$0"; installed`, s.Path)
		cmd.Stderr = &stderr
		err := cmd.Run()
		facts.Scripts[s.Name] = err == nil
		if msg := bytes.TrimSpace(stderr.Bytes()); err != nil && len(msg) > 0 {
			fmt.Fprintf(warn, "cdots: warning: script %q: installed check failed (%v), planned as install:\n%s\n", s.Name, err, msg)
		}
	}
	return facts, nil
}

// queryArgv returns the read-only command that checks names with tool.
func queryArgv(tool string, names []string) []string {
	var argv []string
	switch tool {
	case "pacman":
		argv = []string{"pacman", "-T"}
	case "rpm":
		argv = []string{"rpm", "-q", "--queryformat", "%{NAME}\n"}
	default: // dpkg-query
		argv = []string{"dpkg-query", "-W", "--showformat=${Package}\t${db:Status-Status}\n"}
	}
	return append(argv, names...)
}

// parsers turn a query's stdout, stderr and exit code into the set of
// installed names, or an error when the query itself failed.
var parsers = map[string]func(stdout, stderr string, code int, names []string) (map[string]bool, error){
	"pacman":     parsePacman,
	"rpm":        parseRPM,
	"dpkg-query": parseDpkg,
}

// native marks the installed names in one batched query.
func native(tool string, names []string, installed map[string]bool) error {
	if len(names) == 0 {
		return nil
	}
	argv := queryArgv(tool, names)
	var stdout, stderr bytes.Buffer
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	code := 0
	if err := cmd.Run(); err != nil {
		var exitErr *exec.ExitError
		if !errors.As(err, &exitErr) {
			return fmt.Errorf("%s: %w", argv[0], err)
		}
		code = exitErr.ExitCode()
	}
	set, err := parsers[tool](stdout.String(), stderr.String(), code, names)
	if err != nil {
		return err
	}
	for _, n := range names {
		installed[n] = set[n]
	}
	return nil
}

// parsePacman reads pacman -T: it prints the unsatisfied names one per line
// and exits 127 when any is missing, 0 when all are installed.
func parsePacman(stdout, stderr string, code int, names []string) (map[string]bool, error) {
	if code != 0 && code != 127 {
		return nil, queryError("pacman -T", code, stderr)
	}
	missing := strings.Fields(stdout)
	set := map[string]bool{}
	for _, n := range names {
		if !slices.Contains(missing, n) {
			set[n] = true
		}
	}
	return set, nil
}

// parseRPM reads rpm -q --queryformat '%{NAME}\n': installed names print
// themselves, each missing one prints "package X is not installed", and the
// exit code is the number of missing names. Warning lines are ignored; any
// other stderr line (e.g. an rpmdb error) means the query failed.
func parseRPM(stdout, stderr string, code int, names []string) (map[string]bool, error) {
	isMissing := func(line string) bool {
		return strings.HasPrefix(line, "package ") && strings.HasSuffix(line, " is not installed")
	}
	missing := 0
	for _, line := range lines(stderr) {
		if isWarning(line) {
			continue
		}
		if !isMissing(line) {
			return nil, queryError("rpm -q", code, stderr)
		}
		missing++
	}
	set := map[string]bool{}
	for _, line := range lines(stdout) {
		if isMissing(line) {
			missing++
		} else if slices.Contains(names, line) {
			set[line] = true
		}
	}
	if code != 0 && missing == 0 {
		return nil, queryError("rpm -q", code, stderr)
	}
	return set, nil
}

// parseDpkg reads dpkg-query -W --showformat='${Package}\t${db:Status-Status}\n':
// known packages print a line whose status is exactly "installed" when
// installed (held ones too), unknown ones print "dpkg-query: no packages found
// matching X" on stderr and the exit code is 1. Warnings are ignored: lines
// starting with "warning:", optionally after a "dpkg-query: " or "dpkg: "
// prefix, plus the indented lines right after them (dpkg's parse warnings
// span two lines). Anything else is a failure.
func parseDpkg(stdout, stderr string, code int, names []string) (map[string]bool, error) {
	if code != 0 && code != 1 {
		return nil, queryError("dpkg-query", code, stderr)
	}
	inWarning := false
	for _, line := range lines(stderr) {
		if inWarning && (line[0] == ' ' || line[0] == '\t') {
			continue // continuation of the warning above
		}
		msg := strings.TrimPrefix(strings.TrimPrefix(line, "dpkg-query: "), "dpkg: ")
		inWarning = isWarning(msg)
		if !inWarning && !strings.HasPrefix(line, "dpkg-query: no packages found matching ") {
			return nil, queryError("dpkg-query", code, stderr)
		}
	}
	set := map[string]bool{}
	for _, line := range lines(stdout) {
		name, status, _ := strings.Cut(line, "\t")
		if status == "installed" && slices.Contains(names, name) {
			set[name] = true
		}
	}
	return set, nil
}

// isWarning reports a benign stderr line such as rpm's "warning: Found bdb
// Packages database ...".
func isWarning(line string) bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(line)), "warning:")
}

// lines returns the non-empty lines of s.
func lines(s string) []string {
	var out []string
	for _, line := range strings.Split(s, "\n") {
		if line != "" {
			out = append(out, line)
		}
	}
	return out
}

// queryError describes a failed query with its exit code and stderr.
func queryError(what string, code int, stderr string) error {
	if msg := strings.TrimSpace(stderr); msg != "" {
		return fmt.Errorf("%s: exit status %d: %s", what, code, msg)
	}
	return fmt.Errorf("%s: exit status %d", what, code)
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
