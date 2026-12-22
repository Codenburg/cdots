package record_test

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/Codenburg/cdots/internal/record"
)

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// One entry per kind and name: the first one stays.
func TestRecord_Add(t *testing.T) {
	var rec record.Record
	if !rec.Add(record.Entry{Kind: record.KindPackage, Name: "zed", Had: true}) {
		t.Error("Add() of a new entry = false")
	}
	if rec.Add(record.Entry{Kind: record.KindPackage, Name: "zed"}) {
		t.Error("Add() of a known entry = true")
	}
	if !rec.Add(record.Entry{Kind: record.KindScript, Name: "zed"}) {
		t.Error("Add() of the same name with another kind = false")
	}
	if e := rec.Get(record.KindPackage, "zed"); e == nil || !e.Had {
		t.Errorf("Get() = %+v, want the first entry", e)
	}
	rec.Remove(record.KindPackage, "zed")
	if rec.Get(record.KindPackage, "zed") != nil || rec.Get(record.KindScript, "zed") == nil {
		t.Errorf("after Remove(package zed): %+v", rec.Entries)
	}
}

func TestKind(t *testing.T) {
	for kind, want := range map[string]string{"pacman": "package", "dnf": "package", "apt": "package", "aur": "package", "flatpak": "flatpak", "link": "link"} {
		if got := record.Kind(kind); got != want {
			t.Errorf("Kind(%q) = %q, want %q", kind, got, want)
		}
	}
}

func TestSaveLoad(t *testing.T) {
	state := t.TempDir()
	rec := &record.Record{Entries: []record.Entry{
		{Kind: record.KindPackage, Name: "git", Had: true},
		{Kind: record.KindPackage, Name: "brave-browser", For: []string{"brave"}, Explicit: true},
		{Kind: record.KindScript, Name: "fish-shell", Paths: []string{"/home/u/x"}, Shell: "/bin/bash"},
		{Kind: record.KindLink, Name: "~/.bashrc", Backup: "20261209-172433"},
	}}
	if err := rec.Save(state); err != nil {
		t.Fatal(err)
	}
	got, err := record.Load(state, t.TempDir(), "box")
	if err != nil || !reflect.DeepEqual(got, rec) {
		t.Errorf("Load() = %+v, %v; want %+v", got, err, rec)
	}
	entries, _ := os.ReadDir(filepath.Join(state, "cdots"))
	if len(entries) != 1 {
		t.Errorf("state dir has %d entries, want only installed.json", len(entries))
	}
}

// A record that does not parse is an error, never an empty record.
func TestLoad_Corrupt(t *testing.T) {
	state := t.TempDir()
	path := filepath.Join(state, "cdots", "installed.json")
	for _, content := range []string{"", `{"entries": [`} {
		write(t, path, content)
		rec, err := record.Load(state, t.TempDir(), "box")
		if err == nil || rec != nil || !strings.Contains(err.Error(), path) {
			t.Errorf("Load(%q) = %v, %v; want an error naming %s", content, rec, err, path)
		}
		if data, _ := os.ReadFile(path); string(data) != content {
			t.Errorf("the file changed to %q", data)
		}
	}
}

// S7: a host's committed record stands in for a missing installed.json, only
// on the installation it describes.
func TestLoad_Seed(t *testing.T) {
	const seed = `{"applied": "20261209-172433", "entries": [{"kind": "package", "name": "zed"}]}`
	const backup = "cdots/backup/20261209-172433/x"
	tests := []struct {
		name  string
		host  string
		repo  map[string]string
		state map[string]string
		want  int
	}{
		{name: "first apply's backup dir is there", host: "box", repo: map[string]string{"box": seed}, state: map[string]string{backup: ""}, want: 1},
		{name: "short hostname", host: "box.lan", repo: map[string]string{"box": seed}, state: map[string]string{backup: ""}, want: 1},
		{name: "the full hostname goes first", host: "box.lan", repo: map[string]string{"box": seed, "box.lan": `{"applied": "20261209-172433", "entries": []}`}, state: map[string]string{backup: ""}},
		{name: "reinstalled machine", host: "box", repo: map[string]string{"box": seed}, state: map[string]string{"cdots/backup/20270101-000000/x": ""}},
		{name: "no applied", host: "box", repo: map[string]string{"box": `{"entries": [{"kind": "package", "name": "zed"}]}`}, state: map[string]string{backup: ""}},
		{name: "installed.json wins", host: "box", repo: map[string]string{"box": seed}, state: map[string]string{backup: "", "cdots/installed.json": `{"entries": []}`}},
		{name: "another host", host: "other", repo: map[string]string{"box": seed}, state: map[string]string{backup: ""}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir, state := t.TempDir(), t.TempDir()
			for host, content := range tt.repo {
				write(t, filepath.Join(dir, "config", "installed", host+".json"), content)
			}
			for path, content := range tt.state {
				write(t, filepath.Join(state, path), content)
			}
			rec, err := record.Load(state, dir, tt.host)
			if err != nil {
				t.Fatal(err)
			}
			if len(rec.Entries) != tt.want {
				t.Errorf("entries = %+v, want %d", rec.Entries, tt.want)
			}
		})
	}
}

// S7: the committed record of moby-dick's first apply.
func TestMobyDick(t *testing.T) {
	const applied = "20261209-172433"
	state := t.TempDir()
	write(t, filepath.Join(state, "cdots", "backup", applied, "x"), "")
	rec, err := record.Load(state, "../..", "moby-dick")
	if err != nil {
		t.Fatal(err)
	}
	if rec.Applied != applied {
		t.Errorf("applied = %q, want %q", rec.Applied, applied)
	}
	var had, owned []string
	seen := map[string]bool{}
	for _, e := range rec.Entries {
		id := e.Kind + " " + e.Name
		if seen[id] {
			t.Errorf("%s is there twice", id)
		}
		seen[id] = true
		if len(e.For) > 0 {
			id += " for " + strings.Join(e.For, ",")
		}
		if e.Backup != "" {
			id += " backup " + e.Backup
		}
		if e.Explicit || e.Shell != "" || len(e.Paths) > 0 {
			t.Errorf("%s has explicit, shell or paths set: %+v", id, e)
		}
		if e.Had {
			had = append(had, id)
		} else {
			owned = append(owned, id)
		}
	}
	wantHad := []string{
		"package unzip", "package git", "package fish", "package curl", "package alacritty", "package keepassxc",
		"package localsend", "package obsidian", "package github-cli", "package go", "package python",
		"script fish-shell", "script fnm", "script node", "script codegraph", "script herdr", "script gentle-ai", "script gentle-shell",
	}
	wantOwned := []string{
		"package flashrom", "package flatpak", "package paru", "package brave-bin", "package zed",
		"package ttf-jetbrains-mono-nerd", "package balena-etcher",
		"package libmalcontent for flatpak", "package composefs for flatpak", "package ostree for flatpak",
		"package ada for zed", "package simdjson for zed", "package nodejs for zed", "package nodejs-nopt for zed",
		"package semver for zed", "package node-gyp for zed", "package npm for zed",
		"package electron44 for balena-etcher",
		"remote flathub", "runtimes runtimes",
		"flatpak com.github.tchx84.Flatseal", "flatpak org.telegram.desktop", "flatpak com.rtosta.zapzap",
		"link ~/.config/fish/config.fish backup " + applied,
		"link ~/.config/fish/conf.d/fnm.fish backup " + applied,
		"link ~/.config/alacritty/alacritty.toml backup " + applied,
		"file ~/.config/alacritty/local.toml",
	}
	for _, l := range [][]string{had, owned, wantHad, wantOwned} {
		slices.Sort(l)
	}
	if !slices.Equal(had, wantHad) {
		t.Errorf("had = %q\nwant %q", had, wantHad)
	}
	if !slices.Equal(owned, wantOwned) {
		t.Errorf("owned = %q\nwant %q", owned, wantOwned)
	}
}
