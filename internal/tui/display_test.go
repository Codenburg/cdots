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

// S2: enter saves the size, writes Alacritty's local.toml and returns to
// the menu with the result; a failed save stays on the screen.
func TestDisplaySave(t *testing.T) {
	for _, tc := range []struct {
		name string
		f    *fakeEnv
		want result
	}{
		{"linked", &fakeEnv{}, result{ok: true, title: "Display set to Medium", detail: "Font 12, padding 10. Applied right now."}},
		{"not linked", &fakeEnv{inactive: true}, result{ok: true, title: "Display saved as Medium", detail: "Not active yet. It takes effect once an installation links Alacritty's config."}},
		{"write fails", &fakeEnv{writeErr: errors.New("disk full")}, result{title: "Display not applied", detail: "Medium is saved, but Alacritty's file could not be updated. Set it again to retry. Error: disk full"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := tc.f
			f.display = DisplayInfo{Suggested: "small"}
			m, _ := send(t, New(f.env()), keyD)
			m, _ = send(t, m, keyDown)
			m, cmd := send(t, m, keyEnter)
			if !reflect.DeepEqual(f.dispSaves, []string{"medium"}) || f.writes != 1 {
				t.Fatalf("display saves = %v writes = %d, want [medium] and 1", f.dispSaves, f.writes)
			}
			if m.screen != screenMain || cmd != nil || f.plans != 0 {
				t.Fatalf("screen = %d cmd nil = %v plans = %d, want the main menu, nothing else", m.screen, cmd == nil, f.plans)
			}
			if f.detects != 2 {
				t.Fatalf("detects = %d, want 2", f.detects)
			}
			checkResult(t, m, tc.want)
		})
	}

	f := &fakeEnv{dispErr: errors.New("read-only")}
	m, _ := send(t, New(f.env()), keyD)
	m, cmd := send(t, m, keyEnter)
	if cmd != nil || m.screen != screenDisplay || f.detects != 1 || f.writes != 0 {
		t.Fatalf("save error: cmd nil = %v screen = %d detects = %d writes = %d", cmd == nil, m.screen, f.detects, f.writes)
	}
	checkResult(t, m, result{title: "Display not saved", detail: "Nothing was changed. Error: read-only"})
	for _, size := range []tea.WindowSizeMsg{{Width: 80, Height: 24}, {Width: 80, Height: 12}, {Width: 40, Height: 14}} {
		m, _ = send(t, m, size)
		want := []string{"✗ Display not saved", "Nothing was changed. Error: read-", "enter set", "Small"}
		if size.Width == 80 {
			want = append(want, "Medium", "Large")
		}
		checkView(t, m, size, want...)
	}
	if m, _ = send(t, m, keyEsc); m.result != nil {
		t.Errorf("esc kept the result: %+v", m.result)
	}
}

// S2: esc goes back without saving.
func TestDisplayEsc(t *testing.T) {
	f := &fakeEnv{}
	m, _ := send(t, New(f.env()), keyD)
	m, _ = send(t, m, keyDown)
	m, cmd := send(t, m, keyEsc)
	if m.screen != screenMain || cmd != nil || f.dispSaves != nil || f.writes != 0 {
		t.Fatalf("esc: screen = %d cmd nil = %v saves = %v writes = %d", m.screen, cmd == nil, f.dispSaves, f.writes)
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
