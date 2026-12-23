package tui

import (
	"cmp"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/Codenburg/cdots/internal/config"
	"github.com/Codenburg/cdots/internal/record"
	"github.com/Codenburg/cdots/internal/rollback"
)

// summary is what a rollback plan means for the user, in plain words. Its
// lists are in the order of config/apps.toml.
type summary struct {
	role       string // empty: everything
	empty      bool   // nothing to undo
	lose       []entry
	own        []entry // settings whose original comes back
	defaults   []entry // settings that had none
	shell      string  // login shell that comes back
	had        []entry // what was there before cdots
	unrecorded []entry // what may have been
	stuck      []entry // what cdots brought but stays, with the reason
	off, on    []string
	details    []rollback.Item // internals, and what the lists above say less about
	goes       int             // how many internals go
}

// entry is one line of a summary's list.
type entry struct {
	name, about string
	order       int // in config/apps.toml
}

// summarize says what p means, with the names of apps. An item apps does not
// name shows as it is.
func summarize(p rollback.Plan, apps []config.App) summary {
	s := summary{role: p.Role, empty: p.Empty()}
	app := func(it rollback.Item) (config.App, int) {
		i := slices.IndexFunc(apps, func(a config.App) bool { return a.ID == it.Name })
		if i < 0 {
			return config.App{Name: it.Name}, len(apps)
		}
		return apps[i], i
	}
	add := func(list *[]entry, e entry) {
		// Several items may be one app, as its package and its script.
		if !slices.ContainsFunc(*list, func(x entry) bool { return x.name == e.name && x.about == e.about }) {
			*list = append(*list, e)
		}
	}
	for _, it := range p.Remove {
		a, order := app(it)
		switch {
		case it.Part || a.Internal:
			s.details = append(s.details, it)
			s.goes++
		case it.Kind == rollback.KindRole:
			s.off = append(s.off, it.Name)
		case it.Kind == record.KindLink:
			add(&s.defaults, entry{a.Name, "back to its default, you had none", order})
		default:
			add(&s.lose, entry{a.Name, a.About, order})
		}
	}
	for _, it := range p.Restore {
		a, order := app(it)
		switch {
		case it.Part:
			s.details = append(s.details, it)
		case it.Kind == rollback.KindShell:
			s.shell = filepath.Base(it.Name)
		default:
			add(&s.own, entry{a.Name, a.About, order})
		}
	}
	for _, it := range p.Keep {
		a, order := app(it)
		reason := plainReason(it.Reason)
		if it.Part || a.Internal || reason != it.Reason {
			detail := it
			if it.Kind != rollback.KindRole { // its reason says so
				detail.Reason = "stays: " + it.Reason
			}
			s.details = append(s.details, detail)
		}
		switch {
		case it.Part || a.Internal:
		case it.Kind == rollback.KindRole:
			s.on = append(s.on, it.Name)
		case it.Reason == rollback.ThereBefore:
			add(&s.had, entry{a.Name, "", order})
		case it.Reason == rollback.NoRecord:
			add(&s.unrecorded, entry{a.Name, "", order})
		case it.Kind == rollback.KindShell:
			add(&s.stuck, entry{"Login shell", reason, order})
		case it.Kind == record.KindLink && order < len(apps):
			add(&s.stuck, entry{a.Name + " settings", reason, order})
		default:
			add(&s.stuck, entry{a.Name, reason, order})
		}
	}
	for _, list := range [][]entry{s.lose, s.own, s.defaults, s.had, s.unrecorded, s.stuck} {
		slices.SortStableFunc(list, func(a, b entry) int { return cmp.Compare(a.order, b.order) })
	}
	return s
}

// plainReason leaves out of why an item stays what only the details say:
// paths, errors and cdots' own words.
func plainReason(reason string) string {
	switch {
	case strings.HasPrefix(reason, "yours"):
		return "yours, you changed them"
	case strings.ContainsAny(reason, "/:"):
		return "could not go back, o shows why"
	}
	return reason
}

// settings are the settings that go back, with what they are or go back to.
func (s summary) settings() []entry {
	list := slices.Concat(s.own, s.defaults)
	slices.SortStableFunc(list, func(a, b entry) int { return cmp.Compare(a.order, b.order) })
	if s.shell != "" {
		list = append(list, entry{name: "Login shell", about: "back to " + s.shell})
	}
	return list
}

// option is what rolling back means, in one line.
func (s summary) option() string {
	if s.empty {
		return "There is nothing to undo."
	}
	settings := s.settings()
	var changes []string
	if s.role == "" {
		if n := len(s.lose); n > 0 {
			changes = append(changes, plural(n, "1 app goes", "%d apps and tools go"))
		}
		if n := len(settings); n > 0 {
			changes = append(changes, plural(n, "1 setting goes back", "%d settings go back"))
		}
		if len(changes) == 0 {
			changes = []string{"no app or setting changes"}
		}
		return "Back to how this machine was before cdots: " + strings.Join(changes, ", ") + "."
	}
	for _, c := range []struct {
		list      []entry
		one, many string
	}{
		{s.lose, " goes", " go"},
		{s.own, " goes back to your settings", " go back to your settings"},
		{s.defaults, " goes back to its default", " go back to their defaults"},
	} {
		if list := names(c.list); len(list) > 0 {
			changes = append(changes, upTo3(list)+plural(len(list), c.one, c.many))
		}
	}
	if s.shell != "" {
		your := "your"
		if len(changes) == 0 {
			your = "Your"
		}
		changes = append(changes, your+" login shell goes back to "+s.shell)
	}
	if len(changes) == 0 {
		return "No app or setting changes."
	}
	return strings.Join(changes, "; ") + "."
}

// text is the whole summary in lines of at most width cells: what goes, what
// goes back and what stays, then the internals, listed when expanded. at is
// the line the internals start on and their height.
func (s summary) text(width int, expanded bool) (text string, at [2]int) {
	settings := s.settings()
	column := 0 // the names' width, the same in every section
	for _, e := range slices.Concat(s.lose, settings, s.stuck) {
		column = max(column, lipgloss.Width(e.name))
	}
	column = min(column, width/3)

	var lines []string
	head := func(glyph, title string, style lipgloss.Style) {
		lines = append(lines, wrapped(style.Render(glyph+" "), []string{title}, width, style))
	}
	list := func(entries []entry) {
		for _, e := range entries {
			prefix := "    " + textStyle.Render(fmt.Sprintf("%-*s", column, e.name)) + "  "
			switch {
			case e.about == "":
				lines = append(lines, wrapped("    ", []string{e.name}, width, textStyle))
			case lipgloss.Width(prefix)+12 > width: // no room for a second column
				lines = append(lines, wrapped("    ", []string{e.name + " · " + e.about}, width, textStyle))
			default:
				lines = append(lines, wrapped(prefix, []string{e.about}, width, dimStyle))
			}
		}
	}
	if n := len(s.lose); n > 0 {
		head("−", "You lose "+plural(n, "1 app", "%d apps and tools"), removeStyle)
		list(s.lose)
	}
	if n := len(settings); n > 0 {
		head("←", plural(n, "1 setting goes back to how it was", "%d settings go back to how they were"), restoreStyle)
		list(settings)
	}
	const always = "Your files, app data and app settings stay%s, and so do system upgrades."
	if n := len(s.had); n > 0 {
		head("✓", plural(n, "1 app stays, you had it before cdots", "%d apps and tools stay, you had them before cdots"), keepStyle)
		lines = append(lines, wrapped("    ", names(s.had), width, textStyle))
	}
	if n := len(s.unrecorded); n > 0 {
		head("✓", plural(n, "1 app stays, cdots has no record of installing it", "%d apps and tools stay, cdots has no record of installing them"), keepStyle)
		lines = append(lines, wrapped("    ", names(s.unrecorded), width, textStyle))
	}
	if len(s.had)+len(s.unrecorded) > 0 {
		lines = append(lines, wrapped("    ", []string{fmt.Sprintf(always, " too")}, width, dimStyle))
	} else {
		head("✓", fmt.Sprintf(always, ""), keepStyle)
	}
	if len(s.stuck) > 0 {
		head("!", "Stays although cdots installed it", keepStyle)
		list(s.stuck)
	}

	if len(s.off)+len(s.on)+len(s.details) > 0 {
		lines = append(lines, "")
	}
	if n := len(s.off); n > 0 {
		lines = append(lines, wrapped("", []string{and(s.off) + " will be turned off on this machine. To get " + plural(n, "it", "them") +
			" back, turn " + plural(n, "it", "them") + " on in Profiles."}, width, textStyle))
	}
	if n := len(s.on); n > 0 {
		lines = append(lines, wrapped("", []string{and(s.on) + plural(n, " stays", " stay") + " turned on on this machine, o shows why."}, width, textStyle))
	}
	if len(s.details) == 0 {
		return strings.Join(lines, "\n"), at
	}
	at[0] = lipgloss.Height(strings.Join(lines, "\n"))
	lines = append(lines, s.internals(width, expanded))
	at[1] = lipgloss.Height(lines[len(lines)-1])
	return strings.Join(lines, "\n"), at
}

// internals is the line that counts what o expands, with the list when
// expanded.
func (s summary) internals(width int, expanded bool) string {
	line := "More details"
	if s.goes > 0 {
		line = plural(s.goes, "1 internal part goes too", "%d internal parts go too")
	}
	if what := s.internalKinds(); s.goes > 1 && len(what) > 0 {
		line += ": " + and(what)
	}
	glyph, verb := "▸ ", "shows"
	if expanded {
		glyph, verb = "▾ ", "hides"
	}
	line += "   (o " + verb + " " + plural(len(s.details), "it", "them") + ")"
	lines := []string{wrapped(accentStyle.Render(glyph), []string{line}, width, dimStyle)}
	if !expanded {
		return lines[0]
	}
	kinds, column, reasons := 0, 0, 0
	for _, it := range s.details {
		kinds, column, reasons = max(kinds, lipgloss.Width(it.Kind)), max(column, lipgloss.Width(it.Name)), max(reasons, lipgloss.Width(it.Reason))
	}
	for _, it := range s.details {
		text := fmt.Sprintf("%-*s  %s", column, it.Name, it.Reason)
		if 4+kinds+2+column+2+reasons > width { // no room for a third column
			text = it.Name + " · " + it.Reason
		}
		lines = append(lines, wrapped("    "+accentStyle.Render(fmt.Sprintf("%-*s", kinds, it.Kind))+"  ", []string{text}, width, dimStyle))
	}
	return strings.Join(lines, "\n")
}

// internalKinds says what the internals that go are, in a few words.
func (s summary) internalKinds() []string {
	var kinds []string
	for _, kind := range []struct {
		what string
		is   func(rollback.Item) bool
	}{
		{"dependencies", func(it rollback.Item) bool { return it.Part && it.Kind == record.KindPackage }},
		{"program files", func(it rollback.Item) bool { return it.Kind == rollback.KindPath }},
		{"Flatpak support", func(it rollback.Item) bool {
			return it.Name == "flatpak" || it.Kind == record.KindRuntimes || it.Kind == record.KindRemote
		}},
	} {
		if slices.ContainsFunc(s.details[:s.goes], kind.is) { // the ones that go come first
			kinds = append(kinds, kind.what)
		}
	}
	return kinds
}

// names are the names in list, each once.
func names(list []entry) []string {
	var out []string
	for _, e := range list {
		if !slices.Contains(out, e.name) {
			out = append(out, e.name)
		}
	}
	return out
}

// upTo3 lists up to three names, and how many more there are.
func upTo3(names []string) string {
	if len(names) > 3 {
		return fmt.Sprintf("%s and %d more", joinComma(names[:3]), len(names)-3)
	}
	return and(names)
}

// and joins words as "a, b and c".
func and(words []string) string {
	last := len(words) - 1
	if last < 1 {
		return strings.Join(words, "")
	}
	return joinComma(words[:last]) + " and " + words[last]
}

// plural picks the wording for n; many may hold n as %d.
func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return strings.Replace(many, "%d", fmt.Sprint(n), 1)
}

// scopeName is what a rollback covers, as the CLI names it.
func scopeName(p rollback.Plan) string {
	if p.Role == "" {
		return "everything"
	}
	return p.Role
}

// rollbackHeader is the options, each with what it means, and the line that
// says y does it. Compact leaves out the intro and the blank lines, for short
// terminals.
func (m Model) rollbackHeader(compact bool) string {
	width := m.innerWidth()
	title, gap := titleStyle.Render("Rollback"), "\n\n"
	if compact {
		gap = "\n"
	} else if m.canRollBack() {
		title = wrapped(title+"   ", []string{"Nothing changes until you press y."}, width, dimStyle)
	}
	switch {
	case m.loading:
		return title + gap + textStyle.Render("Probing this machine…")
	case m.rollbackErr != nil:
		return title + gap + wrapped("✗ ", []string{m.rollbackErr.Error()}, width, boldStyle)
	case len(m.rollbacks) == 0:
		return title
	}
	labels, column := make([]string, len(m.rollbacks)), 0
	for i, p := range m.rollbacks {
		labels[i] = p.Role
		if p.Role == "" {
			labels[i] = "Everything"
		}
		column = max(column, lipgloss.Width(labels[i]))
	}
	options := make([]string, len(m.rollbacks))
	for i, label := range labels {
		cursor, name, desc := "  ", textStyle, dimStyle
		if i == m.scope {
			cursor, name, desc = accentStyle.Render("› "), titleStyle, textStyle
		}
		options[i] = wrapped(cursor+name.Render(fmt.Sprintf("%-*s", column, label))+"   ", []string{m.summaries[i].option()}, width, desc)
	}
	head := title + gap + strings.Join(options, "\n")
	if m.canRollBack() {
		confirm := "y  Roll back " + scopeName(m.rollbacks[m.scope]) + " for real. It starts right away."
		head += gap + confirmStyle.Render(strings.Join(wrapItems([]string{confirm}, width-confirmStyle.GetHorizontalPadding()), "\n"))
	}
	return head
}
