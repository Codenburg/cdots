package tui

import (
	_ "embed"
	"fmt"
	"strings"

	"charm.land/bubbles/v2/help"
	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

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
	frameStyle  = lipgloss.NewStyle().Border(lipgloss.DoubleBorder()).BorderForeground(accent).Padding(0, 1)
	boxStyle    = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(dim).Padding(0, 1)
)

const description = "Installs software, links dotfiles."

// View implements tea.Model.
func (m Model) View() tea.View {
	var body, hints string
	switch m.screen {
	case screenProfiles:
		body = m.viewProfiles()
		hints = helpView(keys.Up, keys.Down, keys.Toggle, keys.Save, keys.Back)
	case screenApply:
		body = m.viewApply()
		applyKey := key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "apply everything"))
		hints = helpView(applyKey, keys.Refresh, scrollKey, keys.Back, keys.Quit)
	default:
		body = m.viewMain()
		hints = helpView(keys.Up, keys.Down, keys.Enter, keys.Apply, keys.Profiles, keys.Quit)
	}
	footer := hints
	if m.status != "" {
		footer = accentStyle.Render(m.status) + "\n" + hints
	}
	inner := m.innerHeight() - lipgloss.Height(footer)
	body = lipgloss.NewStyle().Height(max(inner, 0)).MaxHeight(max(inner, 0)).Render(body)
	content := lipgloss.NewStyle().Width(m.innerWidth()).Render(body + "\n" + footer)

	v := tea.NewView(frameStyle.Render(content))
	v.AltScreen = true
	v.BackgroundColor = background
	return v
}

var scrollKey = key.NewBinding(key.WithKeys("up", "down"), key.WithHelp("↑/↓", "scroll"))

func helpView(bindings ...key.Binding) string {
	h := help.New()
	h.Styles.ShortKey = accentStyle
	h.Styles.ShortDesc = dimStyle
	h.Styles.ShortSeparator = dimStyle
	return h.ShortHelpView(bindings)
}

// innerWidth and innerHeight are the space inside the frame's border and padding.
func (m Model) innerWidth() int  { return max(m.width-4, 20) }
func (m Model) innerHeight() int { return max(m.height-2, 5) }

func (m Model) viewMain() string {
	left := strings.Join([]string{
		titleStyle.Render("cdots") + " " + dimStyle.Render(m.env.Version),
		dimStyle.Render(description),
	}, "\n")
	if m.innerHeight() >= lipgloss.Height(logo)+10 {
		left = accentStyle.Render(strings.TrimRight(logo, "\n")) + "\n\n" + left
	}

	right := m.systemBox() + "\n\n" + m.menuView()
	if lipgloss.Width(left)+4+lipgloss.Width(right) > m.innerWidth() {
		return left + "\n\n" + right
	}
	return lipgloss.JoinHorizontal(lipgloss.Top, left, "    ", right)
}

func (m Model) systemBox() string {
	s := m.sys
	distro := s.Distro
	if s.Base != "" {
		distro += dimStyle.Render(" (" + s.Base + " based)")
	}
	host := s.Host
	if s.HostFile != "" {
		host += dimStyle.Render(" (" + s.HostFile + ")")
	} else {
		host += dimStyle.Render(" (no host file)")
	}
	roles := rolesText(s.Roles)
	check := "✓ " + s.Check
	if !s.CheckOK {
		check = "✗ " + s.Check
	}
	rows := [][2]string{
		{"distro", distro},
		{"managers", joinComma(s.Managers)},
		{"kernel", s.Kernel},
		{"host", host},
		{"roles", roles},
		{"check", check},
	}
	var b strings.Builder
	b.WriteString(titleStyle.Render("Detected system"))
	for _, r := range rows {
		fmt.Fprintf(&b, "\n%s %s", dimStyle.Render(fmt.Sprintf("%-9s", r[0])), textStyle.Render(r[1]))
	}
	return boxStyle.Render(b.String())
}

func (m Model) menuView() string {
	var lines []string
	for i, it := range menu {
		cursor := "  "
		title := boldStyle.Render(it.title)
		if it.disabled {
			title = dimStyle.Render(it.title) + " " + accentStyle.Render("soon")
		} else if i == m.menu {
			cursor = accentStyle.Render("› ")
			title = titleStyle.Render(it.title)
		}
		lines = append(lines, cursor+title, "  "+dimStyle.Render(it.desc))
	}
	return strings.Join(lines, "\n")
}

func (m Model) viewProfiles() string {
	head := titleStyle.Render("Profiles") + "\n" + dimStyle.Render("Pick the roles of this machine; base always applies.") + "\n"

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
	left := strings.Join(list, "\n")

	width := max(m.innerWidth()-lipgloss.Width(left)-6, 30)
	right := m.previewView(width)
	return head + "\n" + lipgloss.JoinHorizontal(lipgloss.Top, left, "    ", right)
}

func (m Model) previewView(width int) string {
	layers := append([]string{"base"}, m.chosen()...)
	var b strings.Builder
	b.WriteString(titleStyle.Render("This machine gets") + " " + textStyle.Render(strings.Join(layers, " + ")))
	if m.previewErr != nil {
		b.WriteString("\n\n" + boldStyle.Render("✗ "+m.previewErr.Error()))
		return lipgloss.NewStyle().Width(width).Render(b.String())
	}
	p := m.preview
	for _, sec := range []struct {
		name  string
		items []string
	}{
		{"Packages", p.Packages}, {"AUR", p.AUR}, {"Flatpaks", p.Flatpaks}, {"Scripts", p.Scripts}, {"Dotfiles", p.Dotfiles},
	} {
		if len(sec.items) == 0 {
			continue
		}
		fmt.Fprintf(&b, "\n\n%s %s\n%s", boldStyle.Render(sec.name), dimStyle.Render(fmt.Sprintf("(%d)", len(sec.items))),
			dimStyle.Width(width).Render(joinComma(sec.items)))
	}
	return b.String()
}

func (m Model) viewApply() string {
	return m.applyHeader() + "\n" + m.view.View()
}

func (m Model) applyHeader() string {
	head := titleStyle.Render("Apply setup") + "\n" +
		dimStyle.Render("Apply everything: install what is missing, link dotfiles, remove stale links.") + "\n\n"
	switch {
	case m.loading:
		return head + textStyle.Render("Probing this machine…") + "\n"
	case m.planErr != nil:
		return head + boldStyle.Render("✗ "+m.planErr.Error()) + "\n"
	case m.plan != nil:
		todo := pending(m.plan.Items)
		summary := fmt.Sprintf("%d to do, %d ok", todo, len(m.plan.Items)-todo)
		if todo == 0 {
			summary = "Everything is in place; applying again changes nothing."
		}
		return head + textStyle.Render(summary) + "   " + accentStyle.Render("[ enter: Apply everything ]") + "\n"
	}
	return head
}

// refreshPlanView sizes the plan viewport and fills it from the plan.
func (m *Model) refreshPlanView() {
	m.view.SetWidth(m.innerWidth())
	// Header, footer (status and hints) and the blank lines around them.
	m.view.SetHeight(max(m.innerHeight()-lipgloss.Height(m.applyHeader())-4, 3))
	if m.plan == nil {
		m.view.SetContent("")
		return
	}
	var b strings.Builder
	if m.warn != "" {
		b.WriteString(dimStyle.Width(m.innerWidth()).Render(strings.TrimSpace(m.warn)) + "\n\n")
	}
	for _, g := range groupPlan(*m.plan) {
		todo := pending(g.items)
		fmt.Fprintf(&b, "%s %s\n", titleStyle.Render(g.title), dimStyle.Render(fmt.Sprintf("(%d to do, %d total)", todo, len(g.items))))
		var ok []string
		for _, it := range g.items {
			if it.Status == plan.StatusOK {
				ok = append(ok, it.Name)
				continue
			}
			fmt.Fprintf(&b, "  %s %s\n", accentStyle.Render(fmt.Sprintf("%-7s", it.Status)), textStyle.Render(it.Name))
		}
		if len(ok) > 0 {
			b.WriteString(dimStyle.Width(m.innerWidth()).Render("  ok: "+joinComma(ok)) + "\n")
		}
		b.WriteString("\n")
	}
	m.view.SetContent(strings.TrimRight(b.String(), "\n"))
}

func contains(items []string, s string) bool {
	for _, it := range items {
		if it == s {
			return true
		}
	}
	return false
}
