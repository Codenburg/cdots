package apply

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"

	"github.com/Codenburg/cdots/internal/dotfiles"
	"github.com/Codenburg/cdots/internal/plan"
	"github.com/Codenburg/cdots/internal/record"
)

// cut runs s until during has run, then dies as cdots does on a power cut.
// The record is what is on disk afterwards.
func cut(t *testing.T, r *Recorder, s Step, during func()) {
	t.Helper()
	func() {
		defer func() { _ = recover() }()
		_, _ = r.step(s, func(Step) (bool, error) { during(); panic("cut") })
	}()
	rec, err := record.Load(r.StateHome, t.TempDir(), "box")
	if err != nil {
		t.Fatal(err)
	}
	r.Record = rec
}

func start(t *testing.T, r *Recorder, items ...plan.Item) {
	t.Helper()
	if err := r.Start(items); err != nil {
		t.Fatal(err)
	}
}

// S1: what a cut step never installed is not cdots' when the user installs
// it later.
func TestRecorder_CutNotInstalled(t *testing.T) {
	m := &machine{installed: []string{"bash"}}
	r := m.recorder(t)
	cut(t, r, batchStep("pacman", []string{"obsidian"}), func() {})

	start(t, r, plan.Item{Kind: "pacman", Name: "obsidian", Status: plan.StatusInstall}) // still missing, and skipped
	checkEntries(t, saved(t, r), nil)
	m.installed = append(m.installed, "obsidian") // by hand
	start(t, r, plan.Item{Kind: "pacman", Name: "obsidian", Status: plan.StatusOK})
	checkEntries(t, saved(t, r), []record.Entry{had(record.KindPackage, "obsidian")})
}

// S1: when it is there by the next command, nobody can tell who installed it:
// it stays the user's, with what it needs and what else is new.
func TestRecorder_CutThenThere(t *testing.T) {
	m := &machine{installed: []string{"bash"}, dependents: map[string][]string{"lib": {"obsidian"}}}
	r := m.recorder(t)
	cut(t, r, batchStep("dnf", []string{"obsidian", "zed"}), func() { m.installed = append(m.installed, "obsidian", "lib", "vlc-plugins") })
	start(t, r, plan.Item{Kind: "dnf", Name: "obsidian", Status: plan.StatusOK})
	checkEntries(t, saved(t, r), []record.Entry{had(record.KindPackage, "obsidian")})
}

// S1: the packages a cut step brought go with its items.
func TestRecorder_CutDependencies(t *testing.T) {
	m := &machine{installed: []string{"bash"}, dependents: map[string][]string{"ostree": {"flatpak"}}}
	r := m.recorder(t)
	s := batchStep("pacman", []string{"flatpak"})
	cut(t, r, s, func() { m.installed = append(m.installed, "ostree") })

	start(t, r, plan.Item{Kind: "pacman", Name: "flatpak", Status: plan.StatusInstall})
	if _, err := r.step(s, func(Step) (bool, error) { m.installed = append(m.installed, "flatpak"); return false, nil }); err != nil {
		t.Fatal(err)
	}
	if e := r.Record.Get(record.KindPackage, "ostree"); e == nil || !slices.Equal(e.For, []string{"flatpak"}) {
		t.Errorf("ostree entry = %+v, want one for flatpak", e)
	}
}

// S1: what a cut script left is still cdots' after the next apply.
func TestRecorder_CutScriptPaths(t *testing.T) {
	font := filepath.Join(t.TempDir(), "font")
	m := &machine{paths: []string{font}}
	r := m.recorder(t)
	cut(t, r, script("nerd-font"), func() { write(t, font, "half") })

	start(t, r, plan.Item{Kind: "script", Name: "nerd-font", Status: plan.StatusInstall})
	if _, err := r.step(script("nerd-font"), func(Step) (bool, error) { return false, nil }); err != nil {
		t.Fatal(err)
	}
	checkEntries(t, saved(t, r), []record.Entry{{Kind: record.KindScript, Name: "nerd-font", Paths: []string{font}}})
}

// Ctrl-C lets the running step end and be recorded, then stops: no retry, no
// other step.
func TestRunEach_Interrupted(t *testing.T) {
	var ran []string
	step := func(name string, interrupt bool) Step {
		return Step{Name: name, Do: func(io.Writer) error {
			ran = append(ran, name)
			if interrupt {
				return syscall.Kill(os.Getpid(), syscall.SIGINT)
			}
			return nil
		}}
	}
	recorded := 0
	each := func(s Step, run func(Step) (bool, error)) (bool, error) {
		retry, err := run(s)
		recorded++
		return retry || len(s.Retry) > 0, err
	}
	var stderr bytes.Buffer
	first := step("one", true)
	first.Retry = []Step{step("retry", false)}
	failed := RunEach([]Step{first, step("two", false), step("three", false)}, each, nil, io.Discard, &stderr)
	if !slices.Equal(ran, []string{"one"}) || recorded != 1 {
		t.Errorf("ran %q, %d recorded; want only one", ran, recorded)
	}
	if !slices.Equal(failed, []string{"two", "three"}) {
		t.Errorf("failed = %q, want the steps that did not run", failed)
	}
	if want := "cdots: interrupted; not run: \"two\", \"three\"\n"; stderr.String() != want {
		t.Errorf("stderr = %q, want %q", stderr.String(), want)
	}
}

// S5: a file the user put over a link where nothing had been is theirs: apply
// moves it, so the entry says where it is.
func TestRecorder_LinkOverTheUsersFile(t *testing.T) {
	const rel = ".vimrc"
	home := t.TempDir()
	write(t, filepath.Join(home, rel), "mine")
	link := record.Entry{Kind: record.KindLink, Name: "~/" + rel}
	r := (&machine{}).recorder(t, link)
	s := Step{Items: []plan.Item{{Kind: "link", Name: "~/" + rel, Status: plan.StatusReplace}}, Link: &dotfiles.Op{Home: home, Rel: rel, Source: "/repo/x", Backup: r.Backup}}
	if _, err := r.step(s, func(s Step) (bool, error) { return false, s.Link.Run(io.Discard) }); err != nil {
		t.Fatal(err)
	}
	link.Backup = runName
	checkEntries(t, saved(t, r), []record.Entry{link})
	checkFile(t, filepath.Join(r.Backup, rel), "mine")
}

// Where bootstrap.sh does not upgrade the system, all it brought is cdots'.
func TestRecorder_BootstrapWithoutUpgrade(t *testing.T) {
	m := &machine{installed: []string{"git", "golang-go", "g++"}, explicit: []string{"git", "golang-go"}}
	r := m.recorder(t)
	r.Upgrades = false
	write(t, filepath.Join(r.StateHome, "cdots", "bootstrap-packages"), strings.Join([]string{"g++", "golang-go"}, "\n"))
	start(t, r)
	checkEntries(t, saved(t, r), []record.Entry{pkg("golang-go"), pkg("g++", "golang-go")})
}
