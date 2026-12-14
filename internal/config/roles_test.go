package config_test

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/Codenburg/cdots/internal/config"
)

func rolesRepo(t *testing.T, host string) string {
	files := map[string]string{
		"config/base.toml":          "packages = [\"git\"]\n",
		"config/cachyos.toml":       "packages = [\"paru\"]\n[develop]\npackages = [\"go\"]\n",
		"config/roles/desktop.toml": "packages = [\"alacritty\"]\n",
		"config/roles/develop.toml": "packages = [\"gh\"]\n",
		"config/roles/server.toml":  "",
		"config/roles/notes.txt":    "not a role",
		"scripts/.keep":             "",
	}
	if host != "" {
		files["config/hosts/moby-dick.toml"] = host
	}
	return writeRepo(t, files)
}

func TestRoles(t *testing.T) {
	got, err := config.Roles(rolesRepo(t, ""))
	if err != nil {
		t.Fatalf("Roles() unexpected error: %v", err)
	}
	if want := []string{"desktop", "develop", "server"}; !reflect.DeepEqual(got, want) {
		t.Errorf("Roles() = %v, want %v", got, want)
	}
}

func TestLoadRoles(t *testing.T) {
	dir := rolesRepo(t, "roles = [\"desktop\"]\npackages = [\"steam\"]\n")
	// The given roles replace the host file's roles; its other keys still apply.
	cfg, err := config.LoadRoles(dir, "cachyos", "moby-dick", []string{"develop"})
	if err != nil {
		t.Fatalf("LoadRoles() unexpected error: %v", err)
	}
	if want := []string{"git", "gh", "paru", "go", "steam"}; !reflect.DeepEqual(cfg.Packages, want) {
		t.Errorf("Packages = %v, want %v", cfg.Packages, want)
	}
	if want := []string{"develop"}; !reflect.DeepEqual(cfg.Roles, want) {
		t.Errorf("Roles = %v, want %v", cfg.Roles, want)
	}
	// No roles at all is base only.
	cfg, err = config.LoadRoles(dir, "cachyos", "moby-dick", []string{})
	if err != nil {
		t.Fatalf("LoadRoles() unexpected error: %v", err)
	}
	if want := []string{"git", "paru", "steam"}; !reflect.DeepEqual(cfg.Packages, want) {
		t.Errorf("Packages = %v, want %v", cfg.Packages, want)
	}
	// An unknown role is still an error.
	if _, err := config.LoadRoles(dir, "cachyos", "moby-dick", []string{"gaming"}); err == nil {
		t.Error("LoadRoles() with an unknown role: want error")
	}
}

func TestHostFile(t *testing.T) {
	dir := rolesRepo(t, "roles = []\n")
	if got, want := config.HostFile(dir, "moby-dick.lan"), filepath.Join(dir, "config/hosts/moby-dick.toml"); got != want {
		t.Errorf("HostFile(existing short name) = %q, want %q", got, want)
	}
	if got, want := config.HostFile(dir, "box.lan"), filepath.Join(dir, "config/hosts/box.toml"); got != want {
		t.Errorf("HostFile(missing) = %q, want %q", got, want)
	}
}

func TestSetRoles(t *testing.T) {
	tests := []struct {
		name, in, want string
		roles          []string
	}{
		{
			name:  "replaces the roles line, keeps the rest",
			in:    "# moby-dick\nroles = [\"desktop\", \"develop\"]\n\n# skip = [\"flashrom\"]\n",
			roles: []string{"server"},
			want:  "# moby-dick\nroles = [\"server\"]\n\n# skip = [\"flashrom\"]\n",
		},
		{
			name:  "replaces a multi-line roles array",
			in:    "roles = [\n  \"desktop\",\n  \"develop\",\n]\npackages = [\"steam\"]\n",
			roles: []string{"develop"},
			want:  "roles = [\"develop\"]\npackages = [\"steam\"]\n",
		},
		{
			name:  "adds roles after the leading comments",
			in:    "# moby-dick\n\npackages = [\"steam\"]\n",
			roles: []string{"desktop", "develop"},
			want:  "# moby-dick\n\nroles = [\"desktop\", \"develop\"]\npackages = [\"steam\"]\n",
		},
		{
			name:  "empty roles",
			in:    "roles = [\"desktop\"]\n",
			roles: []string{},
			want:  "roles = []\n",
		},
		{
			name:  "roles under a table is not the top-level key",
			in:    "# c\n[extra]\nroles = [\"x\"]\n",
			roles: []string{"server"},
			want:  "# c\nroles = [\"server\"]\n[extra]\nroles = [\"x\"]\n",
		},
		{
			name:  "a commented roles line is not roles",
			in:    "# roles = [\"x\"]\n",
			roles: []string{"server"},
			want:  "# roles = [\"x\"]\nroles = [\"server\"]\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := config.SetRoles(tt.in, tt.roles); got != tt.want {
				t.Errorf("SetRoles() =\n%q\nwant\n%q", got, tt.want)
			}
		})
	}
}

func TestWriteRoles(t *testing.T) {
	dir := rolesRepo(t, "")
	path := config.HostFile(dir, "moby-dick")
	if err := config.WriteRoles(path, "moby-dick", []string{"desktop"}); err != nil {
		t.Fatalf("WriteRoles() unexpected error: %v", err)
	}
	cfg, err := config.Load(dir, "cachyos", "moby-dick")
	if err != nil {
		t.Fatalf("Load() after WriteRoles: %v", err)
	}
	if cfg.Profile != path || !reflect.DeepEqual(cfg.Roles, []string{"desktop"}) {
		t.Errorf("Load() profile %q roles %v, want %q [desktop]", cfg.Profile, cfg.Roles, path)
	}
	if err := config.WriteRoles(path, "moby-dick", []string{"develop", "server"}); err != nil {
		t.Fatalf("WriteRoles() rewrite: %v", err)
	}
	data, _ := os.ReadFile(path)
	if cfg, err = config.Load(dir, "cachyos", "moby-dick"); err != nil || !reflect.DeepEqual(cfg.Roles, []string{"develop", "server"}) {
		t.Errorf("Load() roles after rewrite = %v (err %v), file:\n%s", cfg.Roles, err, data)
	}
}

func TestWriteRoles_UnusualLayoutLeavesFileAlone(t *testing.T) {
	dir := rolesRepo(t, "")
	path := config.HostFile(dir, "moby-dick")
	// The closing bracket in the comment ends the array early: the result
	// would not parse, so nothing is written.
	orig := "roles = [ # see ] below\n  \"desktop\",\n]\n"
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(orig), 0o644); err != nil {
		t.Fatal(err)
	}
	err := config.WriteRoles(path, "moby-dick", []string{"develop"})
	if err == nil || !strings.Contains(err.Error(), "edit it by hand") {
		t.Fatalf("WriteRoles() error = %v, want 'edit it by hand'", err)
	}
	if data, _ := os.ReadFile(path); string(data) != orig {
		t.Errorf("host file changed to %q", data)
	}
	entries, _ := os.ReadDir(filepath.Dir(path))
	if len(entries) != 1 {
		t.Errorf("hosts dir has %d entries, want only the host file", len(entries))
	}
}
