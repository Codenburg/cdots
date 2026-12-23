package main

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/Codenburg/cdots/internal/config"
	"github.com/Codenburg/cdots/internal/dotfiles"
	"github.com/Codenburg/cdots/internal/probe"
	"github.com/Codenburg/cdots/internal/record"
	"github.com/Codenburg/cdots/internal/tui"
)

// rollbackBox is a machine in a temp dir with the desktop role applied: its
// .vimrc is linked over an original. No command runs: PATH is empty.
func rollbackBox(t *testing.T) (r *rollbacks, root string) {
	t.Helper()
	root = t.TempDir()
	repo, home, state := root+"/repo", root+"/home", root+"/state"
	for path, content := range map[string]string{
		repo + "/config/base.toml":                "packages = [\"git\"]\n",
		repo + "/config/cachyos.toml":             "",
		repo + "/config/roles/desktop.toml":       "",
		repo + "/config/roles/develop.toml":       "packages = [\"zed\"]\n",
		repo + "/config/hosts/box.toml":           "roles = [\"desktop\"]\n",
		repo + "/home/desktop/.vimrc":             "cdots",
		state + "/cdots/backup/20270101/.vimrc":   "original",
		state + "/cdots/installed.json":           `{"entries": [{"kind": "package", "name": "git", "had": true}, {"kind": "link", "name": "~/.vimrc", "backup": "20270101"}]}`,
		home + "/.config/mine":                    "",
		repo + "/config/installed/other-box.json": "{}",
	} {
		if err := dotfiles.WriteFile(path, content, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(repo+"/home/desktop/.vimrc", home+"/.vimrc"); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", "")
	t.Setenv("XDG_STATE_HOME", state)
	cfg, err := config.Load(repo, "cachyos", "box")
	if err != nil {
		t.Fatal(err)
	}
	if r, err = newRollbacks(cfg, home); err != nil {
		t.Fatal(err)
	}
	r.facts.Installed = map[string]bool{"git": true}
	r.facts.Inspect(r.inspected())
	r.apps = func() ([]probe.App, error) { return nil, nil }
	return r, root
}

// tree is every path under root with what it holds.
func tree(t *testing.T, root string) map[string]string {
	t.Helper()
	files := map[string]string{}
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		if dest, err := os.Readlink(path); err == nil {
			files[path] = "-> " + dest
			return nil
		}
		data, err := os.ReadFile(path)
		files[path] = string(data)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

// The plan is printed, then one question: only y or yes goes on, and anything
// else changes nothing. --dry-run asks nothing and --yes neither.
func TestRollbacks_Run(t *testing.T) {
	const question = "Roll back? [y/N] "
	for _, tt := range []struct {
		name         string
		opts         rollbackOptions
		stdin        string
		asks, undoes bool
		err          string
	}{
		{name: "y", stdin: "y\n", asks: true, undoes: true},
		{name: "yes", stdin: "yes\n", asks: true, undoes: true},
		{name: "n", stdin: "n\ny\n", asks: true, err: "cancelled, nothing changed"},
		{name: "enter", stdin: "\n", asks: true, err: "cancelled, nothing changed"},
		{name: "something else", stdin: "yep\n", asks: true, err: "cancelled, nothing changed"},
		{name: "end of input", asks: true, err: "cancelled, nothing changed"},
		{name: "dry run", opts: rollbackOptions{dryRun: true}, stdin: "y\n"},
		{name: "dry run with --yes", opts: rollbackOptions{dryRun: true, yes: true}},
		{name: "--yes", opts: rollbackOptions{yes: true}, undoes: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			r, root := rollbackBox(t)
			before := tree(t, root)
			var out bytes.Buffer
			err := r.run(tt.opts, strings.NewReader(tt.stdin), &out, io.Discard)
			if got := errText(err); got != tt.err {
				t.Errorf("error = %q, want %q", got, tt.err)
			}
			if !strings.Contains(out.String(), "Rollback of everything on box\n") || !strings.Contains(out.String(), "Restore (1)\n") {
				t.Errorf("no plan in the output:\n%s", out.String())
			}
			if got := strings.Count(out.String(), question); got != map[bool]int{true: 1}[tt.asks] {
				t.Errorf("asked %d times, want %v:\n%s", got, tt.asks, out.String())
			}
			after := tree(t, root)
			if !tt.undoes {
				if !reflect.DeepEqual(after, before) {
					t.Errorf("files changed:\n%v\nwas\n%v", after, before)
				}
				return
			}
			if got := after[root+"/home/.vimrc"]; got != "original" {
				t.Errorf(".vimrc = %q, want the original", got)
			}
			if got := after[root+"/repo/config/hosts/box.toml"]; got != "roles = []\n" {
				t.Errorf("host file = %q", got)
			}
			rec, err := record.Load(root+"/state", root+"/repo", "box")
			if want := []record.Entry{{Kind: "package", Name: "git", Had: true}}; err != nil || !reflect.DeepEqual(rec.Entries, want) {
				t.Errorf("entries = %+v, %v; want %+v", rec, err, want)
			}
		})
	}
}

func errText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// A failed step makes the command fail, is listed, and stays recorded.
func TestRollbacks_RunFailed(t *testing.T) {
	r, root := rollbackBox(t)
	host := root + "/repo/config/hosts/box.toml"
	if err := dotfiles.WriteFile(host, "roles = [\"develop\"]\n", 0o644); err != nil {
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	err := r.run(rollbackOptions{yes: true}, strings.NewReader(""), io.Discard, &stderr)
	if got := errText(err); got != "rollback: 1 failed (listed above); run it again to retry what is left" {
		t.Errorf("error = %q", got)
	}
	if !strings.HasSuffix(stderr.String(), "\nfailed (1):\n  update the host file\n") {
		t.Errorf("stderr = %q", stderr.String())
	}
	if got, want := reportOf(err), (tui.Report{Failed: []tui.Failure{{Verb: "update", Name: "the host file"}}}); !reflect.DeepEqual(got, want) {
		t.Errorf("report = %+v, want %+v", got, want)
	}
}

func TestRollbacks_RunNothing(t *testing.T) {
	r, root := rollbackBox(t)
	before := tree(t, root)
	var out bytes.Buffer
	if err := r.run(rollbackOptions{role: "develop"}, strings.NewReader("y\n"), &out, io.Discard); err != nil {
		t.Errorf("error = %v", err)
	}
	if !strings.HasSuffix(out.String(), "\nnothing to undo\n") || strings.Contains(out.String(), "Roll back?") {
		t.Errorf("output:\n%s", out.String())
	}
	if after := tree(t, root); !reflect.DeepEqual(after, before) {
		t.Errorf("files changed:\n%v\nwas\n%v", after, before)
	}
}

// One load plans every scope, and lists the roles with something recorded.
func TestRollbacks_Plan(t *testing.T) {
	r, _ := rollbackBox(t)
	if got := r.recorded(); !reflect.DeepEqual(got, []string{"desktop"}) {
		t.Errorf("recorded() = %q, want desktop", got)
	}
	p, err := r.plan("desktop")
	if err != nil || len(p.Restore) != 1 || p.Restore[0].Name != "~/.vimrc" || len(p.Keep) != 0 {
		t.Errorf("plan(desktop) = %+v, %v", p, err)
	}
	if _, err := r.plan("nope"); errText(err) != `unknown role "nope" (roles: desktop, develop)` {
		t.Errorf("plan(nope) = %v", err)
	}
}

// The TUI gets everything first, then the roles with something recorded; a
// scope that cannot be planned is an error.
func TestRollbacks_Plans(t *testing.T) {
	r, root := rollbackBox(t)
	before := tree(t, root)
	plans, err := r.plans()
	var roles []string
	for _, p := range plans {
		roles = append(roles, p.Role)
	}
	if err != nil || !reflect.DeepEqual(roles, []string{"", "desktop"}) || plans[0].Empty() || plans[1].Empty() {
		t.Errorf("plans() = %+v, %v; want everything and desktop", plans, err)
	}
	if after := tree(t, root); !reflect.DeepEqual(after, before) {
		t.Errorf("files changed:\n%v\nwas\n%v", after, before)
	}
	r.layerErr = map[string]error{"base": errors.New("home/base: permission denied")}
	if plans, err := r.plans(); errText(err) != "home/base: permission denied" || plans != nil {
		t.Errorf("plans() = %+v, %v; want the error", plans, err)
	}
}

// The TUI's command is what the CLI reads as the confirmed scope.
func TestRollbackArgv(t *testing.T) {
	for role, want := range map[string][]string{
		"develop": {"/bin/cdots", "rollback", "develop", "--yes", "--dir", "/repo"},
		"":        {"/bin/cdots", "rollback", "--yes", "--dir", "/repo"},
	} {
		got := rollbackArgv("/bin/cdots", "/repo", role)
		if !reflect.DeepEqual(got, want) {
			t.Errorf("rollbackArgv(%q) = %q, want %q", role, got, want)
			continue
		}
		if o, err := parseRollback(got[2:]); err != nil || o != (rollbackOptions{role: role, dir: "/repo", yes: true}) {
			t.Errorf("parseRollback(%q) = %+v, %v", got[2:], o, err)
		}
	}
}

// Bootstrap's list counts for the plan, and is only read for it.
func TestNewRollbacks_Bootstrap(t *testing.T) {
	r, root := rollbackBox(t)
	list := root + "/state/cdots/bootstrap-packages"
	if err := dotfiles.WriteFile(list, "go\n", 0o644); err != nil {
		t.Fatal(err)
	}
	bin := root + "/bin/pacman"
	if err := dotfiles.WriteFile(bin, "#!/bin/sh\necho go\n", 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", root+"/bin")
	before := tree(t, root)
	r, err := newRollbacks(r.cfg, root+"/home")
	if err != nil {
		t.Fatal(err)
	}
	if e := r.rec.Record.Get(record.KindPackage, "go"); e == nil || e.Had {
		t.Errorf("go = %+v, want an owned entry", e)
	}
	if after := tree(t, root); !reflect.DeepEqual(after, before) {
		t.Errorf("files changed:\n%v\nwas\n%v", after, before)
	}
}

// The role may come before, between or after the flags; an empty one must not
// mean everything.
func TestParseRollback(t *testing.T) {
	for _, tt := range []struct {
		args string
		want rollbackOptions
		err  string
	}{
		{"", rollbackOptions{}, ""},
		{"develop --dry-run", rollbackOptions{role: "develop", dryRun: true}, ""},
		{"--yes develop --dir /x", rollbackOptions{role: "develop", yes: true, dir: "/x"}, ""},
		{"--dry-run", rollbackOptions{dryRun: true}, ""},
		{"develop desktop", rollbackOptions{}, `unexpected argument "desktop"`},
		{"develop --dry-run desktop", rollbackOptions{}, `unexpected argument "desktop"`},
		{"--nope", rollbackOptions{}, "flag provided but not defined: -nope"},
	} {
		got, err := parseRollback(strings.Fields(tt.args))
		if errText(err) != tt.err || err == nil && got != tt.want {
			t.Errorf("parseRollback(%q) = %+v, %v; want %+v, %s", tt.args, got, err, tt.want, tt.err)
		}
	}
	if _, err := parseRollback([]string{""}); errText(err) != "empty role name (leave it out to roll back everything)" {
		t.Errorf(`parseRollback("") = %v`, err)
	}
}
