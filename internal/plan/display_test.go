package plan_test

import (
	"bytes"
	"reflect"
	"strings"
	"testing"

	"github.com/Codenburg/cdots/internal/config"
	"github.com/Codenburg/cdots/internal/dotfiles"
	"github.com/Codenburg/cdots/internal/plan"
)

func displayCfg(name string) *config.Config {
	return &config.Config{Distro: "cachyos", Host: "box", Packages: []string{"git"}, Display: name}
}

// S6: the Alacritty local.toml is planned only where alacritty.toml (which
// imports it) is linked, with or without display: ok when its content
// matches, write otherwise (and in a preview).
func TestBuild_Display(t *testing.T) {
	file := func(status string) plan.Item {
		return plan.Item{Kind: "file", Name: "~/.config/alacritty/local.toml", Status: status}
	}
	alacritty := []dotfiles.Link{{Rel: ".config/alacritty/alacritty.toml", Source: "/repo/home/desktop/.config/alacritty/alacritty.toml"}}
	other := []dotfiles.Link{{Rel: ".bashrc", Source: "/repo/home/base/.bashrc"}}
	git := plan.Item{Kind: "pacman", Name: "git", Status: plan.StatusOK}
	alacrittyLink := plan.Item{Kind: "link", Name: "~/.config/alacritty/alacritty.toml", Status: plan.StatusLink}
	bashrcLink := plan.Item{Kind: "link", Name: "~/.bashrc", Status: plan.StatusLink}
	probed := func(displayOK bool) *plan.Facts {
		return &plan.Facts{NativeManager: true, Native: set("git"), DisplayOK: displayOK}
	}
	tests := []struct {
		name  string
		cfg   *config.Config
		links []dotfiles.Link
		facts *plan.Facts
		want  []plan.Item
	}{
		{"differs: write", displayCfg("small"), alacritty, probed(false), []plan.Item{git, alacrittyLink, file(plan.StatusWrite)}},
		{"same content: ok", displayCfg("small"), alacritty, probed(true), []plan.Item{git, alacrittyLink, file(plan.StatusOK)}},
		{"preview: write", displayCfg("large"), alacritty, nil, []plan.Item{{Kind: "pacman", Name: "git", Status: plan.StatusInstall}, alacrittyLink, file(plan.StatusWrite)}},
		{"unset display + alacritty link: file item", displayCfg(""), alacritty, probed(false), []plan.Item{git, alacrittyLink, file(plan.StatusWrite)}},
		{"no alacritty link: no item even with display set", displayCfg("small"), other, probed(true), []plan.Item{git, bashrcLink}},
		{"no links, no display: no item", displayCfg(""), nil, probed(true), []plan.Item{git}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p, err := plan.Build(tt.cfg, tt.links, tt.facts)
			if err != nil {
				t.Fatalf("Build() unexpected error: %v", err)
			}
			if !reflect.DeepEqual(p.Items, tt.want) {
				t.Errorf("Items = %v, want %v", p.Items, tt.want)
			}
		})
	}
}

// S2: the summary counts files to write, after unlink and before skipped.
func TestRender_Write(t *testing.T) {
	p := plan.Plan{Distro: "cachyos", Host: "box", Profile: "box", Roles: []string{}, Skipped: []string{"vim"}, Items: []plan.Item{
		{Kind: "link", Name: "~/.old", Status: plan.StatusUnlink},
		{Kind: "file", Name: "~/.config/alacritty/local.toml", Status: plan.StatusWrite},
	}}
	var buf bytes.Buffer
	if err := plan.Render(&buf, p); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "\nfile  write   ~/.config/alacritty/local.toml\n") {
		t.Errorf("Render() item line missing:\n%s", buf.String())
	}
	if want := "\n0 ok, 0 to install, 0 to link, 0 to replace, 1 to unlink, 1 to write, 1 skipped (vim)\n"; !strings.HasSuffix(buf.String(), want) {
		t.Errorf("Render() summary:\n%s\nwant suffix %q", buf.String(), want)
	}
}
