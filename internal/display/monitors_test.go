package display_test

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/Codenburg/cdots/internal/display"
)

// S6: Monitors reads the EDID of each connected screen under <root>/class/drm
// and leaves out disconnected screens and unreadable EDIDs.
func TestMonitors(t *testing.T) {
	root := t.TempDir()
	write := func(connector, status string, edid []byte) {
		dir := filepath.Join(root, "class", "drm", connector)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "status"), []byte(status+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if edid != nil {
			if err := os.WriteFile(filepath.Join(dir, "edid"), edid, 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	write("card1-eDP-1", "connected", edid(26, 14, 1366))
	write("card1-HDMI-A-1", "disconnected", edid(60, 34, 3840))
	write("card1-DP-1", "connected", nil)      // no edid file
	write("card1-DP-2", "connected", []byte{}) // empty edid

	got := display.Monitors(root)
	if len(got) != 1 || got[0].Name != "eDP-1" || got[0].Width != 1366 {
		t.Errorf("Monitors() = %+v, want only eDP-1 at 1366 px", got)
	}
	if got := display.Monitors(filepath.Join(root, "missing")); got != nil {
		t.Errorf("Monitors(missing root) = %+v, want nil", got)
	}
}

// S6: the host's display wins; unset, the suggestion from the monitors; with
// nothing readable, medium.
func TestEffective(t *testing.T) {
	laptop := []display.Monitor{{Name: "eDP-1", Inches: 11.6, Width: 1366}}
	tests := []struct {
		name     string
		set      string
		monitors []display.Monitor
		want     string
		why      string
	}{
		{"set wins", "large", laptop, "large", "host file"},
		{"unset: suggested", "", laptop, "small", "suggested"},
		{"unset, nothing readable: medium", "", nil, "medium", "default"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, why := display.Effective(tt.set, tt.monitors)
			want, _ := display.Lookup(tt.want)
			if !reflect.DeepEqual(s, want) || why != tt.why {
				t.Errorf("Effective(%q) = %+v, %q; want %s, %q", tt.set, s, why, tt.want, tt.why)
			}
		})
	}
}
