package config_test

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/Codenburg/cdots/internal/config"
	"github.com/Codenburg/cdots/internal/dotfiles"
)

func TestApps(t *testing.T) {
	for _, tt := range []struct {
		name, content string
		want          []config.App
		err           string // after "<dir>/config/apps.toml: "
	}{
		{name: "file order", content: `"org.z" = { name = "Zeta", about = "chat" }
"~/.vimrc" = { name = "Vim", about = "editor settings" }
flatpak = { name = "Flatpak", about = "support", internal = true }
`, want: []config.App{{ID: "org.z", Name: "Zeta", About: "chat"}, {ID: "~/.vimrc", Name: "Vim", About: "editor settings"},
			{ID: "flatpak", Name: "Flatpak", About: "support", Internal: true}}},
		{name: "unknown key", content: `"org.z" = { name = "Zeta", abuot = "chat" }`, err: `unknown key "\"org.z\".abuot"`},
		{name: "unknown top-level key", content: "x = 1", err: `toml: line 1 (last key "x"): type mismatch for config.App: expected table but found int64`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := writeRepo(t, map[string]string{"config/apps.toml": tt.content})
			got, err := config.Apps(dir)
			if tt.err != "" {
				tt.err = dir + "/config/apps.toml: " + tt.err
			}
			if !reflect.DeepEqual(got, tt.want) || errText(err) != tt.err {
				t.Errorf("Apps() = %+v, %s\nwant %+v, %s", got, errText(err), tt.want, tt.err)
			}
		})
	}
	dir := t.TempDir()
	if _, err := config.Apps(dir); errText(err) != "missing required config file "+dir+"/config/apps.toml" {
		t.Errorf("Apps() without the file: %v", err)
	}
}

// S13: every item of the repo's config, on any distro, and every dotfile has a
// name and a few words in config/apps.toml.
func TestApps_Complete(t *testing.T) {
	const repo = "../.."
	apps, err := config.Apps(repo)
	if err != nil {
		t.Fatal(err)
	}
	roles, err := config.Roles(repo)
	if err != nil {
		t.Fatal(err)
	}
	var items []string
	for _, distro := range []string{"cachyos", "fedora", "mint"} {
		in, err := config.ReadInputs(repo, distro, "no-such-host", roles)
		if err != nil {
			t.Fatal(err)
		}
		cfg := in.ProbeConfig()
		items = slices.Concat(items, cfg.Packages, cfg.AUR, cfg.Flatpaks)
		for _, script := range cfg.Scripts {
			items = append(items, script.Name)
		}
	}
	layers, err := os.ReadDir(repo + "/home")
	if err != nil {
		t.Fatal(err)
	}
	abs, err := filepath.Abs(repo)
	if err != nil {
		t.Fatal(err)
	}
	for _, layer := range layers {
		links, err := dotfiles.List(abs, []string{layer.Name()})
		if err != nil {
			t.Fatal(err)
		}
		for _, l := range links {
			items = append(items, l.Name())
		}
	}
	if len(items) < 30 {
		t.Fatalf("only %d items found: %q", len(items), items)
	}
	for _, item := range items {
		i := slices.IndexFunc(apps, func(a config.App) bool { return a.ID == item })
		if i < 0 {
			t.Errorf("config/apps.toml has no line for %q", item)
		} else if apps[i].Name == "" || apps[i].About == "" {
			t.Errorf("config/apps.toml: %q needs a name and an about", item)
		}
	}
}
