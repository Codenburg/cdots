package tui

import (
	"reflect"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
)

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
