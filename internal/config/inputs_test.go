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
