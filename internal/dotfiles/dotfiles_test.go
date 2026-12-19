package dotfiles_test

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Codenburg/cdots/internal/dotfiles"
)

func TestList(t *testing.T) {
	repo := t.TempDir()
	for _, rel := range []string{"base/.config/fish/config.fish", "develop/.config/fish/conf.d/fnm.fish", "desktop/.config/alacritty/alacritty.toml", "base/.bashrc", "server/.config/srv.conf"} {
		path := filepath.Join(repo, "home", rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// Only regular files are linked: a symlink inside home/ is skipped.
	if err := os.Symlink("/nowhere", filepath.Join(repo, "home", "base", ".profile")); err != nil {
		t.Fatal(err)
	}

	// Layers in the given order, each in lexical order; unchosen layers
	// (server) and missing layer dirs (gaming) add nothing.
	got, err := dotfiles.List(repo, []string{"base", "develop", "gaming", "desktop"})
	if err != nil {
		t.Fatalf("List() unexpected error: %v", err)
	}
	home := filepath.Join(repo, "home")
	want := []dotfiles.Link{
		{Rel: ".bashrc", Source: filepath.Join(home, "base/.bashrc")},
		{Rel: ".config/fish/config.fish", Source: filepath.Join(home, "base/.config/fish/config.fish")},
		{Rel: ".config/fish/conf.d/fnm.fish", Source: filepath.Join(home, "develop/.config/fish/conf.d/fnm.fish")},
		{Rel: ".config/alacritty/alacritty.toml", Source: filepath.Join(home, "desktop/.config/alacritty/alacritty.toml")},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("List() =\n%v\nwant\n%v", got, want)
	}
	if name := got[3].Name(); name != "~/.config/alacritty/alacritty.toml" {
		t.Errorf("Name() = %q, want %q", name, "~/.config/alacritty/alacritty.toml")
	}
}

func TestList_SameFileInTwoLayers(t *testing.T) {
	repo := t.TempDir()
	for _, rel := range []string{"base/.bashrc", "desktop/.bashrc"} {
		path := filepath.Join(repo, "home", rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got, err := dotfiles.List(repo, []string{"base", "desktop"})
	want := "list dotfiles: ~/.bashrc is in both home/base and home/desktop"
	if err == nil || err.Error() != want || got != nil {
		t.Fatalf("List() = %v, %v; want no links and error %q", got, err, want)
	}
}

// S3: Layers.Links is List from layers read once: same order, same error
// for a file in two picked layers, and a layer not picked adds nothing.
func TestLayers(t *testing.T) {
	repo := t.TempDir()
	for _, rel := range []string{"base/.bashrc", "base/.vimrc", "desktop/.bashrc", "develop/.gitconfig"} {
		writeFile(t, filepath.Join(repo, "home", rel), "x")
	}
	ls, errs := dotfiles.ReadLayers(repo, []string{"base", "desktop", "develop"})
	if len(errs) != 0 {
		t.Fatalf("ReadLayers() unexpected errors: %v", errs)
	}
	want, _ := dotfiles.List(repo, []string{"base", "develop"})
	if got, err := ls.Links([]string{"base", "develop"}); err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("Links(base, develop) = %v, %v; want %v", got, err, want)
	}
	_, wantErr := dotfiles.List(repo, []string{"base", "desktop"})
	if got, err := ls.Links([]string{"base", "desktop"}); err == nil || err.Error() != wantErr.Error() || got != nil {
		t.Errorf("Links(base, desktop) = %v, %v; want %v", got, err, wantErr)
	}
}

func TestList_NoHomeDir(t *testing.T) {
	got, err := dotfiles.List(t.TempDir(), []string{"base"})
	if err != nil || len(got) != 0 {
		t.Fatalf("List() = %v, %v; want no links and no error", got, err)
	}
}

func TestList_RelativeDir(t *testing.T) {
	got, err := dotfiles.List("repo", []string{"base"})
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

func TestStale(t *testing.T) {
	repo, home := t.TempDir(), t.TempDir()
	write := func(path string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	symlink := func(dest, rel string) {
		t.Helper()
		target := filepath.Join(home, rel)
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(dest, target); err != nil {
			t.Fatal(err)
		}
	}
	src := func(rel string) string { return filepath.Join(repo, "home", rel) }
	write(src("base/.config/fish/config.fish"))
	write(src("develop/.config/fish/conf.d/fnm.fish"))
	write(src("base/.bashrc"))

	write(src("server/.config/srv.conf"))

	symlink(src("base/.config/fish/config.fish"), ".config/fish/config.fish")            // current link
	symlink(src("develop/.config/fish/conf.d/fnm.fish"), ".config/fish/conf.d/fnm.fish") // role no longer picked
	symlink(src("server/.config/srv.conf"), ".config/srv.conf")                          // role never picked
	// Only paths of files in some home/<layer>/ are checked: these are left
	// alone even though they point into the repo.
	symlink(src("base/.config/fish/conf.d/old.fish"), ".config/fish/conf.d/old.fish") // file gone from the repo
	symlink(src("base/.gone"), ".gone")
	// A known path that points elsewhere, or is a regular file, is not stale.
	symlink("/etc/hosts", ".bashrc")
	write(filepath.Join(home, ".config/alacritty/alacritty.toml"))
	write(src("desktop/.config/alacritty/alacritty.toml"))
	// A known path reached through a dir symlink into the repo is the repo
	// file itself, not a symlink.
	symlink(src("develop/.config/fish"), ".config/whole")
	write(src("develop/.config/whole/x.fish"))

	links, err := dotfiles.List(repo, []string{"base"})
	if err != nil {
		t.Fatal(err)
	}
	got := dotfiles.Stale(repo, home, links)
	want := []string{".config/fish/conf.d/fnm.fish", ".config/srv.conf"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Stale() = %v, want %v", got, want)
	}
}

func TestOpRun_Unlink(t *testing.T) {
	home := t.TempDir()
	target := filepath.Join(home, "stale")
	op := dotfiles.Op{Home: home, Rel: "stale", Source: "/repo/home", Unlink: true}
	if err := os.Symlink("/repo/home/base/stale", target); err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	if err := op.Run(&out); err != nil {
		t.Fatalf("Run() unexpected error: %v", err)
	}
	if _, err := os.Lstat(target); !os.IsNotExist(err) {
		t.Errorf("target still there (lstat err %v)", err)
	}
	if want := "==> unlink ~/stale\n"; out.String() != want {
		t.Errorf("output = %q, want %q", out.String(), want)
	}

	// Already gone is done.
	out.Reset()
	if err := op.Run(&out); err != nil {
		t.Errorf("Run() on a missing target: %v", err)
	}
	if want := "==> unlink ~/stale (already gone)\n"; out.String() != want {
		t.Errorf("output = %q, want %q", out.String(), want)
	}

	// A symlink retargeted outside the repo's home is left untouched.
	if err := os.Symlink("/etc/hosts", target); err != nil {
		t.Fatal(err)
	}
	if err := op.Run(&out); err == nil || !strings.Contains(err.Error(), "outside /repo/home") {
		t.Errorf("Run() error = %v, want 'outside /repo/home'", err)
	}
	if dest, _ := os.Readlink(target); dest != "/etc/hosts" {
		t.Errorf("symlink changed to %q", dest)
	}

	// A target that is no longer a symlink is left untouched.
	if err := os.Remove(target); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, []byte("mine"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := op.Run(&out); err == nil || !strings.Contains(err.Error(), "no longer a symlink") {
		t.Errorf("Run() error = %v, want 'no longer a symlink'", err)
	}
	if data, _ := os.ReadFile(target); string(data) != "mine" {
		t.Errorf("file changed to %q", data)
	}
}

// Inspect names the other cdots checkout a target's symlink points into: a
// symlink to <dir>/home/<layer>/<same path> where <dir> has config/base.toml
// and is not the links' own checkout.
func TestInspect_OtherCheckout(t *testing.T) {
	const rel = ".config/fish/config.fish"
	root := t.TempDir()
	repo, other, plain, home := filepath.Join(root, "repo"), filepath.Join(root, "other"), filepath.Join(root, "plain"), filepath.Join(root, "home")
	for _, f := range []string{
		"repo/config/base.toml", "repo/home/base/" + rel, "repo/home/develop/" + rel,
		"other/config/base.toml", "other/home/develop/" + rel, "other/home/home/" + rel,
		"plain/home/base/" + rel, // no config/base.toml
		"home/.config/fish/.keep",
	} {
		writeFile(t, filepath.Join(root, f), "x")
	}
	links := []dotfiles.Link{{Rel: rel, Source: filepath.Join(repo, "home/base", rel)}}
	tests := []struct {
		name string
		dest string // symlink destination at ~/rel
		want string
	}{
		{name: "absolute link into another checkout", dest: filepath.Join(other, "home/develop", rel), want: other},
		{name: "link into another checkout's layer named home", dest: filepath.Join(other, "home/home", rel), want: other},
		{name: "relative link into another checkout", dest: "../../../other/home/develop/" + rel, want: other},
		{name: "link into this checkout's other layer is not another checkout", dest: filepath.Join(repo, "home/develop", rel)},
		{name: "link into a dir without config/base.toml", dest: filepath.Join(plain, "home/base", rel)},
		{name: "link to a different path", dest: filepath.Join(other, "home/develop/.config/other.fish")},
		{name: "link elsewhere", dest: "/etc/fish/config.fish"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			target := filepath.Join(home, rel)
			_ = os.Remove(target)
			if err := os.Symlink(tt.dest, target); err != nil {
				t.Fatal(err)
			}
			st := dotfiles.Inspect(home, links)[rel]
			if st.Checkout != tt.want || st.Dest != tt.dest {
				t.Errorf("Inspect() = %+v, want Checkout %q", st, tt.want)
			}
		})
	}
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}
