// Package plan builds and renders what cdots apply would do, from the merged
// config and what a probe observed on the machine. It runs no commands.
package plan

import (
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/Codenburg/cdots/internal/config"
	"github.com/Codenburg/cdots/internal/display"
	"github.com/Codenburg/cdots/internal/dotfiles"
)

// Item statuses.
const (
	StatusOK      = "ok"
	StatusInstall = "install"
	StatusLink    = "link"
	StatusReplace = "replace"
	StatusUnlink  = "unlink" // a stale dotfile symlink, removed by apply
	StatusWrite   = "write"  // a generated file whose content differs, written by apply
)

// Item is one thing cdots manages. Kind is the native manager name
// (pacman, dnf, apt), "aur", "remote", "flatpak", "script", "link"
// (a dotfile; its Name is the ~/... target) or "file" (a file cdots
// generates, e.g. Alacritty's local.toml; its Name is the ~/... target).
//
// From is set on a replace link whose target is a symlink into another cdots
// checkout (dotfiles.State.Checkout): that checkout's dir.
type Item struct {
	Kind   string
	Name   string
	Status string
	From   string
}

// Facts is what a probe observed on this machine.
type Facts struct {
	NativeManager bool                      // the distro's package query tool is present
	Native        map[string]bool           // installed native and AUR package names
	Flatpak       bool                      // the flatpak binary is present
	Flathub       bool                      // the flathub user remote exists
	Flatpaks      map[string]bool           // installed Flatpak app IDs (user or system)
	Scripts       map[string]bool           // script names whose installed() succeeded
	Links         map[string]dotfiles.State // dotfile targets by Link.Rel; absent means missing
	Stale         []string                  // stale dotfile symlinks (dotfiles.Stale), planned as unlink
	DisplayOK     bool                      // the display file already has the content for the effective display size
}

// Plan is the ordered list of items for one distro and host.
type Plan struct {
	Distro  string
	Host    string
	Profile string   // host profile file's base name, or "none"; cdots apply shows the same path as cdots info
	Roles   []string // roles the host file picks; only read when Profile is not "none"
	Preview bool     // built without facts: nothing was probed
	Items   []Item
	Skipped []string // pending item names left out by Skip, in plan order
}

// managers maps each distro to its native package manager.
var managers = map[string]string{
	"cachyos": "pacman",
	"fedora":  "dnf",
	"mint":    "apt",
}

// Build returns the plan for cfg and the dotfile links. A nil facts means
// preview: every item is install and every link is link.
// Order: native packages, AUR (CachyOS only), the Flathub remote, flatpaks,
// scripts, stale links (unlink), links, and the display file when the links
// include the Alacritty config that imports it.
func Build(cfg *config.Config, links []dotfiles.Link, facts *Facts) (Plan, error) {
	manager, ok := managers[cfg.Distro]
	if !ok {
		return Plan{}, fmt.Errorf("unsupported distro %q (supported: cachyos, fedora, mint)", cfg.Distro)
	}
	p := Plan{Distro: cfg.Distro, Host: cfg.Host, Profile: "none", Roles: cfg.Roles, Preview: facts == nil}
	if cfg.Profile != "" {
		p.Profile = strings.TrimSuffix(filepath.Base(cfg.Profile), ".toml")
	}
	if facts == nil {
		facts = &Facts{}
	}

	add := func(kind, name string, ok bool) {
		status := StatusInstall
		if ok {
			status = StatusOK
		}
		p.Items = append(p.Items, Item{Kind: kind, Name: name, Status: status})
	}
	for _, name := range cfg.Packages {
		add(manager, name, facts.NativeManager && facts.Native[name])
	}
	if cfg.Distro == "cachyos" {
		for _, name := range cfg.AUR {
			add("aur", name, facts.NativeManager && facts.Native[name])
		}
	}
	if len(cfg.Flatpaks) > 0 {
		add("remote", "flathub", facts.Flatpak && facts.Flathub)
	}
	for _, id := range cfg.Flatpaks {
		add("flatpak", id, facts.Flatpak && facts.Flatpaks[id])
	}
	for _, s := range cfg.Scripts {
		add("script", s.Name, facts.Scripts[s.Name])
	}
	// Stale links go first: one may sit on the path of a new link.
	for _, rel := range facts.Stale {
		p.Items = append(p.Items, Item{Kind: "link", Name: dotfiles.Link{Rel: rel}.Name(), Status: StatusUnlink})
	}
	importer := false
	for _, l := range links {
		st := facts.Links[l.Rel]
		it := Item{Kind: "link", Name: l.Name(), Status: linkStatus(st, l.Source)}
		if it.Status == StatusReplace {
			it.From = st.Checkout
		}
		p.Items = append(p.Items, it)
		importer = importer || l.Rel == display.Importer
	}
	if importer {
		status := StatusWrite
		if facts.DisplayOK {
			status = StatusOK
		}
		p.Items = append(p.Items, Item{Kind: "file", Name: "~/" + display.Target, Status: status})
	}
	return p, nil
}

// linkStatus decides a dotfile from its target's state: missing is link, a
// symlink to the repo file (or the repo file itself) is ok, anything else is
// replace (backed up, then linked). A target that could not be inspected is
// replace too; its apply step then fails with the inspect error.
func linkStatus(st dotfiles.State, source string) string {
	switch {
	case st.Err != nil:
		return StatusReplace
	case !st.Exists:
		return StatusLink
	case st.Dest == source || st.Same:
		return StatusOK
	default:
		return StatusReplace
	}
}

// Render writes a header, one aligned "<kind>  <status>  <name>" line per item
// and a summary of the counts per status (unlink, write and skipped only
// when there is any).
func Render(w io.Writer, p Plan) error {
	var b strings.Builder
	distro := p.Distro
	if p.Preview {
		distro += " (preview: not this machine's distro, nothing probed, every item shown as install or link)"
	}
	fmt.Fprintf(&b, "distro:   %s\nhost:     %s\nprofile:  %s\nroles:    %s\n\n",
		distro, p.Host, p.Profile, RolesText(p.Profile != "none", p.Host, p.Roles))

	kindWidth, statusWidth := 0, 0
	for _, it := range p.Items {
		kindWidth = max(kindWidth, len(it.Kind))
		statusWidth = max(statusWidth, len(it.Status))
	}
	counts := map[string]int{}
	for _, it := range p.Items {
		fmt.Fprintf(&b, "%-*s  %-*s  %s\n", kindWidth, it.Kind, statusWidth, it.Status, it.Name)
		counts[it.Status]++
	}
	fmt.Fprintf(&b, "\n%d ok, %d to install, %d to link, %d to replace",
		counts[StatusOK], counts[StatusInstall], counts[StatusLink], counts[StatusReplace])
	if counts[StatusUnlink] > 0 {
		fmt.Fprintf(&b, ", %d to unlink", counts[StatusUnlink])
	}
	if counts[StatusWrite] > 0 {
		fmt.Fprintf(&b, ", %d to write", counts[StatusWrite])
	}
	if len(p.Skipped) > 0 {
		fmt.Fprintf(&b, ", %d skipped (%s)", len(p.Skipped), strings.Join(p.Skipped, ", "))
	}
	b.WriteString("\n")
	_, err := io.WriteString(w, b.String())
	return err
}

// RolesText describes the roles for the header of cdots info and apply. With
// no host file only base applies, and it says how to add roles.
func RolesText(hasProfile bool, host string, roles []string) string {
	switch {
	case !hasProfile:
		short, _, _ := strings.Cut(host, ".")
		return fmt.Sprintf(`none (no host file, only base applies; to add roles, create config/hosts/%s.toml with roles = ["desktop", "develop"])`, short)
	case len(roles) == 0:
		return "none (only base applies; add roles = [...] to the host file)"
	default:
		return strings.Join(roles, ", ")
	}
}
