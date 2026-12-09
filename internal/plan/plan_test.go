package plan_test

import (
	"bytes"
	"reflect"
	"strings"
	"testing"

	"github.com/Codenburg/cdots/internal/config"
	"github.com/Codenburg/cdots/internal/plan"
)

func set(names ...string) map[string]bool {
	m := map[string]bool{}
	for _, n := range names {
		m[n] = true
	}
	return m
}

func cachyCfg() *config.Config {
	return &config.Config{
		Distro:   "cachyos",
		Host:     "moby-dick",
		Profile:  "/repo/config/hosts/moby-dick.toml",
		Dir:      "/repo",
		Packages: []string{"git", "flatpak", "zed"},
		Flatpaks: []string{"org.telegram.desktop", "com.rtosta.zapzap"},
		AUR:      []string{"balena-etcher"},
		Scripts:  []config.Script{{Name: "fnm", Path: "/repo/scripts/fnm.sh"}, {Name: "node", Path: "/repo/scripts/node.sh"}},
	}
}

func allFacts() *plan.Facts {
	return &plan.Facts{
		NativeManager: true,
		Native:        set("git", "flatpak", "zed", "balena-etcher"),
		Flatpak:       true,
		Flathub:       true,
		Flatpaks:      set("org.telegram.desktop", "com.rtosta.zapzap"),
		Scripts:       set("fnm", "node"),
	}
}

func TestBuild(t *testing.T) {
	ok, inst := plan.StatusOK, plan.StatusInstall
	tests := []struct {
		name        string
		cfg         func() *config.Config
		facts       func() *plan.Facts
		wantItems   []plan.Item
		wantProfile string
		wantPreview bool
	}{
		{
			name:        "everything present is ok, order kept: native, aur, remote, flatpaks, scripts",
			cfg:         cachyCfg,
			facts:       allFacts,
			wantProfile: "moby-dick",
			wantItems: []plan.Item{
				{Kind: "pacman", Name: "git", Status: ok},
				{Kind: "pacman", Name: "flatpak", Status: ok},
				{Kind: "pacman", Name: "zed", Status: ok},
				{Kind: "aur", Name: "balena-etcher", Status: ok},
				{Kind: "remote", Name: "flathub", Status: ok},
				{Kind: "flatpak", Name: "org.telegram.desktop", Status: ok},
				{Kind: "flatpak", Name: "com.rtosta.zapzap", Status: ok},
				{Kind: "script", Name: "fnm", Status: ok},
				{Kind: "script", Name: "node", Status: ok},
			},
		},
		{
			name: "absent items are install, present ones ok",
			cfg:  cachyCfg,
			facts: func() *plan.Facts {
				f := allFacts()
				f.Native = set("git")
				f.Flathub = false
				f.Flatpaks = set("com.rtosta.zapzap")
				f.Scripts = set("node")
				return f
			},
			wantProfile: "moby-dick",
			wantItems: []plan.Item{
				{Kind: "pacman", Name: "git", Status: ok},
				{Kind: "pacman", Name: "flatpak", Status: inst},
				{Kind: "pacman", Name: "zed", Status: inst},
				{Kind: "aur", Name: "balena-etcher", Status: inst},
				{Kind: "remote", Name: "flathub", Status: inst},
				{Kind: "flatpak", Name: "org.telegram.desktop", Status: inst},
				{Kind: "flatpak", Name: "com.rtosta.zapzap", Status: ok},
				{Kind: "script", Name: "fnm", Status: inst},
				{Kind: "script", Name: "node", Status: ok},
			},
		},
		{
			name: "absent native manager makes native and aur items install",
			cfg:  cachyCfg,
			facts: func() *plan.Facts {
				f := allFacts()
				f.NativeManager = false
				return f
			},
			wantProfile: "moby-dick",
			wantItems: []plan.Item{
				{Kind: "pacman", Name: "git", Status: inst},
				{Kind: "pacman", Name: "flatpak", Status: inst},
				{Kind: "pacman", Name: "zed", Status: inst},
				{Kind: "aur", Name: "balena-etcher", Status: inst},
				{Kind: "remote", Name: "flathub", Status: ok},
				{Kind: "flatpak", Name: "org.telegram.desktop", Status: ok},
				{Kind: "flatpak", Name: "com.rtosta.zapzap", Status: ok},
				{Kind: "script", Name: "fnm", Status: ok},
				{Kind: "script", Name: "node", Status: ok},
			},
		},
		{
			name: "absent flatpak makes remote and apps install",
			cfg:  cachyCfg,
			facts: func() *plan.Facts {
				f := allFacts()
				f.Flatpak = false
				return f
			},
			wantProfile: "moby-dick",
			wantItems: []plan.Item{
				{Kind: "pacman", Name: "git", Status: ok},
				{Kind: "pacman", Name: "flatpak", Status: ok},
				{Kind: "pacman", Name: "zed", Status: ok},
				{Kind: "aur", Name: "balena-etcher", Status: ok},
				{Kind: "remote", Name: "flathub", Status: inst},
				{Kind: "flatpak", Name: "org.telegram.desktop", Status: inst},
				{Kind: "flatpak", Name: "com.rtosta.zapzap", Status: inst},
				{Kind: "script", Name: "fnm", Status: ok},
				{Kind: "script", Name: "node", Status: ok},
			},
		},
		{
			name: "fedora uses dnf, no aur items, no profile",
			cfg: func() *config.Config {
				c := cachyCfg()
				c.Distro = "fedora"
				c.Profile = ""
				c.Packages = []string{"gh", "golang"}
				c.Flatpaks = nil
				return c
			},
			facts: func() *plan.Facts {
				f := allFacts()
				f.Native = set("gh", "balena-etcher")
				return f
			},
			wantProfile: "none",
			wantItems: []plan.Item{
				{Kind: "dnf", Name: "gh", Status: ok},
				{Kind: "dnf", Name: "golang", Status: inst},
				{Kind: "script", Name: "fnm", Status: ok},
				{Kind: "script", Name: "node", Status: ok},
			},
		},
		{
			name: "mint uses apt",
			cfg: func() *config.Config {
				c := cachyCfg()
				c.Distro = "mint"
				c.Packages = []string{"golang-go"}
				c.AUR = nil
				c.Flatpaks = nil
				c.Scripts = nil
				return c
			},
			facts:       allFacts,
			wantProfile: "moby-dick",
			wantItems: []plan.Item{
				{Kind: "apt", Name: "golang-go", Status: inst},
			},
		},
		{
			name:        "preview (no facts) marks every item install",
			cfg:         cachyCfg,
			facts:       func() *plan.Facts { return nil },
			wantProfile: "moby-dick",
			wantPreview: true,
			wantItems: []plan.Item{
				{Kind: "pacman", Name: "git", Status: inst},
				{Kind: "pacman", Name: "flatpak", Status: inst},
				{Kind: "pacman", Name: "zed", Status: inst},
				{Kind: "aur", Name: "balena-etcher", Status: inst},
				{Kind: "remote", Name: "flathub", Status: inst},
				{Kind: "flatpak", Name: "org.telegram.desktop", Status: inst},
				{Kind: "flatpak", Name: "com.rtosta.zapzap", Status: inst},
				{Kind: "script", Name: "fnm", Status: inst},
				{Kind: "script", Name: "node", Status: inst},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := tt.cfg()
			p, err := plan.Build(cfg, tt.facts())
			if err != nil {
				t.Fatalf("Build() unexpected error: %v", err)
			}
			if p.Distro != cfg.Distro || p.Host != cfg.Host || p.Profile != tt.wantProfile || p.Preview != tt.wantPreview {
				t.Errorf("Build() header = %q %q %q preview=%v, want %q %q %q preview=%v",
					p.Distro, p.Host, p.Profile, p.Preview, cfg.Distro, cfg.Host, tt.wantProfile, tt.wantPreview)
			}
			if !reflect.DeepEqual(p.Items, tt.wantItems) {
				t.Errorf("Build() items =\n%v\nwant\n%v", p.Items, tt.wantItems)
			}
		})
	}
}

func TestBuild_UnknownDistro(t *testing.T) {
	cfg := cachyCfg()
	cfg.Distro = "ubuntu"
	_, err := plan.Build(cfg, allFacts())
	want := `unsupported distro "ubuntu" (supported: cachyos, fedora, mint)`
	if err == nil || err.Error() != want {
		t.Fatalf("Build() error = %v, want %q", err, want)
	}
}

func TestRender(t *testing.T) {
	items := []plan.Item{
		{Kind: "pacman", Name: "git", Status: plan.StatusOK},
		{Kind: "aur", Name: "balena-etcher", Status: plan.StatusInstall},
		{Kind: "flatpak", Name: "org.telegram.desktop", Status: plan.StatusInstall},
		{Kind: "script", Name: "fnm", Status: plan.StatusOK},
	}
	tests := []struct {
		name string
		plan plan.Plan
		want string
	}{
		{
			name: "probed plan",
			plan: plan.Plan{Distro: "cachyos", Host: "moby-dick", Profile: "moby-dick", Items: items},
			want: `distro:   cachyos
host:     moby-dick
profile:  moby-dick

pacman   ok       git
aur      install  balena-etcher
flatpak  install  org.telegram.desktop
script   ok       fnm

2 ok, 2 to install
`,
		},
		{
			name: "preview says nothing was probed",
			plan: plan.Plan{Distro: "fedora", Host: "moby-dick", Profile: "none", Preview: true,
				Items: []plan.Item{{Kind: "dnf", Name: "gh", Status: plan.StatusInstall}}},
			want: `distro:   fedora (preview: not this machine's distro, nothing probed, every item shown as install)
host:     moby-dick
profile:  none

dnf  install  gh

0 ok, 1 to install
`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer
			if err := plan.Render(&buf, tt.plan); err != nil {
				t.Fatalf("Render() unexpected error: %v", err)
			}
			if got := buf.String(); got != tt.want {
				t.Errorf("Render() =\n%s\nwant\n%s\ndiff lines: %q", got, tt.want, strings.Split(got, "\n"))
			}
		})
	}
}
