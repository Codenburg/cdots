package probe

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/Codenburg/cdots/internal/config"
	"github.com/Codenburg/cdots/internal/plan"
)

// output runs a read-only query in the C locale and returns its stdout.
func output(argv []string) (string, error) {
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	out, err := cmd.Output()
	if err != nil {
		return "", cmdError(strings.Join(argv, " "), err)
	}
	return string(out), nil
}

// Installed returns the names of every installed package.
func Installed(distro string) ([]string, error) {
	argv, parse := []string{"pacman", "-Qq"}, parseNames
	switch distro {
	case "fedora":
		argv = []string{"rpm", "-qa", "--qf", `%{NAME}\n`}
	case "mint":
		argv, parse = []string{"dpkg-query", "-W", "-f", `${Package}\t${db:Status-Status}\n`}, parseStatus
	}
	out, err := output(argv)
	return parse(out), err
}

// Explicit returns the packages marked as explicitly installed, not as a
// dependency.
func Explicit(distro string) ([]string, error) {
	argv := []string{"pacman", "-Qqe"}
	switch distro {
	case "fedora":
		argv = []string{"dnf", "-q", "repoquery", "--userinstalled", "--qf", `%{name}\n`}
	case "mint":
		argv = []string{"apt-mark", "showmanual"}
	}
	out, err := output(argv)
	return parseNames(out), err
}

// Dependents returns the installed packages that need name, directly or not,
// without name itself.
func Dependents(distro, name string) ([]string, error) {
	parse := parseNames
	if distro == "mint" {
		parse = parseRemv
	}
	out, err := output(dependentsArgv(distro, name))
	return others(parse(out), name), err
}

// dependentsArgv only prints or simulates: none of them removes anything or
// needs root. pacman gets no config file, since its HoldPkg asks a question
// that fails without a terminal.
func dependentsArgv(distro, name string) []string {
	switch distro {
	case "fedora":
		return []string{"dnf", "-q", "repoquery", "--installed", "--whatrequires", name, "--recursive", "--qf", `%{name}\n`}
	case "mint":
		return []string{"apt-get", "-s", "-qq", "remove", name}
	default:
		return []string{"pacman", "--config", os.DevNull, "-Rc", "--print", "--print-format", "%n", name}
	}
}

// App is an installed Flatpak app.
type App struct {
	ID   string
	User bool // in the user installation, not the system one
}

// Apps returns the installed Flatpak apps, none without the flatpak binary.
func Apps() ([]App, error) {
	if !hasBinary("flatpak") {
		return nil, nil
	}
	out, err := output([]string{"flatpak", "list", "--app", "--columns=application,installation"})
	return parseApps(out), err
}

// Runtimes reports whether the user has any Flatpak runtime installed.
func Runtimes() (bool, error) {
	if !hasBinary("flatpak") {
		return false, nil
	}
	out, err := output([]string{"flatpak", "list", "--user", "--runtime", "--columns=application"})
	return len(parseNames(out)) > 0, err
}

// Shell returns the user's login shell.
func Shell() (string, error) {
	out, err := output([]string{"getent", "passwd", strconv.Itoa(os.Getuid())})
	return parseShell(out), err
}

// Items probes only the given flatpak and script items, and the Flathub remote.
func Items(cfg *config.Config, items []plan.Item) (*plan.Facts, error) {
	some := &config.Config{Distro: cfg.Distro}
	for _, it := range items {
		switch it.Kind {
		case "flatpak":
			some.Flatpaks = append(some.Flatpaks, it.Name)
		case "script":
			i := slices.IndexFunc(cfg.Scripts, func(s config.Script) bool { return s.Name == it.Name })
			if i >= 0 {
				some.Scripts = append(some.Scripts, cfg.Scripts[i])
			}
		}
	}
	return Run(some, io.Discard)
}

// ScriptPaths returns the absolute paths the optional paths() function of
// cfg's script name prints: what its install() creates, there or not.
func ScriptPaths(cfg *config.Config, name string) ([]string, error) {
	paths, err := scriptList(cfg, name, "paths")
	return slices.DeleteFunc(paths, func(p string) bool { return !filepath.IsAbs(p) }), err
}

// ScriptPackages returns the names the optional packages() function of cfg's
// script name prints: what its install() asks the package manager for.
func ScriptPackages(cfg *config.Config, name string) ([]string, error) {
	return scriptList(cfg, name, "packages")
}

// scriptList returns the lines the script's function fn prints, none when it
// has no such function.
func scriptList(cfg *config.Config, name, fn string) ([]string, error) {
	i := slices.IndexFunc(cfg.Scripts, func(s config.Script) bool { return s.Name == name })
	if i < 0 {
		return nil, nil // of an interrupted run; the config has dropped it since
	}
	out, err := exec.Command("bash", "-euo", "pipefail", "-c", `source "$0"; if declare -F "$1" >/dev/null; then "$1"; fi`, cfg.Scripts[i].Path, fn).Output()
	if err != nil {
		return nil, cmdError(fmt.Sprintf("script %q: %s()", name, fn), err)
	}
	return lines(string(out)), nil
}

// parseNames reads one name per line, each kept once.
func parseNames(out string) []string {
	names := lines(out)
	slices.Sort(names)
	return slices.Compact(names)
}

// parseStatus reads dpkg-query's "name<tab>status" lines and returns the
// installed names.
func parseStatus(out string) []string {
	var names []string
	for _, line := range lines(out) {
		if name, status, _ := strings.Cut(line, "\t"); status == "installed" {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return slices.Compact(names)
}

// parseRemv reads apt-get -s remove: "Remv NAME [version] ..." per package
// (NAME:ARCH for a foreign one), among notes.
func parseRemv(out string) []string {
	var names []string
	for _, line := range lines(out) {
		if fields := strings.Fields(line); len(fields) > 1 && fields[0] == "Remv" {
			name, _, _ := strings.Cut(fields[1], ":")
			names = append(names, name)
		}
	}
	return names
}

// parseApps reads flatpak's "id<tab>installation" lines.
func parseApps(out string) []App {
	var apps []App
	for _, line := range lines(out) {
		id, installation, _ := strings.Cut(line, "\t")
		apps = append(apps, App{ID: id, User: installation == "user"})
	}
	return apps
}

// parseShell reads the shell, the last field of a passwd line.
func parseShell(out string) string {
	fields := strings.Split(strings.TrimSpace(out), ":")
	if len(fields) != 7 {
		return ""
	}
	return fields[6]
}

func others(names []string, name string) []string {
	return slices.DeleteFunc(names, func(n string) bool { return n == name })
}
