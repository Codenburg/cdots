package dotfiles_test

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/Codenburg/cdots/internal/dotfiles"
)

func TestList(t *testing.T) {
	repo := t.TempDir()
	for _, rel := range []string{".config/fish/config.fish", ".config/fish/conf.d/fnm.fish", ".config/alacritty/alacritty.toml", ".bashrc"} {
		path := filepath.Join(repo, "home", rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// Only regular files are linked: a symlink inside home/ is skipped.
	if err := os.Symlink("/nowhere", filepath.Join(repo, "home", ".profile")); err != nil {
		t.Fatal(err)
	}

	got, err := dotfiles.List(repo)
	if err != nil {
		t.Fatalf("List() unexpected error: %v", err)
	}
	home := filepath.Join(repo, "home")
	want := []dotfiles.Link{
		{Rel: ".bashrc", Source: filepath.Join(home, ".bashrc")},
		{Rel: ".config/alacritty/alacritty.toml", Source: filepath.Join(home, ".config/alacritty/alacritty.toml")},
		{Rel: ".config/fish/conf.d/fnm.fish", Source: filepath.Join(home, ".config/fish/conf.d/fnm.fish")},
		{Rel: ".config/fish/config.fish", Source: filepath.Join(home, ".config/fish/config.fish")},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("List() =\n%v\nwant\n%v", got, want)
	}
	if name := got[1].Name(); name != "~/.config/alacritty/alacritty.toml" {
		t.Errorf("Name() = %q, want %q", name, "~/.config/alacritty/alacritty.toml")
	}
}

func TestList_NoHomeDir(t *testing.T) {
	got, err := dotfiles.List(t.TempDir())
	if err != nil || len(got) != 0 {
		t.Fatalf("List() = %v, %v; want no links and no error", got, err)
	}
}

func TestList_RelativeDir(t *testing.T) {
	got, err := dotfiles.List("repo")
	want := `list dotfiles: repo dir "repo" is not absolute`
	if err == nil || err.Error() != want || got != nil {
		t.Fatalf("List() = %v, %v; want no links and error %q", got, err, want)
	}
}

func TestStateHome(t *testing.T) {
	tests := []struct {
		name string
		xdg  string
		want string
	}{
		{name: "unset falls back to ~/.local/state", xdg: "", want: "/home/u/.local/state"},
		{name: "absolute XDG_STATE_HOME wins", xdg: "/srv/state", want: "/srv/state"},
		{name: "relative XDG_STATE_HOME is ignored (XDG spec)", xdg: "state", want: "/home/u/.local/state"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := dotfiles.StateHome("/home/u", tt.xdg); got != tt.want {
				t.Errorf("StateHome() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestBackupDir(t *testing.T) {
	now := time.Date(2026, 12, 9, 15, 4, 5, 0, time.UTC)
	want := "/home/u/.local/state/cdots/backup/20261209-150405"
	if got := dotfiles.BackupDir("/home/u/.local/state", now); got != want {
		t.Errorf("BackupDir() = %q, want %q", got, want)
	}
}
