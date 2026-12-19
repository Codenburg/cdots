package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"strings"

	"github.com/charmbracelet/x/term"

	"github.com/Codenburg/cdots/internal/config"
	"github.com/Codenburg/cdots/internal/display"
	"github.com/Codenburg/cdots/internal/dotfiles"
	"github.com/Codenburg/cdots/internal/plan"
	"github.com/Codenburg/cdots/internal/system"
	"github.com/Codenburg/cdots/internal/tui"
)

// isTerminal reports whether f is a terminal.
func isTerminal(f *os.File) bool { return term.IsTerminal(f.Fd()) }

// distroBases is what each distro is based on, for the TUI.
var distroBases = map[string]string{"cachyos": "Arch", "mint": "Ubuntu"}

// distroManagers are the package managers cdots uses on each distro.
var distroManagers = map[string][]string{
	"cachyos": {"pacman", "paru", "flatpak"},
	"fedora":  {"dnf", "flatpak"},
	"mint":    {"apt", "flatpak"},
}

// runTUI opens the interactive TUI on the repo cdots would use for apply.
func runTUI() error {
	if os.Geteuid() == 0 {
		return errors.New("do not run cdots as root; run it as your normal user (apply calls sudo itself for the system package manager)")
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	// Fail before the TUI starts when there is no repo or the distro is unsupported.
	cfg, _, err := loadConfig("", "")
	if err != nil {
		return err
	}
	dir, distro, host := cfg.Dir, cfg.Distro, cfg.Host
	roles, err := config.Roles(dir)
	if err != nil {
		return err
	}
	return tui.Run(tui.Env{
		Version: version(dir),
		Roles:   roles,
		Detect:  func() tui.System { return detect(dir) },
		Preview: func(roles []string) (tui.Preview, error) {
			cfg, err := config.LoadRoles(dir, distro, host, roles)
			if err != nil {
				return tui.Preview{}, err
			}
			links, err := homeLinks(cfg)
			if err != nil {
				return tui.Preview{}, err
			}
			p := tui.Preview{Packages: cfg.Packages, AUR: cfg.AUR, Flatpaks: cfg.Flatpaks}
			for _, s := range cfg.Scripts {
				p.Scripts = append(p.Scripts, s.Name)
			}
			for _, l := range links {
				p.Dotfiles = append(p.Dotfiles, l.Name())
			}
			return p, nil
		},
		Save: func(roles []string) error {
			return config.WriteRoles(config.HostFile(dir, host), host, roles)
		},
		SaveSkips: func(names []string) error {
			return config.WriteSkip(config.HostFile(dir, host), host, names)
		},
		Plan: func() (plan.Plan, string, error) {
			var warn bytes.Buffer
			st, err := prepare(dir, "", &warn)
			if err != nil {
				return plan.Plan{}, warn.String(), err
			}
			return st.plan, warn.String(), nil
		},
		Display: func() tui.DisplayInfo {
			info := tui.DisplayInfo{}
			if cfg, _, err := loadConfig(dir, ""); err == nil {
				info.Current = cfg.Display
			}
			info.Suggested, info.Reason = display.Suggest(monitors())
			return info
		},
		SaveDisplay: func(name string) error {
			return config.WriteDisplay(config.HostFile(dir, host), host, name)
		},
		ApplyArgv: []string{exe, "apply", "--dir", dir},
	})
}

// detect reads what the main screen shows. The quick check loads the config
// and inspects the dotfiles only; packages are probed on Apply setup.
func detect(dir string) tui.System {
	s := tui.System{}
	s.Distro, _ = system.DetectDistro()
	s.Host, _ = system.Hostname()
	s.Base = distroBases[s.Distro]
	for _, m := range distroManagers[s.Distro] {
		if _, err := exec.LookPath(m); err == nil {
			s.Managers = append(s.Managers, m)
		}
	}
	if k, err := os.ReadFile("/proc/sys/kernel/osrelease"); err == nil {
		s.Kernel = strings.TrimSpace(string(k))
	}

	cfg, _, err := loadConfig(dir, "")
	if err != nil {
		s.Check = "config error: " + err.Error()
		return s
	}
	s.Roles = cfg.Roles
	s.Display = cfg.Display
	if cfg.Profile != "" {
		s.HostFile = rel(dir, cfg.Profile)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		s.Check = err.Error()
		return s
	}
	links, err := homeLinks(cfg)
	if err != nil {
		s.Check = "config ok, dotfiles: " + err.Error()
		return s
	}
	states := dotfiles.Inspect(home, links)
	stale := dotfiles.Stale(dir, home, links)
	p, err := plan.Build(cfg, links, &plan.Facts{Links: states, Stale: stale})
	if err != nil {
		s.Check = err.Error()
		return s
	}
	linked := 0
	for _, it := range p.Items {
		if it.Kind == "link" && it.Status == plan.StatusOK {
			linked++
		}
	}
	s.Check = fmt.Sprintf("config ok · dotfiles %d/%d linked", linked, len(links))
	if len(stale) > 0 {
		s.Check += fmt.Sprintf(" · %d stale", len(stale))
	}
	s.CheckOK = linked == len(links) && len(stale) == 0
	return s
}

// monitors reads the EDID of each connected screen under /sys/class/drm;
// screens whose EDID cannot be read are left out.
func monitors() []display.Monitor {
	statuses, _ := filepath.Glob("/sys/class/drm/*/status")
	var list []display.Monitor
	for _, status := range statuses {
		if b, err := os.ReadFile(status); err != nil || strings.TrimSpace(string(b)) != "connected" {
			continue
		}
		dir := filepath.Dir(status)
		edid, err := os.ReadFile(filepath.Join(dir, "edid"))
		if err != nil {
			continue
		}
		m, ok := display.ParseEDID(edid)
		if !ok {
			continue
		}
		m.Name = filepath.Base(dir) // card1-eDP-1 -> eDP-1
		if card, connector, found := strings.Cut(m.Name, "-"); found && strings.HasPrefix(card, "card") {
			m.Name = connector
		}
		list = append(list, m)
	}
	return list
}

// version returns "dev (branch @ commit)" from the repo's git checkout, or
// the commit stamped into the binary when git cannot tell.
func version(dir string) string {
	git := func(args ...string) string {
		out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).Output()
		if err != nil {
			return ""
		}
		return strings.TrimSpace(string(out))
	}
	branch, commit := git("rev-parse", "--abbrev-ref", "HEAD"), git("rev-parse", "--short", "HEAD")
	if commit == "" {
		if info, ok := debug.ReadBuildInfo(); ok {
			for _, s := range info.Settings {
				if s.Key == "vcs.revision" && len(s.Value) >= 7 {
					commit = s.Value[:7]
				}
			}
		}
	}
	switch {
	case branch != "" && commit != "":
		return "dev (" + branch + " @ " + commit + ")"
	case commit != "":
		return "dev (" + commit + ")"
	}
	return "dev"
}
