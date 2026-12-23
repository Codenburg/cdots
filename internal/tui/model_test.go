package tui

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/Codenburg/cdots/internal/config"
	"github.com/Codenburg/cdots/internal/plan"
	"github.com/Codenburg/cdots/internal/rollback"
)

// fakeEnv records the calls the model makes to the rest of cdots.
type fakeEnv struct {
	roles      []string // roles Detect reports
	noHostFile bool     // Detect reports no host file
	checkout   string   // Detect's Checkout
	detects    int
	probes     int           // ProbeInstalled calls
	probeErr   error         // ProbeInstalled fails
	loads      int           // LoadProfiles calls
	loadErr    error         // LoadProfiles fails
	planned    [][]string    // role sets the planner was asked for
	installed  []*plan.Facts // the probe result each plan was built from
	saves      [][]string
	plans      int
	saveErr    error
	previewErr error // the planner fails for every role set
	plan       plan.Plan
	planErr    error
	skipSaves  [][]string
	skipErr    error
	display    DisplayInfo
	dispSaves  []string
	dispErr    error
	writes     int   // WriteDisplay calls
	inactive   bool  // WriteDisplay finds alacritty.toml not linked
	writeErr   error // WriteDisplay fails
	rollbacks  []rollback.Plan
	apps       []config.App
	rollbkErr  error // Rollbacks fails
	rollbkRuns int   // Rollbacks calls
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
		ProbeInstalled: func() (*plan.Facts, string, error) {
			f.probes++
			if f.probeErr != nil {
				return nil, "", f.probeErr
			}
			return &plan.Facts{}, "", nil
		},
		LoadProfiles: func() (Planner, error) {
			f.loads++
			if f.loadErr != nil {
				return nil, f.loadErr
			}
			// The plan is f.plan plus one link per picked role.
			return func(roles []string, installed *plan.Facts) (plan.Plan, error) {
				f.planned = append(f.planned, roles)
				f.installed = append(f.installed, installed)
				p := plan.Plan{Items: slices.Clone(f.plan.Items)}
				for _, r := range roles {
					p.Items = append(p.Items, plan.Item{Kind: "link", Name: "~/." + r, Status: plan.StatusLink})
				}
				return p, f.previewErr
			}, nil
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
		WriteDisplay: func() (bool, error) {
			f.writes++
			return !f.inactive, f.writeErr
		},
		ApplyArgv: []string{"true"},
		Rollbacks: func() ([]rollback.Plan, []config.App, error) {
			f.rollbkRuns++
			return f.rollbacks, f.apps, f.rollbkErr
		},
		RollbackArgv: func(role string) []string { return []string{"cdots", "rollback", role} },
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

// openedProfiles opens Profiles and delivers its probe.
func openedProfiles(t *testing.T, f *fakeEnv) Model {
	t.Helper()
	m, cmd := send(t, New(f.env()), keyP)
	return deliver(t, m, cmd)
}

// deliver runs cmd, which must probe what is installed, and sends its message.
func deliver(t *testing.T, m Model, cmd tea.Cmd) Model {
	t.Helper()
	m, _ = send(t, m, probed(t, cmd))
	return m
}

// probed runs cmd, which must probe what is installed, and returns its message.
func probed(t *testing.T, cmd tea.Cmd) installedMsg {
	t.Helper()
	if cmd == nil {
		t.Fatal("cmd is nil, want the probe")
	}
	msg, ok := cmd().(installedMsg)
	if !ok {
		t.Fatalf("cmd did not probe what is installed")
	}
	return msg
}

// isExec reports whether cmd suspends the TUI to run a command.
func isExec(cmd tea.Cmd) bool { return cmd != nil && fmt.Sprintf("%T", cmd()) == "tea.execMsg" }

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
	if !m.probing || f.probes != 0 {
		t.Fatalf("no host file: probing = %v probes = %d, want loading and the probe left to Init", m.probing, f.probes)
	}
	m = deliver(t, m, m.Init())
	if f.probes != 1 || f.loads != 1 || !reflect.DeepEqual(f.planned, [][]string{{}}) || m.plan == nil {
		t.Fatalf("Init: probes = %d planned = %v plan = %v, want one probe and the plan of no roles", f.probes, f.planned, m.plan)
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
	var titles []string
	for _, it := range menu {
		titles = append(titles, it.title)
	}
	if want := []string{"Review installation", "Profiles", "Display", "Rollback", "Benchmarks", "Quit"}; !reflect.DeepEqual(titles, want) {
		t.Fatalf("menu = %v, want %v", titles, want)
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
	rm, cmd := send(t, m, keyEnter)
	if rm.screen != screenRollback || !rm.loading || cmd == nil {
		t.Fatalf("enter on Rollback: screen = %d loading = %v cmd nil = %v, want rollback planning", rm.screen, rm.loading, cmd == nil)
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
	if m.menu != menuRollback {
		t.Fatalf("up past disabled: cursor = %d, want %d", m.menu, menuRollback)
	}
	m, _ = send(t, m, keyUp)
	m, _ = send(t, m, keyUp)
	if m.menu != menuProfiles {
		t.Fatalf("up: cursor = %d, want %d", m.menu, menuProfiles)
	}

	pm, cmd := send(t, m, keyEnter)
	if pm.screen != screenProfiles || !pm.probing || cmd == nil {
		t.Fatalf("enter on Profiles: screen = %d loading = %v cmd nil = %v, want profiles probing", pm.screen, pm.loading, cmd == nil)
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

// S3: Profiles probes once on open; space edits the draft and rebuilds the
// plan from that probe without probing again or saving.
func TestProfilesToggle(t *testing.T) {
	f := &fakeEnv{roles: []string{"desktop", "develop"}}
	m, cmd := send(t, New(f.env()), keyP)
	if m.screen != screenProfiles || !m.probing || m.plan != nil {
		t.Fatalf("p: screen = %d probing = %v plan = %v, want profiles probing", m.screen, m.probing, m.plan)
	}
	if got := m.chosen(); !reflect.DeepEqual(got, []string{"desktop", "develop"}) {
		t.Fatalf("initial selection = %v", got)
	}
	m, _ = send(t, m, keyDown)
	m, _ = send(t, m, keyDown)
	m, _ = send(t, m, keySpace) // server on while probing: no plan yet
	if f.planned != nil {
		t.Fatalf("planned while probing: %v", f.planned)
	}
	m = deliver(t, m, cmd)
	if m.probing || m.plan == nil || f.probes != 1 {
		t.Fatalf("probed: loading = %v plan = %v probes = %d", m.loading, m.plan, f.probes)
	}

	m, _ = send(t, m, keyDown)
	if m.cursor != 2 {
		t.Fatalf("down at bottom: cursor = %d, want 2", m.cursor)
	}
	m, _ = send(t, m, keyUp)
	m, _ = send(t, m, keyUp)
	m, _ = send(t, m, keyUp)
	if m.cursor != 0 {
		t.Fatalf("up at top: cursor = %d", m.cursor)
	}
	m, _ = send(t, m, keySpace) // desktop off
	want := [][]string{{"desktop", "develop", "server"}, {"develop", "server"}}
	if !reflect.DeepEqual(f.planned, want) {
		t.Fatalf("planned = %v, want %v", f.planned, want)
	}
	if f.probes != 1 || f.loads != 1 || f.saves != nil || f.plans != 0 {
		t.Fatalf("toggling: probes = %d loads = %d saves = %v plans = %d, want 1, 1, none, 0", f.probes, f.loads, f.saves, f.plans)
	}
	if got := ansi.Strip(m.view.GetContent()); strings.Contains(got, "~/.desktop") || !strings.Contains(got, "~/.server") {
		t.Fatalf("plan does not follow the draft:\n%s", got)
	}
}

// S3: the inline plan shows all pending work, link removals and unrelated
// items included, without checkboxes; it scrolls when it does not fit.
func TestProfilesPlan(t *testing.T) {
	f := &fakeEnv{roles: []string{"desktop"}}
	f.plan.Items = []plan.Item{
		{Kind: "pacman", Name: "git", Status: plan.StatusInstall},
		{Kind: "pacman", Name: "vim", Status: plan.StatusOK},
		{Kind: "link", Name: "~/.old", Status: plan.StatusUnlink},
		{Kind: "file", Name: "~/.config/alacritty/local.toml", Status: plan.StatusWrite},
	}
	for i := range 30 {
		f.plan.Items = append(f.plan.Items, plan.Item{Kind: "script", Name: fmt.Sprintf("s%02d", i), Status: plan.StatusInstall})
	}
	m := openedProfiles(t, f)
	m, _ = send(t, m, tea.WindowSizeMsg{Width: 80, Height: 24})
	content := ansi.Strip(m.view.GetContent())
	for _, want := range []string{"install git", "unlink  ~/.old", "write   ~/.config/alacritty/local.toml", "link    ~/.desktop", "Packages: 1 ok"} {
		if !strings.Contains(content, want) {
			t.Errorf("plan missing %q:\n%s", want, content)
		}
	}
	if strings.Contains(content, "[x]") {
		t.Errorf("plan has checkboxes:\n%s", content)
	}
	if head := ansi.Strip(m.profilesHeader(false)); !strings.Contains(head, "34 to do, 1 ok") || !strings.Contains(head, "[ enter: Save and install ]") {
		t.Errorf("header:\n%s", head)
	}
	if m.view.TotalLineCount() <= m.view.Height() {
		t.Fatalf("plan of %d lines fits in %d, want it to scroll", m.view.TotalLineCount(), m.view.Height())
	}
	m, _ = send(t, m, tea.KeyPressMsg{Code: tea.KeyPgDown})
	if m.view.YOffset() == 0 {
		t.Fatal("pgdown did not scroll the plan")
	}
	if lipgloss.Height(ansi.Strip(m.View().Content)) > 24 {
		t.Fatal("view taller than the terminal")
	}
}

func TestProfilesAlreadyInPlace(t *testing.T) {
	f := skipEnv()
	f.plan.Items = append(f.plan.Items, plan.Item{Kind: "script", Name: "fnm", Status: plan.StatusOK})
	m := openedProfiles(t, f)
	content := func() string { return ansi.Strip(m.view.GetContent()) }
	collapsed := content()
	if !strings.Contains(ansi.Strip(m.footer()), "o toggle ok") || !strings.HasSuffix(collapsed, "Packages: 1 ok\nScripts: 1 ok") || strings.Contains(collapsed, "vim") || strings.Contains(collapsed, "fnm") || strings.Contains(collapsed, "0 to do") {
		t.Errorf("expected only summaries after pending work:\n%s\n%s", collapsed, m.footer())
	}
	o := tea.KeyPressMsg{Code: 'o', Text: "o"}
	m, _ = send(t, m, o)
	if got := content(); !strings.Contains(got, "vim") || !strings.Contains(got, "fnm") || strings.Index(got, "vim") < strings.Index(got, "~/.bashrc") {
		t.Errorf("expanded plan:\n%s", got)
	}
	m, _ = send(t, m, o)
	if content() != collapsed || f.probes != 1 || len(f.planned) != 1 || len(f.saves) != 0 {
		t.Error("toggle did not restore the summary without replanning or saving")
	}
}

func TestProfilesConfirmation(t *testing.T) {
	for _, tc := range []struct{ status, label string }{
		{plan.StatusOK, "Save"},
		{plan.StatusUnlink, "Save and apply"},
		{plan.StatusInstall, "Save and install"},
	} {
		t.Run(tc.status, func(t *testing.T) {
			it := plan.Item{Kind: "link", Name: "~/.old", Status: tc.status}
			if tc.status == plan.StatusInstall {
				it.Kind, it.Name = "script", "fnm"
			}
			f := &fakeEnv{plan: plan.Plan{Items: []plan.Item{it}}}
			m := openedProfiles(t, f)
			head, foot := ansi.Strip(m.profilesHeader(false)), ansi.Strip(m.footer())
			if !strings.Contains(head, "[ enter: "+tc.label+" ]") || !strings.Contains(foot, "enter "+tc.label+" •") {
				t.Errorf("want %q in header and footer:\n%s\n%s", tc.label, head, foot)
			}
			if _, cmd := send(t, m, keyS); cmd != nil || f.saves != nil {
				t.Fatal("s confirmed Profiles")
			}
			if _, cmd := send(t, m, keyEnter); len(f.saves) != 1 || isExec(cmd) != (tc.status != plan.StatusOK) {
				t.Fatal("Enter did not perform the displayed action")
			}
		})
	}
}

// S3: on a short terminal the header shrinks so the plan still shows and
// scrolls from its top to its last item.
func TestProfilesPlanShortTerminal(t *testing.T) {
	f := &fakeEnv{}
	for i := range 30 {
		f.plan.Items = append(f.plan.Items, plan.Item{Kind: "script", Name: fmt.Sprintf("s%02d", i), Status: plan.StatusInstall})
	}
	m := openedProfiles(t, f)
	m, _ = send(t, m, tea.WindowSizeMsg{Width: 80, Height: 14})
	for range 20 {
		m, _ = send(t, m, tea.KeyPressMsg{Code: tea.KeyPgDown})
	}
	if view := ansi.Strip(m.View().Content); !strings.Contains(view, "s29") {
		t.Fatalf("pgdown to the end: s29 not shown:\n%s", view)
	}
	for range 20 {
		m, _ = send(t, m, tea.KeyPressMsg{Code: tea.KeyPgUp})
	}
	if view := ansi.Strip(m.View().Content); !strings.Contains(view, "Scripts") {
		t.Fatalf("pgup to the top: Scripts not shown:\n%s", view)
	}
}

// Skips ticked on Review installation are not counted on Profiles.
func TestProfilesIgnoresReviewSkips(t *testing.T) {
	f := skipEnv()
	m := loadedApply(t, f)
	m, _ = send(t, m, keySpace) // skip git
	m, _ = send(t, m, keyEsc)
	m, cmd := send(t, m, keyP)
	m = deliver(t, m, cmd)
	content := ansi.Strip(m.view.GetContent())
	if !strings.Contains(content, "Packages (pacman) (1 to do, 2 total)") || strings.Contains(content, "skipped") {
		t.Fatalf("Profiles plan counts Review's skips:\n%s", content)
	}
}

// S3: enter does nothing until the plan is ready, then saves the roles and
// starts the installation once.
func TestProfilesSave(t *testing.T) {
	f := &fakeEnv{roles: []string{"desktop"}, plan: plan.Plan{Items: []plan.Item{{Kind: "pacman", Name: "git", Status: plan.StatusInstall}}}}
	m, cmd := send(t, New(f.env()), keyP)
	if _, c := send(t, m, keyEnter); c != nil || f.saves != nil {
		t.Fatalf("enter while probing: cmd nil = %v saves = %v", c == nil, f.saves)
	}
	m = deliver(t, m, cmd)
	m, _ = send(t, m, keyDown)
	m, _ = send(t, m, keySpace) // develop on
	m, cmd = send(t, m, keyEnter)

	if !reflect.DeepEqual(f.saves, [][]string{{"desktop", "develop"}}) {
		t.Fatalf("saves = %v", f.saves)
	}
	if !isExec(cmd) {
		t.Fatal("enter did not start the installation")
	}
	if f.detects != 2 || f.plans != 0 || f.probes != 1 {
		t.Fatalf("detects = %d plans = %d probes = %d, want 2, 0, 1", f.detects, f.plans, f.probes)
	}
	for _, queued := range []tea.KeyPressMsg{keyEnter, keySpace, keyEsc} {
		m, cmd = send(t, m, queued)
		if cmd != nil || len(f.saves) != 1 || m.screen != screenProfiles || !slices.Equal(m.chosen(), f.saves[0]) {
			t.Fatalf("queued %s: cmd=%v saves=%v screen=%v draft=%v", queued, cmd != nil, f.saves, m.screen, m.chosen())
		}
	}
	m, _ = send(t, m, applyDoneMsg{})
	if m, cmd = send(t, m, keyP); m.screen != screenProfiles || cmd == nil {
		t.Fatal("Profiles did not reopen after installation")
	}
}

// S3: with nothing to install, enter saves and returns to the menu.
func TestProfilesSaveNothingToInstall(t *testing.T) {
	f := &fakeEnv{roles: []string{"desktop"}}
	f.plan.Items = []plan.Item{{Kind: "pacman", Name: "git", Status: plan.StatusOK}}
	f.roles = nil
	m := openedProfiles(t, f)
	if head := ansi.Strip(m.profilesHeader(false)); !strings.Contains(head, "Nothing to install.") || !strings.Contains(head, "[ enter: Save ]") {
		t.Fatalf("header:\n%s", head)
	}
	m, cmd := send(t, m, keyEnter)
	if cmd != nil || m.screen != screenMain {
		t.Fatalf("cmd nil = %v screen = %d", cmd == nil, m.screen)
	}
	checkResult(t, m, result{ok: true, title: "Roles saved: none (base only)", detail: "Everything they need is already in place."})
	if !reflect.DeepEqual(f.saves, [][]string{{}}) {
		t.Fatalf("saves = %v", f.saves)
	}
}

func TestProfilesSaveError(t *testing.T) {
	f := &fakeEnv{roles: []string{"desktop"}, saveErr: errors.New("read-only")}
	m := openedProfiles(t, f)
	m, cmd := send(t, m, keyEnter)
	if m.screen != screenProfiles || cmd != nil {
		t.Fatalf("screen = %d cmd nil = %v, want profiles and nil", m.screen, cmd == nil)
	}
	checkResult(t, m, result{title: "Roles not saved", detail: "Nothing was changed. Error: read-only"})
	if len(f.saves) != 1 || f.detects != 1 {
		t.Fatalf("saves = %v detects = %d, want 1 save and no re-detect", f.saves, f.detects)
	}
	for _, size := range []tea.WindowSizeMsg{{Width: 40, Height: 14}, {Width: 80, Height: 24}} {
		m, _ = send(t, m, size)
		checkView(t, m, size, "✗ Roles not saved", "Nothing was changed. Error: read-", "enter Save")
	}
	small := m.view.Height()
	if m, _ = send(t, m, keySpace); m.result != nil || m.view.Height() <= small {
		t.Fatalf("after a toggle: result = %+v, a plan of %d lines, was %d", m.result, m.view.Height(), small)
	}
}

// A role set the config rejects blocks saving; a failed probe shows and
// enter does nothing.
func TestProfilesPreviewErrorBlocksSave(t *testing.T) {
	f := &fakeEnv{roles: []string{"desktop"}, previewErr: errors.New("bad config")}
	m := openedProfiles(t, f)
	m, cmd := send(t, m, keyEnter)
	if f.saves != nil {
		t.Fatalf("Save called despite preview error: %v", f.saves)
	}
	if m.screen != screenProfiles || cmd != nil {
		t.Fatalf("screen = %d cmd nil = %v", m.screen, cmd == nil)
	}
	checkResult(t, m, result{title: "Roles not saved", detail: "Nothing was changed. Error: bad config"})

	g := &fakeEnv{probeErr: errors.New("pacman -T: exit status 2")}
	m = openedProfiles(t, g)
	if !strings.Contains(ansi.Strip(m.profilesHeader(false)), "✗ pacman -T: exit status 2") {
		t.Fatalf("header:\n%s", ansi.Strip(m.profilesHeader(false)))
	}
	if _, c := send(t, m, keyEnter); c != nil || g.saves != nil {
		t.Fatalf("enter after a failed probe: cmd nil = %v saves = %v", c == nil, g.saves)
	}
	// Reopening retries a failed probe.
	m, _ = send(t, m, keyEsc)
	g.probeErr = nil
	m, cmd = send(t, m, keyP)
	if m = deliver(t, m, cmd); m.plan == nil || g.probes != 2 {
		t.Fatalf("retry: plan = %v probes = %d, want a plan from a second probe", m.plan, g.probes)
	}

	h := &fakeEnv{loadErr: errors.New("config/base.toml: bad")}
	m = openedProfiles(t, h)
	if !strings.Contains(ansi.Strip(m.profilesHeader(false)), "✗ config/base.toml: bad") || m.plan != nil {
		t.Fatalf("load error: plan = %v header:\n%s", m.plan, ansi.Strip(m.profilesHeader(false)))
	}
}

// S3: the probe of what is installed is kept when Profiles closes, even when
// it answers after esc, and reused on reopen (the config, dotfiles and display
// file are read again, so a Display change shows) until an installation
// drops it; an answer from before the installation is ignored.
func TestProfilesSnapshot(t *testing.T) {
	f := &fakeEnv{roles: []string{"desktop"}}
	m, first := send(t, New(f.env()), keyP)
	m, _ = send(t, m, keyEsc)
	m, again := send(t, m, keyP) // reopened while the probe runs
	if again != nil || m.plan != nil {
		t.Fatalf("reopen while probing: cmd nil = %v plan = %v, want no second probe and no plan yet", again == nil, m.plan)
	}
	m, _ = send(t, m, keyEsc)
	m = deliver(t, m, first) // late: Profiles is closed
	if m.screen != screenMain || f.probes != 1 {
		t.Fatalf("late answer: screen = %d probes = %d", m.screen, f.probes)
	}

	m, _ = send(t, m, keyD)
	m, _ = send(t, m, keyEnter) // Display set
	m, cmd := send(t, m, keyP)
	if cmd != nil || m.plan == nil || f.probes != 1 || f.loads != 3 || f.writes != 1 {
		t.Fatalf("reopen: cmd nil = %v plan = %v probes = %d loads = %d writes = %d, want the kept probe and a fresh load",
			cmd == nil, m.plan, f.probes, f.loads, f.writes)
	}
	if last := f.installed[len(f.installed)-1]; last == nil || last != f.installed[0] {
		t.Fatal("plans do not come from the one probe")
	}

	m, _ = send(t, m, keyEsc)
	m, _ = send(t, m, applyDoneMsg{})
	m, cmd = send(t, m, keyP)
	if cmd == nil || m.plan != nil {
		t.Fatalf("after an installation: cmd nil = %v plan = %v, want a new probe", cmd == nil, m.plan)
	}
	m, _ = send(t, m, probed(t, first)) // from before the installation
	if m.plan != nil {
		t.Fatal("a probe from before the installation was used")
	}
	if m = deliver(t, m, cmd); m.plan == nil || f.probes != 3 {
		t.Fatalf("new probe: plan = %v probes = %d", m.plan, f.probes)
	}
}

// S3: esc discards the draft.
func TestProfilesEsc(t *testing.T) {
	f := &fakeEnv{roles: []string{"desktop"}}
	m := openedProfiles(t, f)
	m, _ = send(t, m, keySpace)
	m, cmd := send(t, m, keyEsc)
	if m.screen != screenMain || cmd != nil {
		t.Fatalf("screen = %d cmd nil = %v, want main and nil", m.screen, cmd == nil)
	}
	if f.saves != nil {
		t.Fatalf("Save called on esc: %v", f.saves)
	}
	m, _ = send(t, m, keyP)
	if got := m.chosen(); !reflect.DeepEqual(got, []string{"desktop"}) {
		t.Fatalf("reopened selection = %v, want the saved [desktop]", got)
	}
}

// S6: the Review installation screen loads the plan, confirms, re-plans and goes back.
func TestApplyScreen(t *testing.T) {
	f := &fakeEnv{plan: plan.Plan{Items: []plan.Item{{Kind: "pacman", Name: "git", Status: plan.StatusInstall}}}}
	m, cmd := send(t, New(f.env()), keyEnter) // Review installation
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
	if _, c := send(t, loaded, keyEnter); !isExec(c) {
		t.Fatal("enter with a plan did not start the installation")
	}
	if head := ansi.Strip(loaded.applyHeader()); !strings.Contains(head, "Review installation") || !strings.Contains(head, "[ enter: Start installation ]") {
		t.Fatalf("header:\n%s", head)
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

// checkResult compares the result the model shows; no status line is left.
func checkResult(t *testing.T, m Model, want result) {
	t.Helper()
	if m.result == nil || !reflect.DeepEqual(*m.result, want) {
		t.Fatalf("result = %+v\nwant %+v", m.result, want)
	}
	if m.status != "" {
		t.Fatalf("status = %q, want none", m.status)
	}
}

// The menu comes back with what the installation did, or what failed.
func TestApplyDone(t *testing.T) {
	const stays = "What did finish stays. Open Review installation to see what's left and retry."
	failed := []Failure{{"install", "Zed"}}
	exit := errors.New("exit status 1")
	for _, tc := range []struct {
		name             string
		err              error
		review, profiles result // from each screen
	}{
		{"ok", nil,
			result{ok: true, title: "Installation finished", detail: "Everything in the plan is in place. Skipped: git."},
			result{ok: true, title: "Installation finished", detail: "Roles saved: desktop. Everything in the plan is in place."}},
		{"failed", &runError{exit, Report{Failed: failed}},
			result{title: "Installation failed", failed: failed, detail: stays},
			result{title: "Installation failed", failed: failed, detail: "Roles saved: desktop. " + stays}},
		{"before any step", &runError{exit, Report{Error: "bad config"}},
			result{title: "Installation failed", detail: "Nothing was changed. Error: bad config"},
			result{title: "Installation failed", detail: "Roles saved: desktop. Nothing else was changed. Error: bad config"}},
		{"no report", exit,
			result{title: "Installation failed", detail: "It stopped before finishing. " + stays + " Error: exit status 1"},
			result{title: "Installation failed", detail: "Roles saved: desktop. It stopped before finishing. " + stays + " Error: exit status 1"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := skipEnv()
			f.roles = []string{"desktop"}
			m := loadedApply(t, f)
			m.status = "skip saved"
			m, _ = send(t, m, keySpace) // skip git
			m, cmd := send(t, m, applyDoneMsg{err: tc.err})
			if m.screen != screenMain || cmd != nil || f.plans != 1 || f.detects != 2 {
				t.Fatalf("screen = %d cmd nil = %v plans = %d detects = %d, want the main menu, no re-plan", m.screen, cmd == nil, f.plans, f.detects)
			}
			checkResult(t, m, tc.review)

			m, cmd = send(t, m, keyP)
			m = deliver(t, m, cmd)
			m, _ = send(t, m, keyEnter)
			m, _ = send(t, m, applyDoneMsg{err: tc.err})
			checkResult(t, m, tc.profiles)
		})
	}
}

// The result stays while nothing else is done, and goes when a screen opens.
func TestResultLifetime(t *testing.T) {
	f := skipEnv()
	m, probe := send(t, New(f.env()), keyP)
	m, _ = send(t, m, keyEsc)
	m, _ = send(t, m, keyD)
	m, _ = send(t, m, keyEnter)
	for _, msg := range []tea.Msg{keyDown, keyUp, tea.WindowSizeMsg{Width: 80, Height: 24}, probed(t, probe)} {
		if m, _ = send(t, m, msg); m.result == nil {
			t.Fatalf("%T cleared the result", msg)
		}
	}
	for _, k := range []tea.KeyPressMsg{{Code: 'a', Text: "a"}, keyP, keyD, keyR} {
		if opened, _ := send(t, m, k); opened.result != nil || opened.screen == screenMain {
			t.Errorf("%s: screen = %d result = %+v, want another screen without it", k, opened.screen, opened.result)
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
	m, first := send(t, New(f.env()), keyEnter) // Review installation: first request
	oldMsg := runPlanCmd(t, first)
	m, _ = send(t, m, tea.KeyPressMsg{Code: tea.KeyEsc})
	m, second := send(t, m, keyEnter) // Review installation again: second request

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
