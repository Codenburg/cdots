package config_test

import (
	"os"
	"reflect"
	"testing"

	"github.com/Codenburg/cdots/internal/config"
)

// S3: Inputs read once give, for every set of the candidate roles, what
// LoadRoles gives (host skips and script resolution included), and Config
// reads nothing more from disk.
func TestInputs(t *testing.T) {
	dir := skipRepo(t, "roles = [\"desktop\"]\nskip = [\"vim\", \"~/.config/alacritty/a.toml\"]\n")
	if err := os.WriteFile(dir+"/config/roles/develop.toml", []byte("scripts = [\"fnm\"]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	sets := [][]string{{}, {"desktop"}, {"develop"}, {"desktop", "develop"}}
	type result struct {
		cfg *config.Config
		err string
	}
	want := map[int]result{}
	for i, roles := range sets {
		cfg, err := config.LoadRoles(dir, "cachyos", "box", roles)
		want[i] = result{cfg, errText(err)}
	}
	if want[2].err == "" || want[1].err != "" {
		t.Fatalf("fixture: want develop alone to fail (skip and script), desktop to load: %+v", want)
	}

	in, err := config.ReadInputs(dir, "cachyos", "box", []string{"desktop", "develop"})
	if err != nil {
		t.Fatalf("ReadInputs() unexpected error: %v", err)
	}
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	for i, roles := range sets {
		cfg, err := in.Config(roles)
		if got := (result{cfg, errText(err)}); !reflect.DeepEqual(got, want[i]) {
			t.Errorf("Config(%v) = %+v, %s; want %+v, %s", roles, got.cfg, got.err, want[i].cfg, want[i].err)
		}
	}
	if _, err := in.Config([]string{"server"}); err == nil {
		t.Error("Config() with a role that was not read: want error")
	}
}

func errText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// S2: a role's items are its file's and its distro table's; what base, the
// distro's top level, the host file and the other picked roles list is told
// apart, skip is ignored, and the role need not be picked.
func TestInputs_RoleItems(t *testing.T) {
	dir := writeRepo(t, map[string]string{
		"config/base.toml":          "packages = [\"git\"]\nscripts = [\"fish-shell\"]\n",
		"config/cachyos.toml":       "packages = [\"paru\"]\n[desktop]\naur = [\"etcher\"]\n[develop]\npackages = [\"zed\"]\n",
		"config/roles/desktop.toml": "packages = [\"flashrom\", \"git\"]\nflatpaks = [\"org.x.App\"]\n",
		"config/roles/develop.toml": "packages = [\"flashrom\"]\nscripts = [\"fnm\"]\n",
		"config/roles/server.toml":  "packages = [\"nginx\"]\n",
		"config/hosts/box.toml":     "roles = [\"desktop\"]\npackages = [\"steam\"]\nskip = [\"flashrom\"]\n",
	})
	in, err := config.ReadInputs(dir, "cachyos", "box", []string{"desktop", "develop", "server"})
	if err != nil {
		t.Fatal(err)
	}
	rest := []string{"git", "paru", "steam"}
	for _, tt := range []struct {
		role        string
		own, others config.Items
	}{
		{"desktop",
			config.Items{Packages: []string{"flashrom", "git", "etcher"}, Flatpaks: []string{"org.x.App"}, Scripts: []string{}},
			config.Items{Packages: rest, Flatpaks: []string{}, Scripts: []string{"fish-shell"}}},
		{"develop",
			config.Items{Packages: []string{"flashrom", "zed"}, Flatpaks: []string{}, Scripts: []string{"fnm"}},
			config.Items{Packages: []string{"git", "paru", "steam", "flashrom", "etcher"}, Flatpaks: []string{"org.x.App"}, Scripts: []string{"fish-shell"}}},
	} {
		own, others, err := in.RoleItems(tt.role)
		if err != nil || !reflect.DeepEqual(own, tt.own) || !reflect.DeepEqual(others, tt.others) {
			t.Errorf("RoleItems(%s) = %v, %v, %v\nwant %v, %v", tt.role, own, others, err, tt.own, tt.others)
		}
	}
	if _, _, err := in.RoleItems("gone"); err == nil {
		t.Error("RoleItems() of a role that was not read: want error")
	}
}
