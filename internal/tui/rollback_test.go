package tui

import (
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/Codenburg/cdots/internal/config"
	"github.com/Codenburg/cdots/internal/rollback"
)

var (
	keyY      = tea.KeyPressMsg{Code: 'y', Text: "y"}
	keyO      = tea.KeyPressMsg{Code: 'o', Text: "o"}
	keyPgDown = tea.KeyPressMsg{Code: tea.KeyPgDown}
)

// rollbackEnv has Everything, desktop with work, and develop with nothing to
// undo.
func rollbackEnv() *fakeEnv {
	zed := rollback.Item{Kind: "package", Name: "zed", Reason: "installed by cdots"}
	local := rollback.Item{Kind: "file", Name: "~/.config/alacritty/local.toml", Reason: "written by cdots, nothing was there before", Part: true}
	fish := rollback.Item{Kind: "link", Name: "~/.config/fish/config.fish", Reason: "your original, from backup/20261209-172433"}
	git := rollback.Item{Kind: "package", Name: "git", Reason: "there before cdots"}
	send := rollback.Item{Kind: "package", Name: "localsend", Reason: "there before cdots"}
	return &fakeEnv{apps: apps, rollbacks: []rollback.Plan{
		{Host: "box", Remove: []rollback.Item{zed, local}, Restore: []rollback.Item{fish}, Keep: []rollback.Item{git, send}},
		{Host: "box", Role: "desktop", Remove: []rollback.Item{local}, Restore: []rollback.Item{fish}, Keep: []rollback.Item{send}},
		{Host: "box", Role: "develop", Keep: []rollback.Item{git}},
	}}
}

// apps names what the fixtures hold, in display order.
var apps = []config.App{
	{ID: "brave-bin", Name: "Brave", About: "web browser"},
	{ID: "org.telegram.desktop", Name: "Telegram", About: "chat"},
	{ID: "localsend", Name: "LocalSend", About: "sends files to nearby devices"},
	{ID: "org.localsend.localsend_app", Name: "LocalSend", About: "sends files to nearby devices"},
	{ID: "zed", Name: "Zed", About: "code editor"},
	{ID: "git", Name: "Git", About: "keeps the history of code"},
	{ID: "flatpak", Name: "Flatpak", About: "support for Flatpak apps", Internal: true},
	{ID: "~/.config/alacritty/alacritty.toml", Name: "Alacritty", About: "look and keys of the terminal"},
	{ID: "~/.config/fish/config.fish", Name: "Fish", About: "how the command line starts"},
}

// item and part are plan items; a kind and a name are enough for most tests.
func item(kind, name, reason string) rollback.Item {
	return rollback.Item{Kind: kind, Name: name, Reason: reason}
}

func part(kind, name, reason string) rollback.Item {
	return rollback.Item{Kind: kind, Name: name, Reason: reason, Part: true}
}

// removed are Remove items cdots installed.
func removed(kind string, names ...string) []rollback.Item {
	var items []rollback.Item
	for _, name := range names {
		items = append(items, item(kind, name, "installed by cdots"))
	}
	return items
}

const original = "your original, from backup/20261209-172433"

var (
	alacritty = item("link", "~/.config/alacritty/alacritty.toml", original)
	fishLink  = item("link", "~/.config/fish/config.fish", original)
	roleOff   = item("role", "desktop", "will be turned off on this machine")
)

// richPlan has something in every section.
func richPlan() rollback.Plan {
	return rollback.Plan{Host: "box", Role: "desktop",
		Remove: slices.Concat(removed("package", "zed", "htop", "flatpak", "brave-bin"), removed("flatpak", "org.telegram.desktop"), []rollback.Item{
			part("package", "ada", "came with zed"),
			part("runtimes", "Flatpak runtimes", "the unused ones, they came with the apps"),
			part("remote", "flathub", "added by cdots"),
			part("file", "~/.config/alacritty/local.toml", "written by cdots, nothing was there before"),
			item("link", "~/.config/fish/config.fish", "linked by cdots, nothing was there before"), roleOff}),
		Restore: []rollback.Item{alacritty, item("shell", "/bin/bash", "your login shell before cdots")},
		Keep: []rollback.Item{item("package", "git", rollback.ThereBefore), item("flatpak", "org.localsend.localsend_app", rollback.ThereBefore),
			item("package", "localsend", rollback.ThereBefore), item("script", "fnm", rollback.NoRecord),
			item("package", "brave-beta", "needed by goverlay"), part("package", "ostree", "needed by mine")}}
}

// openedOn opens Rollback on the plans in a terminal of width x height, on the
// first role when there is one.
func openedOn(t *testing.T, width, height int, plans ...rollback.Plan) Model {
	t.Helper()
	m := openedRollback(t, &fakeEnv{apps: apps, rollbacks: plans})
	m, _ = send(t, m, tea.WindowSizeMsg{Width: width, Height: height})
	return m
}

// summaryText is all the highlighted plan shows, scrolled out or not.
func summaryText(m Model) string {
	lines := strings.Split(ansi.Strip(m.view.GetContent()), "\n")
	for i, l := range lines {
		lines[i] = strings.TrimRight(l, " ")
	}
	return strings.Join(lines, "\n")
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

// unwrapped is a view on one line, without its frame and boxes: hints and lists may
// wrap between any two words.
func unwrapped(view string) string {
	return strings.Join(strings.Fields(strings.NewReplacer("║", "", "│", "").Replace(view)), " ")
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
	if strings.Contains(content(), "Zed") || !strings.Contains(content(), "1 setting goes back") {
		t.Fatalf("desktop plan:\n%s", content())
	}
	m, _ = send(t, m, keyPgDown)
	if m.view.YOffset() == 0 {
		t.Fatal("pgdown did not scroll the plan")
	}
	m, _ = send(t, m, keyUp)
	if m.scope != 0 || m.view.YOffset() != 0 || !strings.Contains(content(), "Zed") {
		t.Fatalf("up: scope = %d offset = %d, want everything from its top:\n%s", m.scope, m.view.YOffset(), content())
	}
	if m, _ = send(t, m, keyUp); m.scope != 0 {
		t.Fatalf("up at top: scope = %d", m.scope)
	}
	for range 4 {
		m, _ = send(t, m, keyDown)
	}
	if m.scope != 2 || strings.Contains(content(), "goes back") || !strings.Contains(content(), "Git") {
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
	const stays = "What was undone stays undone. Open Rollback to see what's left and retry."
	failed := []Failure{{"remove", "Zed"}}
	exit := errors.New("exit status 1")
	developOff := item("role", "develop", "will be turned off on this machine")
	everything := rollback.Plan{Remove: []rollback.Item{roleOff, developOff}}
	desktop := rollback.Plan{Role: "desktop", Remove: []rollback.Item{roleOff}}
	for _, tc := range []struct {
		name     string
		plan     rollback.Plan
		roles    []string // the host file's, afterwards
		noConfig bool     // it does not load afterwards
		err      error
		want     result
	}{
		{"role off", desktop, []string{"develop"}, false, nil,
			result{ok: true, title: "Rolled back desktop", detail: "Everything the plan listed was undone. The role is now off."}},
		{"role still on", desktop, []string{"desktop"}, false, nil,
			result{ok: true, title: "Rolled back desktop", detail: "Everything the plan listed was undone."}},
		{"config error", desktop, nil, true, nil,
			result{ok: true, title: "Rolled back desktop", detail: "Everything the plan listed was undone."}},
		{"everything", everything, nil, false, nil,
			result{ok: true, title: "Rolled back everything", detail: "Everything the plan listed was undone. Roles now off: desktop, develop."}},
		{"failed", desktop, nil, false, &runError{exit, Report{Failed: failed}},
			result{title: "Rollback of desktop failed", failed: failed, detail: stays}},
		{"before any step", desktop, nil, false, &runError{exit, Report{Error: "read-only"}},
			result{title: "Rollback of desktop failed", detail: "Nothing was changed. Error: read-only"}},
		{"no report", desktop, nil, false, exit,
			result{title: "Rollback of desktop failed", detail: "It stopped before finishing. " + stays + " Error: exit status 1"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &fakeEnv{apps: apps, rollbacks: []rollback.Plan{tc.plan}, roles: []string{"desktop", "develop"}}
			m := openedProfiles(t, f)
			m, _ = send(t, m, keyEsc)
			m, cmd := send(t, m, keyR)
			m, _ = send(t, m, rollbackPlans(t, cmd))
			m, _ = send(t, m, keyEnter)
			m, _ = send(t, m, keyY)
			f.roles, f.noHostFile = tc.roles, tc.noConfig
			m, cmd = send(t, m, applyDoneMsg{rollback: true, err: tc.err})
			if m.screen != screenMain || cmd != nil || f.detects != 2 {
				t.Fatalf("screen = %d cmd = %v detects = %d, want the menu and 2", m.screen, cmd != nil, f.detects)
			}
			checkResult(t, m, tc.want)
			if m, cmd = send(t, m, keyP); !m.probing || cmd == nil {
				t.Fatal("Profiles kept the probe from before the rollback")
			}
		})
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

// S11: each option says in one line what it means.
func TestRollbackOptionLine(t *testing.T) {
	everything := func(p rollback.Plan) rollback.Plan { p.Role = ""; return p }
	tests := []struct {
		name string
		plan rollback.Plan
		want string
	}{
		{"everything", everything(richPlan()), "Everything   Back to how this machine was before cdots: 4 apps and tools go, 3 settings go back."},
		{"everything, one of each", rollback.Plan{Remove: removed("package", "zed"), Restore: []rollback.Item{fishLink}},
			"Everything   Back to how this machine was before cdots: 1 app goes, 1 setting goes back."},
		{"everything, only roles", rollback.Plan{Remove: []rollback.Item{roleOff}},
			"Everything   Back to how this machine was before cdots: no app or setting changes."},
		{"everything, nothing", rollback.Plan{Keep: []rollback.Item{item("package", "git", rollback.ThereBefore)}}, "Everything   There is nothing to undo."},
		{"nothing", rollback.Plan{Role: "develop"}, "develop   There is nothing to undo."},
		{"many apps", rollback.Plan{Role: "desktop", Remove: removed("package", "one", "two", "zed", "brave-bin", "org.telegram.desktop"), Restore: []rollback.Item{alacritty}},
			"desktop   Brave, Telegram, Zed and 2 more go; Alacritty goes back to your settings."},
		{"three apps", rollback.Plan{Role: "desktop", Remove: removed("package", "one", "zed", "brave-bin")}, "desktop   Brave, Zed and one go."},
		{"one app", rollback.Plan{Role: "develop", Remove: append(removed("package", "zed"), part("package", "ada", "came with zed"))}, "develop   Zed goes."},
		{"only settings", rollback.Plan{Role: "develop", Restore: []rollback.Item{fishLink, alacritty}}, "develop   Alacritty and Fish go back to your settings."},
		{"settings you had none of, and the login shell", rollback.Plan{Role: "develop", Remove: []rollback.Item{fishLink},
			Restore: []rollback.Item{item("shell", "/bin/bash", "your login shell before cdots")}},
			"develop   Fish goes back to its default; your login shell goes back to bash."},
		{"only defaults", rollback.Plan{Role: "develop", Remove: []rollback.Item{fishLink, alacritty}}, "develop   Alacritty and Fish go back to their defaults."},
		{"only the login shell", rollback.Plan{Role: "develop", Restore: []rollback.Item{item("shell", "/bin/bash", "")}}, "develop   Your login shell goes back to bash."},
		{"only turned off", rollback.Plan{Role: "desktop", Remove: []rollback.Item{roleOff}}, "desktop   No app or setting changes."},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.plan.Host = "box"
			view := ansi.Strip(openedOn(t, 140, 40, tt.plan).View().Content)
			if !strings.Contains(view, "› "+tt.want+" ") {
				t.Errorf("view misses %q:\n%s", tt.want, view)
			}
		})
	}
}

// S12 S13 S15 S16: the result in plain words: what goes, by its real name and
// in the order of apps.toml, what goes back, what stays, and what is turned off.
func TestRollbackSummary(t *testing.T) {
	want := `− You lose 4 apps and tools
    Brave        web browser
    Telegram     chat
    Zed          code editor
    htop
← 3 settings go back to how they were
    Alacritty    look and keys of the terminal
    Fish         back to its default, you had none
    Login shell  back to bash
✓ 2 apps and tools stay, you had them before cdots
    LocalSend, Git
✓ 1 app stays, cdots has no record of installing it
    fnm
    Your files, app data and app settings stay too, and so do system upgrades.
! Stays although cdots installed it
    brave-beta   needed by goverlay

desktop will be turned off on this machine. To get it back, turn it on in Profiles.
▸ 5 internal parts go too: dependencies and Flatpak support   (o shows them)`
	if got := summaryText(openedOn(t, 110, 50, richPlan())); got != want {
		t.Errorf("summary =\n%s\nwant\n%s", got, want)
	}

	for _, tt := range []struct {
		name string
		plan rollback.Plan
		want string
	}{
		{"nothing to say but what always stays", rollback.Plan{}, "✓ Your files, app data and app settings stay, and so do system upgrades."},
		{"one of each", rollback.Plan{Remove: removed("package", "zed"), Restore: []rollback.Item{fishLink}, Keep: []rollback.Item{item("package", "git", rollback.ThereBefore)}},
			`− You lose 1 app
    Zed   code editor
← 1 setting goes back to how it was
    Fish  how the command line starts
✓ 1 app stays, you had it before cdots
    Git
    Your files, app data and app settings stay too, and so do system upgrades.`},
		{"several roles", rollback.Plan{Remove: []rollback.Item{item("role", "desktop", ""), item("role", "develop", "")}},
			`✓ Your files, app data and app settings stay, and so do system upgrades.

desktop and develop will be turned off on this machine. To get them back, turn them on in Profiles.`},
		{"kept for a technical reason", rollback.Plan{Keep: []rollback.Item{
			item("link", "~/.config/alacritty/alacritty.toml", "your original is no longer in backup/x"),
			item("link", "~/.config/fish/config.fish", "yours, you replaced the cdots link"),
			item("shell", "/usr/bin/fish", "you changed it after cdots did"),
			item("role", "desktop", "stays turned on on this machine: the host file would not load without it: x"),
		}}, `✓ Your files, app data and app settings stay, and so do system upgrades.
! Stays although cdots installed it
    Alacritty settings  could not go back, o shows why
    Fish settings       yours, you changed them
    Login shell         you changed it after cdots did

desktop stays turned on on this machine, o shows why.
▸ More details   (o shows them)`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := summaryText(openedOn(t, 110, 50, tt.plan)); got != tt.want {
				t.Errorf("summary =\n%s\nwant\n%s", got, tt.want)
			}
		})
	}
}

// S14: o expands the internals, with what stays marked, and they stay that way
// while moving; opening the screen again starts collapsed.
func TestRollbackDetails(t *testing.T) {
	everything := richPlan()
	everything.Role = ""
	m := openedOn(t, 110, 50, everything, richPlan())
	if view := unwrapped(ansi.Strip(m.View().Content)); strings.Contains(view, "ostree") || !strings.Contains(view, "o details") {
		t.Fatalf("collapsed:\n%s", view)
	}
	want := `▾ 5 internal parts go too: dependencies and Flatpak support   (o hides them)
    package   flatpak                         installed by cdots
    package   ada                             came with zed
    runtimes  Flatpak runtimes                the unused ones, they came with the apps
    remote    flathub                         added by cdots
    file      ~/.config/alacritty/local.toml  written by cdots, nothing was there before
    package   ostree                          stays: needed by mine`
	m, _ = send(t, m, keyO)
	for _, step := range []tea.KeyPressMsg{keyUp, keyDown} {
		if got := summaryText(m); !strings.HasSuffix(got, "\n"+want) {
			t.Errorf("expanded:\n%s\nwant at the end\n%s", got, want)
		}
		m, _ = send(t, m, step)
	}
	m, _ = send(t, m, keyO)
	if got := summaryText(m); strings.Contains(got, "ostree") || !strings.HasSuffix(got, "(o shows them)") {
		t.Errorf("collapsed again:\n%s", got)
	}

	m, _ = send(t, m, keyO)
	m, _ = send(t, m, keyEsc)
	m, cmd := send(t, m, keyR)
	if m, _ = send(t, m, rollbackPlans(t, cmd)); m.showOK {
		t.Error("opened again: still expanded")
	}

	// On a short terminal o also brings the details into view.
	m, _ = send(t, openedOn(t, 80, 24, everything, richPlan()), keyO)
	if view := ansi.Strip(m.View().Content); !strings.Contains(view, "stays: needed by mine") {
		t.Errorf("80x24, expanded:\n%s", view)
	}
	// Nothing collapsed: no key for it.
	m = openedOn(t, 110, 50, rollback.Plan{Remove: removed("package", "zed")})
	if view := ansi.Strip(m.View().Content); strings.Contains(view, "o details") || strings.Contains(view, "▸") {
		t.Errorf("no internals:\n%s", view)
	}
}

// S15: none of cdots' own words, nor a path, until the details are expanded.
func TestRollbackPlainWords(t *testing.T) {
	technical := regexp.MustCompile(`(?i)host file|\b(packages?|links?|dotfiles?|runtimes?|remotes?)\b|/bin|~/|backup/`)
	for _, items := range [][]rollback.Item{nil, {
		item("link", "~/.config/fish/config.fish", "yours, it links to ~/mine/config.fish"),
		item("link", "~/.config/alacritty/alacritty.toml", "cannot be inspected: lstat /home/u: permission denied"),
		item("shell", "/usr/bin/fish", "your old one, /bin/bash, is no longer there"),
		item("role", "desktop", "stays turned on on this machine: the host file would not load without it: /repo/x.toml"),
	}} {
		p := richPlan()
		p.Keep = append(p.Keep, items...)
		m := openedOn(t, 140, 60, p)
		if words := technical.FindAllString(ansi.Strip(m.View().Content), -1); words != nil {
			t.Errorf("the screen says %q:\n%s", words, ansi.Strip(m.View().Content))
		}
		m, _ = send(t, m, keyO)
		for _, it := range items {
			if view := strings.ReplaceAll(unwrapped(ansi.Strip(m.View().Content)), " ·", ""); !strings.Contains(view, it.Name+" stays") || !strings.Contains(view, it.Reason) {
				t.Errorf("the details miss %q:\n%s", it.Reason, view)
			}
		}
	}
}

// S16: one line says that y does it for real, only when there is something to
// undo; remove, restore and keep have their own glyph and color.
func TestRollbackConfirmLine(t *testing.T) {
	everything := richPlan()
	everything.Role = ""
	m := openedOn(t, 110, 50, everything, richPlan(), rollback.Plan{Role: "develop"})
	for _, tt := range []struct {
		move tea.KeyPressMsg
		name string // what y rolls back; empty: nothing
	}{{keyR, "desktop"}, {keyUp, "everything"}, {keyDown, "desktop"}, {keyDown, ""}} {
		m, _ = send(t, m, tt.move)
		view := ansi.Strip(m.View().Content)
		if tt.name == "" {
			for _, not := range []string{"for real", "press y", "y roll back"} {
				if strings.Contains(view, not) {
					t.Errorf("nothing to undo, but the screen says %q:\n%s", not, view)
				}
			}
			continue
		}
		for _, want := range []string{"Rollback   Nothing changes until you press y.", "  y  Roll back " + tt.name + " for real. It starts right away.", "• y roll back " + tt.name + " for real •"} {
			if !strings.Contains(view, want) {
				t.Errorf("view misses %q:\n%s", want, view)
			}
		}
	}
	m, _ = send(t, m, keyUp)
	for glyph, style := range map[string]lipgloss.Style{"−": removeStyle, "←": restoreStyle, "✓": keepStyle, "!": keepStyle} {
		if lipgloss.Width(glyph) != 1 {
			t.Errorf("%s is not one cell wide", glyph)
		}
		before, _, found := strings.Cut(m.view.GetContent(), glyph+" ")
		if color := style.Render("x"); !found || !strings.HasSuffix(before, color[:strings.Index(color, "x")]) {
			t.Errorf("%s is not in its color", glyph)
		}
	}
	if removeStyle.GetForeground() == restoreStyle.GetForeground() || restoreStyle.GetForeground() == keepStyle.GetForeground() || removeStyle.GetForeground() == keepStyle.GetForeground() {
		t.Error("remove, restore and keep share a color")
	}
}

// The screen fits any terminal, scrolls to its end and keeps the y line and
// the options in view; a short one drops the intro.
func TestRollbackView(t *testing.T) {
	everything := richPlan()
	everything.Role = ""
	m := openedOn(t, 100, 40, everything, richPlan(), rollback.Plan{Role: "develop"})
	m, _ = send(t, m, keyO)
	for _, size := range []tea.WindowSizeMsg{{Width: 100, Height: 40}, {Width: 80, Height: 24}, {Width: 50, Height: 40}, {Width: 50, Height: 24}, {Width: 40, Height: 30}} {
		for _, k := range []tea.KeyPressMsg{keyUp, keyDown} {
			m, _ = send(t, m, k)
			m, _ = send(t, m, size)
			for range 30 {
				m, _ = send(t, m, tea.KeyPressMsg{Code: tea.KeyPgUp})
			}
			view := ansi.Strip(m.View().Content)
			if w, h := lipgloss.Size(view); w > size.Width || h > size.Height {
				t.Errorf("view is %dx%d on %dx%d", w, h, size.Width, size.Height)
			}
			if w := lipgloss.Width(m.view.GetContent()); w > size.Width-4 {
				t.Errorf("%dx%d: the summary is %d wide", size.Width, size.Height, w)
			}
			for _, want := range []string{"Everything Back to", "desktop Brave,", "develop There is", "for real. It starts right away.", "You lose 4"} {
				if !strings.Contains(unwrapped(view), want) {
					t.Errorf("%dx%d misses %q:\n%s", size.Width, size.Height, want, view)
				}
			}
			if intro := strings.Contains(unwrapped(view), "Nothing changes until"); intro != (size.Height == 40 || size.Width == 80) {
				t.Errorf("%dx%d: intro = %v:\n%s", size.Width, size.Height, intro, view)
			}
			for range 30 {
				m, _ = send(t, m, keyPgDown)
			}
			if view := unwrapped(ansi.Strip(m.View().Content)); !strings.Contains(view, "needed by mine") {
				t.Errorf("%dx%d: pgdown does not reach the end:\n%s", size.Width, size.Height, view)
			}
		}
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
	m.result = &result{ok: true, title: "Rolled back desktop", detail: "Everything the plan listed was undone. The role is now off."}
	for _, size := range []tea.WindowSizeMsg{{Width: 110, Height: 34}, {Width: 80, Height: 24}, {Width: 80, Height: 12}, {Width: 40, Height: 14}} {
		m, _ = send(t, m, size)
		view := ansi.Strip(m.View().Content)
		if w, h := lipgloss.Size(view); w > size.Width || h > size.Height {
			t.Errorf("view is %dx%d on %dx%d", w, h, size.Width, size.Height)
		}
		for _, want := range []string{"Review installation", "Profiles", "Display", "Rollback", "Benchmarks", "Quit", "r rollback", "q quit", "✓ Rolled back desktop"} {
			if !strings.Contains(unwrapped(view), want) {
				t.Errorf("%dx%d misses %q:\n%s", size.Width, size.Height, want, view)
			}
		}
		if logo := strings.Contains(view, "⣿"); logo != (size.Width == 110) {
			t.Errorf("%dx%d: logo = %v", size.Width, size.Height, logo)
		}
	}
}
