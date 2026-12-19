package config_test

import (
	"os"
	"testing"

	"github.com/Codenburg/cdots/internal/config"
)

func displayRepo(t *testing.T, host string) string {
	return writeRepo(t, map[string]string{
		"config/base.toml":          "packages = [\"git\"]\n",
		"config/cachyos.toml":       "",
		"config/roles/desktop.toml": "",
		"config/hosts/box.toml":     host,
	})
}

// S2: the host file's display key picks the screen size; LoadRoles keeps it.
func TestLoad_Display(t *testing.T) {
	dir := displayRepo(t, "roles = [\"desktop\"]\ndisplay = \"small\"\n")
	for name, load := range map[string]func() (*config.Config, error){
		"Load":      func() (*config.Config, error) { return config.Load(dir, "cachyos", "box") },
		"LoadRoles": func() (*config.Config, error) { return config.LoadRoles(dir, "cachyos", "box", nil) },
	} {
		cfg, err := load()
		if err != nil {
			t.Fatalf("%s() unexpected error: %v", name, err)
		}
		if cfg.Display != "small" {
			t.Errorf("%s() Display = %q, want small", name, cfg.Display)
		}
	}

	cfg, err := config.Load(displayRepo(t, "roles = [\"desktop\"]\n"), "cachyos", "box")
	if err != nil {
		t.Fatalf("Load() without display: %v", err)
	}
	if cfg.Display != "" {
		t.Errorf("Load() without display: Display = %q, want empty", cfg.Display)
	}

	dir = displayRepo(t, "display = \"huge\"\n")
	_, err = config.Load(dir, "cachyos", "box")
	want := dir + "/config/hosts/box.toml: display \"huge\": want small, medium or large"
	if err == nil || err.Error() != want {
		t.Errorf("Load(huge) error = %v, want %q", err, want)
	}

	dir = writeRepo(t, map[string]string{"config/base.toml": "display = \"small\"\n", "config/cachyos.toml": ""})
	_, err = config.Load(dir, "cachyos", "box")
	want = dir + "/config/base.toml: unknown key \"display\""
	if err == nil || err.Error() != want {
		t.Errorf("display in base.toml: error = %v, want %q", err, want)
	}
}

// S2: WriteDisplay sets display in the host file, keeping everything else.
func TestWriteDisplay(t *testing.T) {
	dir := displayRepo(t, "# box\nroles = [\"desktop\"]\n\n# packages = [\"steam\"]\n")
	path := config.HostFile(dir, "box")
	if err := config.WriteDisplay(path, "box", "medium"); err != nil {
		t.Fatalf("WriteDisplay() unexpected error: %v", err)
	}
	if err := config.WriteDisplay(path, "box", "large"); err != nil {
		t.Fatalf("WriteDisplay() again: %v", err)
	}
	data, _ := os.ReadFile(path)
	want := "# box\ndisplay = \"large\"\nroles = [\"desktop\"]\n\n# packages = [\"steam\"]\n"
	if string(data) != want {
		t.Errorf("host file =\n%q\nwant\n%q", data, want)
	}
	if cfg, err := config.Load(dir, "cachyos", "box"); err != nil || cfg.Display != "large" {
		t.Errorf("Load() after WriteDisplay: %+v, err %v; want display large", cfg, err)
	}

	if err := config.WriteDisplay(path, "box", "huge"); err == nil {
		t.Error("WriteDisplay(huge) succeeded, want an error")
	}
	if after, _ := os.ReadFile(path); string(after) != want {
		t.Errorf("WriteDisplay(huge) changed the file:\n%q", after)
	}
}
