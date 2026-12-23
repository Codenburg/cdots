package apply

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

	"github.com/Codenburg/cdots/internal/dotfiles"
	"github.com/Codenburg/cdots/internal/plan"
	"github.com/Codenburg/cdots/internal/record"
)

const runName = "20270101-120000"

// machine is what the recorder's queries see; steps change it.
type machine struct {
	installed  []string
	explicit   []string
	dependents map[string][]string
	facts      plan.Facts
	runtimes   bool
	paths      []string
	packages   []string // what the script says it installs
	shell      string
	queryErr   error // of the installed names query
}

func (m *machine) recorder(t *testing.T, entries ...record.Entry) *Recorder {
	t.Helper()
	state := t.TempDir()
	return &Recorder{
		Record:     &record.Record{Entries: entries},
		StateHome:  state,
		Upgrades:   true,
		Backup:     filepath.Join(state, "cdots", "backup", runName),
		Installed:  func() ([]string, error) { return slices.Clone(m.installed), m.queryErr },
		Explicit:   func() ([]string, error) { return m.explicit, nil },
		Dependents: func(name string) ([]string, error) { return m.dependents[name], nil },
		Probe:      func([]plan.Item) (*plan.Facts, error) { return &m.facts, nil },
		Runtimes:   func() (bool, error) { return m.runtimes, nil },
		Paths:      func(string) ([]string, error) { return m.paths, nil },
		Packages:   func(string) ([]string, error) { return m.packages, nil },
		Shell:      func() (string, error) { return m.shell, nil },
	}
}

// saved returns the entries on disk.
func saved(t *testing.T, r *Recorder) []record.Entry {
	t.Helper()
	rec, err := record.Load(r.StateHome, t.TempDir(), "box")
	if err != nil {
		t.Fatal(err)
	}
	return rec.Entries
}

func checkEntries(t *testing.T, got, want []record.Entry) {
	t.Helper()
	if len(got) == 0 && len(want) == 0 {
		return
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("entries =\n%+v\nwant\n%+v", got, want)
	}
}

func pkg(name string, forItems ...string) record.Entry {
	return record.Entry{Kind: record.KindPackage, Name: name, For: forItems}
}

func had(kind, name string) record.Entry { return record.Entry{Kind: kind, Name: name, Had: true} }

func script(name string) Step {
	return Step{Name: "script " + name, Items: []plan.Item{{Kind: "script", Name: name, Status: plan.StatusInstall}}}
}

// S1: what is there when cdots first sees it is had, once and for good.
func TestRecorder_Start(t *testing.T) {
	m := &machine{}
	r := m.recorder(t, pkg("flashrom"), had(record.KindPackage, "localsend"))
	err := r.Start([]plan.Item{
		{Kind: "pacman", Name: "git", Status: plan.StatusOK},
		{Kind: "aur", Name: "herdr-bin", Status: plan.StatusOK},
		{Kind: "pacman", Name: "flashrom", Status: plan.StatusOK},
		{Kind: "pacman", Name: "localsend", Status: plan.StatusInstall},
		{Kind: "pacman", Name: "zed", Status: plan.StatusInstall},
		{Kind: "remote", Name: "flathub", Status: plan.StatusOK},
		{Kind: "flatpak", Name: "org.x.App", Status: plan.StatusOK},
		{Kind: "script", Name: "fnm", Status: plan.StatusOK},
		{Kind: "link", Name: "~/.bashrc", Status: plan.StatusOK},
		{Kind: "file", Name: "~/.config/alacritty/local.toml", Status: plan.StatusOK},
	})
	if err != nil {
		t.Fatal(err)
	}
	checkEntries(t, saved(t, r), []record.Entry{
		pkg("flashrom"), had(record.KindPackage, "localsend"), had(record.KindPackage, "git"), had(record.KindPackage, "herdr-bin"),
		had(record.KindRemote, "flathub"), had(record.KindFlatpak, "org.x.App"), had(record.KindScript, "fnm"),
	})
}

// A record that cannot be written stops apply before it installs anything.
func TestRecorder_StartUnwritable(t *testing.T) {
	r := (&machine{}).recorder(t)
	if err := os.MkdirAll(filepath.Join(r.StateHome, "cdots", "installed.json"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := r.Start(nil); err == nil || !strings.HasPrefix(err.Error(), "write install record: ") {
		t.Errorf("Start() = %v, want a write error", err)
	}
}

// bootstrap.sh's list: the git/go it asked for are owned, what they need goes
// with them, the rest came with the system upgrade it ran, even when marked
// explicit (pacman's replacements keep the reason of what they replace).
func TestRecorder_StartImportsBootstrap(t *testing.T) {
	m := &machine{
		installed:  []string{"bash", "git", "go", "perl-error", "newlib", "replacement"},
		explicit:   []string{"bash", "git", "go", "replacement"},
		dependents: map[string][]string{"perl-error": {"git"}, "newlib": {"bash"}},
	}
	r := m.recorder(t, had(record.KindPackage, "go"))
	list := filepath.Join(r.StateHome, "cdots", "bootstrap-packages")
	if err := os.MkdirAll(filepath.Dir(list), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(list, []byte("git\ngo\nnewlib\nperl-error\nreplacement\nremoved-since\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	items := []plan.Item{{Kind: "pacman", Name: "git", Status: plan.StatusOK}}

	m.queryErr = errors.New("pacman -Qq: exit status 1")
	if err := r.Start(items); err == nil {
		t.Error("Start() with a failed query: no error")
	}
	if _, err := os.Stat(list); err != nil {
		t.Errorf("the list was not kept for the next run: %v", err)
	}

	m.queryErr = nil
	if err := r.Start(items); err != nil {
		t.Fatal(err)
	}
	checkEntries(t, saved(t, r), []record.Entry{had(record.KindPackage, "go"), pkg("git"), pkg("perl-error", "git")})
	if _, err := os.Stat(list); !os.IsNotExist(err) {
		t.Errorf("the imported list is still there (%v)", err)
	}
}

// Each case runs one step: what it changes on the machine, how it ends, and
// the entries it leaves.
func TestRecorder_Step(t *testing.T) {
	failed := errors.New("exit status 1")
	pacman := func(names ...string) Step { return batchStep("pacman", names) }
	flatpak := func(names ...string) Step { return batchStep("flatpak", names) }
	flatpakEntry := func(id string) record.Entry { return record.Entry{Kind: record.KindFlatpak, Name: id} }
	runtimes := record.Entry{Kind: record.KindRuntimes, Name: "runtimes"}
	scriptEntry := record.Entry{Kind: record.KindScript, Name: "tool"}

	tests := []struct {
		name    string
		entries []record.Entry
		machine machine
		step    Step
		run     func(*machine)
		err     error
		want    []record.Entry
	}{
		{
			name: "installed package is owned",
			step: pacman("zed"),
			run:  func(m *machine) { m.installed = append(m.installed, "zed") },
			want: []record.Entry{pkg("zed")},
		},
		{
			name:    "had stays had and owned stays owned when reinstalled",
			entries: []record.Entry{had(record.KindPackage, "localsend"), pkg("brave-bin")},
			step:    pacman("localsend", "brave-bin"),
			run:     func(m *machine) { m.installed = append(m.installed, "localsend", "brave-bin") },
			want:    []record.Entry{had(record.KindPackage, "localsend"), pkg("brave-bin")},
		},
		{
			name:    "failed with nothing installed leaves no entry, older ones stay",
			entries: []record.Entry{pkg("brave-bin")},
			step:    pacman("brave-bin", "zed"),
			err:     failed,
			want:    []record.Entry{pkg("brave-bin")},
		},
		{
			name: "partly failed batch keeps what got installed",
			step: batchStep("aur", []string{"a", "b"}),
			run:  func(m *machine) { m.installed = append(m.installed, "a") },
			err:  failed,
			want: []record.Entry{pkg("a")},
		},
		{
			name: "pacman: only dependencies of owned items are recorded",
			entries: []record.Entry{
				had(record.KindPackage, "localsend"),
			},
			machine: machine{
				installed: []string{"bash", "old"},
				dependents: map[string][]string{
					"ada": {"nodejs", "zed"}, "shared": {"localsend", "zed"}, "libhad": {"localsend"}, "newlib": {"bash"},
				},
			},
			step: pacman("zed", "localsend"),
			run: func(m *machine) {
				m.installed = append(m.installed, "zed", "localsend", "ada", "shared", "libhad", "newlib")
			},
			want: []record.Entry{had(record.KindPackage, "localsend"), pkg("zed"), pkg("ada", "zed"), pkg("shared", "zed")},
		},
		{
			name: "aur: a new package nothing needs came with the step",
			step: batchStep("aur", []string{"balena-etcher"}),
			run:  func(m *machine) { m.installed = append(m.installed, "balena-etcher", "nvm") },
			want: []record.Entry{pkg("balena-etcher"), pkg("nvm", "balena-etcher")},
		},
		{
			name:    "aur: nothing is recorded for an item that was there before",
			entries: []record.Entry{had(record.KindPackage, "herdr-bin")},
			step:    batchStep("aur", []string{"herdr-bin"}),
			run:     func(m *machine) { m.installed = append(m.installed, "herdr-bin", "nvm") },
			want:    []record.Entry{had(record.KindPackage, "herdr-bin")},
		},
		{
			name:    "a dependency now installed as an item stands on its own",
			entries: []record.Entry{pkg("zed"), {Kind: record.KindPackage, Name: "nodejs", For: []string{"zed"}, Explicit: true}},
			step:    pacman("nodejs"),
			run:     func(m *machine) { m.installed = append(m.installed, "nodejs") },
			want:    []record.Entry{pkg("zed"), pkg("nodejs")},
		},
		{
			name: "script: the packages it says it installs and what they need, not the user's from another terminal",
			step: script("brave"),
			run: func(m *machine) {
				m.packages = []string{"brave-browser", "was-there"}
				m.installed = append(m.installed, "brave-browser", "keyring", "mine", "mine-lib")
				m.explicit = []string{"brave-browser", "mine"}
				m.dependents = map[string][]string{"keyring": {"brave-browser"}, "mine-lib": {"mine"}}
			},
			want: []record.Entry{
				{Kind: record.KindScript, Name: "brave"},
				{Kind: record.KindPackage, Name: "brave-browser", For: []string{"brave"}, Explicit: true},
				pkg("keyring", "brave"),
			},
		},
		{
			name:    "script: a changed login shell keeps the old one",
			machine: machine{shell: "/bin/bash"},
			step:    script("fish-shell"),
			run:     func(m *machine) { m.shell = "/usr/bin/fish" },
			want:    []record.Entry{{Kind: record.KindScript, Name: "fish-shell", Shell: "/bin/bash"}},
		},
		{
			name:    "script: an unchanged login shell is not recorded",
			machine: machine{shell: "/bin/bash"},
			step:    script("tool"),
			want:    []record.Entry{scriptEntry},
		},
		{
			name:    "script: the first login shell is kept when it changes again",
			entries: []record.Entry{{Kind: record.KindScript, Name: "fish-shell", Shell: "/bin/bash"}},
			machine: machine{shell: "/bin/zsh"},
			step:    script("fish-shell"),
			run:     func(m *machine) { m.shell = "/usr/bin/fish" },
			want:    []record.Entry{{Kind: record.KindScript, Name: "fish-shell", Shell: "/bin/bash"}},
		},
		{
			name:    "script there before cdots: nothing it does is recorded",
			entries: []record.Entry{had(record.KindScript, "fish-shell")},
			machine: machine{shell: "/bin/bash"},
			step:    script("fish-shell"),
			run:     func(m *machine) { m.shell = "/usr/bin/fish"; m.installed = append(m.installed, "x") },
			want:    []record.Entry{had(record.KindScript, "fish-shell")},
		},
		{
			name: "failed script that left nothing behind leaves no entry",
			step: script("tool"),
			run:  func(*machine) {},
			err:  failed,
		},
		{
			name: "failed script that installed a package is recorded with it",
			step: script("tool"),
			run: func(m *machine) {
				m.packages = []string{"x"}
				m.installed = append(m.installed, "x")
			},
			err:  failed,
			want: []record.Entry{scriptEntry, {Kind: record.KindPackage, Name: "x", For: []string{"tool"}, Explicit: true}},
		},
		{
			name: "failed script whose installed() passes is recorded",
			step: script("tool"),
			run:  func(m *machine) { m.facts.Scripts = map[string]bool{"tool": true} },
			err:  failed,
			want: []record.Entry{scriptEntry},
		},
		{
			name: "remote",
			step: Step{Items: []plan.Item{{Kind: "remote", Name: "flathub", Status: plan.StatusInstall}}},
			want: []record.Entry{{Kind: record.KindRemote, Name: "flathub"}},
		},
		{
			name: "failed remote",
			step: Step{Items: []plan.Item{{Kind: "remote", Name: "flathub", Status: plan.StatusInstall}}},
			err:  failed,
		},
		{
			name: "first flatpaks: the runtimes are cdots' too; a failed app is dropped",
			step: flatpak("org.x.A", "org.x.B"),
			run: func(m *machine) {
				m.runtimes = true
				m.facts.Flatpaks = map[string]bool{"org.x.A": true}
			},
			err:  failed,
			want: []record.Entry{flatpakEntry("org.x.A"), runtimes},
		},
		{
			name:    "runtimes there before the first flatpak are had",
			machine: machine{runtimes: true},
			step:    flatpak("org.x.A"),
			want:    []record.Entry{flatpakEntry("org.x.A"), had(record.KindRuntimes, "runtimes")},
		},
		{
			name:    "runtimes already recorded stay as they are",
			entries: []record.Entry{runtimes},
			machine: machine{runtimes: true},
			step:    flatpak("org.x.A"),
			want:    []record.Entry{runtimes, flatpakEntry("org.x.A")},
		},
		{
			name: "failed flatpak without runtimes leaves nothing",
			step: flatpak("org.x.A"),
			err:  failed,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := tt.machine
			r := m.recorder(t, tt.entries...)
			retry, err := r.step(tt.step, func(Step) (bool, error) {
				// An interrupted step is still known.
				onDisk := &record.Record{Entries: saved(t, r)}
				for _, it := range tt.step.Items {
					if onDisk.Get(record.Kind(it.Kind), it.Name) == nil {
						t.Errorf("%s has no saved entry while its step runs", it.Name)
					}
				}
				if tt.run != nil {
					tt.run(&m)
				}
				return tt.err != nil, tt.err
			})
			if err != tt.err || retry != (tt.err != nil) {
				t.Errorf("step() = %v, %v; want the step's own result", retry, err)
			}
			checkEntries(t, saved(t, r), tt.want)
		})
	}
}

// Only what a script creates is recorded, not what was already there.
func TestRecorder_ScriptPaths(t *testing.T) {
	dir := t.TempDir()
	at := func(name string) string { return filepath.Join(dir, name) }
	create := func(names ...string) {
		for _, n := range names {
			if err := os.WriteFile(at(n), nil, 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	create("before")
	m := &machine{paths: []string{at("before"), at("*")}}
	r := m.recorder(t)
	_, err := r.step(script("node"), func(Step) (bool, error) {
		create("v26")
		if err := os.Symlink(at("gone"), at("default")); err != nil {
			t.Fatal(err)
		}
		m.paths = []string{at("before"), at("v26"), at("default"), at("never")}
		return false, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []record.Entry{{Kind: record.KindScript, Name: "node", Paths: []string{at("v26"), at("default")}}}
	checkEntries(t, saved(t, r), want)

	// Reinstalled later: what it adds is cdots' too.
	if _, err := r.step(script("node"), func(Step) (bool, error) {
		create("v28")
		m.paths = append(m.paths, at("v28"))
		return false, nil
	}); err != nil {
		t.Fatal(err)
	}
	want[0].Paths = append(want[0].Paths, at("v28"))
	checkEntries(t, saved(t, r), want)
}

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func checkFile(t *testing.T, path, want string) {
	t.Helper()
	if data, err := os.ReadFile(path); err != nil || string(data) != want {
		t.Errorf("%s = %q, %v; want %q", path, data, err, want)
	}
}

// S5: a link remembers the backup with the original from the first time.
func TestRecorder_Links(t *testing.T) {
	const rel = ".config/fish/config.fish"
	entry := record.Entry{Kind: record.KindLink, Name: "~/" + rel}
	withBackup := func(run string) record.Entry { e := entry; e.Backup = run; return e }

	tests := []struct {
		name     string
		entries  []record.Entry
		status   string
		from     string
		original bool // something is at the target
		source   bool // false: the step fails before linking
		want     []record.Entry
	}{
		{name: "link: nothing was there", status: plan.StatusLink, source: true, want: []record.Entry{entry}},
		{name: "replace: the original is in this run's backup", status: plan.StatusReplace, original: true, source: true, want: []record.Entry{withBackup(runName)}},
		{name: "a later replace keeps the first original", entries: []record.Entry{withBackup("20261209-172433")}, status: plan.StatusReplace, original: true, source: true, want: []record.Entry{withBackup("20261209-172433")}},
		{name: "a link into another checkout without a record is not cdots' first", status: plan.StatusReplace, from: "/other", original: true, source: true},
		{name: "failed replace leaves no entry", status: plan.StatusReplace},
		{name: "failed link leaves no entry", status: plan.StatusLink, original: true},
		{name: "unlink changes no entry", entries: []record.Entry{entry}, status: plan.StatusUnlink, source: true, want: []record.Entry{entry}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := (&machine{}).recorder(t, tt.entries...)
			write(t, filepath.Join(r.StateHome, "cdots", "backup", "20261209-172433", rel), "first original")
			home, repo := t.TempDir(), t.TempDir()
			source := filepath.Join(repo, "home", "base", rel)
			write(t, source, "cdots")
			if tt.original {
				write(t, filepath.Join(home, rel), "mine")
			}
			items := []plan.Item{{Kind: "link", Name: "~/" + rel, Status: tt.status, From: tt.from}}
			steps, err := Steps(plan.Plan{Items: items}, nil, Dotfiles{
				RepoHome: filepath.Join(repo, "home"), Links: []dotfiles.Link{{Rel: rel, Source: source}}, Home: home, Backup: r.Backup,
			})
			if err != nil {
				t.Fatal(err)
			}
			var stderr bytes.Buffer
			failed := stepNames(Run(steps, r, nil, io.Discard, &stderr))
			if (len(failed) == 0) != tt.source {
				t.Fatalf("failed = %q, stderr %q", failed, stderr.String())
			}
			checkEntries(t, r.Record.Entries, tt.want)
			if tt.status != plan.StatusUnlink {
				checkEntries(t, saved(t, r), tt.want)
			}
		})
	}

	// Interrupted before the original was moved, the entry names a backup that
	// is not there; the replace that does move it corrects the entry.
	home := t.TempDir()
	write(t, filepath.Join(home, rel), "mine")
	r := (&machine{}).recorder(t, withBackup("20261209-172433"))
	moved := Step{Items: []plan.Item{{Kind: "link", Name: "~/" + rel, Status: plan.StatusReplace}}, Link: &dotfiles.Op{Home: home, Rel: rel, Source: "/repo/x", Backup: r.Backup}}
	if _, err := r.step(moved, func(s Step) (bool, error) { return false, s.Link.Run(io.Discard) }); err != nil {
		t.Fatal(err)
	}
	checkEntries(t, saved(t, r), []record.Entry{withBackup(runName)})
	checkFile(t, filepath.Join(r.Backup, rel), "mine")

	// The original was moved but the link failed: the record says where it is.
	r = (&machine{}).recorder(t)
	op := &dotfiles.Op{Home: t.TempDir(), Rel: rel, Backup: r.Backup}
	s := Step{Items: []plan.Item{{Kind: "link", Name: "~/" + rel, Status: plan.StatusReplace}}, Link: op}
	_, err := r.step(s, func(Step) (bool, error) {
		write(t, filepath.Join(r.Backup, rel), "mine")
		return false, errors.New("create symlink")
	})
	if err == nil {
		t.Error("step() hid the step's error")
	}
	checkEntries(t, saved(t, r), []record.Entry{withBackup(runName)})
}

// S5: an existing local.toml is kept in the backup dir the first time only.
func TestRecorder_WriteFile(t *testing.T) {
	const rel = ".config/alacritty/local.toml"
	entry := record.Entry{Kind: record.KindFile, Name: "~/" + rel}
	f := File{Home: t.TempDir(), Rel: rel, Content: "cdots\n"}

	r := (&machine{}).recorder(t)
	if err := r.WriteFile(f, io.Discard); err != nil {
		t.Fatal(err)
	}
	checkEntries(t, saved(t, r), []record.Entry{entry})
	if _, err := os.Stat(r.Backup); !os.IsNotExist(err) {
		t.Errorf("backup dir made with nothing to keep (%v)", err)
	}

	target := filepath.Join(f.Home, rel)
	write(t, target, "mine\n")
	r = (&machine{}).recorder(t)
	if err := r.WriteFile(f, io.Discard); err != nil {
		t.Fatal(err)
	}
	entry.Backup = runName
	checkEntries(t, saved(t, r), []record.Entry{entry})
	checkFile(t, filepath.Join(r.Backup, rel), "mine\n")
	checkFile(t, target, "cdots\n")

	r.Backup = filepath.Join(filepath.Dir(r.Backup), "20270102-120000")
	f.Content = "bigger\n"
	if err := r.WriteFile(f, io.Discard); err != nil {
		t.Fatal(err)
	}
	checkEntries(t, saved(t, r), []record.Entry{entry})
	checkFile(t, target, "bigger\n")
	if _, err := os.Stat(r.Backup); !os.IsNotExist(err) {
		t.Errorf("cdots' own file was backed up again (%v)", err)
	}

	// The original cannot be kept: it stays, and nothing is recorded.
	write(t, target, "mine\n")
	r = (&machine{}).recorder(t)
	write(t, filepath.Join(r.Backup, rel), "taken\n")
	if err := r.WriteFile(f, io.Discard); err == nil {
		t.Error("WriteFile() overwrote a file it could not back up")
	}
	checkFile(t, target, "mine\n")
	checkEntries(t, saved(t, r), nil)
}

// An apply interrupted right before the write already kept the original, where
// the saved entry says, so the next one can replace the file.
func TestRecorder_WriteFileInterrupted(t *testing.T) {
	const rel = ".config/alacritty/local.toml"
	f := File{Home: t.TempDir(), Rel: rel, Content: "cdots\n"}
	target := filepath.Join(f.Home, rel)
	write(t, target, "mine\n")

	r := (&machine{}).recorder(t)
	first := r.Backup
	func() {
		defer func() { _ = recover() }()
		_, _ = r.step(Step{Items: []plan.Item{{Kind: "file", Name: "~/" + rel, Status: plan.StatusWrite}}, File: &f},
			func(Step) (bool, error) { panic("interrupted") })
	}()
	r.Record = &record.Record{Entries: saved(t, r)}
	r.Backup = filepath.Join(filepath.Dir(first), "20270102-120000")
	if err := r.WriteFile(f, io.Discard); err != nil {
		t.Fatal(err)
	}
	checkFile(t, filepath.Join(first, rel), "mine\n")
	checkFile(t, target, "cdots\n")
	checkEntries(t, saved(t, r), []record.Entry{{Kind: record.KindFile, Name: "~/" + rel, Backup: runName}})
}

// A step whose machine state cannot be recorded does not run.
func TestRecorder_StepQueryFails(t *testing.T) {
	m := &machine{queryErr: errors.New("rpm -qa: exit status 1")}
	r := m.recorder(t)
	_, err := r.step(batchStep("dnf", []string{"gh"}), func(Step) (bool, error) {
		t.Error("the step ran")
		return false, nil
	})
	if !errors.Is(err, m.queryErr) {
		t.Errorf("step() = %v, want %v", err, m.queryErr)
	}
	checkEntries(t, r.Record.Entries, nil)
}

// Batch and retries go through the recorder alike; a step skipped for lack of
// sudo does not.
func TestRecorder_Run(t *testing.T) {
	for _, tt := range []struct {
		name    string
		authErr error
		want    []record.Entry
	}{
		{name: "batch fails, one retry works", want: []record.Entry{pkg("git")}},
		{name: "no sudo", authErr: errors.New("no sudo")},
	} {
		t.Run(tt.name, func(t *testing.T) {
			m := &machine{}
			r := m.recorder(t)
			run := &runner{
				auth: func() error { return tt.authErr },
				step: func(s Step) (bool, error) {
					return r.step(s, func(s Step) (bool, error) {
						if s.Name == "pacman git" {
							m.installed = append(m.installed, "git")
							return false, nil
						}
						return len(s.Retry) > 0, errors.New("exit status 1")
					})
				},
				stderr: io.Discard,
			}
			run.run([]Step{batchStep("pacman", []string{"git", "nope"})})
			checkEntries(t, saved(t, r), tt.want)
		})
	}
}

// What a failed step leaves behind is recorded too: by the time a retry
// works it was already there.
func TestRecorder_FailedStepLeftovers(t *testing.T) {
	fail := errors.New("exit status 1")
	t.Run("script paths", func(t *testing.T) {
		core := filepath.Join(t.TempDir(), "herdr-core")
		m := &machine{paths: []string{core}}
		r := m.recorder(t)
		for _, stepErr := range []error{fail, nil} {
			if _, err := r.step(script("herdr"), func(Step) (bool, error) {
				write(t, core, "")
				return false, stepErr
			}); err != stepErr {
				t.Fatalf("step() = %v, want %v", err, stepErr)
			}
			checkEntries(t, saved(t, r), []record.Entry{{Kind: record.KindScript, Name: "herdr", Paths: []string{core}}})
		}
	})
	t.Run("build dependencies", func(t *testing.T) {
		m := &machine{}
		r := m.recorder(t)
		if _, err := r.step(batchStep("aur", []string{"balena-etcher"}), func(Step) (bool, error) {
			m.installed = append(m.installed, "electron44")
			return false, fail
		}); err != fail {
			t.Fatalf("step() = %v, want %v", err, fail)
		}
		checkEntries(t, saved(t, r), []record.Entry{pkg("electron44", "balena-etcher")})
	})
}
