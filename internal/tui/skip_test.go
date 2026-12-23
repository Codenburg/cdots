package tui

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/Codenburg/cdots/internal/plan"
)

var keyS = tea.KeyPressMsg{Code: 's', Text: "s"}

func skipEnv() *fakeEnv {
	it := func(kind, name, status string) plan.Item { return plan.Item{Kind: kind, Name: name, Status: status} }
	return &fakeEnv{plan: plan.Plan{Items: []plan.Item{
		it("pacman", "git", plan.StatusInstall),
		it("pacman", "vim", plan.StatusOK),
		it("remote", "flathub", plan.StatusInstall),
		it("flatpak", "org.app.A", plan.StatusInstall),
		it("link", "~/.old", plan.StatusUnlink),
		it("link", "~/.bashrc", plan.StatusReplace),
	}}}
}

// loadedApply opens Review installation and delivers its plan.
func loadedApply(t *testing.T, f *fakeEnv) Model {
	t.Helper()
	m, cmd := send(t, New(f.env()), keyEnter)
	m, _ = send(t, m, runPlanCmd(t, cmd))
	return m
}

// S1: pending items can be unticked (not ok ones, the Flathub remote or
// stale-link removals); the summary and the apply command follow.
func TestApplySkipToggle(t *testing.T) {
	f := skipEnv()
	m := loadedApply(t, f)
	if got := m.skippable(); !reflect.DeepEqual(got, []string{"git", "org.app.A", "~/.bashrc"}) {
		t.Fatalf("skippable = %v", got)
	}
	if todo, skipped, ok := m.applyCounts(); todo != 5 || skipped != 0 || ok != 1 {
		t.Fatalf("counts = %d to do, %d skipped, %d ok; want 5, 0, 1", todo, skipped, ok)
	}

	m, _ = send(t, m, keySpace) // skip git
	m, _ = send(t, m, keyDown)
	m, _ = send(t, m, keyDown)
	m, _ = send(t, m, keyDown)  // stops at the last
	m, _ = send(t, m, keySpace) // skip ~/.bashrc
	if todo, skipped, ok := m.applyCounts(); todo != 3 || skipped != 2 || ok != 1 {
		t.Fatalf("counts = %d to do, %d skipped, %d ok; want 3, 2, 1", todo, skipped, ok)
	}
	if !strings.Contains(m.applyHeader(), "3 to do, 2 skipped, 1 ok") {
		t.Fatalf("header does not show the counts:\n%s", m.applyHeader())
	}
	if got, want := m.applyArgv(), []string{"true", "--skip", "git,~/.bashrc"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("applyArgv = %v, want %v", got, want)
	}

	m, _ = send(t, m, keyUp)
	m, _ = send(t, m, keyUp)
	m, _ = send(t, m, keySpace) // git back on
	if got, want := m.applyArgv(), []string{"true", "--skip", "~/.bashrc"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("applyArgv = %v, want %v", got, want)
	}
	if _, c := send(t, m, keyEnter); c == nil {
		t.Fatal("enter returned nil, want the apply exec")
	}

	// A new plan keeps the skips of items still pending and drops the rest.
	f.plan.Items[5].Status = plan.StatusOK
	m, cmd := send(t, m, keyR)
	m, _ = send(t, m, runPlanCmd(t, cmd))
	if got := m.applyArgv(); !reflect.DeepEqual(got, []string{"true"}) {
		t.Fatalf("applyArgv after re-plan = %v, want no --skip", got)
	}
}

// S1: s saves the skips to the host file and re-plans; with none it saves
// nothing. A failed save shows in the red box until the skips change.
func TestApplySaveSkips(t *testing.T) {
	f := skipEnv()
	m := loadedApply(t, f)
	m, cmd := send(t, m, keyS)
	if f.skipSaves != nil || cmd != nil || m.status != "nothing to save: untick items to skip them" {
		t.Fatalf("s with no skips: saves = %v cmd nil = %v status = %q", f.skipSaves, cmd == nil, m.status)
	}

	m, _ = send(t, m, keyDown)
	m, _ = send(t, m, keySpace) // skip org.app.A
	m, cmd = send(t, m, keyS)
	if !reflect.DeepEqual(f.skipSaves, [][]string{{"org.app.A"}}) {
		t.Fatalf("skip saves = %v", f.skipSaves)
	}
	if m.status != "skip saved to config/hosts/box.toml: org.app.A" || !m.loading {
		t.Fatalf("status = %q loading = %v", m.status, m.loading)
	}
	runPlanCmd(t, cmd)

	f = skipEnv()
	f.skipErr = errors.New("read-only")
	m = loadedApply(t, f)
	m, _ = send(t, m, keyS) // the hint it leaves must not hide the error
	m, _ = send(t, m, keySpace)
	m, cmd = send(t, m, keyS)
	want := &result{title: "Skips not saved", detail: "Nothing was changed. Error: read-only"}
	if cmd != nil || m.screen != screenApply || !reflect.DeepEqual(m.result, want) || m.loading {
		t.Fatalf("save error: cmd nil = %v screen = %d result = %+v loading = %v", cmd == nil, m.screen, m.result, m.loading)
	}
	for _, size := range []tea.WindowSizeMsg{{Width: 80, Height: 24}, {Width: 40, Height: 14}} {
		m, _ = send(t, m, size)
		view := ansi.Strip(m.View().Content)
		if !strings.Contains(view, "✗ Skips not saved") || !strings.Contains(view, "Nothing was changed. Error:") {
			t.Errorf("%dx%d misses the error:\n%s", size.Width, size.Height, view)
		}
		if w, h := lipgloss.Size(view); w > size.Width || h > size.Height {
			t.Errorf("view is %dx%d on %dx%d", w, h, size.Width, size.Height)
		}
	}
	if m, _ = send(t, m, keySpace); m.result != nil {
		t.Errorf("result after changing the skips = %+v, want none", m.result)
	}
}

// S7: a group's "to do" count leaves out its skipped items, and toggling a
// skip updates the heading.
func TestApplyGroupCountsSkips(t *testing.T) {
	m := loadedApply(t, skipEnv())
	content := func() string { return ansi.Strip(m.view.GetContent()) }
	if !strings.Contains(content(), "Dotfiles (2 to do, 2 total)") {
		t.Fatalf("no skips: heading missing:\n%s", content())
	}
	m, _ = send(t, m, keyDown)
	m, _ = send(t, m, keyDown)
	m, _ = send(t, m, keySpace) // skip ~/.bashrc
	if !strings.Contains(content(), "Dotfiles (1 to do, 2 total, 1 skipped)") {
		t.Fatalf("after skip: heading missing:\n%s", content())
	}
	m, _ = send(t, m, keySpace) // ~/.bashrc back on
	if !strings.Contains(content(), "Dotfiles (2 to do, 2 total)") || strings.Contains(content(), "skipped)") {
		t.Fatalf("after unskip: heading wrong:\n%s", content())
	}
}

// S8: after a refresh the skip cursor stays on screen.
func TestApplyCursorVisibleAfterRefresh(t *testing.T) {
	f := &fakeEnv{}
	for i := range 40 {
		f.plan.Items = append(f.plan.Items, plan.Item{Kind: "pacman", Name: fmt.Sprintf("pkg%02d", i), Status: plan.StatusInstall})
	}
	m := loadedApply(t, f)
	m, _ = send(t, m, tea.WindowSizeMsg{Width: 100, Height: 20})
	for range 39 {
		m, _ = send(t, m, keyDown)
	}
	m, cmd := send(t, m, keyR)
	m, _ = send(t, m, runPlanCmd(t, cmd))
	if m.skipCursor != 39 {
		t.Fatalf("skipCursor = %d, want 39", m.skipCursor)
	}
	top, off, h := m.cursorLine[0], m.view.YOffset(), m.view.Height()
	if top < off || top >= off+h {
		t.Fatalf("cursor line %d outside the viewport [%d, %d)", top, off, off+h)
	}
}
