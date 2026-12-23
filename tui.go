package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strings"

	"github.com/charmbracelet/x/term"

	"github.com/Codenburg/cdots/internal/apply"
	"github.com/Codenburg/cdots/internal/config"
	"github.com/Codenburg/cdots/internal/display"
	"github.com/Codenburg/cdots/internal/dotfiles"
	"github.com/Codenburg/cdots/internal/plan"
	"github.com/Codenburg/cdots/internal/probe"
	"github.com/Codenburg/cdots/internal/rollback"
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
		ProbeInstalled: func() (*plan.Facts, string, error) {
			var warn bytes.Buffer
			installed, err := probeInstalled(dir, distro, host, roles, &warn)
			return installed, warn.String(), err
		},
		LoadProfiles: func() (tui.Planner, error) {
			s, err := loadProfiles(dir, distro, host, roles)
			if err != nil {
				return nil, err
			}
			return s.plan, nil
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
			info.Suggested, info.Reason = display.Suggest(display.Monitors("/sys"))
			return info
		},
		SaveDisplay: func(name string) error {
			return config.WriteDisplay(config.HostFile(dir, host), host, name)
		},
		WriteDisplay: func() (bool, error) { return writeDisplay(dir) },
		ApplyArgv:    []string{exe, "apply", "--dir", dir},
		Rollbacks: func() ([]rollback.Plan, []config.App, error) {
			apps, err := config.Apps(dir)
			if err != nil {
				return nil, nil, err
			}
			r, err := loadRollbacks(dir)
			if err != nil {
				return nil, nil, err
			}
			plans, err := r.plans()
			return plans, apps, err
		},
		RollbackArgv: func(role string) []string { return rollbackArgv(exe, dir, role) },
	})
}

// probeInstalled probes what is installed for the items of every role
// (warnings go to warn). Profiles keeps it until an installation.
func probeInstalled(dir, distro, host string, roles []string, warn io.Writer) (*plan.Facts, error) {
	in, err := config.ReadInputs(dir, distro, host, roles)
	if err != nil {
		return nil, err
	}
	return probe.Run(in.ProbeConfig(), warn)
}

// profileSnapshot is what Profiles reads when it opens, so each toggle
// plans the picked roles without I/O.
type profileSnapshot struct {
	config   func(roles []string) (*config.Config, error) // config.Inputs.Config
	layers   dotfiles.Layers                              // base and every role
	layerErr map[string]error                             // traversal errors by layer
	states   map[string]dotfiles.State                    // targets by Link.Source, from each layer's own Inspect
	stale    []string                                     // dotfiles.Stale with no links: the stale ones when nothing is linked
	monitors []display.Monitor
	local    *string // the display file's content, nil when unreadable
}

// loadProfiles reads the config, every layer's dotfiles and their targets,
// the stale candidates, the monitors and the display file.
func loadProfiles(dir, distro, host string, roles []string) (*profileSnapshot, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	in, err := config.ReadInputs(dir, distro, host, roles)
	if err != nil {
		return nil, err
	}
	layers, errs := dotfiles.ReadLayers(dir, append([]string{"base"}, roles...))
	s := &profileSnapshot{config: in.Config, layers: layers, layerErr: errs, states: map[string]dotfiles.State{},
		stale: dotfiles.Stale(dir, home, nil), monitors: display.Monitors("/sys")}
	for _, links := range layers {
		states := dotfiles.Inspect(home, links)
		for _, l := range links {
			if st, ok := states[l.Rel]; ok {
				s.states[l.Source] = st
			}
		}
	}
	if data, err := os.ReadFile(filepath.Join(home, display.Target)); err == nil {
		local := string(data)
		s.local = &local
	}
	return s, nil
}

// plan builds the plan for roles as prepare would, with installed (not
// changed) for what the probe saw. The stale links are the stale candidates
// minus the picked links: dotfiles.Stale(links) is dotfiles.Stale(nil)
// without the targets of links.
func (s *profileSnapshot) plan(roles []string, installed *plan.Facts) (plan.Plan, error) {
	cfg, err := s.config(roles)
	if err != nil {
		return plan.Plan{}, err
	}
	picked := append([]string{"base"}, cfg.Roles...)
	for _, layer := range picked {
		if err := s.layerErr[layer]; err != nil {
			return plan.Plan{}, err
		}
	}
	links, err := s.layers.Links(picked)
	if err != nil {
		return plan.Plan{}, err
	}
	links = withoutSkipped(cfg, links)
	facts := *installed
	facts.Links = map[string]dotfiles.State{}
	current := map[string]bool{}
	for _, l := range links {
		if st, ok := s.states[l.Source]; ok {
			facts.Links[l.Rel] = st
		}
		current[l.Rel] = true
	}
	facts.Stale = slices.DeleteFunc(slices.Clone(s.stale), func(rel string) bool { return current[rel] })
	size, _ := display.Effective(cfg.Display, s.monitors)
	facts.DisplayOK = s.local != nil && *s.local == generatedFiles(size)["~/"+display.Target]
	p, err := plan.Build(cfg, links, &facts)
	if err != nil {
		return plan.Plan{}, err
	}
	p.Profile = profileName(cfg) // same as cdots info
	return p, nil
}

// writeDisplay writes Alacritty's local.toml for the host file's display
// size, as apply would (recorded too), when alacritty.toml is linked from this checkout;
// active is false (nothing written) when it is not.
func writeDisplay(dir string) (active bool, err error) {
	cfg, _, err := loadConfig(dir, "")
	if err != nil {
		return false, err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return false, err
	}
	links, err := homeLinks(cfg)
	if err != nil {
		return false, err
	}
	i := slices.IndexFunc(links, func(l dotfiles.Link) bool { return l.Rel == display.Importer })
	if i < 0 {
		return false, nil
	}
	// Linked as plan.Build's ok: a symlink to the repo file, or the file itself.
	st := dotfiles.Inspect(home, links[i:i+1])[display.Importer]
	if st.Err != nil {
		return false, st.Err
	}
	if st.Dest != links[i].Source && !st.Same {
		return false, nil
	}
	size, _ := display.Effective(cfg.Display, display.Monitors("/sys"))
	rec, err := newRecorder(cfg, home)
	if err != nil {
		return false, err
	}
	f := apply.File{Home: home, Rel: display.Target, Content: generatedFiles(size)["~/"+display.Target]}
	return true, rec.WriteFile(f, io.Discard)
}

// detect reads what the main screen shows. The quick check loads the config
// and inspects the dotfiles only; packages are probed on Review installation
// and Profiles.
func detect(dir string) tui.System {
	s := tui.System{Checkout: dir}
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
	s.Display = displayText(cfg.Display, display.Monitors("/sys"))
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
	for _, st := range states {
		if st.Checkout != "" && !slices.Contains(s.LinkedFrom, st.Checkout) {
			s.LinkedFrom = append(s.LinkedFrom, st.Checkout)
		}
	}
	slices.Sort(s.LinkedFrom)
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

// displayText is the System box's display row: the host value, or when unset
// the size apply uses instead, e.g. "not set · small (suggested)".
func displayText(set string, monitors []display.Monitor) string {
	if set != "" {
		return set
	}
	size, why := display.Effective(set, monitors)
	return "not set · " + size.Name + " (" + why + ")"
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
