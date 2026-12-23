package tui

import (
	"fmt"
	"reflect"
	"regexp"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// checkView checks that the view fits size and shows every want.
func checkView(t *testing.T, m Model, size tea.WindowSizeMsg, want ...string) {
	t.Helper()
	view := ansi.Strip(m.View().Content)
	if w, h := lipgloss.Size(view); w > size.Width || h > size.Height {
		t.Errorf("view is %dx%d on %dx%d", w, h, size.Width, size.Height)
	}
	for _, s := range want {
		if !strings.Contains(unwrapped(view), s) {
			t.Errorf("%dx%d misses %q:\n%s", size.Width, size.Height, s, view)
		}
	}
}

func TestFailedText(t *testing.T) {
	failed := []Failure{{"install", "a"}, {"install", "b"}, {"link", "Fish settings"}, {"link", "c"}}
	for n, want := range map[int]string{
		1: "Could not install: a and 3 more.",
		2: "Could not install: a, b and 2 more.",
		3: "Could not install: a, b. Could not link: Fish settings and 1 more.",
		4: "Could not install: a, b. Could not link: Fish settings, c.",
	} {
		if got := failedText(failed, n); got != want {
			t.Errorf("failedText(%d) = %q, want %q", n, got, want)
		}
	}
}

func TestResult_box(t *testing.T) {
	r := result{ok: true, title: "Display set to Small", detail: "Font 10.5, padding 6. Applied right now."}
	want := `╭──────────────────────────────────────────╮
│ ✓ Display set to Small                   │
│ Font 10.5, padding 6. Applied right now. │
╰──────────────────────────────────────────╯`
	if got := ansi.Strip(r.box(76, 0)); got != want {
		t.Errorf("box:\n%s\nwant\n%s", got, want)
	}
}

// The menu and the result show on every terminal: names give way to "and N
// more", then the border and the hints go.
func TestMainMenuResult(t *testing.T) {
	var many []Failure
	for i := range 40 {
		many = append(many, Failure{"install", fmt.Sprintf("Application %02d", i)})
	}
	const stays = "What did finish stays. Open Review installation to see what's left and retry."
	more := regexp.MustCompile(`and \d+ more\.`)
	for _, tc := range []struct {
		name  string
		r     result
		short bool // the logo fits beside it
		want  []string
	}{
		{"success", result{ok: true, title: "Display set to Small", detail: "Font 10.5, padding 6. Applied right now."}, true,
			[]string{"✓ Display set to Small", "Applied right now."}},
		{"2 failures", result{title: "Installation failed", failed: []Failure{{"install", "balenaEtcher"}, {"install", "Zed"}}, detail: stays}, true,
			[]string{"✗ Installation failed", "Could not install: balenaEtcher, Zed."}},
		{"40 failures", result{title: "Installation failed", failed: many, detail: stays}, false,
			[]string{"✗ Installation failed", "Could not install: Application 00"}},
		{"long error", result{title: "Installation failed", detail: "Nothing was changed. Error: " + strings.Repeat("bad config ", 200)}, false,
			[]string{"✗ Installation failed", "Nothing was changed."}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := New((&fakeEnv{roles: []string{"desktop"}, checkout: "/repo"}).env())
			m.result = &tc.r
			for _, size := range []tea.WindowSizeMsg{{Width: 110, Height: 34}, {Width: 80, Height: 24}, {Width: 80, Height: 12}, {Width: 40, Height: 14}} {
				m, _ = send(t, m, size)
				checkView(t, m, size, append([]string{"Review installation", "Profiles", "Display", "Rollback", "Benchmarks", "Quit", "enter select", "q quit"}, tc.want...)...)
				view := ansi.Strip(m.View().Content)
				if logo := strings.Contains(view, "⣿"); logo != (tc.short && size.Width == 110) {
					t.Errorf("%dx%d: logo = %v", size.Width, size.Height, logo)
				}
				if got := more.MatchString(unwrapped(view)); got != (len(tc.r.failed) == 40 && size.Width < 110) {
					t.Errorf("%dx%d: \"and N more\" = %v:\n%s", size.Width, size.Height, got, view)
				}
			}
		})
	}
}

// S10: lists wrap between items, and an item longer than a line is broken.
func TestWrapItems(t *testing.T) {
	tests := []struct {
		name  string
		items []string
		width int
		want  []string
	}{
		{"fits on one line", []string{"git", "fish"}, 20, []string{"git, fish"}},
		{"breaks between items", []string{"unzip", "git", "fish", "localsend"}, 12, []string{"unzip, git,", "fish,", "localsend"}},
		{"long item breaks at slashes", []string{"~/.config/fish/conf.d/fnm.fish"}, 15, []string{"~/.config/fish/", "conf.d/fnm.fish"}},
		{"empty list is one empty line", nil, 10, []string{""}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := wrapItems(tt.items, tt.width)
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("wrapItems() = %q, want %q", got, tt.want)
			}
			for _, l := range got {
				if w := lipgloss.Width(l); w > tt.width {
					t.Errorf("line %q is %d wide, max %d", l, w, tt.width)
				}
			}
		})
	}
}

// S10: continuation lines are indented under the first item and stay within the width.
func TestWrapped(t *testing.T) {
	got := wrapped("  ok: ", []string{"unzip", "git", "fish", "localsend"}, 18, lipgloss.NewStyle())
	want := "  ok: unzip, git,\n      fish,\n      localsend"
	if got != want {
		t.Errorf("wrapped() =\n%q\nwant\n%q", got, want)
	}
}

// S11: the logo only shows when the terminal is wide and tall enough; a
// shorter one drops the logo, then the title, then the box, never the menu.
func TestPickMainLayout(t *testing.T) {
	const rightW, rightH = 53, 16
	tests := []struct {
		name          string
		width, height int
		want          mainLayout
	}{
		{"wide and tall: logo", 120, 40, layoutLogo},
		{"tall but narrow: no logo", 80, 40, layoutStacked},
		{"wide but too short for the logo", 120, 24, layoutStacked},
		{"no room for the title", 120, 17, layoutTight},
		{"no room for the box", 120, 10, layoutCompact},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := pickMainLayout(tt.width, tt.height, rightW, rightH); got != tt.want {
				t.Errorf("pickMainLayout(%d, %d) = %d, want %d", tt.width, tt.height, got, tt.want)
			}
		})
	}
	if !strings.Contains(logo, "⣿") || logoLines != 27 || logoWidth != 34 {
		t.Errorf("logo is %dx%d, want the 34x27 braille logo", logoWidth, logoLines)
	}
}
