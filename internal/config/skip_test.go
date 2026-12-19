package config_test

import (
	"os"
	"reflect"
	"testing"

	"github.com/Codenburg/cdots/internal/config"
)

func skipRepo(t *testing.T, host string) string {
	return writeRepo(t, map[string]string{
		"config/base.toml":                      "packages = [\"git\", \"vim\"]\n",
		"config/cachyos.toml":                   "",
		"config/roles/desktop.toml":             "",
		"config/roles/develop.toml":             "",
		"config/hosts/box.toml":                 host,
		"home/base/.bashrc":                     "",
		"home/desktop/.config/alacritty/a.toml": "",
		"home/develop/.gitconfig":               "",
	})
}

// S1: a host skip entry starting with ~/ drops that dotfile; it must be a
// file of base or a picked role.
func TestLoad_SkipDotfiles(t *testing.T) {
	dir := skipRepo(t, "roles = [\"desktop\"]\nskip = [\"vim\", \"~/.bashrc\", \"~/.config/alacritty/a.toml\"]\n")
	cfg, err := config.Load(dir, "cachyos", "box")
	if err != nil {
		t.Fatalf("Load() unexpected error: %v", err)
	}
	if want := []string{"git"}; !reflect.DeepEqual(cfg.Packages, want) {
		t.Errorf("Packages = %v, want %v", cfg.Packages, want)
	}
	if want := []string{"~/.bashrc", "~/.config/alacritty/a.toml"}; !reflect.DeepEqual(cfg.SkipLinks, want) {
		t.Errorf("SkipLinks = %v, want %v", cfg.SkipLinks, want)
	}

	for _, skip := range []string{"~/.gitconfig", "~/../x", "~/"} {
		dir := skipRepo(t, "roles = [\"desktop\"]\nskip = [\""+skip+"\"]\n")
		_, err := config.Load(dir, "cachyos", "box")
		want := dir + "/config/hosts/box.toml: skip entry \"" + skip + "\" matches nothing"
		if err == nil || err.Error() != want {
			t.Errorf("skip %q: Load() error = %v, want %q", skip, err, want)
		}
	}
}

// S1: WriteSkip adds names to the host file's skip key, keeping the others.
func TestWriteSkip(t *testing.T) {
	dir := skipRepo(t, "# box\nroles = [\"desktop\"]\nskip = [\"vim\"]\n\n# packages = [\"steam\"]\n")
	path := config.HostFile(dir, "box")
	if err := config.WriteSkip(path, "box", []string{"~/.bashrc", "vim"}); err != nil {
		t.Fatalf("WriteSkip() unexpected error: %v", err)
	}
	data, _ := os.ReadFile(path)
	want := "# box\nroles = [\"desktop\"]\nskip = [\"vim\", \"~/.bashrc\"]\n\n# packages = [\"steam\"]\n"
	if string(data) != want {
		t.Errorf("host file =\n%q\nwant\n%q", data, want)
	}
	cfg, err := config.Load(dir, "cachyos", "box")
	if err != nil || !reflect.DeepEqual(cfg.SkipLinks, []string{"~/.bashrc"}) {
		t.Errorf("Load() after WriteSkip: SkipLinks = %v, err %v", cfg.SkipLinks, err)
	}
}

// A string key's line is replaced alone, never the lines after it.
func TestSetKey_String(t *testing.T) {
	in := "display = \"small\"\nroles = [\n  \"desktop\",\n]\n"
	want := "display = \"large\"\nroles = [\n  \"desktop\",\n]\n"
	if got := config.SetKey(in, "display", `"large"`); got != want {
		t.Errorf("SetKey() =\n%q\nwant\n%q", got, want)
	}
}
