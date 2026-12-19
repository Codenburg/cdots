package config

import (
	"errors"
	"reflect"
	"testing"
)

// S3: the probe covers the items of every role that reads, so one probe
// serves any draft. A role whose script is missing is still probed for its
// other items and does not block the others; picking it still fails.
func TestProbeConfig(t *testing.T) {
	missing := errors.New(`script "nope": neither a nor b exists`)
	in := &Inputs{
		distro:    "cachyos",
		base:      &layer{Packages: []string{"git"}, Scripts: []string{"fish-shell"}},
		dist:      &layer{Packages: []string{"paru"}, tables: map[string]*layer{"develop": {Packages: []string{"go"}}}},
		hostLayer: &layer{Packages: []string{"steam"}},
		roles: map[string]roleInput{
			"desktop": {l: &layer{Packages: []string{"alacritty"}, Flatpaks: []string{"org.app.A"}}},
			"develop": {l: &layer{Packages: []string{"gh", "git"}, Scripts: []string{"nope", "fnm"}}},
			"server":  {missing: true},
		},
		scripts: map[string]scriptInput{"fish-shell": {path: "/s/fish-shell.sh"}, "fnm": {path: "/s/fnm.sh"}, "nope": {err: missing}},
	}
	got := in.ProbeConfig()
	want := &Config{Distro: "cachyos",
		Packages: []string{"git", "alacritty", "gh", "paru", "go", "steam"},
		Flatpaks: []string{"org.app.A"},
		AUR:      []string{},
		Scripts:  []Script{{Name: "fish-shell", Path: "/s/fish-shell.sh"}, {Name: "fnm", Path: "/s/fnm.sh"}}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("ProbeConfig() =\n%+v\nwant\n%+v", got, want)
	}
	if _, err := in.Config([]string{"desktop"}); err != nil {
		t.Errorf("Config(desktop): %v", err)
	}
	if _, err := in.Config([]string{"develop"}); err != missing {
		t.Errorf("Config(develop) error = %v, want %v", err, missing)
	}
}
