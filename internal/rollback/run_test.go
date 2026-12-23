package rollback_test

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Codenburg/cdots/internal/apply"
	"github.com/Codenburg/cdots/internal/config"
	"github.com/Codenburg/cdots/internal/dotfiles"
	"github.com/Codenburg/cdots/internal/probe"
	"github.com/Codenburg/cdots/internal/record"
	"github.com/Codenburg/cdots/internal/rollback"
)

// machine fakes the commands a rollback runs: PATH holds only fakes of sudo
// and flatpak that log their arguments. They act on the arguments in order
// (what is done is gone from the queries) and fail at the first one in fails.
type machine struct {
	t     *testing.T
	dir   string
	rec   *apply.Recorder
	facts rollback.Facts
}

const fakeCommand = `#!/bin/sh
echo "${0##*/} $*" >>"$FAKE/log"
for arg; do
  while read -r bad; do [ "$arg" != "$bad" ] || exit 1; done <"$FAKE/fails"
  echo "$arg" >>"$FAKE/done"
done
`

func newMachine(t *testing.T, distro string, fails ...string) *machine {
	t.Helper()
	dir := t.TempDir()
	m := &machine{t: t, dir: dir}
	m.write("fake/fails", strings.Join(fails, "\n")+"\n")
	m.write("fake/log", "")
	m.write("fake/done", "")
	for _, name := range []string{"sudo", "flatpak"} {
		m.write("fake/bin/"+name, fakeCommand)
		if err := os.Chmod(filepath.Join(dir, "fake/bin", name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir+"/fake/bin")
	t.Setenv("FAKE", dir+"/fake")
	m.facts = rollback.Facts{Distro: distro, Host: "box", Dir: dir + "/repo", Home: dir + "/home", StateHome: dir + "/state", User: "me",
		Installed: map[string]bool{}, Dependents: map[string][]string{}, Chsh: true}
	m.rec = &apply.Recorder{Record: &record.Record{}, StateHome: m.facts.StateHome}
	m.rec.Installed = func() ([]string, error) {
		var names []string
		for name := range m.facts.Installed {
			if !slices.Contains(m.lines("fake/done"), name) {
				names = append(names, name)
			}
		}
		return names, nil
	}
	return m
}

func (m *machine) write(rel, content string) {
	m.t.Helper()
	if err := dotfiles.WriteFile(filepath.Join(m.dir, rel), content, 0o644); err != nil {
		m.t.Fatal(err)
	}
}

func (m *machine) symlink(dest, rel string) {
	m.t.Helper()
	path := filepath.Join(m.dir, rel)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		m.t.Fatal(err)
	}
	if err := os.Symlink(dest, path); err != nil {
		m.t.Fatal(err)
	}
}

func (m *machine) remove(rel string) {
	m.t.Helper()
	if err := os.Remove(filepath.Join(m.dir, rel)); err != nil {
		m.t.Fatal(err)
	}
}

func (m *machine) checkGone(rel string) {
	m.t.Helper()
	if _, err := os.Lstat(filepath.Join(m.dir, rel)); !os.IsNotExist(err) {
		m.t.Errorf("%s is still there (%v)", rel, err)
	}
}

func (m *machine) read(rel string) string {
	m.t.Helper()
	data, err := os.ReadFile(filepath.Join(m.dir, rel))
	if err != nil {
		m.t.Error(err)
	}
	return string(data)
}

func (m *machine) lines(rel string) []string {
	return strings.FieldsFunc(m.read(rel), func(r rune) bool { return r == '\n' })
}

func (m *machine) apps() ([]probe.App, error) {
	gone := func(a probe.App) bool { return slices.Contains(m.lines("fake/done"), a.ID) }
	return slices.DeleteFunc(slices.Clone(m.facts.Apps), gone), nil
}

func (m *machine) plan(s rollback.Scope, entries ...record.Entry) rollback.Plan {
	m.rec.Record.Entries = entries
	m.facts.Inspect(entries)
	return rollback.Build(m.rec.Record, s, m.facts)
}

func (m *machine) run(p rollback.Plan) (failed []string, stderr string) {
	m.t.Helper()
	var errs bytes.Buffer
	steps, err := rollback.Run(p, m.rec, m.apps, strings.NewReader(""), io.Discard, &errs)
	if err != nil {
		m.t.Fatal(err)
	}
	for _, s := range steps {
		failed = append(failed, s.Name)
	}
	return failed, errs.String()
}

// saved returns "kind name" of the entries on disk.
func (m *machine) saved() []string {
	m.t.Helper()
	rec, err := record.Load(m.facts.StateHome, m.dir, "box")
	if err != nil {
		m.t.Fatal(err)
	}
	var out []string
	for _, e := range rec.Entries {
		out = append(out, e.Kind+" "+e.Name)
	}
	return out
}

// Packages go in one command per distro that takes nothing else along, the
// ones fewest others need first.
func TestRun_PackageCommand(t *testing.T) {
	for distro, want := range map[string]string{
		"cachyos": "sudo pacman -R --noconfirm zed nodejs ada",
		"fedora":  "sudo rpm -e zed nodejs ada",
		"mint":    "sudo env DEBIAN_FRONTEND=noninteractive dpkg -r zed nodejs ada",
	} {
		t.Run(distro, func(t *testing.T) {
			m := newMachine(t, distro)
			m.facts.Installed = set("ada", "nodejs", "zed", "git")
			m.facts.Dependents = map[string][]string{"ada": {"nodejs", "zed"}, "nodejs": {"zed"}}
			failed, _ := m.run(m.plan(rollback.Scope{}, pkg("ada", "zed"), pkg("nodejs", "zed"), pkg("zed"), had("package", "git"), pkg("gone")))
			equal(t, "failed", failed, nil)
			equal(t, "commands", m.lines("fake/log"), []string{"sudo -v", want})
			equal(t, "entries", m.saved(), []string{"package git"})
		})
	}
}

// A batch that fails is retried name by name; only what is gone leaves the
// record, the other steps run, and another run retries what is left.
func TestRun_PartlyFailed(t *testing.T) {
	m := newMachine(t, "cachyos", "etcher")
	m.symlink(m.dir+"/repo/home/base/.vimrc", "home/.vimrc")
	m.facts.Installed = set("etcher", "zed")
	failed, stderr := m.run(m.plan(rollback.Scope{}, pkg("etcher"), pkg("zed"), record.Entry{Kind: record.KindLink, Name: "~/.vimrc"}))
	equal(t, "failed", failed, []string{"remove package etcher"})
	equal(t, "commands", m.lines("fake/log"), []string{"sudo -v", "sudo pacman -R --noconfirm etcher zed",
		"sudo pacman -R --noconfirm etcher", "sudo pacman -R --noconfirm zed"})
	equal(t, "entries", m.saved(), []string{"package etcher"})
	if !strings.Contains(stderr, `step "remove package etcher" failed`) {
		t.Errorf("stderr = %q", stderr)
	}
	m.checkGone("home/.vimrc")

	m.write("fake/fails", "")
	failed, _ = m.run(m.plan(rollback.Scope{}, m.rec.Record.Entries...))
	equal(t, "failed", failed, nil)
	equal(t, "entries", m.saved(), nil)
}

// Without sudo its steps are skipped and stay recorded; the others run.
func TestRun_SudoFailed(t *testing.T) {
	m := newMachine(t, "cachyos", "-v")
	m.facts.Installed = set("zed")
	m.facts.Flatpak, m.facts.Apps = true, []probe.App{{ID: "org.a", User: true}}
	failed, _ := m.run(m.plan(rollback.Scope{}, pkg("zed"), app("org.a")))
	equal(t, "failed", failed, []string{"remove package zed"})
	equal(t, "commands", m.lines("fake/log"), []string{"flatpak uninstall --user -y --noninteractive org.a", "sudo -v"})
	equal(t, "entries", m.saved(), []string{"package zed"})
}

func TestRun_Flatpak(t *testing.T) {
	const uninstall = "flatpak uninstall --user -y --noninteractive "
	for _, tt := range []struct {
		name            string
		fails           []string
		others          []probe.App
		commands        []string
		failed, entries []string
	}{
		{
			name: "apps, runtimes and remote go before flatpak",
			commands: []string{uninstall + "org.a org.b", uninstall + "--unused",
				"flatpak remote-delete --user flathub", "sudo -v", "sudo pacman -R --noconfirm flatpak zed ostree"},
		},
		{
			name:     "an app that stays keeps the remote, the runtimes entry and flatpak",
			others:   []probe.App{{ID: "org.mine", User: true}},
			commands: []string{uninstall + "org.a org.b", uninstall + "--unused", "sudo -v", "sudo pacman -R --noconfirm zed"},
			entries:  []string{"package flatpak", "package ostree", "remote flathub", "runtimes runtimes"},
		},
		{
			name:  "an app that fails to go keeps the same in this run",
			fails: []string{"org.b"},
			commands: []string{uninstall + "org.a org.b", uninstall + "org.b", uninstall + "--unused",
				"sudo -v", "sudo pacman -R --noconfirm zed"},
			failed:  []string{"remove flatpak org.b"},
			entries: []string{"package flatpak", "package ostree", "remote flathub", "runtimes runtimes", "flatpak org.b"},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			m := newMachine(t, "cachyos", tt.fails...)
			m.facts.Installed = set("flatpak", "ostree", "zed")
			m.facts.Flatpak, m.facts.Flathub, m.facts.Runtimes = true, true, true
			m.facts.Apps = append([]probe.App{{ID: "org.a", User: true}, {ID: "org.b", User: true}}, tt.others...)
			m.facts.Dependents = map[string][]string{"ostree": {"flatpak"}}
			failed, _ := m.run(m.plan(rollback.Scope{}, pkg("flatpak"), pkg("ostree", "flatpak"), pkg("zed"),
				record.Entry{Kind: record.KindRemote, Name: "flathub"}, record.Entry{Kind: record.KindRuntimes, Name: "runtimes"}, app("org.a"), app("org.b")))
			equal(t, "failed", failed, tt.failed)
			equal(t, "commands", m.lines("fake/log"), tt.commands)
			equal(t, "entries", m.saved(), tt.entries)
		})
	}
}

func TestRun_Shell(t *testing.T) {
	for _, tt := range []struct {
		name                      string
		chsh                      bool
		fails                     []string
		commands, failed, entries []string
	}{
		{
			name: "restored before its package goes", chsh: true,
			commands: []string{"sudo -v", "sudo chsh -s /bin/sh me", "sudo pacman -R --noconfirm fish zed less"},
		},
		{
			name:     "usermod where chsh is missing",
			commands: []string{"sudo -v", "sudo usermod -s /bin/sh me", "sudo pacman -R --noconfirm fish zed less"},
		},
		{
			name: "not restored: its package and what came with it stay in this run", chsh: true, fails: []string{"/bin/sh"},
			commands: []string{"sudo -v", "sudo chsh -s /bin/sh me", "sudo pacman -R --noconfirm zed"},
			failed:   []string{"restore login shell /bin/sh"},
			entries:  []string{"package fish", "package less", "script fish-shell"},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			m := newMachine(t, "cachyos", tt.fails...)
			m.facts.Installed = set("fish", "zed", "less")
			m.facts.Shell, m.facts.Chsh = "/usr/bin/fish", tt.chsh
			failed, _ := m.run(m.plan(rollback.Scope{}, pkg("fish"), pkg("zed"), pkg("less", "fish"), record.Entry{Kind: record.KindScript, Name: "fish-shell", Shell: "/bin/sh"}))
			equal(t, "failed", failed, tt.failed)
			equal(t, "commands", m.lines("fake/log"), tt.commands)
			equal(t, "entries", m.saved(), tt.entries)
		})
	}
}

// S10: an original is copied back as it was and stays in the backup dir too.
func TestRun_KeepsTheOriginals(t *testing.T) {
	m := newMachine(t, "cachyos")
	from := "state/cdots/backup/" + backup + "/"
	m.write(from+".script", "original")
	m.symlink("dotfiles/vimrc", from+".vimrc")
	old := time.Date(2026, 12, 3, 10, 24, 0, 0, time.UTC)
	if err := errors.Join(os.Chmod(filepath.Join(m.dir, from, ".script"), 0o700), os.Chtimes(filepath.Join(m.dir, from, ".script"), old, old)); err != nil {
		t.Fatal(err)
	}
	var entries []record.Entry
	for _, name := range []string{".script", ".vimrc"} {
		m.write("repo/home/base/"+name, "cdots")
		m.symlink(m.dir+"/repo/home/base/"+name, "home/"+name)
		entries = append(entries, record.Entry{Kind: record.KindLink, Name: "~/" + name, Backup: backup})
	}
	failed, stderr := m.run(m.plan(rollback.Scope{}, entries...))
	if len(failed) > 0 {
		t.Fatalf("failed = %q: %s", failed, stderr)
	}
	for _, dir := range []string{"home/", from} {
		if got := m.read(dir + ".script"); got != "original" {
			t.Errorf("%s.script = %q", dir, got)
		}
		info, err := os.Lstat(filepath.Join(m.dir, dir, ".script"))
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode() != 0o700 || !info.ModTime().Equal(old) {
			t.Errorf("%s.script: %v %v, want its mode and date", dir, info.Mode(), info.ModTime())
		}
		if dest, err := os.Readlink(filepath.Join(m.dir, dir, ".vimrc")); dest != "dotfiles/vimrc" {
			t.Errorf("%s.vimrc -> %q (%v)", dir, dest, err)
		}
	}
	// Two files, not one with two names: editing one must not change the other.
	if err := os.WriteFile(filepath.Join(m.dir, "home/.script"), []byte("edited"), 0o700); err != nil {
		t.Fatal(err)
	}
	if got := m.read(from + ".script"); got != "original" {
		t.Errorf("the safe copy changed to %q", got)
	}
	left, err := filepath.Glob(filepath.Join(m.dir, "home", ".*-*"))
	if err != nil || len(left) > 0 {
		t.Errorf("temp files left: %q (%v)", left, err)
	}
}

// The original comes back over the link; a target the user changed after the
// plan is not touched and stays recorded.
func TestRun_Targets(t *testing.T) {
	m := newMachine(t, "cachyos")
	for _, name := range []string{".a", ".b", ".c", ".d"} {
		m.write("repo/home/base/"+name, "cdots")
		m.write("state/cdots/backup/"+backup+"/"+name, "original "+name)
		if name != ".d" {
			m.symlink(m.dir+"/repo/home/base/"+name, "home/"+name)
		}
	}
	entry := func(name, from string) record.Entry {
		return record.Entry{Kind: record.KindLink, Name: "~/" + name, Backup: from}
	}
	p := m.plan(rollback.Scope{}, entry(".a", backup), entry(".b", ""), entry(".c", backup), entry(".d", backup))
	m.remove("home/.c")
	m.write("home/.c", "mine")

	failed, stderr := m.run(p)
	equal(t, "failed", failed, []string{"restore ~/.c"})
	if !strings.Contains(stderr, "changed since the plan, left untouched") {
		t.Errorf("stderr = %q", stderr)
	}
	for name, want := range map[string]string{"home/.a": "original .a", "home/.c": "mine", "home/.d": "original .d", "repo/home/base/.a": "cdots"} {
		if got := m.read(name); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
	m.checkGone("home/.b")
	equal(t, "entries", m.saved(), []string{"link ~/.c"})
}

// Script paths: $HOME in process, the rest through sudo; a symlink the user
// repoints after the plan stays, with its entry.
func TestRun_Paths(t *testing.T) {
	m := newMachine(t, "fedora")
	home, outside := m.facts.Home, m.dir+"/etc/tool.repo"
	m.write("home/.t/versions/1/tool", "")
	m.write("home/mine", "mine")
	m.write("etc/tool.repo", "")
	m.symlink("versions/1", "home/.t/current")
	m.symlink("versions/1/tool", "home/.t/bin")
	other := record.Entry{Kind: record.KindScript, Name: "other", Paths: []string{home + "/.t/bin"}}
	p := m.plan(rollback.Scope{}, record.Entry{Kind: record.KindScript, Name: "tool",
		Paths: []string{home + "/.t/versions", home + "/.t/current", home + "/.t/gone", outside}}, other)
	m.remove("home/.t/bin")
	m.symlink(home+"/mine", "home/.t/bin")

	failed, _ := m.run(p)
	equal(t, "failed", failed, []string{"remove what other created"})
	equal(t, "commands", m.lines("fake/log"), []string{"sudo -v", "sudo rm -rf -- " + outside})
	m.checkGone("home/.t/versions")
	m.checkGone("home/.t/current")
	if got := m.read("home/.t/bin"); got != "mine" {
		t.Errorf("the user's symlink reads %q", got)
	}
	// The fake sudo removes nothing, so that path stays recorded.
	want := []record.Entry{{Kind: record.KindScript, Name: "tool", Paths: []string{outside}}, other}
	if !reflect.DeepEqual(m.rec.Record.Entries, want) {
		t.Errorf("entries = %+v\nwant %+v", m.rec.Record.Entries, want)
	}
}

// A script that only installed packages is undone when they are gone.
func TestRun_ScriptPackages(t *testing.T) {
	m := newMachine(t, "mint")
	m.facts.Installed = set("balena-etcher")
	m.run(m.plan(rollback.Scope{}, record.Entry{Kind: record.KindScript, Name: "etcher"},
		record.Entry{Kind: record.KindPackage, Name: "balena-etcher", For: []string{"etcher"}, Explicit: true}))
	equal(t, "entries", m.saved(), nil)
}

func TestRun_HostFile(t *testing.T) {
	const host = "# mine\ndisplay = \"small\"\nroles = [\"desktop\", \"develop\"]\n"
	const skip = "skip = [\"flashrom\"]\n"
	for _, tt := range []struct {
		name, role string
		since      string // the host file when it runs
		want       string
		failed     []string
	}{
		{"one role", "develop", host, "# mine\ndisplay = \"small\"\nroles = [\"desktop\"]\n", nil},
		{"everything", "", host, "# mine\ndisplay = \"small\"\nroles = []\n", nil},
		{"changed since the plan", "", "roles = [\"desktop\"]\n", "roles = [\"desktop\"]\n", []string{"update the host file"}},
		{"it would no longer load", "", host + skip, host + skip, []string{"update the host file"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			m := newMachine(t, "cachyos")
			for name, content := range map[string]string{
				"base.toml": "", "cachyos.toml": "", "roles/desktop.toml": "packages = [\"flashrom\"]\n", "roles/develop.toml": "", "hosts/box.toml": tt.since,
			} {
				m.write("repo/config/"+name, content)
			}
			failed, _ := m.run(m.plan(rollback.Scope{Role: tt.role, Roles: []string{"desktop", "develop"}}, had("package", "git")))
			equal(t, "failed", failed, tt.failed)
			if got := m.read("repo/config/hosts/box.toml"); got != tt.want {
				t.Errorf("host file = %q, want %q", got, tt.want)
			}
			if _, err := config.Load(m.facts.Dir, "cachyos", "box"); err != nil {
				t.Errorf("the host file does not load: %v", err)
			}
			equal(t, "entries", m.saved(), []string{"package git"})
		})
	}
}

// The record must be writable before anything is removed.
func TestRun_Unrecordable(t *testing.T) {
	m := newMachine(t, "cachyos")
	m.facts.Installed = set("zed")
	p := m.plan(rollback.Scope{}, pkg("zed"))
	m.write("state/cdots/installed.json/x", "")
	if _, err := rollback.Run(p, m.rec, m.apps, strings.NewReader(""), io.Discard, io.Discard); err == nil {
		t.Error("Run() with an unwritable record: no error")
	}
	equal(t, "commands", m.lines("fake/log"), nil)
}
