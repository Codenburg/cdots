// Package rollback plans and runs the undoing of what cdots installed and
// configured, from the record apply keeps. What was there before cdots, what
// the user changed since and what something that stays needs is kept.
package rollback

import (
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/Codenburg/cdots/internal/config"
	"github.com/Codenburg/cdots/internal/display"
	"github.com/Codenburg/cdots/internal/dotfiles"
	"github.com/Codenburg/cdots/internal/probe"
	"github.com/Codenburg/cdots/internal/record"
)

// Kinds only a rollback has, besides the record's.
const (
	KindPath  = "path"  // something a script created
	KindShell = "shell" // the login shell
	KindRole  = "role"  // a role in the host file
)

// Reasons to keep what cdots did not install, as far as it knows.
const (
	ThereBefore = "there before cdots"
	NoRecord    = "cdots has no record of installing it"
)

// kindOrder is the order kinds are shown in.
var kindOrder = []string{record.KindPackage, record.KindFlatpak, record.KindRuntimes, record.KindRemote,
	record.KindScript, KindPath, record.KindLink, record.KindFile, KindShell, KindRole}

// Key names an entry of the record.
type Key struct{ Kind, Name string }

// Keys returns the entries that what items and links list may have. The
// Flathub remote and the runtimes come with any Flatpak app, and Alacritty's
// local.toml with the dotfile that imports it.
func Keys(items config.Items, links []dotfiles.Link) []Key {
	var keys []Key
	add := func(kind string, names ...string) {
		for _, name := range names {
			keys = append(keys, Key{kind, name})
		}
	}
	add(record.KindPackage, items.Packages...)
	add(record.KindFlatpak, items.Flatpaks...)
	if len(items.Flatpaks) > 0 {
		add(record.KindRemote, "flathub")
		add(record.KindRuntimes, "runtimes")
	}
	add(record.KindScript, items.Scripts...)
	for _, l := range links {
		add(record.KindLink, l.Name())
		if l.Rel == display.Importer {
			add(record.KindFile, "~/"+display.Target)
		}
	}
	return keys
}

// Scope is what a rollback covers: everything in the record, or one role,
// that is what it lists and nothing that stays lists too.
type Scope struct {
	Role    string   // empty: everything
	Items   []Key    // what the role lists; for everything, what this host gets
	Stays   []Key    // for a role: what base, the host file and the other picked roles list
	Roles   []string // the roles the host file picks now
	HostErr error    // why the host file would not load with After's roles
}

// After returns the roles the host file picks once s is rolled back.
func (s Scope) After() []string {
	after := []string{}
	for _, role := range s.Roles {
		if s.Role != "" && role != s.Role {
			after = append(after, role)
		}
	}
	return after
}

// lists reports whether k is in s by itself.
func (s Scope) lists(k Key) bool {
	return s.Role == "" || slices.Contains(s.Items, k) && !slices.Contains(s.Stays, k)
}

// covers reports whether e is in s. A package that came with other items is
// when one of them is, or when none is recorded any more, unless something
// that stays lists it.
func (s Scope) covers(rec *record.Record, e record.Entry) bool {
	k := Key{e.Kind, e.Name}
	if s.Role == "" || len(e.For) == 0 {
		return s.lists(k)
	}
	if slices.Contains(s.Stays, k) {
		return false
	}
	recorded := false
	for _, owner := range e.For {
		for _, kind := range []string{record.KindPackage, record.KindScript} {
			if o := rec.Get(kind, owner); o != nil && !o.Had {
				if s.lists(Key{kind, owner}) {
					return true
				}
				recorded = true
			}
		}
	}
	return !recorded
}

// Recorded reports whether cdots recorded installing an item of s.
func (s Scope) Recorded(rec *record.Record) bool {
	return slices.ContainsFunc(rec.Entries, func(e record.Entry) bool {
		return !e.Had && len(e.For) == 0 && s.lists(Key{e.Kind, e.Name})
	})
}

// Facts is what was seen on this machine. Inspect fills the last three.
type Facts struct {
	Distro, Host, Dir string // the repo dir
	Home, StateHome   string // StateHome as in dotfiles.StateHome
	User              string // login name

	Installed  map[string]bool     // package names
	Explicit   map[string]bool     // the ones marked as explicitly installed
	Dependents map[string][]string // recorded packages: what needs them, transitively
	Flatpak    bool                // the flatpak binary is present
	Flathub    bool                // the flathub user remote exists
	Runtimes   bool                // a user Flatpak runtime is installed
	Apps       []probe.App
	Scripts    map[string]bool // whether installed() succeeds, for the scripts some config lists
	Shell      string          // login shell
	Chsh       bool            // chsh is present

	Shells  map[string]bool   // recorded login shells that can still be used
	Targets map[string]Target // links and files by entry name
	Paths   map[string]Path   // recorded script paths
}

// Item is one line of the plan. A Part came with another item: a dependency,
// the Flatpak runtimes and remote, what a script created, local.toml.
type Item struct {
	Kind, Name, Reason string
	Part               bool
}

// Plan is what a rollback would do. The unexported fields are what Run needs
// for the items in Remove and Restore.
type Plan struct {
	Role, Host            string // no Role: everything
	Remove, Restore, Keep []Item

	facts    Facts
	packages []string // fewest dependents first
	apps     []string
	runtimes bool
	remote   bool
	targets  []record.Entry // links and files
	paths    []scriptPaths
	scripts  []string // scripts with something recorded: done when nothing of it is left
	shell    string   // script that changed the login shell; empty: not restored
	oldShell string
	roles    []string // the host file's roles now, and
	after    []string // then; nil leaves it alone
	gone     []Key    // recorded, but no longer on the machine
}

// scriptPaths are the paths of a script to remove.
type scriptPaths struct {
	script string
	paths  []string
}

// Empty reports whether there is nothing to undo.
func (p Plan) Empty() bool { return len(p.Remove)+len(p.Restore) == 0 }

// builder holds the plan being built.
type builder struct {
	Plan
	rec *record.Record
	s   Scope
	f   Facts
}

// Build returns the plan that undoes what rec says cdots did in scope s, on
// the machine f describes. It does no I/O.
func Build(rec *record.Record, s Scope, f Facts) Plan {
	b := &builder{Plan: Plan{Role: s.Role, Host: f.Host, facts: f}, rec: rec, s: s, f: f}
	b.kept()
	b.planTargets()
	b.planShell()
	b.planFlatpaks()
	b.planScripts()
	b.planPackages()
	b.planScriptItems()
	b.planHostFile()
	for _, items := range [][]Item{b.Remove, b.Restore, b.Keep} {
		for i, it := range items {
			items[i].Part = b.part(it)
		}
		slices.SortStableFunc(items, func(x, y Item) int {
			return slices.Index(kindOrder, x.Kind) - slices.Index(kindOrder, y.Kind)
		})
	}
	return b.Plan
}

func (b *builder) remove(kind, name, reason string) {
	b.Remove = append(b.Remove, Item{Kind: kind, Name: name, Reason: reason})
}

func (b *builder) restore(kind, name, reason string) {
	b.Restore = append(b.Restore, Item{Kind: kind, Name: name, Reason: reason})
}

func (b *builder) keep(kind, name, reason string) {
	b.Keep = append(b.Keep, Item{Kind: kind, Name: name, Reason: reason})
}

// part reports whether it came with another item.
func (b *builder) part(it Item) bool {
	switch it.Kind {
	case record.KindRuntimes, record.KindRemote, KindPath, record.KindFile:
		return true
	case record.KindPackage:
		e := b.rec.Get(it.Kind, it.Name)
		return e != nil && len(e.For) > 0
	}
	return false
}

// owned returns the entries of kinds in scope that cdots installed.
func (b *builder) owned(kinds ...string) []record.Entry {
	var out []record.Entry
	for _, e := range b.rec.Entries {
		if !e.Had && slices.Contains(kinds, e.Kind) && b.s.covers(b.rec, e) {
			out = append(out, e)
		}
	}
	return out
}

// kept lists what is there and not cdots' to undo: what it found there, and
// what the config lists that has no entry.
func (b *builder) kept() {
	for _, e := range b.rec.Entries {
		if k := (Key{e.Kind, e.Name}); e.Had && b.s.lists(k) && b.present(k) {
			b.keep(e.Kind, title(k), ThereBefore)
		}
	}
	for _, k := range b.s.Items {
		if b.s.lists(k) && b.rec.Get(k.Kind, k.Name) == nil && b.present(k) {
			reason := NoRecord
			if k.Kind == record.KindLink || k.Kind == record.KindFile {
				reason = "cdots has no record of making it"
			}
			b.keep(k.Kind, title(k), reason)
		}
	}
}

// present reports whether k is on the machine; a link or file only counts
// while it is what cdots makes.
func (b *builder) present(k Key) bool {
	switch k.Kind {
	case record.KindPackage:
		return b.f.Installed[k.Name]
	case record.KindFlatpak:
		return slices.ContainsFunc(b.f.Apps, func(a probe.App) bool { return a.ID == k.Name })
	case record.KindRemote:
		return b.f.Flathub
	case record.KindRuntimes:
		return b.f.Runtimes
	case record.KindScript:
		installed, known := b.f.Scripts[k.Name]
		return installed || !known
	default:
		return b.f.Targets[k.Name].Ours
	}
}

// title is how k is shown.
func title(k Key) string {
	if k.Kind == record.KindRuntimes {
		return "Flatpak runtimes"
	}
	return k.Name
}

// planTargets undoes links and files while they are what cdots made, or
// missing: the original comes back, or nothing stays when there was none.
func (b *builder) planTargets() {
	for _, e := range b.owned(record.KindLink, record.KindFile) {
		t := b.f.Targets[e.Name]
		switch {
		case t.Err != "":
			b.keep(e.Kind, e.Name, "cannot be inspected: "+t.Err)
		case !t.Missing && !t.Ours && t.Dest != "":
			b.keep(e.Kind, e.Name, "yours, it links to "+b.short(t.Dest))
		case !t.Missing && !t.Ours && e.Kind == record.KindFile:
			b.keep(e.Kind, e.Name, "yours, you changed it")
		case !t.Missing && !t.Ours:
			b.keep(e.Kind, e.Name, "yours, you replaced the cdots link")
		case e.Backup != "" && !t.Original:
			b.keep(e.Kind, e.Name, "your original is no longer in backup/"+e.Backup)
		case e.Backup != "":
			b.restore(e.Kind, e.Name, "your original, from backup/"+e.Backup)
			b.targets = append(b.targets, e)
		case t.Missing:
			b.gone = append(b.gone, Key{e.Kind, e.Name})
		case e.Kind == record.KindFile:
			b.remove(e.Kind, e.Name, "written by cdots, nothing was there before")
			b.targets = append(b.targets, e)
		default:
			b.remove(e.Kind, e.Name, "linked by cdots, nothing was there before")
			b.targets = append(b.targets, e)
		}
	}
}

// planShell restores the login shell while it is the one scripts/fish-shell.sh
// sets and the old one can still be used.
func (b *builder) planShell() {
	for _, e := range b.owned(record.KindScript) {
		switch {
		case e.Shell == "" || e.Shell == b.f.Shell:
		case b.f.Shell != "/usr/bin/fish" && b.f.Shell != "/bin/fish":
			b.keep(KindShell, b.f.Shell, "you changed it after cdots did")
		case !b.f.Shells[e.Shell]:
			b.keep(KindShell, b.f.Shell, "your old one, "+e.Shell+", is no longer there")
		default:
			b.restore(KindShell, e.Shell, "your login shell before cdots")
			b.shell, b.oldShell = e.Name, e.Shell
		}
	}
}

// planFlatpaks removes the apps, then what came with them: the runtimes
// nothing uses, and the remote when no other app of the user stays.
func (b *builder) planFlatpaks() {
	entries := b.owned(record.KindFlatpak, record.KindRuntimes, record.KindRemote)
	if !b.f.Flatpak {
		for _, e := range entries {
			b.keep(e.Kind, title(Key{e.Kind, e.Name}), "cannot be removed, flatpak is not installed")
		}
		return
	}
	for _, e := range entries {
		k := Key{e.Kind, e.Name}
		switch {
		case e.Kind != record.KindFlatpak:
		case slices.Contains(b.f.Apps, probe.App{ID: e.Name, User: true}):
			b.remove(e.Kind, e.Name, "installed by cdots")
			b.apps = append(b.apps, e.Name)
		default:
			b.gone = append(b.gone, k)
		}
	}
	stays := b.appThatStays(true)
	for _, e := range entries {
		k := Key{e.Kind, e.Name}
		switch {
		case e.Kind == record.KindFlatpak:
		case !b.present(k):
			b.gone = append(b.gone, k)
		case e.Kind == record.KindRuntimes && (stays == "" || len(b.apps) > 0):
			b.remove(e.Kind, title(k), "the unused ones, they came with the apps")
			b.runtimes = true
		case stays != "":
			b.keep(e.Kind, title(k), stays+" stays and needs it")
		default:
			b.remove(e.Kind, e.Name, "added by cdots")
			b.remote = true
		}
	}
}

// appThatStays returns a Flatpak app this rollback does not remove, only of
// the user's installation when user is set; empty when there is none.
func (b *builder) appThatStays(user bool) string {
	for _, a := range b.f.Apps {
		if (a.User || !user) && !(a.User && slices.Contains(b.apps, a.ID)) {
			return a.ID
		}
	}
	return ""
}

// planScripts removes the paths scripts created that are still there. A
// symlink among them goes only when it dangles or leads into another path
// that goes: else the user repointed it.
func (b *builder) planScripts() {
	type found struct{ script, path string }
	var there []found
	for _, e := range b.owned(record.KindScript) {
		brought := slices.ContainsFunc(b.rec.Entries, func(p record.Entry) bool { return slices.Contains(p.For, e.Name) })
		if len(e.Paths) == 0 && e.Shell == "" && !brought {
			if k := (Key{e.Kind, e.Name}); b.present(k) {
				b.keep(e.Kind, e.Name, "cdots did not record what it created")
			} else {
				b.gone = append(b.gone, k)
			}
			continue
		}
		b.scripts = append(b.scripts, e.Name)
		for _, path := range e.Paths {
			if b.f.Paths[path].Exists {
				there = append(there, found{e.Name, path})
			}
		}
	}

	goes := map[string]bool{}
	intoWhatGoes := func(dest string) bool {
		for path := range goes {
			if inside(path, dest) {
				return true
			}
		}
		return false
	}
	for more := true; more; { // a symlink may lead through another one
		more = false
		for _, x := range there {
			p := b.f.Paths[x.path]
			if !goes[x.path] && b.removable(x.path) && (p.Dest == "" || p.Dangling || intoWhatGoes(p.Dest) || intoWhatGoes(p.Real)) {
				goes[x.path], more = true, true
			}
		}
	}
	for _, x := range there {
		switch {
		case goes[x.path]:
			b.remove(KindPath, b.short(x.path), "created by "+x.script)
			if n := len(b.paths); n == 0 || b.paths[n-1].script != x.script {
				b.paths = append(b.paths, scriptPaths{script: x.script})
			}
			last := &b.paths[len(b.paths)-1]
			last.paths = append(last.paths, x.path)
		case !b.removable(x.path):
			b.keep(KindPath, b.short(x.path), "cdots does not remove such a path")
		default:
			b.keep(KindPath, b.short(x.path), "yours, it links to "+b.short(b.f.Paths[x.path].Dest))
		}
	}
}

// removable rejects what no script creates, whatever the record says: a
// relative path, $HOME and the dirs that hold it.
func (b *builder) removable(path string) bool {
	return filepath.IsAbs(path) && !inside(path, b.f.Home)
}

// neededBy says what keeps e while the packages in goes go: something that
// needs it, or an item it came with (one that recommends it, for example).
// It is empty when nothing does.
func (b *builder) neededBy(e record.Entry, goes map[string]bool) string {
	users := slices.DeleteFunc(slices.Clone(b.f.Dependents[e.Name]), func(name string) bool { return goes[name] })
	switch len(users) {
	case 0:
	case 1:
		return "needed by " + users[0]
	default:
		return fmt.Sprintf("needed by %s and %d more", users[0], len(users)-1)
	}
	for _, owner := range e.For {
		p, script := b.rec.Get(record.KindPackage, owner), b.rec.Get(record.KindScript, owner)
		if p != nil && !p.Had && b.f.Installed[owner] && !goes[owner] ||
			script != nil && !script.Had && !b.s.covers(b.rec, *script) {
			return "came with " + owner + ", which stays"
		}
	}
	return ""
}

// planPackages removes the packages in scope that nothing staying needs.
func (b *builder) planPackages() {
	loginShell := filepath.Base(b.f.Shell)
	if b.oldShell != "" {
		loginShell = filepath.Base(b.oldShell)
	}
	var candidates []record.Entry
	goes := map[string]bool{}
	for _, e := range b.owned(record.KindPackage) {
		app := b.appThatStays(false)
		switch {
		case !b.f.Installed[e.Name]:
			b.gone = append(b.gone, Key{e.Kind, e.Name})
		case len(e.For) > 0 && !e.Explicit && b.f.Explicit[e.Name]:
			b.keep(e.Kind, e.Name, "you marked it as explicitly installed")
		case e.Name == "flatpak" && app != "":
			b.keep(e.Kind, e.Name, app+" stays and needs it")
		case e.Name == loginShell:
			b.keep(e.Kind, e.Name, "it is your login shell")
		default:
			candidates = append(candidates, e)
			goes[e.Name] = true
		}
	}
	why := map[string]string{} // why a candidate stays
	for more := true; more; {  // one that stays may keep others
		more = false
		for _, e := range candidates {
			if !goes[e.Name] {
				continue
			}
			if why[e.Name] = b.neededBy(e, goes); why[e.Name] != "" {
				goes[e.Name], more = false, true
			}
		}
	}
	for _, e := range candidates {
		switch {
		case !goes[e.Name]:
			b.keep(e.Kind, e.Name, why[e.Name])
			continue
		case len(e.For) > 0:
			b.remove(e.Kind, e.Name, "came with "+strings.Join(e.For, ", "))
		default:
			b.remove(e.Kind, e.Name, "installed by cdots")
		}
		b.packages = append(b.packages, e.Name)
	}
	sort.SliceStable(b.packages, func(i, j int) bool {
		return len(b.f.Dependents[b.packages[i]]) < len(b.f.Dependents[b.packages[j]])
	})
}

// planScriptItems lists the scripts of which a path or a package goes. One
// whose own package stays is still there: it stays, for the same reason.
func (b *builder) planScriptItems() {
	for _, name := range b.scripts {
		stays := slices.IndexFunc(b.Keep, func(it Item) bool {
			e := b.rec.Get(it.Kind, it.Name)
			return e != nil && e.Explicit && slices.Contains(e.For, name)
		})
		if stays >= 0 {
			b.keep(record.KindScript, name, b.Keep[stays].Reason)
			continue
		}
		if slices.ContainsFunc(b.paths, func(s scriptPaths) bool { return s.script == name }) ||
			slices.ContainsFunc(b.packages, func(p string) bool {
				return slices.Contains(b.rec.Get(record.KindPackage, p).For, name)
			}) {
			b.remove(record.KindScript, name, "installed by cdots")
		}
	}
}

// planHostFile takes the rolled back roles out of the host file. A machine
// with nothing recorded has nothing to undo there either.
func (b *builder) planHostFile() {
	after := b.s.After()
	if len(b.rec.Entries) == 0 || len(after) == len(b.s.Roles) {
		return
	}
	for _, role := range b.s.Roles {
		switch {
		case slices.Contains(after, role):
		case b.s.HostErr != nil:
			b.keep(KindRole, role, fmt.Sprintf("stays turned on on this machine: the host file would not load without it: %v", b.s.HostErr))
		default:
			b.remove(KindRole, role, "will be turned off on this machine")
			b.roles, b.after = b.s.Roles, after
		}
	}
}

// short shows a path under $HOME as ~/...
func (b *builder) short(path string) string {
	if rel, ok := strings.CutPrefix(path, b.f.Home+string(filepath.Separator)); ok {
		return "~/" + rel
	}
	return path
}

// inside reports whether path is dir or below it.
func inside(dir, path string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, "../")
}

// AlwaysStays ends every plan.
const AlwaysStays = "App data and settings, system upgrades, the cdots checkout and its backups stay."

// Render writes the plan: a header, the Remove, Restore and Keep sections
// with one aligned "kind  name  reason" line per item, and what always stays.
func Render(w io.Writer, p Plan) error {
	var b strings.Builder
	what := p.Role
	if what == "" {
		what = "everything"
	}
	fmt.Fprintf(&b, "Rollback of %s on %s\n", what, p.Host)

	kindWidth, nameWidth := 0, 0
	for _, it := range slices.Concat(p.Remove, p.Restore, p.Keep) {
		kindWidth = max(kindWidth, len(it.Kind))
		nameWidth = max(nameWidth, len(it.Name))
	}
	for _, section := range []struct {
		title string
		items []Item
	}{{"Remove", p.Remove}, {"Restore", p.Restore}, {"Keep", p.Keep}} {
		if len(section.items) == 0 {
			continue
		}
		fmt.Fprintf(&b, "\n%s (%d)\n", section.title, len(section.items))
		for _, it := range section.items {
			fmt.Fprintf(&b, "  %-*s  %-*s  %s\n", kindWidth, it.Kind, nameWidth, it.Name, it.Reason)
		}
	}
	b.WriteString("\n" + AlwaysStays + "\n")
	_, err := io.WriteString(w, b.String())
	return err
}
