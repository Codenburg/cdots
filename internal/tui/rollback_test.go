package tui

import (
	"errors"
	"fmt"
	"io"
	"reflect"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/Codenburg/cdots/internal/rollback"
)

var (
	keyY      = tea.KeyPressMsg{Code: 'y', Text: "y"}
	keyPgDown = tea.KeyPressMsg{Code: tea.KeyPgDown}
)

// rollbackEnv has Everything, desktop with work, and develop with nothing to
// undo.
func rollbackEnv() *fakeEnv {
	zed := rollback.Item{Kind: "package", Name: "zed", Reason: "installed by cdots"}
	local := rollback.Item{Kind: "file", Name: "~/.config/alacritty/local.toml", Reason: "written by cdots, nothing was there before"}
	fish := rollback.Item{Kind: "link", Name: "~/.config/fish/config.fish", Reason: "your original, from backup/20261209-172433"}
	git := rollback.Item{Kind: "package", Name: "git", Reason: "there before cdots"}
	send := rollback.Item{Kind: "package", Name: "localsend", Reason: "there before cdots"}
	return &fakeEnv{rollbacks: []rollback.Plan{
		{Host: "box", Remove: []rollback.Item{zed, local}, Restore: []rollback.Item{fish}, Keep: []rollback.Item{git, send}},
		{Host: "box", Role: "desktop", Remove: []rollback.Item{local}, Restore: []rollback.Item{fish}, Keep: []rollback.Item{send}},
		{Host: "box", Role: "develop", Keep: []rollback.Item{git}},
	}}
}

// openedRollback opens Rollback and delivers its plans.
func openedRollback(t *testing.T, f *fakeEnv) Model {
	t.Helper()
	m, cmd := send(t, New(f.env()), keyR)
	m, _ = send(t, m, rollbackPlans(t, cmd))
	return m
}

// rollbackPlans runs cmd, which must plan the rollbacks, and returns its message.
func rollbackPlans(t *testing.T, cmd tea.Cmd) rollbackMsg {
	t.Helper()
	if cmd == nil {
		t.Fatal("cmd is nil, want the rollback plans")
	}
	msg, ok := cmd().(rollbackMsg)
	if !ok {
		t.Fatal("cmd did not plan the rollbacks")
	}
	return msg
}

// execArgv is the command cmd suspends the TUI for, nil when it does not.
func execArgv(cmd tea.Cmd) []string {
	if !isExec(cmd) {
		return nil
	}
	v := reflect.ValueOf(cmd()).FieldByName("cmd").Elem().Elem().FieldByName("argv")
	var argv []string
	for i := range v.Len() {
		argv = append(argv, v.Index(i).String())
	}
	return argv
}

// unwrapped is a view on one line, without its frame: hints and lists may
// wrap between any two words.
func unwrapped(view string) string {
	return strings.Join(strings.Fields(strings.ReplaceAll(view, "║", "")), " ")
}

// S3: r opens Rollback at once and plans every scope, once, in the
// background; the cursor then starts on the first role.
func TestRollbackOpen(t *testing.T) {
	f := rollbackEnv()
	m, cmd := send(t, New(f.env()), keyR)
	if m.screen != screenRollback || !m.loading || f.rollbkRuns != 0 {
		t.Fatalf("r: screen = %d loading = %v runs = %d, want rollback, planning in the background", m.screen, m.loading, f.rollbkRuns)
	}
	if view := ansi.Strip(m.View().Content); !strings.Contains(view, "Probing this machine…") || strings.Contains(view, "y roll back") {
		t.Errorf("view while planning:\n%s", view)
	}
	m, cmd = send(t, m, rollbackPlans(t, cmd))
	if m.loading || cmd != nil || f.rollbkRuns != 1 || m.scope != 1 {
		t.Fatalf("planned: loading = %v cmd nil = %v runs = %d scope = %d, want one run and the first role", m.loading, cmd == nil, f.rollbkRuns, m.scope)
	}

	f.rollbacks = f.rollbacks[:1]
	if m = openedRollback(t, f); m.scope != 0 {
		t.Errorf("no role recorded: scope = %d, want everything", m.scope)
	}
}

// Plans that arrive after leaving the screen, or answer an earlier opening,
// are ignored; so is a Review installation plan that arrives here.
func TestRollbackIgnoresStalePlans(t *testing.T) {
	f := rollbackEnv()
	m, first := send(t, New(f.env()), keyR)
	left, _ := send(t, m, keyEsc)
	if left, _ = send(t, left, rollbackPlans(t, first)); left.screen != screenMain || left.rollbacks != nil {
		t.Fatalf("after esc: screen = %d plans = %v, want the menu and none", left.screen, left.rollbacks)
	}
	m, second := send(t, left, keyR)
	m, _ = send(t, m, rollbackPlans(t, first))
	if _, c := send(t, m, keyY); !m.loading || m.rollbacks != nil || c != nil {
		t.Fatalf("earlier plans used: loading = %v plans = %v", m.loading, m.rollbacks)
	}
	if m, _ = send(t, m, rollbackPlans(t, second)); m.loading || len(m.rollbacks) != 3 {
		t.Fatalf("latest plans: loading = %v plans = %v", m.loading, m.rollbacks)
	}

	m, review := send(t, New(f.env()), keyEnter)
	m, _ = send(t, m, keyEsc)
	m, _ = send(t, m, keyR)
	if m, _ = send(t, m, runPlanCmd(t, review)); !m.loading || m.plan != nil {
		t.Fatalf("Review's plan used on Rollback: loading = %v plan = %v", m.loading, m.plan)
	}
}

// Up and down move between the scopes, stop at the ends and show the scope's
// plan from its top.
func TestRollbackMove(t *testing.T) {
	f := rollbackEnv()
	for i := range 40 {
		f.rollbacks[0].Keep = append(f.rollbacks[0].Keep, rollback.Item{Kind: "script", Name: fmt.Sprintf("s%02d", i), Reason: "there before cdots"})
	}
	f.rollbacks[1].Keep = f.rollbacks[0].Keep
	m := openedRollback(t, f)
	m, _ = send(t, m, tea.WindowSizeMsg{Width: 80, Height: 24})
	content := func() string { return ansi.Strip(m.view.GetContent()) }
	if strings.Contains(content(), "zed") || !strings.Contains(content(), "Remove (1)") {
		t.Fatalf("desktop plan:\n%s", content())
	}
	m, _ = send(t, m, keyPgDown)
	if m.view.YOffset() == 0 {
		t.Fatal("pgdown did not scroll the plan")
	}
	m, _ = send(t, m, keyUp)
	if m.scope != 0 || m.view.YOffset() != 0 || !strings.Contains(content(), "zed") {
		t.Fatalf("up: scope = %d offset = %d, want everything from its top:\n%s", m.scope, m.view.YOffset(), content())
	}
	if m, _ = send(t, m, keyUp); m.scope != 0 {
		t.Fatalf("up at top: scope = %d", m.scope)
	}
	for range 4 {
		m, _ = send(t, m, keyDown)
	}
	if m.scope != 2 || strings.Contains(content(), "Remove") {
		t.Fatalf("down at bottom: scope = %d, want 2 and its plan:\n%s", m.scope, content())
	}
	if f.rollbkRuns != 1 {
		t.Fatalf("moving planned again: %d runs", f.rollbkRuns)
	}
}

// S4: y runs cdots rollback for the highlighted scope, once: every key is
// ignored until it returns.
func TestRollbackConfirm(t *testing.T) {
	for _, tc := range []struct {
		name string
		move []tea.KeyPressMsg
		want []string
	}{
		{"role", nil, []string{"cdots", "rollback", "desktop"}},
		{"everything", []tea.KeyPressMsg{keyUp}, []string{"cdots", "rollback", ""}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := openedRollback(t, rollbackEnv())
			for _, k := range tc.move {
				m, _ = send(t, m, k)
			}
			m, cmd := send(t, m, keyY)
			if got := execArgv(cmd); !slices.Equal(got, tc.want) {
				t.Fatalf("y ran %q, want %q", got, tc.want)
			}
			scope := m.scope
			for _, queued := range []tea.KeyPressMsg{keyY, keyEnter, keyUp, keyDown, keyEsc, keyR, {Code: 'q', Text: "q"}, {Code: 'c', Mod: tea.ModCtrl}} {
				m, cmd = send(t, m, queued)
				if cmd != nil || m.screen != screenRollback || m.scope != scope {
					t.Fatalf("queued %s: cmd = %v screen = %d scope = %d", queued, cmd != nil, m.screen, m.scope)
				}
			}
		})
	}
}

// S4: nothing but y on a loaded plan with something to undo starts a
// rollback; enter says which key does.
func TestRollbackNotStarted(t *testing.T) {
	f := rollbackEnv()
	loading, _ := send(t, New(f.env()), keyR)
	for _, k := range []tea.KeyPressMsg{keyY, keyEnter, keyUp, keyDown, keyPgDown, keySpace} {
		m, cmd := send(t, loading, k)
		if cmd != nil || m.installing || m.status != "" || m.scope != 0 || m.screen != screenRollback {
			t.Errorf("%s while planning: cmd = %v status = %q scope = %d", k, cmd != nil, m.status, m.scope)
		}
	}
	for _, k := range []tea.KeyPressMsg{{Code: 'q', Text: "q"}, {Code: 'c', Mod: tea.ModCtrl}} {
		if _, cmd := send(t, loading, k); cmd == nil || cmd() != (tea.QuitMsg{}) {
			t.Errorf("%s while planning did not quit", k)
		}
	}

	m := openedRollback(t, f)
	m, cmd := send(t, m, keyEnter)
	if cmd != nil || m.installing || m.status != "press y to roll back" {
		t.Errorf("enter: cmd = %v status = %q", cmd != nil, m.status)
	}
	for _, k := range []tea.KeyPressMsg{keySpace, keyR, {Code: 'Y', Text: "Y"}, {Code: 'y', Mod: tea.ModCtrl}} {
		if n, cmd := send(t, m, k); execArgv(cmd) != nil || n.installing {
			t.Errorf("%s started a rollback", k)
		}
	}

	m, _ = send(t, m, keyDown) // develop: nothing to undo
	if m.status != "" {
		t.Errorf("status after moving = %q", m.status)
	}
	for _, k := range []tea.KeyPressMsg{keyY, keyEnter} {
		if n, cmd := send(t, m, k); cmd != nil || n.installing || n.status != "" {
			t.Errorf("%s with nothing to undo: cmd = %v status = %q", k, cmd != nil, n.status)
		}
	}
}

func TestRollbackEsc(t *testing.T) {
	m := openedRollback(t, rollbackEnv())
	m, _ = send(t, m, keyEnter)
	m, cmd := send(t, m, keyEsc)
	if m.screen != screenMain || cmd != nil || m.status != "" {
		t.Fatalf("esc: screen = %d cmd = %v status = %q", m.screen, cmd != nil, m.status)
	}
}

// The menu comes back with the result, and what is installed is probed again.
func TestRollbackDone(t *testing.T) {
	for _, tc := range []struct {
		err    error
		status string
	}{
		{nil, "Rollback finished."},
		{errors.New("exit status 1"), "Rollback failed: exit status 1"},
	} {
		f := rollbackEnv()
		m := openedProfiles(t, f)
		m, _ = send(t, m, keyEsc)
		m, cmd := send(t, m, keyR)
		m, _ = send(t, m, rollbackPlans(t, cmd))
		m, _ = send(t, m, keyY)
		m, cmd = send(t, m, applyDoneMsg{rollback: true, err: tc.err})
		if m.screen != screenMain || cmd != nil || m.status != tc.status || f.detects != 2 {
			t.Fatalf("screen = %d cmd = %v status = %q detects = %d, want the menu, %q and 2", m.screen, cmd != nil, m.status, f.detects, tc.status)
		}
		if m, cmd = send(t, m, keyP); !m.probing || cmd == nil {
			t.Fatal("Profiles kept the probe from before the rollback")
		}
	}
}

func TestRollbackLoadError(t *testing.T) {
	f := rollbackEnv()
	f.rollbkErr = errors.New("installed.json: unexpected end of JSON input")
	m := openedRollback(t, f)
	view := ansi.Strip(m.View().Content)
	if m.loading || !strings.Contains(view, "✗ installed.json: unexpected end of JSON input") || strings.Contains(view, "y roll back") {
		t.Errorf("view:\n%s", view)
	}
	for _, k := range []tea.KeyPressMsg{keyY, keyEnter, keyUp, keyDown} {
		if n, cmd := send(t, m, k); cmd != nil || n.installing || n.status != "" {
			t.Errorf("%s after an error: cmd = %v status = %q", k, cmd != nil, n.status)
		}
	}
	f.rollbkErr = nil
	m, _ = send(t, m, keyEsc)
	m, cmd := send(t, m, keyR)
	if m, _ = send(t, m, rollbackPlans(t, cmd)); m.rollbackErr != nil || len(m.rollbacks) != 3 {
		t.Errorf("reopened: err = %v plans = %v", m.rollbackErr, m.rollbacks)
	}
}

// S4: the screen lists the scopes and shows what is removed, restored and
// kept, with counts and reasons, what always stays, and its keys.
func TestRollbackView(t *testing.T) {
	m := openedRollback(t, rollbackEnv())
	for _, size := range []tea.WindowSizeMsg{{Width: 100, Height: 40}, {Width: 80, Height: 24}, {Width: 40, Height: 16}} {
		m, _ = send(t, m, size)
		view := ansi.Strip(m.View().Content)
		if w, h := lipgloss.Size(view); w > size.Width || h > size.Height {
			t.Errorf("view is %dx%d on %dx%d", w, h, size.Width, size.Height)
		}
		for _, want := range []string{"Rollback Everything › desktop develop", "y roll back desktop", "Remove (1)"} {
			if size.Height > 16 {
				want = strings.Replace(want, "Rollback E", "never touched. E", 1)
			}
			if !strings.Contains(unwrapped(view), want) {
				t.Errorf("%dx%d misses %q", size.Width, size.Height, want)
			}
		}
		flat := func(s string) string { return strings.Join(strings.Fields(s), "") }
		var cli strings.Builder
		if err := rollback.Render(&cli, m.rollbacks[m.scope]); err != nil {
			t.Fatal(err)
		}
		lines := strings.Split(strings.TrimSpace(cli.String()), "\n")
		for _, want := range []string{
			"Remove (1)", "file ~/.config/alacritty/local.toml · written by cdots, nothing was there before",
			"Restore (1)", "link ~/.config/fish/config.fish · your original, from backup/20261209-172433",
			"Keep (1)", "package localsend · there before cdots",
			lines[len(lines)-1], // the CLI's line about what always stays
		} {
			if content := ansi.Strip(m.view.GetContent()); !strings.Contains(flat(content), flat(want)) {
				t.Errorf("%dx%d: plan misses %q:\n%s", size.Width, size.Height, want, content)
			}
		}
		for range 9 {
			m, _ = send(t, m, keyPgDown)
		}
		if view := ansi.Strip(m.View().Content); !strings.Contains(view, "stay.") {
			t.Errorf("%dx%d: pgdown does not reach the end:\n%s", size.Width, size.Height, view)
		}
		for range 9 {
			m, _ = send(t, m, tea.KeyPressMsg{Code: tea.KeyPgUp})
		}
	}
	m, _ = send(t, m, tea.WindowSizeMsg{Width: 100, Height: 40})
	if view := ansi.Strip(m.View().Content); !strings.Contains(view, "1 to remove, 1 to restore, 1 to keep   [ y: Roll back desktop ]") || !strings.Contains(view, "pgup/pgdn scroll • esc back • q quit") {
		t.Errorf("view:\n%s", view)
	}
	m, _ = send(t, m, keyUp)
	if view := ansi.Strip(m.View().Content); !strings.Contains(view, "[ y: Roll back everything ]") || !strings.Contains(view, "y roll back everything") {
		t.Errorf("everything:\n%s", view)
	}
}

// With nothing recorded the screen says so and offers no y.
func TestRollbackNothing(t *testing.T) {
	f := rollbackEnv()
	f.rollbacks = []rollback.Plan{{Host: "box"}}
	m := openedRollback(t, f)
	view := ansi.Strip(m.View().Content)
	if !strings.Contains(view, "There is nothing to undo.") || strings.Contains(view, "oll back everything") {
		t.Errorf("view:\n%s", view)
	}
	if n, cmd := send(t, m, keyY); cmd != nil || n.installing {
		t.Error("y started a rollback of nothing")
	}
}

// The main menu shows every item, and its key hints, on a small terminal too;
// the logo still fits where the README says.
func TestMainMenuFits(t *testing.T) {
	m := New((&fakeEnv{roles: []string{"desktop"}, checkout: "/repo"}).env())
	m.status = "Rollback finished."
	for _, size := range []tea.WindowSizeMsg{{Width: 110, Height: 34}, {Width: 80, Height: 24}, {Width: 80, Height: 12}, {Width: 40, Height: 14}} {
		m, _ = send(t, m, size)
		view := ansi.Strip(m.View().Content)
		if w, h := lipgloss.Size(view); w > size.Width || h > size.Height {
			t.Errorf("view is %dx%d on %dx%d", w, h, size.Width, size.Height)
		}
		for _, want := range []string{"Review installation", "Profiles", "Display", "Rollback", "Benchmarks", "Quit", "r rollback", "q quit"} {
			if !strings.Contains(unwrapped(view), want) {
				t.Errorf("%dx%d misses %q:\n%s", size.Width, size.Height, want, view)
			}
		}
		if logo := strings.Contains(view, "⣿"); logo != (size.Width == 110) {
			t.Errorf("%dx%d: logo = %v", size.Width, size.Height, logo)
		}
	}
}

// The prompt after the command names what ran.
func TestApplyCommand_Run(t *testing.T) {
	for _, tc := range []struct{ action, program, want string }{
		{"installation", "true", "\ncdots: installation finished. Press Enter to return to the menu."},
		{"installation", "false", "\ncdots: installation failed (exit status 1). Press Enter to return to the menu."},
		{"rollback", "true", "\ncdots: rollback finished. Press Enter to return to the menu."},
		{"rollback", "false", "\ncdots: rollback failed (exit status 1). Press Enter to return to the menu."},
	} {
		var out strings.Builder
		c := newApplyCommand(tc.action, []string{tc.program})
		c.SetStdin(strings.NewReader("\n"))
		c.SetStdout(&out)
		c.SetStderr(io.Discard)
		if err := c.Run(); out.String() != tc.want || (err != nil) != (tc.program == "false") {
			t.Errorf("%s %s: printed %q, %v; want %q", tc.action, tc.program, out.String(), err, tc.want)
		}
	}
}
