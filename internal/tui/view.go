package tui

import (
	_ "embed"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"charm.land/bubbles/v2/help"
	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/Codenburg/cdots/internal/display"
	"github.com/Codenburg/cdots/internal/plan"
)

//go:embed logo.txt
var logo string

var (
	accent     = lipgloss.Color("#5b9dff")
	dim        = lipgloss.Color("#8b8e98")
	text       = lipgloss.Color("#d7dae0")
	background = lipgloss.Color("#101217")

	accentStyle = lipgloss.NewStyle().Foreground(accent)
	titleStyle  = lipgloss.NewStyle().Foreground(accent).Bold(true)
	dimStyle    = lipgloss.NewStyle().Foreground(dim)
	textStyle   = lipgloss.NewStyle().Foreground(text)
	boldStyle   = lipgloss.NewStyle().Foreground(text).Bold(true)

	// What a rollback does: remove, restore, keep; and the line that says y
	// does it.
	red          = lipgloss.Color("#ff7b72")
	green        = lipgloss.Color("#56d364")
	removeStyle  = lipgloss.NewStyle().Foreground(red).Bold(true)
	restoreStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("#e3b341")).Bold(true)
	keepStyle    = lipgloss.NewStyle().Foreground(green).Bold(true)
	confirmStyle = lipgloss.NewStyle().Foreground(background).Background(red).Bold(true).Padding(0, 2)

	frameStyle = lipgloss.NewStyle().Border(lipgloss.DoubleBorder()).BorderForeground(accent).Padding(0, 1)
	boxStyle   = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(dim).Padding(0, 1)

	logoText             = strings.TrimRight(logo, "\n")
	logoWidth, logoLines = lipgloss.Width(logoText), lipgloss.Height(logoText)
)

const description = "Installs software, links dotfiles."

// View implements tea.Model.
func (m Model) View() tea.View {
	footer := m.footer()
	var body string
	switch m.screen {
	case screenProfiles, screenApply, screenRollback:
		body = m.viewPlan(m.bodyHeight(footer))
	case screenDisplay:
		body = m.viewDisplay()
	default:
		body, footer = m.viewMain(footer)
	}
	avail := m.bodyHeight(footer)
	body = clip(body, avail)
	content := lipgloss.NewStyle().Width(m.innerWidth()).Height(m.innerHeight()).
		Render(body + strings.Repeat("\n", avail-lipgloss.Height(body)+1) + footer)

	v := tea.NewView(frameStyle.Render(content))
	v.AltScreen = true
	v.BackgroundColor = background
	return v
}

// footer is the status line or, off the main menu, the result (when any) and
// the key hints, wrapped.
func (m Model) footer() string {
	var bindings []key.Binding
	switch m.screen {
	case screenProfiles:
		discardKey := key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "discard"))
		bindings = []key.Binding{keys.Up, keys.Down, keys.Toggle}
		if m.plan != nil {
			confirm := keys.Enter
			confirm.SetHelp("enter", m.profileAction())
			bindings = append(bindings, confirm, keys.ShowOK)
		}
		bindings = append(bindings, scrollKey, discardKey, keys.Quit)
	case screenApply:
		applyKey := key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "start installation"))
		bindings = []key.Binding{applyKey, moveKey, skipKey, keys.SaveSkips, keys.Refresh, scrollKey, keys.Back, keys.Quit}
	case screenDisplay:
		setKey := key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "set"))
		cancelKey := key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "cancel"))
		bindings = []key.Binding{keys.Up, keys.Down, setKey, cancelKey, keys.Quit}
	case screenRollback:
		if len(m.rollbacks) > 0 {
			bindings = []key.Binding{keys.Up, keys.Down}
			if m.canRollBack() {
				confirm := keys.Confirm
				confirm.SetHelp("y", "roll back "+scopeName(m.rollbacks[m.scope])+" for real")
				bindings = append(bindings, confirm)
			}
			if len(m.summaries[m.scope].details) > 0 {
				details := keys.ShowOK
				details.SetHelp("o", "details")
				bindings = append(bindings, details)
			}
			bindings = append(bindings, scrollKey)
		}
		bindings = append(bindings, keys.Back, keys.Quit)
	default:
		bindings = []key.Binding{keys.Up, keys.Down, keys.Enter, keys.Apply, keys.Profiles, keys.Display, keys.Rollback, keys.Quit}
	}
	hints := m.hints(bindings...)
	switch {
	case m.status != "":
		return wrapped("", []string{m.status}, m.innerWidth(), accentStyle) + "\n" + hints
	case m.result != nil && m.screen != screenMain:
		return m.footerResult() + "\n" + hints
	}
	return hints
}

// hints are the keys of bindings, wrapped.
func (m Model) hints(bindings ...key.Binding) string {
	h := help.New()
	h.Styles.ShortKey = accentStyle
	h.Styles.ShortDesc = dimStyle
	h.Styles.ShortSeparator = dimStyle
	return ansi.Wrap(h.ShortHelpView(bindings), m.innerWidth(), "")
}

// footerResult is the result in at most half the screen, boxed when the
// terminal is tall enough.
func (m Model) footerResult() string {
	r, width, half := m.result, m.innerWidth(), m.innerHeight()/2
	if box := r.box(width, len(r.failed)); m.innerHeight() >= 20 && lipgloss.Height(box) <= half {
		return box
	}
	return clip(r.bar(width, len(r.failed)), half)
}

// heading is the result's color and its title with the glyph.
func (r result) heading() (lipgloss.Style, string) {
	if r.ok {
		return lipgloss.NewStyle().Bold(true).Foreground(green), "✓ " + r.title
	}
	return lipgloss.NewStyle().Bold(true).Foreground(red), "✗ " + r.title
}

// box is the result in a border as wide as its content, at most width, naming
// the first names failures.
func (r result) box(width, names int) string {
	style, title := r.heading()
	inner := width - boxStyle.GetHorizontalFrameSize()
	lines := []string{wrapped("", []string{title}, inner, style)}
	if len(r.failed) > 0 {
		lines = append(lines, wrapped("", []string{failedText(r.failed, names)}, inner, textStyle))
	}
	lines = append(lines, wrapped("", []string{oneLine(r.detail)}, inner, textStyle))
	return boxStyle.BorderForeground(style.GetForeground()).Render(strings.Join(lines, "\n"))
}

// bar is box for small terminals: the title on a solid bar, then the rest
// running on.
func (r result) bar(width, names int) string {
	style, title := r.heading()
	text := r.detail
	if len(r.failed) > 0 {
		text = failedText(r.failed, names) + " " + text
	}
	solid := style.Foreground(background).Background(style.GetForeground()).Padding(0, 1).Width(width)
	return solid.Render(title) + "\n" + wrapped("", []string{oneLine(text)}, width, textStyle)
}

// oneLine joins the lines an error may have.
func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// failedText names the first n failures, e.g. "Could not install: a, b. Could
// not link: c and 4 more."
func failedText(failed []Failure, n int) string {
	var text strings.Builder
	for i, f := range failed[:n] {
		switch {
		case i > 0 && f.Verb == failed[i-1].Verb:
			text.WriteString(", " + f.Name)
		case i > 0:
			text.WriteString(". Could not " + f.Verb + ": " + f.Name)
		default:
			text.WriteString("Could not " + f.Verb + ": " + f.Name)
		}
	}
	if more := len(failed) - n; more > 0 {
		fmt.Fprintf(&text, " and %d more", more)
	}
	return text.String() + "."
}

var (
	moveKey   = key.NewBinding(key.WithKeys("up", "down"), key.WithHelp("↑/↓", "move"))
	skipKey   = key.NewBinding(key.WithKeys("space"), key.WithHelp("space", "skip"))
	scrollKey = key.NewBinding(key.WithKeys("pgup", "pgdown"), key.WithHelp("pgup/pgdn", "scroll"))
)

// innerWidth and innerHeight are the space inside the frame's border and padding.
func (m Model) innerWidth() int  { return max(m.width-4, 20) }
func (m Model) innerHeight() int { return max(m.height-2, 5) }

// bodyHeight is the space above footer.
func (m Model) bodyHeight(footer string) int {
	return max(m.innerHeight()-lipgloss.Height(footer), 1)
}

// wrapItems lays items out as a comma-separated list in lines of at most
// width cells, breaking between items; an item longer than a line is broken
// at '/', '-' or spaces, or anywhere when it must.
func wrapItems(items []string, width int) []string {
	width = max(width, 1)
	var lines []string
	cur := ""
	for i, item := range items {
		tok := item
		if i < len(items)-1 {
			tok += ","
		}
		if cur != "" && lipgloss.Width(cur)+1+lipgloss.Width(tok) <= width {
			cur += " " + tok
			continue
		}
		if cur != "" {
			lines = append(lines, cur)
		}
		parts := strings.Split(ansi.Wrap(tok, width, "/-"), "\n")
		lines = append(lines, parts[:len(parts)-1]...)
		cur = parts[len(parts)-1]
	}
	if cur != "" || len(lines) == 0 {
		lines = append(lines, cur)
	}
	return lines
}

// wrapped renders items (see wrapItems) in style after prefix, with the
// following lines indented under the first item.
func wrapped(prefix string, items []string, width int, style lipgloss.Style) string {
	indent := lipgloss.Width(prefix)
	lines := wrapItems(items, width-indent)
	for i, l := range lines {
		lead := prefix
		if i > 0 {
			lead = strings.Repeat(" ", indent)
		}
		lines[i] = lead + style.Render(l)
	}
	return strings.Join(lines, "\n")
}

// clip keeps at most height lines, replacing the last kept one with "…"
// when something is cut.
func clip(s string, height int) string {
	lines := strings.Split(s, "\n")
	if len(lines) <= height {
		return s
	}
	return strings.Join(append(lines[:max(height-1, 0)], dimStyle.Render("…")), "\n")
}

// mainLayout is how the main screen fits the terminal.
type mainLayout int

const (
	layoutLogo    mainLayout = iota // logo and title left, system box and menu right
	layoutStacked                   // title, system box and menu stacked, no logo
	layoutTight                     // system box and menu only
	layoutCompact                   // one-line system summary and menu
)

// pickMainLayout picks the richest layout that fits width x height, given
// the size of the right column (system box and menu).
// The logo only shows beside the right column, so a short or narrow
// terminal never loses the menu to it.
func pickMainLayout(width, height, rightWidth, rightHeight int) mainLayout {
	const title = 2 // version line and description
	switch {
	case width >= logoWidth+4+rightWidth && height >= max(logoLines+1+title, rightHeight):
		return layoutLogo
	case height >= title+1+rightHeight:
		return layoutStacked
	case height >= rightHeight:
		return layoutTight
	}
	return layoutCompact
}

// viewMain is the main screen above footer, with the result right below the
// menu. A small terminal may shorten the footer to show the result.
func (m Model) viewMain(footer string) (body, foot string) {
	width, avail := m.innerWidth(), m.bodyHeight(footer)
	title := titleStyle.Render("cdots") + " " + dimStyle.Render(m.env.Version) + "\n" + dimStyle.Render(description)
	box, menuView := m.systemBox(width), m.menuView(width)
	right := box + "\n\n" + menuView
	if m.result != nil { // no wider than the column, to leave the logo its place
		right += "\n\n" + m.result.box(lipgloss.Width(right), len(m.result.failed))
	}

	switch pickMainLayout(width, avail, lipgloss.Width(right), lipgloss.Height(right)) {
	case layoutLogo:
		left := accentStyle.Render(logoText) + "\n\n" + title
		return lipgloss.JoinHorizontal(lipgloss.Top, left, "    ", right), footer
	case layoutStacked:
		return titleStyle.Render("cdots") + " " + wrapped("", []string{m.env.Version}, width-6, dimStyle) + "\n" +
			wrapped("", []string{description}, width, dimStyle) + "\n\n" + right, footer
	case layoutTight:
		return right, footer
	}
	if m.result != nil {
		return m.viewCompactResult(footer)
	}
	// The menu always shows (titles only when even that is too tall); the
	// system summary gets what is left above it.
	if lipgloss.Height(menuView) > avail {
		menuView = m.menuView(0)
	}
	return m.withSystemLine(menuView, avail), footer
}

// withSystemLine puts the system summary in the lines left above body.
func (m Model) withSystemLine(body string, avail int) string {
	if room := avail - lipgloss.Height(body) - 1; room > 0 {
		return clip(m.systemLine(m.innerWidth()), room) + "\n\n" + body
	}
	return body
}

// viewCompactResult is the menu and the result for short terminals. First the
// menu descriptions go, then the border, then most key hints; each step names
// as many failures as fit, at least three while the hints allow it. The menu
// titles and the result's title always show.
func (m Model) viewCompactResult(footer string) (body, foot string) {
	width, all := m.innerWidth(), len(m.result.failed)
	full, titles := m.menuView(width), m.menuView(0)
	short := m.hints(keys.Enter, keys.Quit)
	for _, try := range []struct {
		footer string
		names  int // at least
	}{{footer, 3}, {short, 3}, {short, 1}} {
		avail := m.bodyHeight(try.footer)
		for _, form := range []struct {
			menu string
			draw func(width, names int) string
		}{
			{full + "\n\n", m.result.box},
			{titles + "\n\n", m.result.box},
			{full + "\n", m.result.bar},
			{titles + "\n", m.result.bar},
		} {
			for names := all; names >= min(try.names, all); names-- {
				if body := form.menu + form.draw(width, names); lipgloss.Height(body) <= avail {
					return m.withSystemLine(body, avail), try.footer
				}
			}
		}
	}
	return titles + "\n" + m.result.bar(width, min(1, all)), short // View clips it
}

// systemRows are the "Detected system" rows.
func (m Model) systemRows() [][2]string {
	s := m.sys
	distro := s.Distro
	if s.Base != "" {
		distro += " (" + s.Base + " based)"
	}
	host := s.Host + " (no host file)"
	if s.HostFile != "" {
		host = s.Host + " (" + s.HostFile + ")"
	}
	disp := s.Display
	if disp == "" {
		disp = "not set"
	}
	check := "✓ " + s.Check
	if !s.CheckOK {
		check = "✗ " + s.Check
	}
	rows := [][2]string{
		{"distro", distro},
		{"managers", joinComma(s.Managers)},
		{"kernel", s.Kernel},
		{"host", host},
		{"roles", rolesText(s.Roles)},
		{"display", disp},
		{"check", check},
	}
	if s.Checkout != "" {
		checkout := tilde(s.Checkout)
		if len(s.LinkedFrom) > 0 {
			checkout += " (your dotfiles are linked from another checkout: " + joinComma(tildeAll(s.LinkedFrom)) + ")"
		}
		rows = append(rows, [2]string{"checkout", checkout})
	}
	return rows
}

// tilde shows a path under $HOME as ~/...
func tilde(path string) string {
	if home, err := os.UserHomeDir(); err == nil {
		if rel, ok := strings.CutPrefix(path, home+string(filepath.Separator)); ok {
			return "~/" + rel
		}
	}
	return path
}

func tildeAll(paths []string) []string {
	out := make([]string, len(paths))
	for i, p := range paths {
		out[i] = tilde(p)
	}
	return out
}

// otherCheckouts are the checkouts the plan's links are linked from, in
// plan order without repeats.
func otherCheckouts(p plan.Plan) []string {
	var dirs []string
	for _, it := range p.Items {
		if it.From != "" && !slices.Contains(dirs, it.From) {
			dirs = append(dirs, it.From)
		}
	}
	return dirs
}

// systemBox draws the rows in a box no wider than width, wrapping values.
func (m Model) systemBox(width int) string {
	inner := width - 4 // box border and padding
	lines := []string{titleStyle.Render("Detected system")}
	for _, r := range m.systemRows() {
		lines = append(lines, wrapped(dimStyle.Render(fmt.Sprintf("%-9s ", r[0])), []string{r[1]}, inner, textStyle))
	}
	return boxStyle.Render(strings.Join(lines, "\n"))
}

// systemLine is the system box squeezed into wrapped text, for short terminals.
func (m Model) systemLine(width int) string {
	var parts []string
	for _, r := range m.systemRows() {
		if r[1] != "" {
			parts = append(parts, r[0]+": "+r[1])
		}
	}
	return wrapped("", parts, width, dimStyle)
}

// menuView is one line per item (wrapped when narrow): title, then
// description. A width of 0 leaves the descriptions out.
func (m Model) menuView(width int) string {
	titleWidth := 0
	for _, it := range menu {
		titleWidth = max(titleWidth, lipgloss.Width(it.title))
	}
	var lines []string
	for i, it := range menu {
		cursor := "  "
		title := boldStyle.Render(fmt.Sprintf("%-*s", titleWidth, it.title))
		desc := it.desc
		switch {
		case it.disabled:
			title = dimStyle.Render(fmt.Sprintf("%-*s", titleWidth, it.title))
			desc = "soon · " + desc
		case i == m.menu:
			cursor = accentStyle.Render("› ")
			title = titleStyle.Render(fmt.Sprintf("%-*s", titleWidth, it.title))
		}
		if width == 0 {
			if it.disabled {
				title = dimStyle.Render(it.title) + " " + accentStyle.Render("soon")
			}
			lines = append(lines, cursor+title)
			continue
		}
		lines = append(lines, wrapped(cursor+title+"  ", []string{desc}, width, dimStyle))
	}
	return strings.Join(lines, "\n")
}

// profileAction labels Enter in both the header and footer of a ready plan.
func (m Model) profileAction() string {
	action := "Save"
	for _, it := range m.plan.Items {
		if it.Status == plan.StatusInstall {
			return "Save and install"
		}
		if it.Status != plan.StatusOK {
			action = "Save and apply"
		}
	}
	return action
}

// profilesHeader is the role list (the draft), what it adds up to and the
// plan's summary with the Enter action. Compact leaves out the description,
// the blank lines and the "This machine gets" line, for short terminals.
func (m Model) profilesHeader(compact bool) string {
	width := m.innerWidth()
	var list []string
	for i, r := range m.env.Roles {
		box := "[ ]"
		if m.selected[r] {
			box = accentStyle.Render("[x]")
		}
		cursor := "  "
		name := textStyle.Render(r)
		if i == m.cursor {
			cursor = accentStyle.Render("› ")
			name = titleStyle.Render(r)
		}
		line := cursor + box + " " + name
		if contains(m.sys.Roles, r) {
			line += dimStyle.Render("  current")
		}
		list = append(list, line)
	}
	head := titleStyle.Render("Profiles") + "\n" +
		wrapped("", []string{"Pick the roles of this machine; base always applies. Unticked roles lose their dotfile links; their packages stay installed."}, width, dimStyle) + "\n\n" +
		strings.Join(list, "\n") + "\n\n" +
		wrapped(titleStyle.Render("This machine gets")+" ", []string{strings.Join(append([]string{"base"}, m.chosen()...), " + ")}, width, textStyle) + "\n"
	if compact {
		head = titleStyle.Render("Profiles") + "\n" + strings.Join(list, "\n") + "\n"
	}
	switch {
	case m.loadErr != nil:
		return head + wrapped("✗ ", []string{m.loadErr.Error()}, width, boldStyle)
	case m.installedErr != nil:
		return head + wrapped("✗ ", []string{m.installedErr.Error()}, width, boldStyle)
	case m.installed == nil:
		return head + textStyle.Render("Probing this machine…")
	case m.previewErr != nil:
		return head + wrapped("✗ ", []string{m.previewErr.Error()}, width, boldStyle)
	case m.plan != nil:
		todo := pending(m.plan.Items)
		summary := fmt.Sprintf("%d to do, %d ok", todo, len(m.plan.Items)-todo)
		if todo == 0 {
			summary = "Nothing to install."
		}
		button := "[ enter: " + m.profileAction() + " ]"
		return head + wrapped("", []string{summary + "   " + accentStyle.Render(button)}, width, textStyle)
	}
	return strings.TrimRight(head, "\n")
}

// minPlanLines is the plan height below which Profiles and Rollback compact
// their header.
const minPlanLines = 4

// planHeader is what sits above the plan on Profiles, Review installation
// and Rollback, with the gap under it, and the plan's height in avail lines.
// Profiles and Rollback compact it when the plan would get too little.
func (m Model) planHeader(avail int) (header string, height int) {
	render := func(bool) string { return m.applyHeader() }
	switch m.screen {
	case screenProfiles:
		render = m.profilesHeader
	case screenRollback:
		render = m.rollbackHeader
	}
	header = render(false) + "\n\n"
	if m.screen != screenApply && avail-lipgloss.Height(header) < minPlanLines {
		header = render(true) + "\n"
	}
	return header, max(avail-lipgloss.Height(header), 1) // as before: one line spare
}

// viewPlan is the screen's header above its plan, which scrolls.
func (m Model) viewPlan(avail int) string {
	header, height := m.planHeader(avail)
	v := m.view
	v.SetWidth(m.innerWidth())
	v.SetHeight(height)
	return header + v.View()
}

func (m Model) applyHeader() string {
	width := m.innerWidth()
	head := titleStyle.Render("Review installation") + "\n" +
		wrapped("", []string{"Everything cdots will do: install what is missing, link dotfiles, remove stale links. Untick items to skip them."}, width, dimStyle) + "\n\n"
	switch {
	case m.loading:
		return head + textStyle.Render("Probing this machine…")
	case m.planErr != nil:
		return head + wrapped("✗ ", []string{m.planErr.Error()}, width, boldStyle)
	case m.plan != nil:
		todo, skipped, ok := m.applyCounts()
		summary := fmt.Sprintf("%d to do, %d skipped, %d ok", todo, skipped, ok)
		if todo == 0 && skipped == 0 {
			summary = "Everything is in place; installing again changes nothing."
		}
		button := "[ enter: Start installation ]"
		if skipped > 0 {
			button = "[ enter: Start installation without the skipped ]"
		}
		return head + wrapped("", []string{summary + "   " + accentStyle.Render(button)}, width, textStyle)
	}
	return strings.TrimRight(head, "\n")
}

// refreshPlanView sizes the plan viewport and fills it from the plan,
// wrapped to the width.
func (m *Model) refreshPlanView() {
	width := m.innerWidth()
	m.view.SetWidth(width)
	_, viewHeight := m.planHeader(m.bodyHeight(m.footer()))
	m.view.SetHeight(viewHeight)
	m.cursorLine = [2]int{} // no skippable row: the top
	if m.screen == screenRollback {
		if len(m.rollbacks) == 0 {
			m.view.SetContent("")
			return
		}
		text, details := m.summaries[m.scope].text(width, m.showOK)
		m.view.SetContent(text)
		m.cursorLine = [2]int{details[0], min(details[1], viewHeight)}
		return
	}
	if m.plan == nil {
		m.view.SetContent("")
		return
	}
	var lines []string
	height := 0 // lines so far, for the cursor's position
	add := func(l string) {
		lines = append(lines, l)
		height += lipgloss.Height(l)
	}
	if m.warn != "" {
		add(wrapped("", []string{strings.TrimSpace(m.warn)}, width, dimStyle))
		add("")
	}
	if others := otherCheckouts(*m.plan); len(others) > 0 {
		here := "this checkout"
		if m.sys.Checkout != "" {
			here = tilde(m.sys.Checkout)
		}
		from := joinComma(tildeAll(others))
		notice := fmt.Sprintf("Your dotfiles are linked from another cdots checkout, %s. Applying from %s relinks the ones marked relink to %s (the old links go to the backup dir). To keep %s, quit and run ./cdots there.", from, here, here, from)
		add(wrapped("", []string{notice}, width, accentStyle))
		add("")
	}
	boxes := m.screen == screenApply // only Review installation skips items
	row := 0                         // index into skippable()
	var summaries []string
	for _, g := range groupPlan(*m.plan) {
		hasWork := boxes || pending(g.items) > 0
		if hasWork {
			add(wrapped(titleStyle.Render(g.title)+" ", []string{m.groupCounts(g)}, width, dimStyle))
		}
		var ok []string
		for _, it := range g.items {
			if it.Status == plan.StatusOK {
				ok = append(ok, it.Name)
				continue
			}
			// On Review installation a skippable item gets a checkbox: [x]
			// installs it, [ ] skips it.
			lead, box, style := "  ", "", textStyle
			if boxes {
				box = "    "
			}
			if boxes && canSkip(it) {
				box = accentStyle.Render("[x]") + " "
				if m.skips[it.Name] {
					box, style = dimStyle.Render("[ ]")+" ", dimStyle
				}
				if row == m.skipCursor {
					lead = accentStyle.Render("› ")
				}
			}
			status, name := it.Status, []string{it.Name}
			if it.From != "" {
				status, name = "relink", []string{it.Name + " (linked from " + tilde(it.From) + ")"}
			}
			line := wrapped(lead+box+accentStyle.Render(fmt.Sprintf("%-7s", status))+" ", name, width, style)
			if boxes && canSkip(it) {
				if row == m.skipCursor {
					m.cursorLine = [2]int{height, lipgloss.Height(line)}
				}
				row++
			}
			add(line)
		}
		if len(ok) > 0 && boxes {
			add(wrapped(dimStyle.Render("  ok: "), ok, width, dimStyle))
		} else if len(ok) > 0 {
			title, _, _ := strings.Cut(g.title, " (")
			summaries = append(summaries, dimStyle.Render(fmt.Sprintf("%s: %d ok", title, len(ok))))
			if m.showOK {
				summaries = append(summaries, wrapped("  ", ok, width, dimStyle))
			}
		}
		if hasWork {
			add("")
		}
	}
	lines = append(lines, summaries...)
	m.view.SetContent(strings.TrimRight(strings.Join(lines, "\n"), "\n"))
}

// groupCounts is a group heading's counts: "(N to do, T total)", with
// ", M skipped" when some of its items are skipped. To do leaves those out.
func (m Model) groupCounts(g group) string {
	skipped := 0
	for _, it := range g.items {
		if m.screen == screenApply && canSkip(it) && m.skips[it.Name] { // only Review installation skips
			skipped++
		}
	}
	s := fmt.Sprintf("(%d to do, %d total", pending(g.items)-skipped, len(g.items))
	if skipped > 0 {
		s += fmt.Sprintf(", %d skipped", skipped)
	}
	return s + ")"
}

// viewDisplay is the size list under what was detected; a short terminal shows
// only the list.
func (m Model) viewDisplay() string {
	width := m.innerWidth()
	detected := "Monitor size could not be read; pick one."
	if s, ok := display.Lookup(m.display.Suggested); ok {
		detected = "Detected " + m.display.Reason + " → " + s.Title + " suggested"
	}
	head := titleStyle.Render("Display") + "\n" +
		wrapped("", []string{"Alacritty's font size and padding for this screen; enter saves it and writes ~/" + display.Target + " right away."}, width, dimStyle) + "\n\n" +
		wrapped("", []string{detected}, width, textStyle) + "\n"

	var list []string
	for i, s := range display.Sizes {
		cursor, radio, title := "  ", "( )", textStyle.Render(s.Title)
		if i == m.displayCursor {
			cursor, radio, title = accentStyle.Render("› "), accentStyle.Render("(•)"), titleStyle.Render(s.Title)
		}
		desc := fmt.Sprintf("%s · font %g, padding %d", s.Desc, s.Font, s.Padding)
		var tags []string
		if s.Name == m.display.Current {
			tags = append(tags, "current")
		}
		if s.Name == m.display.Suggested {
			tags = append(tags, "suggested")
		}
		if len(tags) > 0 {
			desc += "  " + strings.Join(tags, " · ")
		}
		list = append(list, wrapped(cursor+radio+" "+title+"  ", []string{desc}, width, dimStyle))
	}
	sizes := strings.Join(list, "\n")
	if body := head + "\n" + sizes; lipgloss.Height(body) <= m.bodyHeight(m.footer()) {
		return body
	}
	return titleStyle.Render("Display") + "\n" + sizes
}

func contains(items []string, s string) bool {
	for _, it := range items {
		if it == s {
			return true
		}
	}
	return false
}
