package tui

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/Codenburg/cdots/internal/plan"
)

// fakeEnv records the calls the model makes to the rest of cdots.
type fakeEnv struct {
	roles      []string // roles Detect reports
	noHostFile bool     // Detect reports no host file
	checkout   string   // Detect's Checkout
	detects    int
	previews   [][]string
	saves      [][]string
	plans      int
	saveErr    error
	previewErr error
	plan       plan.Plan
	planErr    error
	skipSaves  [][]string
	skipErr    error
	display    DisplayInfo
	dispSaves  []string
	dispErr    error
}

func (f *fakeEnv) env() Env {
	return Env{
		Version: "dev (test @ 0000000)",
		Roles:   []string{"desktop", "develop", "server"},
		Detect: func() System {
			f.detects++
			if f.noHostFile {
				return System{Host: "box", Roles: f.roles, Checkout: f.checkout}
			}
			return System{Host: "box", HostFile: "config/hosts/box.toml", Roles: f.roles, Checkout: f.checkout}
		},
		Preview: func(roles []string) (Preview, error) {
			f.previews = append(f.previews, roles)
			return Preview{}, f.previewErr
		},
		Save: func(roles []string) error {
			f.saves = append(f.saves, roles)
			return f.saveErr
		},
		Plan: func() (plan.Plan, string, error) {
			f.plans++
			return f.plan, "", f.planErr
		},
		SaveSkips: func(names []string) error {
			f.skipSaves = append(f.skipSaves, names)
			return f.skipErr
		},
		Display: func() DisplayInfo { return f.display },
		SaveDisplay: func(name string) error {
			f.dispSaves = append(f.dispSaves, name)
			return f.dispErr
		},
		ApplyArgv: []string{"true"},
	}
}

var (
	keyDown  = tea.KeyPressMsg{Code: 'j', Text: "j"}
	keyUp    = tea.KeyPressMsg{Code: 'k', Text: "k"}
	keyEnter = tea.KeyPressMsg{Code: tea.KeyEnter}
	keyEsc   = tea.KeyPressMsg{Code: tea.KeyEsc}
	keySpace = tea.KeyPressMsg{Code: tea.KeySpace, Text: " "}
	keyR     = tea.KeyPressMsg{Code: 'r', Text: "r"}
	keyP     = tea.KeyPressMsg{Code: 'p', Text: "p"}
)

func send(t *testing.T, m Model, msg tea.Msg) (Model, tea.Cmd) {
	t.Helper()
	next, cmd := m.Update(msg)
	nm, ok := next.(Model)
	if !ok {
		t.Fatalf("Update returned %T, want Model", next)
	}
	return nm, cmd
}

func runPlanCmd(t *testing.T, cmd tea.Cmd) planMsg {
	t.Helper()
	if cmd == nil {
		t.Fatal("cmd is nil, want a plan command")
	}
	raw := cmd()
	msg, ok := raw.(planMsg)
	if !ok {
		t.Fatalf("cmd returned %T, want planMsg", raw)
	}
	return msg
}

// With a host file the TUI starts on the main screen; without one it starts
// on Profiles with nothing ticked, and esc goes to the main screen with the
// cursor on Profiles.
func TestStartScreen(t *testing.T) {
	m := New((&fakeEnv{roles: []string{"develop"}}).env())
	if m.screen != screenMain || m.menu != menuApply {
		t.Fatalf("with host file: screen = %d menu = %d, want main and %d", m.screen, m.menu, menuApply)
	}

	f := &fakeEnv{noHostFile: true}
	m = New(f.env())
	if m.screen != screenProfiles {
		t.Fatalf("no host file: screen = %d, want profiles", m.screen)
	}
	if got := m.chosen(); len(got) != 0 {
		t.Fatalf("no host file: chosen = %v, want none", got)
	}
	if !reflect.DeepEqual(f.previews, [][]string{{}}) {
		t.Fatalf("previews = %v, want one preview of no roles", f.previews)
	}
	m, _ = send(t, m, keyEsc)
	if m.screen != screenMain || m.menu != menuProfiles {
		t.Fatalf("esc: screen = %d menu = %d, want main and %d", m.screen, m.menu, menuProfiles)
	}
}

// S4: the menu skips disabled items, stops at the ends and opens screens.
func TestMainMenu(t *testing.T) {
	f := &fakeEnv{}
	m := New(f.env())
	m, _ = send(t, m, tea.WindowSizeMsg{Width: 120, Height: 50})

	if m.menu != menuApply {
		t.Fatalf("start cursor = %d, want %d", m.menu, menuApply)
	}
	m, _ = send(t, m, keyUp)
	if m.menu != menuApply {
		t.Fatalf("up at top: cursor = %d, want %d", m.menu, menuApply)
	}
	m, _ = send(t, m, keyDown)
	if m.menu != menuProfiles {
		t.Fatalf("down: cursor = %d, want %d", m.menu, menuProfiles)
	}
	m, _ = send(t, m, keyDown)
	if m.menu != menuDisplay {
		t.Fatalf("down: cursor = %d, want %d", m.menu, menuDisplay)
	}
	dm, cmd := send(t, m, keyEnter)
	if dm.screen != screenDisplay || cmd != nil {
		t.Fatalf("enter on Display: screen = %d cmd = %v, want display and nil", dm.screen, cmd != nil)
	}
	m, _ = send(t, m, keyDown)
	if m.menu != menuQuit {
		t.Fatalf("down past disabled: cursor = %d, want %d", m.menu, menuQuit)
	}
	m, _ = send(t, m, keyDown)
	if m.menu != menuQuit {
		t.Fatalf("down at bottom: cursor = %d, want %d", m.menu, menuQuit)
	}
	_, cmd = send(t, m, keyEnter)
	if cmd == nil || !reflect.DeepEqual(cmd(), tea.QuitMsg{}) {
		t.Fatal("enter on Quit did not return tea.Quit")
	}
	m, _ = send(t, m, keyUp)
	if m.menu != menuDisplay {
		t.Fatalf("up past disabled: cursor = %d, want %d", m.menu, menuDisplay)
	}
	m, _ = send(t, m, keyUp)
	if m.menu != menuProfiles {
		t.Fatalf("up: cursor = %d, want %d", m.menu, menuProfiles)
	}

	pm, cmd := send(t, m, keyEnter)
	if pm.screen != screenProfiles || cmd != nil {
		t.Fatalf("enter on Profiles: screen = %d cmd = %v, want profiles and nil", pm.screen, cmd != nil)
	}

	m, _ = send(t, m, keyUp)
	am, cmd := send(t, m, keyEnter)
	if am.screen != screenApply || !am.loading || cmd == nil {
		t.Fatalf("enter on Apply: screen = %d loading = %v cmd nil = %v", am.screen, am.loading, cmd == nil)
	}
	if f.saves != nil {
		t.Fatalf("Save called from main menu: %v", f.saves)
	}
}

// S5: profiles start from the detected roles; space toggles and previews.
func TestProfilesToggle(t *testing.T) {
	f := &fakeEnv{roles: []string{"desktop", "develop"}}
	m, _ := send(t, New(f.env()), keyP)
	if m.screen != screenProfiles {
		t.Fatalf("screen = %d, want profiles", m.screen)
	}
	if got := m.chosen(); !reflect.DeepEqual(got, []string{"desktop", "develop"}) {
		t.Fatalf("initial selection = %v", got)
	}
	if !reflect.DeepEqual(f.previews, [][]string{{"desktop", "develop"}}) {
		t.Fatalf("previews on open = %v", f.previews)
	}

	m, _ = send(t, m, keyUp)
	if m.cursor != 0 {
		t.Fatalf("up at top: cursor = %d", m.cursor)
	}
	m, _ = send(t, m, keyDown)
	m, _ = send(t, m, keyDown)
	m, _ = send(t, m, keyDown)
	if m.cursor != 2 {
		t.Fatalf("down at bottom: cursor = %d, want 2", m.cursor)
	}
	m, _ = send(t, m, keySpace) // server on
	m, _ = send(t, m, keyUp)
	m, _ = send(t, m, keyUp)
	m, _ = send(t, m, keySpace) // desktop off
	m, _ = send(t, m, keyDown)
	m, _ = send(t, m, keySpace) // develop off
	want := [][]string{
		{"desktop", "develop"},
		{"desktop", "develop", "server"},
		{"develop", "server"},
		{"server"},
	}
	if !reflect.DeepEqual(f.previews, want) {
		t.Fatalf("previews = %v, want %v", f.previews, want)
	}
	if f.saves != nil {
		t.Fatalf("Save called while toggling: %v", f.saves)
	}

	// Toggling desktop off from the detected selection previews only develop.
	g := &fakeEnv{roles: []string{"desktop", "develop"}}
	m, _ = send(t, New(g.env()), keyP)
	send(t, m, keySpace)
	if last := g.previews[len(g.previews)-1]; !reflect.DeepEqual(last, []string{"develop"}) {
		t.Fatalf("desktop off preview = %v, want [develop]", last)
	}
}

// S5, S6: saving writes the roles, re-detects and goes to Apply setup.
func TestProfilesSave(t *testing.T) {
	f := &fakeEnv{roles: []string{"desktop"}}
	m, _ := send(t, New(f.env()), keyP)
	m, _ = send(t, m, keyDown)
	m, _ = send(t, m, keySpace) // develop on
	m, cmd := send(t, m, keyEnter)

	if !reflect.DeepEqual(f.saves, [][]string{{"desktop", "develop"}}) {
		t.Fatalf("saves = %v", f.saves)
	}
	if f.detects != 2 {
		t.Fatalf("Detect calls = %d, want 2", f.detects)
	}
	if m.screen != screenApply || !m.loading {
		t.Fatalf("screen = %d loading = %v, want apply and loading", m.screen, m.loading)
	}
	runPlanCmd(t, cmd)
	if f.plans != 1 {
		t.Fatalf("Plan calls = %d, want 1", f.plans)
	}
	if !strings.Contains(m.status, "desktop, develop") {
		t.Fatalf("status = %q, want the saved roles", m.status)
	}
}

func TestProfilesSaveError(t *testing.T) {
	f := &fakeEnv{roles: []string{"desktop"}, saveErr: errors.New("read-only")}
	m, _ := send(t, New(f.env()), keyP)
	m, cmd := send(t, m, keyEnter)
	if m.screen != screenProfiles || cmd != nil {
		t.Fatalf("screen = %d cmd nil = %v, want profiles and nil", m.screen, cmd == nil)
	}
	if !strings.HasPrefix(m.status, "save failed:") {
		t.Fatalf("status = %q", m.status)
	}
	if len(f.saves) != 1 || f.detects != 1 {
		t.Fatalf("saves = %v detects = %d, want 1 save and no re-detect", f.saves, f.detects)
	}
}

func TestProfilesPreviewErrorBlocksSave(t *testing.T) {
	f := &fakeEnv{roles: []string{"desktop"}, previewErr: errors.New("bad config")}
	m, _ := send(t, New(f.env()), keyP)
	m, cmd := send(t, m, keyEnter)
	if f.saves != nil {
		t.Fatalf("Save called despite preview error: %v", f.saves)
	}
	if m.screen != screenProfiles || cmd != nil {
		t.Fatalf("screen = %d cmd nil = %v", m.screen, cmd == nil)
	}
	if !strings.HasPrefix(m.status, "not saved:") {
		t.Fatalf("status = %q", m.status)
	}
}

// S5: esc leaves profiles without saving.
func TestProfilesEsc(t *testing.T) {
	f := &fakeEnv{roles: []string{"desktop"}}
	m, _ := send(t, New(f.env()), keyP)
	m, _ = send(t, m, keySpace)
	m, cmd := send(t, m, keyEsc)
	if m.screen != screenMain || cmd != nil {
		t.Fatalf("screen = %d cmd nil = %v, want main and nil", m.screen, cmd == nil)
	}
	if f.saves != nil {
		t.Fatalf("Save called on esc: %v", f.saves)
	}
}

// S6: the Apply setup screen loads the plan, confirms, re-plans and goes back.
func TestApplyScreen(t *testing.T) {
	f := &fakeEnv{plan: plan.Plan{Items: []plan.Item{{Kind: "pacman", Name: "git", Status: plan.StatusInstall}}}}
	m, cmd := send(t, New(f.env()), keyEnter) // Apply setup
	if m.screen != screenApply || !m.loading {
		t.Fatalf("screen = %d loading = %v", m.screen, m.loading)
	}

	if _, c := send(t, m, keyEnter); c != nil {
		t.Fatal("enter while loading returned a cmd")
	}

	loaded, _ := send(t, m, runPlanCmd(t, cmd))
	if loaded.loading || loaded.plan == nil || len(loaded.plan.Items) != 1 {
		t.Fatalf("after planMsg: loading = %v plan = %v", loaded.loading, loaded.plan)
	}
	if _, c := send(t, loaded, keyEnter); c == nil {
		t.Fatal("enter with a plan returned nil, want the apply exec")
	}

	failed, _ := send(t, m, planMsg{gen: m.gen, err: errors.New("probe failed")})
	if failed.plan != nil || failed.loading || failed.planErr == nil {
		t.Fatalf("planMsg with err: plan = %v loading = %v err = %v", failed.plan, failed.loading, failed.planErr)
	}
	if _, c := send(t, failed, keyEnter); c != nil {
		t.Fatal("enter without a plan returned a cmd")
	}

	re, c := send(t, loaded, keyR)
	if !re.loading || re.plan != nil || c == nil {
		t.Fatalf("r: loading = %v plan = %v cmd nil = %v", re.loading, re.plan, c == nil)
	}

	back, c := send(t, loaded, keyEsc)
	if back.screen != screenMain || c != nil {
		t.Fatalf("esc: screen = %d cmd nil = %v", back.screen, c == nil)
	}
}

func TestApplyDone(t *testing.T) {
	for _, tc := range []struct {
		err    error
		status string
	}{
		{errors.New("exit status 1"), "apply failed: exit status 1"},
		{nil, "apply finished"},
	} {
		f := &fakeEnv{plan: plan.Plan{Items: []plan.Item{{Kind: "link", Name: "~/.zshrc", Status: plan.StatusOK}}}}
		m, cmd := send(t, New(f.env()), keyEnter)
		m, _ = send(t, m, runPlanCmd(t, cmd))
		m, cmd = send(t, m, applyDoneMsg{err: tc.err})
		if f.detects != 2 {
			t.Fatalf("Detect calls = %d, want 2", f.detects)
		}
		if m.status != tc.status {
			t.Fatalf("status = %q, want %q", m.status, tc.status)
		}
		if m.screen != screenApply || !m.loading || m.plan != nil {
			t.Fatalf("screen = %d loading = %v plan = %v", m.screen, m.loading, m.plan)
		}
		runPlanCmd(t, cmd)
		if f.plans != 2 {
			t.Fatalf("Plan calls = %d, want 2", f.plans)
		}
	}
}

// S6: the plan is grouped by manager, Flatpak, AUR, scripts and dotfiles.
func TestGroupPlan(t *testing.T) {
	it := func(kind, name, status string) plan.Item { return plan.Item{Kind: kind, Name: name, Status: status} }
	p := plan.Plan{Items: []plan.Item{
		it("link", "~/.zshrc", plan.StatusOK),
		it("pacman", "git", plan.StatusInstall),
		it("flatpak", "org.app.A", plan.StatusInstall),
		it("aur", "paru-bin", plan.StatusOK),
		it("remote", "flathub", plan.StatusOK),
		it("script", "rust", plan.StatusInstall),
		it("pacman", "zsh", plan.StatusOK),
		it("link", "~/.gitconfig", plan.StatusUnlink),
	}}
	got := groupPlan(p)
	want := []group{
		{"Packages (pacman)", []plan.Item{p.Items[1], p.Items[6]}},
		{"AUR (paru)", []plan.Item{p.Items[3]}},
		{"Flatpak", []plan.Item{p.Items[2], p.Items[4]}},
		{"Scripts", []plan.Item{p.Items[5]}},
		{"Dotfiles", []plan.Item{p.Items[0], p.Items[7]}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("groupPlan =\n%v\nwant\n%v", got, want)
	}

	partial := groupPlan(plan.Plan{Items: []plan.Item{p.Items[5], p.Items[0]}})
	if len(partial) != 2 || partial[0].title != "Scripts" || partial[1].title != "Dotfiles" {
		t.Fatalf("empty groups not left out: %v", partial)
	}

	if n := pending(p.Items); n != 4 {
		t.Fatalf("pending = %d, want 4", n)
	}
}

// S6: a plan that answers an earlier request is ignored; only the latest one shows.
func TestApplyIgnoresStalePlan(t *testing.T) {
	f := &fakeEnv{plan: plan.Plan{Items: []plan.Item{{Kind: "pacman", Name: "git", Status: plan.StatusInstall}}}}
	m, first := send(t, New(f.env()), keyEnter) // Apply setup: first request
	oldMsg := runPlanCmd(t, first)
	m, _ = send(t, m, tea.KeyPressMsg{Code: tea.KeyEsc})
	m, second := send(t, m, keyEnter) // Apply setup again: second request

	stale, _ := send(t, m, oldMsg)
	if !stale.loading || stale.plan != nil {
		t.Fatalf("earlier planMsg applied: loading = %v plan = %v", stale.loading, stale.plan)
	}
	if _, c := send(t, stale, keyEnter); c != nil {
		t.Fatal("enter after an earlier planMsg returned a cmd")
	}
	latest, _ := send(t, stale, runPlanCmd(t, second))
	if latest.loading || latest.plan == nil {
		t.Fatalf("latest planMsg: loading = %v plan = %v", latest.loading, latest.plan)
	}
}
