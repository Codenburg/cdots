package main

import (
	"errors"
	"flag"
	"io"
	"reflect"
	"slices"
	"testing"

	"github.com/Codenburg/cdots/internal/apply"
	"github.com/Codenburg/cdots/internal/config"
	"github.com/Codenburg/cdots/internal/display"
	"github.com/Codenburg/cdots/internal/dotfiles"
	"github.com/Codenburg/cdots/internal/plan"
	"github.com/Codenburg/cdots/internal/tui"
)

// S6: the System box shows the host's display, or when unset the size apply
// uses instead and why.
func TestDisplayText(t *testing.T) {
	laptop := []display.Monitor{{Name: "eDP-1", Inches: 11.6, Width: 1366}}
	for _, tt := range []struct {
		set      string
		monitors []display.Monitor
		want     string
	}{
		{"large", laptop, "large"},
		{"", laptop, "not set · small (suggested)"},
		{"", nil, "not set · medium (default)"},
	} {
		if got := displayText(tt.set, tt.monitors); got != tt.want {
			t.Errorf("displayText(%q, %v) = %q, want %q", tt.set, tt.monitors, got, tt.want)
		}
	}
}

// S3: the Profiles snapshot plans the picked roles without I/O: each link
// gets the state seen for its own layer's file (not another layer's at the
// same path), the stale candidates minus the picked links (host-skipped ones
// included) are unlinked, the display file is compared for the host's size,
// and the probe's facts are not changed.
func TestProfileSnapshot(t *testing.T) {
	link := func(layer, rel string) dotfiles.Link {
		return dotfiles.Link{Rel: rel, Source: "/repo/home/" + layer + "/" + rel}
	}
	alacritty := ".config/alacritty/alacritty.toml"
	linked := func(l dotfiles.Link) dotfiles.State { return dotfiles.State{Exists: true, Dest: l.Source} }
	local := display.Alacritty(display.Sizes[0])
	snap := profileSnapshot{
		config: func(roles []string) (*config.Config, error) {
			if slices.Contains(roles, "bad") {
				return nil, errors.New("bad role")
			}
			return &config.Config{Distro: "cachyos", Host: "box", Dir: "/repo", Roles: roles, Packages: []string{"git"},
				SkipLinks: []string{"~/.vimrc"}, Display: "small"}, nil
		},
		layers: dotfiles.Layers{
			"base":    {link("base", ".bashrc"), link("base", ".vimrc")},
			"desktop": {link("desktop", alacritty), link("desktop", ".shared")},
			"develop": {link("develop", ".shared")},
		},
		states: map[string]dotfiles.State{
			link("base", ".bashrc").Source:    linked(link("base", ".bashrc")),
			link("desktop", alacritty).Source: linked(link("desktop", alacritty)),
			link("desktop", ".shared").Source: linked(link("desktop", ".shared")),
		},
		stale: []string{alacritty, ".shared", ".vimrc"},
		local: &local,
	}
	installed := &plan.Facts{NativeManager: true, Native: map[string]bool{"git": true}}
	denied := errors.New("home/server: permission denied")
	snap.layerErr = map[string]error{"server": denied}
	if _, err := snap.plan([]string{"server"}, installed); err != denied {
		t.Errorf("unreadable role: got %v, want %v", err, denied)
	}
	it := func(kind, name, status string) plan.Item { return plan.Item{Kind: kind, Name: name, Status: status} }

	p, err := snap.plan([]string{"desktop"}, installed)
	want := []plan.Item{
		it("pacman", "git", plan.StatusOK),
		it("link", "~/.vimrc", plan.StatusUnlink),
		it("link", "~/.bashrc", plan.StatusOK),
		it("link", "~/"+alacritty, plan.StatusOK),
		it("link", "~/.shared", plan.StatusOK),
		it("file", "~/"+display.Target, plan.StatusOK),
	}
	if err != nil || !reflect.DeepEqual(p.Items, want) {
		t.Errorf("desktop: plan = %v, %v\nwant %v", p.Items, err, want)
	}

	p, err = snap.plan([]string{"develop"}, installed)
	want = []plan.Item{
		it("pacman", "git", plan.StatusOK),
		it("link", "~/"+alacritty, plan.StatusUnlink),
		it("link", "~/.vimrc", plan.StatusUnlink),
		it("link", "~/.bashrc", plan.StatusOK),
		it("link", "~/.shared", plan.StatusLink),
	}
	if err != nil || !reflect.DeepEqual(p.Items, want) {
		t.Errorf("develop: plan = %v, %v\nwant %v", p.Items, err, want)
	}

	snap.local = nil
	if p, _ := snap.plan([]string{"desktop"}, installed); p.Items[len(p.Items)-1] != it("file", "~/"+display.Target, plan.StatusWrite) {
		t.Errorf("no display file: last item = %v, want write", p.Items[len(p.Items)-1])
	}
	if _, err := snap.plan([]string{"bad"}, installed); err == nil || err.Error() != "bad role" {
		t.Errorf("bad role: err = %v", err)
	}
	if installed.Links != nil || installed.Stale != nil || installed.DisplayOK {
		t.Errorf("the probe's facts changed: %+v", installed)
	}
}

// The TUI's result names what failed as the user knows it: apps by their
// name, settings by their app, anything else as the step says.
func TestFailures(t *testing.T) {
	apps := []config.App{
		{ID: "zed", Name: "Zed"},
		{ID: "etcher", Name: "balenaEtcher"},
		{ID: "balena-etcher", Name: "balenaEtcher"},
		{ID: "org.telegram.desktop", Name: "Telegram"},
		{ID: "~/.config/fish/config.fish", Name: "Fish"},
	}
	step := func(name, status, kind string, names ...string) apply.Step {
		s := apply.Step{Name: name}
		for _, n := range names {
			s.Items = append(s.Items, plan.Item{Kind: kind, Name: n, Status: status})
		}
		return s
	}
	for _, tt := range []struct {
		name string
		step apply.Step
		want []tui.Failure
	}{
		{"batch", step("pacman zed nope", "install", "pacman", "zed", "nope"), []tui.Failure{{Verb: "install", Name: "Zed"}, {Verb: "install", Name: "nope"}}},
		{"aur", step("aur balena-etcher", "install", "aur", "balena-etcher"), []tui.Failure{{Verb: "install", Name: "balenaEtcher"}}},
		{"flatpak", step("flatpak org.telegram.desktop", "install", "flatpak", "org.telegram.desktop"), []tui.Failure{{Verb: "install", Name: "Telegram"}}},
		{"script", step("script etcher", "install", "script", "etcher"), []tui.Failure{{Verb: "install", Name: "balenaEtcher"}}},
		{"link", step("link ~/.config/fish/config.fish", "link", "link", "~/.config/fish/config.fish"), []tui.Failure{{Verb: "link", Name: "Fish settings"}}},
		{"replace, unknown", step("replace ~/.x", "replace", "link", "~/.x"), []tui.Failure{{Verb: "link", Name: "~/.x"}}},
		{"file", step("write ~/.local", "write", "file", "~/.local"), []tui.Failure{{Verb: "write", Name: "~/.local"}}},
		{"flathub", step("remote flathub", "install", "remote", "flathub"), []tui.Failure{{Verb: "add", Name: "Flathub"}}},
		{"unlink", step("unlink ~/.x", "", ""), []tui.Failure{{Verb: "unlink", Name: "~/.x"}}},
		{"upgrade", step("pacman -Syu", "", ""), []tui.Failure{{Verb: "upgrade", Name: "the system"}}},

		{"rollback packages", step("remove package zed nope", "", "package", "zed", "nope"), []tui.Failure{{Verb: "remove", Name: "Zed"}, {Verb: "remove", Name: "nope"}}},
		{"rollback flatpak", step("remove flatpak org.telegram.desktop", "", "flatpak", "org.telegram.desktop"), []tui.Failure{{Verb: "remove", Name: "Telegram"}}},
		{"rollback link", step("restore ~/.config/fish/config.fish", "", "link", "~/.config/fish/config.fish"), []tui.Failure{{Verb: "restore", Name: "Fish settings"}}},
		{"rollback file", step("remove ~/.local", "", "file", "~/.local"), []tui.Failure{{Verb: "remove", Name: "~/.local"}}},
		{"rollback shell", step("restore login shell /bin/bash", "", "shell", "fish-shell"), []tui.Failure{{Verb: "restore", Name: "login shell /bin/bash"}}},
		{"rollback runtimes", step("remove unused Flatpak runtimes", "", "runtimes", "runtimes"), []tui.Failure{{Verb: "remove", Name: "unused Flatpak runtimes"}}},
		{"rollback paths", step("remove what fnm created", "", "path", "fnm"), []tui.Failure{{Verb: "remove", Name: "what fnm created"}}},
		{"rollback host file", step("update the host file", "", "role", ""), []tui.Failure{{Verb: "update", Name: "the host file"}}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			// Twice the same is one failure.
			if got := failures([]apply.Step{tt.step, tt.step}, apps); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("failures() = %+v, want %+v", got, tt.want)
			}
		})
	}
}

// The report has the failed steps, or the error when there are none; the
// error's text stays, also when apps.toml cannot be read.
func TestReportOf(t *testing.T) {
	const text = "apply: 1 failed (listed above)"
	err := withFailures(errors.New(text), t.TempDir(), []apply.Step{{Name: "unlink ~/.x"}})
	if err.Error() != text {
		t.Errorf("error = %q, want %q", err, text)
	}
	if got, want := reportOf(err), (tui.Report{Failed: []tui.Failure{{Verb: "unlink", Name: "~/.x"}}}); !reflect.DeepEqual(got, want) {
		t.Errorf("report = %+v, want %+v", got, want)
	}
	if got, want := reportOf(errors.New("bad config")), (tui.Report{Error: "bad config"}); !reflect.DeepEqual(got, want) {
		t.Errorf("report = %+v, want %+v", got, want)
	}
}

// S1: --skip takes a comma list, and repeating it adds to the list: no
// skipped name is ever lost.
func TestListFlag(t *testing.T) {
	var skip listFlag
	fs := flag.NewFlagSet("apply", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.Var(&skip, "skip", "")
	if err := fs.Parse([]string{"--skip", "git", "--skip", " vim, ,~/.bashrc", "--skip="}); err != nil {
		t.Fatal(err)
	}
	if want := []string{"git", "vim", "~/.bashrc"}; !reflect.DeepEqual([]string(skip), want) {
		t.Errorf("skip = %q, want %q", skip, want)
	}
}
