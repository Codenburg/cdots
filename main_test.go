package main

import (
	"flag"
	"io"
	"reflect"
	"testing"

	"github.com/Codenburg/cdots/internal/display"
)

// S6: the System box shows the host's display, or when unset the size apply
// uses instead and why.
func TestDisplayText(t *testing.T) {
	laptop := []display.Monitor{{Name: "eDP-1", Inches: 11.6, Width: 1366}}
	for _, tt := range []struct {
		set      string
		monitors []display.Monitor
		want     string
	}{
		{"large", laptop, "large"},
		{"", laptop, "not set · small (suggested)"},
		{"", nil, "not set · medium (default)"},
	} {
		if got := displayText(tt.set, tt.monitors); got != tt.want {
			t.Errorf("displayText(%q, %v) = %q, want %q", tt.set, tt.monitors, got, tt.want)
		}
	}
}

// S1: --skip takes a comma list, and repeating it adds to the list: no
// skipped name is ever lost.
func TestListFlag(t *testing.T) {
	var skip listFlag
	fs := flag.NewFlagSet("apply", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.Var(&skip, "skip", "")
	if err := fs.Parse([]string{"--skip", "git", "--skip", " vim, ,~/.bashrc", "--skip="}); err != nil {
		t.Fatal(err)
	}
	if want := []string{"git", "vim", "~/.bashrc"}; !reflect.DeepEqual([]string(skip), want) {
		t.Errorf("skip = %q, want %q", skip, want)
	}
}
