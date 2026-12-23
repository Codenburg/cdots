package rollback_test

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/Codenburg/cdots/internal/config"
	"github.com/Codenburg/cdots/internal/display"
	"github.com/Codenburg/cdots/internal/dotfiles"
	"github.com/Codenburg/cdots/internal/probe"
	"github.com/Codenburg/cdots/internal/record"
	"github.com/Codenburg/cdots/internal/rollback"
)

const backup = "20270101-120000"

func pkg(name string, owners ...string) record.Entry {
	return record.Entry{Kind: record.KindPackage, Name: name, For: owners}
}

func had(kind, name string) record.Entry { return record.Entry{Kind: kind, Name: name, Had: true} }

func app(id string) record.Entry { return record.Entry{Kind: record.KindFlatpak, Name: id} }

func set(names ...string) map[string]bool {
	m := map[string]bool{}
	for _, n := range names {
		m[n] = true
	}
	return m
}

func keys(kind string, names ...string) []rollback.Key {
	var ks []rollback.Key
	for _, n := range names {
		ks = append(ks, rollback.Key{Kind: kind, Name: n})
	}
	return ks
}

// check compares the items as "kind name: reason".
func check(t *testing.T, what string, items []rollback.Item, want []string) {
	t.Helper()
	var got []string
	for _, it := range items {
		got = append(got, it.Kind+" "+it.Name+": "+it.Reason)
	}
	equal(t, what, got, want)
}

func equal(t *testing.T, what string, got, want []string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("%s =\n  %s\nwant\n  %s", what, strings.Join(got, "\n  "), strings.Join(want, "\n  "))
	}
}

func TestBuild(t *testing.T) {
	remote := record.Entry{Kind: record.KindRemote, Name: "flathub"}
	runtimes := record.Entry{Kind: record.KindRuntimes, Name: "runtimes"}
	fish := record.Entry{Kind: record.KindScript, Name: "fish-shell", Shell: "/bin/bash"}
	link := record.Entry{Kind: record.KindLink, Name: "~/.vimrc"}
	linkWas := record.Entry{Kind: record.KindLink, Name: "~/.vimrc", Backup: backup}
	local := record.Entry{Kind: record.KindFile, Name: "~/" + display.Target}
	localWas := record.Entry{Kind: record.KindFile, Name: "~/" + display.Target, Backup: backup}
	tool := func(paths ...string) record.Entry {
		return record.Entry{Kind: record.KindScript, Name: "tool", Paths: paths}
	}
	flatpaks := func(apps ...probe.App) rollback.Facts {
		return rollback.Facts{Installed: set("flatpak"), Flatpak: true, Flathub: true, Runtimes: true, Apps: apps}
	}
	target := func(tg rollback.Target) rollback.Facts {
		return rollback.Facts{Targets: map[string]rollback.Target{"~/.vimrc": tg, "~/" + display.Target: tg}}
	}

	tests := []struct {
		name                  string
		entries               []record.Entry
		scope                 rollback.Scope
		facts                 rollback.Facts
		remove, restore, keep []string
	}{
		{
			name:    "had stays, whoever installed what is there now",
			entries: []record.Entry{had("package", "localsend"), had("script", "fnm"), pkg("zed"), had("package", "gone")},
			facts:   rollback.Facts{Installed: set("localsend", "zed"), Scripts: set("fnm")},
			remove:  []string{"package zed: installed by cdots"},
			keep:    []string{"package localsend: there before cdots", "script fnm: there before cdots"},
		},
		{
			name:    "no record: kept, saying so",
			scope:   rollback.Scope{Items: slices.Concat(keys("package", "git", "gone"), keys("script", "fnm"), keys("link", "~/.vimrc"))},
			entries: []record.Entry{pkg("removed-by-the-user")},
			facts: rollback.Facts{Installed: set("git"), Scripts: set("fnm"),
				Targets: map[string]rollback.Target{"~/.vimrc": {Ours: true}}},
			keep: []string{"package git: cdots has no record of installing it", "script fnm: cdots has no record of installing it",
				"link ~/.vimrc: cdots has no record of making it"},
		},
		{
			name:    "a role covers what it lists, minus what something that stays lists",
			entries: []record.Entry{pkg("zed"), pkg("flashrom"), pkg("shared"), pkg("ada", "zed"), pkg("sharedlib", "zed"), pkg("other", "flashrom"), pkg("orphan", "undone")},
			scope: rollback.Scope{Role: "develop", Items: keys("package", "zed", "shared"),
				Stays: keys("package", "shared", "flashrom", "sharedlib")},
			facts:  rollback.Facts{Installed: set("zed", "flashrom", "shared", "ada", "sharedlib", "other", "orphan")},
			remove: []string{"package zed: installed by cdots", "package ada: came with zed", "package orphan: came with undone"},
		},
		{
			name:    "everything also covers what no config lists any more",
			entries: []record.Entry{pkg("unlisted")},
			facts:   rollback.Facts{Installed: set("unlisted")},
			remove:  []string{"package unlisted: installed by cdots"},
		},
		{
			name:    "a package that came with one that stays, stays, and so does what it needs",
			entries: []record.Entry{pkg("jq"), pkg("fish"), pkg("less", "fish", "jq"), pkg("lib", "fish", "jq"), pkg("oniguruma", "jq")},
			scope:   rollback.Scope{Role: "develop", Items: keys("package", "jq"), Stays: keys("package", "fish")},
			facts: rollback.Facts{Installed: set("jq", "fish", "less", "lib", "oniguruma"),
				Dependents: map[string][]string{"lib": {"less"}, "oniguruma": {"jq"}}},
			remove: []string{"package jq: installed by cdots", "package oniguruma: came with jq"},
			keep:   []string{"package less: came with fish, which stays", "package lib: needed by less"},
		},
		{
			name:    "a script whose package stays, stays, though its files go",
			entries: []record.Entry{tool("/etc/tool.repo"), {Kind: "package", Name: "tool-browser", For: []string{"tool"}, Explicit: true}},
			facts: rollback.Facts{Installed: set("tool-browser"), Dependents: map[string][]string{"tool-browser": {"mine"}},
				Paths: map[string]rollback.Path{"/etc/tool.repo": {Exists: true}}},
			remove: []string{"path /etc/tool.repo: created by tool"},
			keep:   []string{"package tool-browser: needed by mine", "script tool: needed by mine"},
		},
		{
			name:    "also when it stays for another reason",
			entries: []record.Entry{pkg("fish"), pkg("less", "fish")},
			facts:   rollback.Facts{Shell: "/usr/bin/fish", Installed: set("fish", "less")},
			keep:    []string{"package fish: it is your login shell", "package less: came with fish, which stays"},
		},
		{
			name: "a dependency goes only when all that needs it goes",
			entries: []record.Entry{pkg("zed"), pkg("etcher"), pkg("ada", "zed"), pkg("nodejs", "zed"), pkg("shared", "zed", "etcher"),
				{Kind: "package", Name: "brave", For: []string{"tool"}, Explicit: true}},
			facts: rollback.Facts{Installed: set("zed", "etcher", "ada", "nodejs", "shared", "brave"), Explicit: set("zed", "etcher", "nodejs", "brave"),
				Dependents: map[string][]string{"ada": {"nodejs", "zed"}, "nodejs": {"zed"}, "shared": {"etcher", "mine", "yours", "zed"}}},
			remove: []string{"package zed: installed by cdots", "package etcher: installed by cdots", "package brave: came with tool"},
			keep:   []string{"package nodejs: you marked it as explicitly installed", "package ada: needed by nodejs", "package shared: needed by mine and 1 more"},
		},
		{
			name:    "an installed item something of the user needs stays",
			entries: []record.Entry{pkg("zed")},
			facts:   rollback.Facts{Installed: set("zed"), Dependents: map[string][]string{"zed": {"zed-plugin"}}},
			keep:    []string{"package zed: needed by zed-plugin"},
		},
		{
			name:    "flatpak: apps, their runtimes, the remote and flatpak itself",
			entries: []record.Entry{pkg("flatpak"), remote, runtimes, app("org.a"), app("org.gone")},
			facts:   flatpaks(probe.App{ID: "org.a", User: true}),
			remove: []string{"package flatpak: installed by cdots", "flatpak org.a: installed by cdots",
				"runtimes Flatpak runtimes: the unused ones, they came with the apps", "remote flathub: added by cdots"},
		},
		{
			name:    "flatpak: an app that stays keeps the remote and flatpak, and what flatpak needs",
			entries: []record.Entry{pkg("flatpak"), pkg("ostree", "flatpak"), remote, runtimes, app("org.a"), had("flatpak", "org.b")},
			facts: func() rollback.Facts {
				f := flatpaks(probe.App{ID: "org.a", User: true}, probe.App{ID: "org.b", User: true})
				f.Installed["ostree"] = true
				f.Dependents = map[string][]string{"ostree": {"flatpak"}}
				return f
			}(),
			remove: []string{"flatpak org.a: installed by cdots", "runtimes Flatpak runtimes: the unused ones, they came with the apps"},
			keep: []string{"package flatpak: org.b stays and needs it", "package ostree: needed by flatpak",
				"flatpak org.b: there before cdots", "remote flathub: org.b stays and needs it"},
		},
		{
			name:    "flatpak: a system app keeps flatpak but not the user remote",
			entries: []record.Entry{pkg("flatpak"), remote, app("org.a")},
			facts:   flatpaks(probe.App{ID: "org.a"}),
			remove:  []string{"remote flathub: added by cdots"},
			keep:    []string{"package flatpak: org.a stays and needs it"},
		},
		{
			name:    "flatpak: runtimes from before stay",
			entries: []record.Entry{had("runtimes", "runtimes"), app("org.a")},
			facts:   flatpaks(probe.App{ID: "org.a", User: true}),
			remove:  []string{"flatpak org.a: installed by cdots"},
			keep:    []string{"runtimes Flatpak runtimes: there before cdots"},
		},
		{
			name:    "flatpak: what an earlier run left is retried",
			entries: []record.Entry{runtimes, remote},
			facts:   flatpaks(),
			remove:  []string{"runtimes Flatpak runtimes: the unused ones, they came with the apps", "remote flathub: added by cdots"},
		},
		{
			name:    "flatpak: without the binary nothing can be uninstalled",
			entries: []record.Entry{app("org.a"), runtimes, remote},
			keep: []string{"flatpak org.a: cannot be removed, flatpak is not installed",
				"runtimes Flatpak runtimes: cannot be removed, flatpak is not installed",
				"remote flathub: cannot be removed, flatpak is not installed"},
		},
		{
			name:    "link with an original",
			entries: []record.Entry{linkWas},
			facts:   target(rollback.Target{Ours: true, Original: true}),
			restore: []string{"link ~/.vimrc: your original, from backup/" + backup},
		},
		{
			name:    "link without an original",
			entries: []record.Entry{link},
			facts:   target(rollback.Target{Ours: true}),
			remove:  []string{"link ~/.vimrc: linked by cdots, nothing was there before"},
		},
		{
			name:    "link replaced with the user's file",
			entries: []record.Entry{linkWas},
			facts:   target(rollback.Target{Original: true}),
			keep:    []string{"link ~/.vimrc: yours, you replaced the cdots link"},
		},
		{
			name:    "link replaced with the user's symlink",
			entries: []record.Entry{link},
			facts:   target(rollback.Target{Dest: "/home/u/mine/vimrc"}),
			keep:    []string{"link ~/.vimrc: yours, it links to ~/mine/vimrc"},
		},
		{
			name:    "missing link with an original",
			entries: []record.Entry{linkWas},
			facts:   target(rollback.Target{Missing: true, Original: true}),
			restore: []string{"link ~/.vimrc: your original, from backup/" + backup},
		},
		{
			name:    "missing link without an original: nothing to do",
			entries: []record.Entry{link},
			facts:   target(rollback.Target{Missing: true}),
		},
		{
			name:    "original gone from the backup",
			entries: []record.Entry{linkWas},
			facts:   target(rollback.Target{Ours: true}),
			keep:    []string{"link ~/.vimrc: your original is no longer in backup/" + backup},
		},
		{
			name:    "link that cannot be inspected",
			entries: []record.Entry{linkWas},
			facts:   target(rollback.Target{Err: "not a directory", Original: true}),
			keep:    []string{"link ~/.vimrc: cannot be inspected: not a directory"},
		},
		{
			name:    "local.toml untouched",
			entries: []record.Entry{local},
			facts:   target(rollback.Target{Ours: true}),
			remove:  []string{"file ~/" + display.Target + ": written by cdots, nothing was there before"},
		},
		{
			name:    "local.toml edited",
			entries: []record.Entry{localWas},
			facts:   target(rollback.Target{Original: true}),
			keep:    []string{"file ~/" + display.Target + ": yours, you changed it"},
		},
		{
			name:    "local.toml with an original",
			entries: []record.Entry{localWas},
			facts:   target(rollback.Target{Ours: true, Original: true}),
			restore: []string{"file ~/" + display.Target + ": your original, from backup/" + backup},
		},
		{
			name:    "login shell restored, and fish goes",
			entries: []record.Entry{pkg("fish"), fish},
			facts:   rollback.Facts{Installed: set("fish"), Shell: "/usr/bin/fish", Shells: set("/bin/bash")},
			remove:  []string{"package fish: installed by cdots"},
			restore: []string{"shell /bin/bash: your login shell before cdots"},
		},
		{
			name:    "login shell changed since: it stays with its package",
			entries: []record.Entry{pkg("zsh"), fish},
			facts:   rollback.Facts{Installed: set("zsh"), Shell: "/bin/zsh", Shells: set("/bin/bash")},
			keep:    []string{"package zsh: it is your login shell", "shell /bin/zsh: you changed it after cdots did"},
		},
		{
			name:    "a fish of the user's own is not what cdots set",
			entries: []record.Entry{fish},
			facts:   rollback.Facts{Shell: "/home/u/bin/fish", Shells: set("/bin/bash")},
			keep:    []string{"shell /home/u/bin/fish: you changed it after cdots did"},
		},
		{
			name:    "old login shell gone: fish stays",
			entries: []record.Entry{pkg("fish"), fish},
			facts:   rollback.Facts{Installed: set("fish"), Shell: "/usr/bin/fish"},
			keep:    []string{"package fish: it is your login shell", "shell /usr/bin/fish: your old one, /bin/bash, is no longer there"},
		},
		{
			name:    "the shell to restore is not removed",
			entries: []record.Entry{pkg("bash"), fish},
			facts:   rollback.Facts{Installed: set("bash"), Shell: "/usr/bin/fish", Shells: set("/bin/bash")},
			restore: []string{"shell /bin/bash: your login shell before cdots"},
			keep:    []string{"package bash: it is your login shell"},
		},
		{
			name: "script paths: the ones there, symlinks only into what goes",
			entries: []record.Entry{tool("/home/u/.t/versions", "/home/u/.t/current", "/home/u/bin/tool", "/home/u/bin/mine",
				"/home/u/bin/dangling", "/home/u/gone", "/etc/tool.repo")},
			facts: rollback.Facts{Paths: map[string]rollback.Path{
				"/home/u/.t/versions":  {Exists: true},
				"/home/u/.t/current":   {Exists: true, Dest: "/home/u/.t/versions/1", Real: "/home/u/.t/versions/1"},
				"/home/u/bin/tool":     {Exists: true, Dest: "/home/u/.t/current/tool", Real: "/home/u/.t/versions/1/tool"},
				"/home/u/bin/mine":     {Exists: true, Dest: "/mine/tool", Real: "/mine/tool"},
				"/home/u/bin/dangling": {Exists: true, Dest: "/nowhere", Dangling: true},
				"/etc/tool.repo":       {Exists: true},
			}},
			remove: []string{"script tool: installed by cdots", "path ~/.t/versions: created by tool", "path ~/.t/current: created by tool", "path ~/bin/tool: created by tool",
				"path ~/bin/dangling: created by tool", "path /etc/tool.repo: created by tool"},
			keep: []string{"path ~/bin/mine: yours, it links to /mine/tool"},
		},
		{
			name:    "script paths: a link through a repointed one stays",
			entries: []record.Entry{tool("/home/u/.t/versions", "/home/u/.t/current", "/home/u/bin/tool")},
			facts: rollback.Facts{Paths: map[string]rollback.Path{
				"/home/u/.t/versions": {Exists: true},
				"/home/u/.t/current":  {Exists: true, Dest: "/mine", Real: "/mine"},
				"/home/u/bin/tool":    {Exists: true, Dest: "/home/u/.t/current/tool", Real: "/mine/tool"},
			}},
			remove: []string{"script tool: installed by cdots", "path ~/.t/versions: created by tool"},
			keep:   []string{"path ~/.t/current: yours, it links to /mine", "path ~/bin/tool: yours, it links to ~/.t/current/tool"},
		},
		{
			name:    "script paths: never $HOME or what holds it",
			entries: []record.Entry{tool("/home/u", "/", "relative")},
			facts: rollback.Facts{Paths: map[string]rollback.Path{
				"/home/u": {Exists: true}, "/": {Exists: true}, "relative": {Exists: true}}},
			keep: []string{"path /home/u: cdots does not remove such a path", "path /: cdots does not remove such a path",
				"path relative: cdots does not remove such a path"},
		},
		{
			name:    "script with nothing recorded",
			entries: []record.Entry{tool()},
			facts:   rollback.Facts{Scripts: set("tool")},
			keep:    []string{"script tool: cdots did not record what it created"},
		},
		{
			name:    "the rolled back role leaves the host file",
			entries: []record.Entry{pkg("zed")},
			scope:   rollback.Scope{Role: "develop", Items: keys("package", "zed"), Roles: []string{"desktop", "develop"}},
			facts:   rollback.Facts{Installed: set("zed")},
			remove:  []string{"package zed: installed by cdots", "role develop: will be turned off on this machine"},
		},
		{
			name:    "everything: all roles leave it",
			entries: []record.Entry{pkg("zed")},
			scope:   rollback.Scope{Roles: []string{"desktop", "develop"}},
			facts:   rollback.Facts{Installed: set("zed")},
			remove: []string{"package zed: installed by cdots", "role desktop: will be turned off on this machine",
				"role develop: will be turned off on this machine"},
		},
		{
			name:    "a role that is not picked leaves the host file alone",
			entries: []record.Entry{pkg("zed")},
			scope:   rollback.Scope{Role: "develop", Items: keys("package", "zed"), Roles: []string{"desktop"}},
			facts:   rollback.Facts{Installed: set("zed")},
			remove:  []string{"package zed: installed by cdots"},
		},
		{
			name:    "a host file that would not load is left as is",
			entries: []record.Entry{pkg("zed")},
			scope:   rollback.Scope{Roles: []string{"develop"}, HostErr: errors.New("skip entry matches nothing")},
			facts:   rollback.Facts{Installed: set("zed")},
			remove:  []string{"package zed: installed by cdots"},
			keep:    []string{"role develop: stays turned on on this machine: the host file would not load without it: skip entry matches nothing"},
		},
		{
			name:  "nothing recorded at all: nothing to undo, the host file included",
			scope: rollback.Scope{Roles: []string{"develop"}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.facts.Home = "/home/u"
			p := rollback.Build(&record.Record{Entries: tt.entries}, tt.scope, tt.facts)
			check(t, "remove", p.Remove, tt.remove)
			check(t, "restore", p.Restore, tt.restore)
			check(t, "keep", p.Keep, tt.keep)
			if want := len(tt.remove)+len(tt.restore) == 0; p.Empty() != want {
				t.Errorf("Empty() = %v, want %v", p.Empty(), want)
			}
		})
	}
}

// S14: a dependency, the runtimes, the remote, a script's paths and packages
// and local.toml are parts of an item, wherever they end up; the script itself
// is an item, when something of it goes.
func TestBuild_Parts(t *testing.T) {
	entries := []record.Entry{pkg("zed"), pkg("ada", "zed"), pkg("nodejs", "zed"), had("package", "git"), app("org.a"),
		{Kind: "remote", Name: "flathub"}, {Kind: "runtimes", Name: "runtimes"},
		{Kind: "script", Name: "fnm", Paths: []string{"/home/u/.fnm", "/home/u/mine"}},
		{Kind: "script", Name: "brave"}, {Kind: "package", Name: "brave-browser", For: []string{"brave"}, Explicit: true},
		{Kind: "script", Name: "kept"}, pkg("lib", "kept"),
		{Kind: "script", Name: "fish-shell", Shell: "/bin/bash"},
		{Kind: "link", Name: "~/.vimrc", Backup: backup}, {Kind: "file", Name: "~/" + display.Target, Backup: backup}}
	f := rollback.Facts{Home: "/home/u", Shell: "/usr/bin/fish", Shells: set("/bin/bash"),
		Installed: set("zed", "ada", "nodejs", "git", "brave-browser", "lib"), Explicit: set("nodejs", "brave-browser"),
		Dependents: map[string][]string{"lib": {"mine"}},
		Flatpak:    true, Flathub: true, Runtimes: true, Apps: []probe.App{{ID: "org.a", User: true}},
		Paths:   map[string]rollback.Path{"/home/u/.fnm": {Exists: true}, "/home/u/mine": {Exists: true, Dest: "/mine", Real: "/mine"}},
		Targets: map[string]rollback.Target{"~/.vimrc": {Ours: true, Original: true}, "~/" + display.Target: {Ours: true, Original: true}}}
	p := rollback.Build(&record.Record{Entries: entries}, rollback.Scope{Roles: []string{"develop"}}, f)
	names := func(items []rollback.Item, part bool) []string {
		var out []string
		for _, it := range items {
			if it.Part == part {
				out = append(out, it.Kind+" "+it.Name)
			}
		}
		return out
	}
	equal(t, "removed items", names(p.Remove, false), []string{"package zed", "flatpak org.a", "script fnm", "script brave", "role develop"})
	equal(t, "removed parts", names(p.Remove, true), []string{"package ada", "package brave-browser", "runtimes Flatpak runtimes", "remote flathub", "path ~/.fnm"})
	equal(t, "restored items", names(p.Restore, false), []string{"link ~/.vimrc", "shell /bin/bash"})
	equal(t, "restored parts", names(p.Restore, true), []string{"file ~/" + display.Target})
	equal(t, "kept items", names(p.Keep, false), []string{"package git"})
	equal(t, "kept parts", names(p.Keep, true), []string{"package nodejs", "package lib", "path ~/mine"})
}

// S7: the committed record of moby-dick against what the machine has now.
func TestBuild_MobyDick(t *testing.T) {
	state := t.TempDir()
	if err := os.MkdirAll(filepath.Join(state, "cdots", "backup", "20261209-172433"), 0o755); err != nil {
		t.Fatal(err)
	}
	rec, err := record.Load(state, "../..", "moby-dick")
	if err != nil {
		t.Fatal(err)
	}
	f := rollback.Facts{
		Home: "/home/ace", Shell: "/bin/fish", Flatpak: true, Flathub: true, Runtimes: true,
		Installed: map[string]bool{}, Scripts: map[string]bool{}, Targets: map[string]rollback.Target{},
		Apps: []probe.App{{ID: "com.github.tchx84.Flatseal", User: true}, {ID: "org.telegram.desktop", User: true}, {ID: "com.rtosta.zapzap", User: true}},
		Dependents: map[string][]string{
			"ostree": {"flatpak"}, "composefs": {"flatpak", "ostree"}, "libmalcontent": {"flatpak"}, "electron44": {"balena-etcher"},
			"npm": {"zed"}, "node-gyp": {"npm", "zed"}, "nodejs": {"node-gyp", "nodejs-nopt", "npm", "semver", "zed"},
			"ada": {"nodejs", "zed"}, "simdjson": {"nodejs", "zed"}, "nodejs-nopt": {"node-gyp", "npm", "zed"}, "semver": {"node-gyp", "npm", "zed"},
		},
	}
	for _, e := range rec.Entries {
		switch e.Kind {
		case record.KindPackage:
			f.Installed[e.Name] = true
		case record.KindScript:
			f.Scripts[e.Name] = true
		case record.KindLink:
			f.Targets[e.Name] = rollback.Target{Ours: true, Original: true}
		case record.KindFile:
			f.Targets[e.Name] = rollback.Target{Ours: true}
		}
	}
	p := rollback.Build(rec, rollback.Scope{Roles: []string{"desktop", "develop"}}, f)

	for _, tt := range []struct {
		what  string
		items []rollback.Item
		want  string
	}{
		{"remove", p.Remove, `
package flashrom
package flatpak
package paru
package brave-bin
package zed
package ttf-jetbrains-mono-nerd
package balena-etcher
package libmalcontent
package composefs
package ostree
package ada
package simdjson
package nodejs
package nodejs-nopt
package semver
package node-gyp
package npm
package electron44
flatpak com.github.tchx84.Flatseal
flatpak org.telegram.desktop
flatpak com.rtosta.zapzap
runtimes Flatpak runtimes
remote flathub
file ~/.config/alacritty/local.toml
role desktop
role develop`},
		{"restore", p.Restore, `
link ~/.config/fish/config.fish
link ~/.config/fish/conf.d/fnm.fish
link ~/.config/alacritty/alacritty.toml`},
		{"keep", p.Keep, `
package unzip
package git
package fish
package curl
package alacritty
package keepassxc
package localsend
package obsidian
package github-cli
package go
package python
script fish-shell
script fnm
script node
script codegraph
script herdr
script gentle-ai
script gentle-shell`},
	} {
		var got []string
		for _, it := range tt.items {
			got = append(got, it.Kind+" "+it.Name)
			if tt.what == "keep" && it.Reason != "there before cdots" {
				t.Errorf("%s kept: %s", it.Name, it.Reason)
			}
		}
		equal(t, tt.what, got, strings.Split(strings.TrimSpace(tt.want), "\n"))
	}
}

// Listing a Flatpak app also covers the remote and the runtimes, and linking
// alacritty.toml its local.toml.
func TestKeys(t *testing.T) {
	got := rollback.Keys(config.Items{Packages: []string{"git"}, Flatpaks: []string{"org.a"}, Scripts: []string{"fnm"}},
		[]dotfiles.Link{{Rel: ".vimrc"}, {Rel: display.Importer}})
	want := slices.Concat(keys("package", "git"), keys("flatpak", "org.a"), keys("remote", "flathub"), keys("runtimes", "runtimes"),
		keys("script", "fnm"), keys("link", "~/.vimrc", "~/"+display.Importer), keys("file", "~/"+display.Target))
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Keys() = %v\nwant %v", got, want)
	}
	if got := rollback.Keys(config.Items{Scripts: []string{"fnm"}}, nil); !reflect.DeepEqual(got, keys("script", "fnm")) {
		t.Errorf("Keys() = %v, want only the script", got)
	}
}

func TestScope_Recorded(t *testing.T) {
	rec := &record.Record{Entries: []record.Entry{had("package", "git"), pkg("zed"), pkg("ada", "gone"), pkg("shared")}}
	for _, tt := range []struct {
		name  string
		scope rollback.Scope
		want  bool
	}{
		{"an owned item", rollback.Scope{Role: "develop", Items: keys("package", "zed")}, true},
		{"only had items", rollback.Scope{Role: "desktop", Items: keys("package", "git")}, false},
		{"only what stays lists too", rollback.Scope{Role: "desktop", Items: keys("package", "shared"), Stays: keys("package", "shared")}, false},
		{"everything", rollback.Scope{}, true},
	} {
		if got := tt.scope.Recorded(rec); got != tt.want {
			t.Errorf("%s: Recorded() = %v, want %v", tt.name, got, tt.want)
		}
	}
}

func TestRender(t *testing.T) {
	p := rollback.Plan{Role: "develop", Host: "box",
		Remove:  []rollback.Item{{Kind: "package", Name: "zed", Reason: "installed by cdots"}, {Kind: "package", Name: "simdjson", Reason: "came with zed"}},
		Restore: []rollback.Item{{Kind: "link", Name: "~/.vimrc", Reason: "your original, from backup/x"}},
	}
	var b strings.Builder
	if err := rollback.Render(&b, p); err != nil {
		t.Fatal(err)
	}
	want := `Rollback of develop on box

Remove (2)
  package  zed       installed by cdots
  package  simdjson  came with zed

Restore (1)
  link     ~/.vimrc  your original, from backup/x

App data and settings, system upgrades, the cdots checkout and its backups stay.
`
	if b.String() != want {
		t.Errorf("Render() =\n%s\nwant\n%s", b.String(), want)
	}
	b.Reset()
	if err := rollback.Render(&b, rollback.Plan{Host: "box"}); err != nil || !strings.HasPrefix(b.String(), "Rollback of everything on box\n") {
		t.Errorf("Render() = %q, %v", b.String(), err)
	}
}

// What is at each target and path, from files on disk.
func TestFacts_Inspect(t *testing.T) {
	root := t.TempDir()
	home, repo, other, gone := root+"/home", root+"/repo", root+"/other", root+"/gone"
	write := func(path, content string) {
		t.Helper()
		if err := dotfiles.WriteFile(path, content, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	link := func(dest, name string) {
		t.Helper()
		if err := os.Symlink(dest, filepath.Join(home, name)); err != nil {
			t.Fatal(err)
		}
	}
	write(repo+"/config/base.toml", "")
	write(other+"/config/base.toml", "")
	write(other+"/home/base/other", "")
	write(root+"/notes/home/base/notes", "")
	write(root+"/state/cdots/backup/"+backup+"/here", "mine")
	write(home+"/file", "mine")
	write(home+"/file2", display.Alacritty(display.Sizes[1]))
	write(home+"/file3", display.Alacritty(display.Sizes[1])+"\n")
	link(home+"/file2", "file4")
	link(repo+"/home/base/here", "here")
	link(other+"/home/base/other", "other")
	link(gone+"/home/base/gone", "gone")
	link(gone+"/elsewhere", "dangling")
	link(root+"/notes/home/base/notes", "notes")

	var entries []record.Entry
	for _, name := range []string{"here", "other", "gone", "dangling", "notes", "missing", "file", "file/below"} {
		entries = append(entries, record.Entry{Kind: "link", Name: "~/" + name, Backup: backup})
	}
	for _, name := range []string{"file2", "file3", "file4"} {
		entries = append(entries, record.Entry{Kind: "file", Name: "~/" + name})
	}
	entries = append(entries,
		record.Entry{Kind: "script", Name: "tool", Shell: "/bin/sh", Paths: []string{home + "/file", home + "/file4", home + "/dangling", home + "/nope"}},
		record.Entry{Kind: "script", Name: "tool2", Shell: home + "/file"})
	f := rollback.Facts{Home: home, Dir: repo, StateHome: root + "/state"}
	f.Inspect(entries)

	if below := f.Targets["~/file/below"]; below.Err == "" || below.Ours || below.Missing {
		t.Errorf("below a file: %+v, want an error", below)
	}
	delete(f.Targets, "~/file/below")
	want := map[string]rollback.Target{
		"~/here":     {Ours: true, Original: true, Dest: repo + "/home/base/here"},
		"~/other":    {Ours: true, Dest: other + "/home/base/other"},
		"~/gone":     {Ours: true, Dest: gone + "/home/base/gone"},
		"~/dangling": {Dest: gone + "/elsewhere"},
		"~/notes":    {Dest: root + "/notes/home/base/notes"},
		"~/missing":  {Missing: true},
		"~/file":     {},
		"~/file2":    {Ours: true},
		"~/file3":    {},
		"~/file4":    {Dest: home + "/file2"},
	}
	if !reflect.DeepEqual(f.Targets, want) {
		t.Errorf("Targets =\n%+v\nwant\n%+v", f.Targets, want)
	}
	wantPaths := map[string]rollback.Path{
		home + "/file":     {Exists: true},
		home + "/file4":    {Exists: true, Dest: home + "/file2", Real: home + "/file2"},
		home + "/dangling": {Exists: true, Dest: gone + "/elsewhere", Dangling: true},
		home + "/nope":     {},
	}
	if !reflect.DeepEqual(f.Paths, wantPaths) {
		t.Errorf("Paths =\n%+v\nwant\n%+v", f.Paths, wantPaths)
	}
	if !f.Shells["/bin/sh"] || f.Shells[home+"/file"] {
		t.Errorf("Shells = %v, want only /bin/sh (the other is not executable)", f.Shells)
	}
}
