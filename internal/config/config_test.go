package config_test

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/Codenburg/cdots/internal/config"
)

// writeRepo creates files (relative path -> content) under a fresh temp dir.
func writeRepo(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, content := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestLoad(t *testing.T) {
	full := map[string]string{
		"config/base.toml": `packages = ["git", "fish", "flashrom"]
flatpaks = ["com.github.tchx84.Flatseal"]
scripts = ["fnm", "brave"]
`,
		"config/cachyos.toml": `packages = ["fish", "paru", "zed"]
flatpaks = ["com.github.tchx84.Flatseal", "org.telegram.desktop"]
aur = ["balena-etcher"]
`,
		"config/fedora.toml":           "packages = [\"gh\"]\n",
		"config/hosts/moby-dick.toml":  "packages = [\"steam\", \"git\"]\nskip = [\"zed\", \"flashrom\"]\n",
		"scripts/fnm.sh":               "",
		"scripts/brave.sh":             "",
		"scripts/brave.cachyos.sh":     "",
		"config/hosts/other.host.toml": "packages = [\"exact\"]\n",
		"config/hosts/other.toml":      "packages = [\"short\"]\n",
	}

	tests := []struct {
		name   string
		files  map[string]string
		distro string
		host   string
		// want uses repo-relative paths; Dir is filled in by the test.
		want    config.Config
		wantErr string // "<dir>" is replaced with the repo dir
	}{
		{
			name:   "base + distro + host merged, deduplicated, order kept, minus skip",
			files:  full,
			distro: "cachyos",
			host:   "moby-dick",
			want: config.Config{
				Distro:   "cachyos",
				Host:     "moby-dick",
				Profile:  "config/hosts/moby-dick.toml",
				Packages: []string{"git", "fish", "paru", "steam"},
				Flatpaks: []string{"com.github.tchx84.Flatseal", "org.telegram.desktop"},
				AUR:      []string{"balena-etcher"},
				Scripts: []config.Script{
					{Name: "fnm", Path: "scripts/fnm.sh"},
					{Name: "brave", Path: "scripts/brave.cachyos.sh"},
				},
			},
		},
		{
			name:   "host file absent is fine and generic script is used",
			files:  full,
			distro: "fedora",
			host:   "nohost",
			want: config.Config{
				Distro:   "fedora",
				Host:     "nohost",
				Packages: []string{"git", "fish", "flashrom", "gh"},
				Flatpaks: []string{"com.github.tchx84.Flatseal"},
				AUR:      []string{},
				Scripts: []config.Script{
					{Name: "fnm", Path: "scripts/fnm.sh"},
					{Name: "brave", Path: "scripts/brave.sh"},
				},
			},
		},
		{
			name:   "exact hostname wins over short name",
			files:  full,
			distro: "fedora",
			host:   "other.host",
			want: config.Config{
				Distro:   "fedora",
				Host:     "other.host",
				Profile:  "config/hosts/other.host.toml",
				Packages: []string{"git", "fish", "flashrom", "gh", "exact"},
				Flatpaks: []string{"com.github.tchx84.Flatseal"},
				AUR:      []string{},
				Scripts: []config.Script{
					{Name: "fnm", Path: "scripts/fnm.sh"},
					{Name: "brave", Path: "scripts/brave.sh"},
				},
			},
		},
		{
			name:   "short hostname before the first dot is tried second",
			files:  full,
			distro: "fedora",
			host:   "other.lan",
			want: config.Config{
				Distro:   "fedora",
				Host:     "other.lan",
				Profile:  "config/hosts/other.toml",
				Packages: []string{"git", "fish", "flashrom", "gh", "short"},
				Flatpaks: []string{"com.github.tchx84.Flatseal"},
				AUR:      []string{},
				Scripts: []config.Script{
					{Name: "fnm", Path: "scripts/fnm.sh"},
					{Name: "brave", Path: "scripts/brave.sh"},
				},
			},
		},
		{
			name: "host can skip an aur item on a non-cachyos distro and a skipped script needs no file",
			files: map[string]string{
				"config/base.toml":       "scripts = [\"zed\"]\naur = [\"balena-etcher\"]\n",
				"config/mint.toml":       "",
				"config/hosts/box.toml":  "skip = [\"balena-etcher\", \"zed\"]\n",
				"scripts/unrelated.sh":   "",
				"config/hosts/other.txt": "",
			},
			distro: "mint",
			host:   "box",
			want: config.Config{
				Distro:   "mint",
				Host:     "box",
				Profile:  "config/hosts/box.toml",
				Packages: []string{},
				Flatpaks: []string{},
				AUR:      []string{},
				Scripts:  []config.Script{},
			},
		},
		{
			name:    "missing base.toml",
			files:   map[string]string{"config/cachyos.toml": ""},
			distro:  "cachyos",
			host:    "h",
			wantErr: "missing required config file <dir>/config/base.toml",
		},
		{
			name:    "missing distro file",
			files:   map[string]string{"config/base.toml": ""},
			distro:  "mint",
			host:    "h",
			wantErr: "missing required config file <dir>/config/mint.toml",
		},
		{
			name:    "unknown key in base is rejected",
			files:   map[string]string{"config/base.toml": "pkgs = [\"git\"]\n", "config/cachyos.toml": ""},
			distro:  "cachyos",
			host:    "h",
			wantErr: `<dir>/config/base.toml: unknown key "pkgs"`,
		},
		{
			name:    "unknown key in distro file is rejected",
			files:   map[string]string{"config/base.toml": "", "config/fedora.toml": "flatpak = [\"x\"]\n"},
			distro:  "fedora",
			host:    "h",
			wantErr: `<dir>/config/fedora.toml: unknown key "flatpak"`,
		},
		{
			name:    "skip is only allowed in host files",
			files:   map[string]string{"config/base.toml": "skip = [\"git\"]\n", "config/cachyos.toml": ""},
			distro:  "cachyos",
			host:    "h",
			wantErr: `<dir>/config/base.toml: unknown key "skip"`,
		},
		{
			name: "unknown key in host file is rejected",
			files: map[string]string{
				"config/base.toml": "", "config/cachyos.toml": "",
				"config/hosts/h.toml": "skips = [\"git\"]\n",
			},
			distro:  "cachyos",
			host:    "h",
			wantErr: `<dir>/config/hosts/h.toml: unknown key "skips"`,
		},
		{
			name: "skip entry that matches nothing is an error",
			files: map[string]string{
				"config/base.toml": "packages = [\"flashrom\"]\n", "config/cachyos.toml": "",
				"config/hosts/h.toml": "skip = [\"flashrm\"]\n",
			},
			distro:  "cachyos",
			host:    "h",
			wantErr: `<dir>/config/hosts/h.toml: skip entry "flashrm" matches nothing`,
		},
		{
			name: "aur on a non-cachyos distro is an error",
			files: map[string]string{
				"config/base.toml":   "",
				"config/fedora.toml": "aur = [\"balena-etcher\", \"zapzap\"]\n",
			},
			distro:  "fedora",
			host:    "h",
			wantErr: "aur is only supported on cachyos, but fedora has: balena-etcher, zapzap",
		},
		{
			name: "missing script names both candidate paths",
			files: map[string]string{
				"config/base.toml":      "scripts = [\"brave\"]\n",
				"config/fedora.toml":    "",
				"scripts/brave.mint.sh": "",
			},
			distro:  "fedora",
			host:    "h",
			wantErr: `script "brave": neither <dir>/scripts/brave.fedora.sh nor <dir>/scripts/brave.sh exists`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := writeRepo(t, tt.files)
			got, err := config.Load(dir, tt.distro, tt.host)
			if tt.wantErr != "" {
				want := strings.ReplaceAll(tt.wantErr, "<dir>", dir)
				if err == nil || err.Error() != want {
					t.Fatalf("Load() error = %v, want %q", err, want)
				}
				if got != nil {
					t.Fatalf("Load() returned %+v on error, want nil", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("Load() unexpected error: %v", err)
			}
			want := tt.want
			want.Dir = dir
			if want.Profile != "" {
				want.Profile = filepath.Join(dir, want.Profile)
			}
			for i := range want.Scripts {
				want.Scripts[i].Path = filepath.Join(dir, want.Scripts[i].Path)
			}
			if !reflect.DeepEqual(*got, want) {
				t.Fatalf("Load() =\n%+v\nwant\n%+v", *got, want)
			}
		})
	}
}

func TestFindDir(t *testing.T) {
	repo, err := filepath.EvalSymlinks(writeRepo(t, map[string]string{"config/base.toml": "", "cdots": ""}))
	if err != nil {
		t.Fatal(err)
	}
	empty := t.TempDir()
	linkDir := t.TempDir()
	link := filepath.Join(linkDir, "cdots")
	if err := os.Symlink(filepath.Join(repo, "cdots"), link); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name    string
		flagDir string
		exe     string
		cwd     string
		want    string
		wantErr string
	}{
		{name: "--dir wins", flagDir: repo, exe: link, cwd: empty, want: repo},
		{name: "--dir without base.toml is an error", flagDir: empty, exe: link, cwd: repo,
			wantErr: "no config/base.toml in " + empty + "; pass --dir with the path to your cdots repo"},
		{name: "symlinked executable resolves to the repo", exe: link, cwd: empty, want: repo},
		{name: "executable outside a repo falls back to cwd", exe: filepath.Join(empty, "cdots"), cwd: repo, want: repo},
		{name: "unknown executable falls back to cwd", exe: "", cwd: repo, want: repo},
		{name: "nothing found", exe: filepath.Join(empty, "cdots"), cwd: empty,
			wantErr: "no config/base.toml in " + empty + "; pass --dir with the path to your cdots repo"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := config.FindDir(tt.flagDir, tt.exe, tt.cwd)
			if tt.wantErr != "" {
				if err == nil || err.Error() != tt.wantErr {
					t.Fatalf("FindDir() error = %v, want %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("FindDir() unexpected error: %v", err)
			}
			if got != tt.want {
				t.Fatalf("FindDir() = %q, want %q", got, tt.want)
			}
		})
	}
}

// TestFindDir_Relative changes the process cwd, so it must not run in parallel.
func TestFindDir_Relative(t *testing.T) {
	repo, err := filepath.EvalSymlinks(writeRepo(t, map[string]string{"config/base.toml": ""}))
	if err != nil {
		t.Fatal(err)
	}
	prev, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(filepath.Dir(repo)); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chdir(prev); err != nil {
			t.Fatal(err)
		}
	})
	name := filepath.Base(repo)

	tests := []struct {
		name    string
		flagDir string
		cwd     string
	}{
		{name: "relative --dir becomes absolute and clean", flagDir: "./" + name + "/"},
		{name: "--dir . style path with .. is cleaned", flagDir: name + "/../" + name},
		{name: "relative cwd fallback becomes absolute", cwd: name},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := config.FindDir(tt.flagDir, "", tt.cwd)
			if err != nil {
				t.Fatalf("FindDir() unexpected error: %v", err)
			}
			if got != repo || !filepath.IsAbs(got) {
				t.Fatalf("FindDir() = %q, want %q", got, repo)
			}
		})
	}
}
