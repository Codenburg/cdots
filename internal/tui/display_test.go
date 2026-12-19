package tui

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/Codenburg/cdots/internal/plan"
)

var keyD = tea.KeyPressMsg{Code: 'd', Text: "d"}

// S2: the Display cursor starts at the current size, else the suggested
// one, else medium; it stops at the ends.
func TestDisplayCursor(t *testing.T) {
	for _, tc := range []struct {
		info DisplayInfo
		want int
	}{
		{DisplayInfo{Current: "large", Suggested: "small"}, 2},
		{DisplayInfo{Suggested: "small", Reason: "eDP-1: 11.6″"}, 0},
		{DisplayInfo{}, 1},
	} {
		f := &fakeEnv{display: tc.info}
		m, cmd := send(t, New(f.env()), keyD)
		if m.screen != screenDisplay || cmd != nil {
			t.Fatalf("d: screen = %d cmd nil = %v, want display and nil", m.screen, cmd == nil)
		}
		if m.displayCursor != tc.want {
			t.Errorf("%+v: cursor = %d, want %d", tc.info, m.displayCursor, tc.want)
		}
	}

	f := &fakeEnv{display: DisplayInfo{Suggested: "small"}}
	m, _ := send(t, New(f.env()), keyD)
	m, _ = send(t, m, keyUp)
	if m.displayCursor != 0 {
		t.Fatalf("up at top: cursor = %d", m.displayCursor)
	}
	for range 3 {
		m, _ = send(t, m, keyDown)
	}
	if m.displayCursor != 2 {
		t.Fatalf("down at bottom: cursor = %d, want 2", m.displayCursor)
	}
}

// S2: the screen says what it detected and which size it suggests.
func TestDisplayView(t *testing.T) {
	f := &fakeEnv{display: DisplayInfo{Current: "medium", Suggested: "small", Reason: "eDP-1: 11.6″, 1366 px wide"}}
	m, _ := send(t, New(f.env()), keyD)
	view := ansi.Strip(m.viewDisplay())
	for _, want := range []string{"Display", "Detected eDP-1: 11.6″, 1366 px wide → Small suggested",
		"Small  laptops up to ~14″ · font 10.5, padding 6", "Large  27″+ or 4K · font 14, padding 14", "current", "suggested"} {
		if !strings.Contains(view, want) {
			t.Errorf("view does not contain %q:\n%s", want, view)
		}
	}
	m, _ = send(t, New((&fakeEnv{}).env()), keyD)
	if view := m.viewDisplay(); !strings.Contains(view, "Monitor size could not be read; pick one.") {
		t.Errorf("view without a monitor:\n%s", view)
	}
}

// S2: enter saves the size, re-detects and opens Apply setup; an error stays.
func TestDisplaySave(t *testing.T) {
	f := &fakeEnv{display: DisplayInfo{Suggested: "small"}}
	m, _ := send(t, New(f.env()), keyD)
	m, _ = send(t, m, keyDown)
	m, cmd := send(t, m, keyEnter)
	if !reflect.DeepEqual(f.dispSaves, []string{"medium"}) {
		t.Fatalf("display saves = %v, want [medium]", f.dispSaves)
	}
	if f.detects != 2 || m.status != "display saved to config/hosts/box.toml: medium" {
		t.Fatalf("detects = %d status = %q", f.detects, m.status)
	}
	if m.screen != screenApply || !m.loading {
		t.Fatalf("screen = %d loading = %v, want apply and loading", m.screen, m.loading)
	}
	runPlanCmd(t, cmd)

	f = &fakeEnv{dispErr: errors.New("read-only")}
	m, _ = send(t, New(f.env()), keyD)
	m, cmd = send(t, m, keyEnter)
	if cmd != nil || m.screen != screenDisplay || m.status != "save failed: read-only" || f.detects != 1 {
		t.Fatalf("save error: cmd nil = %v screen = %d status = %q detects = %d", cmd == nil, m.screen, m.status, f.detects)
	}
}

// S2: esc goes back without saving.
func TestDisplayEsc(t *testing.T) {
	f := &fakeEnv{}
	m, _ := send(t, New(f.env()), keyD)
	m, _ = send(t, m, keyDown)
	m, cmd := send(t, m, keyEsc)
	if m.screen != screenMain || cmd != nil || f.dispSaves != nil {
		t.Fatalf("esc: screen = %d cmd nil = %v saves = %v", m.screen, cmd == nil, f.dispSaves)
	}
}

// S2: the system box shows the host's display size, or "not set".
func TestSystemRowsDisplay(t *testing.T) {
	m := Model{sys: System{Display: "small"}}
	if !slicesContain(m.systemRows(), [2]string{"display", "small"}) {
		t.Errorf("rows = %v, want display small", m.systemRows())
	}
	m.sys.Display = ""
	if !slicesContain(m.systemRows(), [2]string{"display", "not set"}) {
		t.Errorf("rows = %v, want display not set", m.systemRows())
	}
}

// S2: the generated local.toml sits with the dotfiles. It is not offered
// as a skip: Display controls it, and a saved skip of it would not load.
func TestGroupPlan_File(t *testing.T) {
	file := plan.Item{Kind: "file", Name: "~/.config/alacritty/local.toml", Status: plan.StatusWrite}
	link := plan.Item{Kind: "link", Name: "~/.zshrc", Status: plan.StatusLink}
	got := groupPlan(plan.Plan{Items: []plan.Item{link, file}})
	if want := []group{{"Dotfiles", []plan.Item{link, file}}}; !reflect.DeepEqual(got, want) {
		t.Fatalf("groupPlan = %v, want %v", got, want)
	}
	if canSkip(file) {
		t.Error("canSkip(file write) = true, want false")
	}
}

func slicesContain(rows [][2]string, row [2]string) bool {
	for _, r := range rows {
		if r == row {
			return true
		}
	}
	return false
}
