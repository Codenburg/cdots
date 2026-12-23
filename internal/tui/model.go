// Package tui is the interactive front end of cdots: a thin Bubble Tea layer
// over the config, roles, plan and apply code. All I/O comes in through Env,
// so the model's state changes can be tested without a terminal.
package tui

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"

	"github.com/Codenburg/cdots/internal/config"
	"github.com/Codenburg/cdots/internal/display"
	"github.com/Codenburg/cdots/internal/plan"
	"github.com/Codenburg/cdots/internal/rollback"
)

// System is what the main screen shows in its "Detected system" box.
type System struct {
	Distro     string   // cdots distro name: cachyos, fedora, mint
	Base       string   // what the distro is based on ("" when nothing)
	Managers   []string // package managers found on this machine
	Kernel     string
	Host       string
	HostFile   string   // host file, relative to the repo ("" when none)
	Roles      []string // roles the host file picks
	Check      string   // result of a quick check (config and dotfiles)
	CheckOK    bool
	Err        error    // the config could not be loaded
	Display    string   // the host file's display size ("" when not set)
	Checkout   string   // the cdots checkout the TUI runs from ("" when unknown)
	LinkedFrom []string // other cdots checkouts this host's dotfile links point into
}

// DisplayInfo is what the Display screen starts from.
type DisplayInfo struct {
	Current   string // the host file's display size, "" when not set
	Suggested string // size suggested from the monitors, "" when none could be read
	Reason    string // which monitor the suggestion comes from, e.g. "eDP-1: 11.6″, 1366 px wide"
}

// Planner returns the plan for a set of roles (in the repo's role order)
// from what was read when Profiles opened and what installed says is
// installed, without I/O.
type Planner func(roles []string, installed *plan.Facts) (plan.Plan, error)

// Env is everything the TUI needs from the rest of cdots.
type Env struct {
	Version        string                                                 // e.g. "dev (main @ 0d6b3f5)"
	Roles          []string                                               // roles the repo defines
	Detect         func() System                                          // reads the machine and the host config
	ProbeInstalled func() (installed *plan.Facts, warn string, err error) // probes what is installed, for the items of every role
	LoadProfiles   func() (Planner, error)                                // reads the config, dotfiles and display file; no probe
	Save           func(roles []string) error                             // writes roles to the host file
	Plan           func() (p plan.Plan, warn string, err error)           // probes and builds the plan
	SaveSkips      func(names []string) error                             // adds names to the host file's skip key
	ApplyArgv      []string                                               // the `cdots apply` command to run
	Display        func() DisplayInfo                                     // reads the current and suggested display size
	SaveDisplay    func(name string) error                                // writes display to the host file
	WriteDisplay   func() (active bool, err error)                        // writes Alacritty's local.toml where alacritty.toml is linked
	Rollbacks      func() ([]rollback.Plan, []config.App, error)          // probes and plans every rollback: everything first, then each recorded role; and how to show the items
	RollbackArgv   func(role string) []string                             // the `cdots rollback` command to run ("" is everything)
}

type screen int

const (
	screenMain screen = iota
	screenProfiles
	screenApply
	screenDisplay
	screenRollback
)

// menuItem is one entry of the main menu.
type menuItem struct {
	title, desc string
	disabled    bool
}

var menu = []menuItem{
	{title: "Review installation", desc: "see what is missing, then start installation"},
	{title: "Profiles", desc: "pick the roles of this machine"},
	{title: "Display", desc: "terminal font and padding for this screen"},
	{title: "Rollback", desc: "undo what cdots installed and configured"},
	{title: "Benchmarks", desc: "measure this machine", disabled: true},
	{title: "Quit", desc: "leave cdots"},
}

const (
	menuApply = iota
	menuProfiles
	menuDisplay
	menuRollback
	menuBenchmarks
	menuQuit
)

// Messages from commands.
type (
	planMsg struct {
		gen  int // the openApply call it answers
		plan plan.Plan
		warn string
		err  error
	}
	installedMsg struct {
		epoch     int // installations before the probe; a later one makes it stale
		installed *plan.Facts
		warn      string
		err       error
	}
	rollbackMsg struct {
		gen   int // the openRollback call it answers
		plans []rollback.Plan
		apps  []config.App
		err   error
	}
	applyDoneMsg struct {
		rollback bool // cdots rollback ran, not an installation
		err      error
	}
)

var keys = struct {
	Up, Down, Enter, Toggle, ShowOK, Back, Quit, Refresh, Apply, Profiles, Display, SaveSkips, Rollback, Confirm key.Binding
}{
	Up:       key.NewBinding(key.WithKeys("up", "k"), key.WithHelp("↑/k", "up")),
	Down:     key.NewBinding(key.WithKeys("down", "j"), key.WithHelp("↓/j", "down")),
	Enter:    key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "select")),
	Toggle:   key.NewBinding(key.WithKeys("space", "x"), key.WithHelp("space", "toggle")),
	ShowOK:   key.NewBinding(key.WithKeys("o"), key.WithHelp("o", "toggle ok")),
	Back:     key.NewBinding(key.WithKeys("esc", "backspace"), key.WithHelp("esc", "back")),
	Quit:     key.NewBinding(key.WithKeys("q", "ctrl+c"), key.WithHelp("q", "quit")),
	Refresh:  key.NewBinding(key.WithKeys("r"), key.WithHelp("r", "refresh")),
	Apply:    key.NewBinding(key.WithKeys("a"), key.WithHelp("a", "review")),
	Profiles: key.NewBinding(key.WithKeys("p"), key.WithHelp("p", "profiles")),
	Display:  key.NewBinding(key.WithKeys("d"), key.WithHelp("d", "display")),

	SaveSkips: key.NewBinding(key.WithKeys("s"), key.WithHelp("s", "save skips")),

	Rollback: key.NewBinding(key.WithKeys("r"), key.WithHelp("r", "rollback")),
	Confirm:  key.NewBinding(key.WithKeys("y"), key.WithHelp("y", "roll back")),
}

// result is what the last action did and what it means. It shows under the main
// menu, or on the screen where saving failed, until something else is done.
type result struct {
	ok     bool
	title  string
	failed []Failure
	detail string // a raw error goes last: a small terminal cuts the end
}

// Model is the TUI state.
type Model struct {
	env           Env
	sys           System
	screen        screen
	width, height int
	status        string // apply, rollback: a message in the footer
	result        *result

	menu int // main menu cursor

	cursor     int             // profiles cursor
	showOK     bool            // profiles: expand the already-in-place lists; rollback: the internals
	selected   map[string]bool // profiles selection (the draft)
	planner    Planner         // profiles: plans from what was read on open
	loadErr    error           // profiles: reading on open failed
	previewErr error           // profiles: the draft's roles do not load

	// What is installed, probed once for Profiles and kept until an
	// installation (epoch counts them) makes it stale.
	installed     *plan.Facts
	installedWarn string
	installedErr  error
	probing       bool
	installing    bool // ignore queued keys until the Profiles installation, or the rollback, returns
	epoch         int

	loading bool // apply, rollback: the plan is being built
	gen     int  // counts plan requests; an older planMsg or rollbackMsg is ignored
	plan    *plan.Plan
	warn    string
	planErr error
	view    viewport.Model

	skips      map[string]bool // apply: skippable item names left out
	skipCursor int             // apply: index into skippable()
	cursorLine [2]int          // apply: first line and height of the cursor's row in the viewport; rollback: of the internals

	display       DisplayInfo // display: what it starts from
	displayCursor int         // display: index into display.Sizes

	rollbacks   []rollback.Plan // rollback: every scope's plan, none while loading
	summaries   []summary       // rollback: what each plan means
	scope       int             // rollback: index into rollbacks
	rollbackErr error
}

// New returns the main screen with the detected system, or Profiles when
// the host has no host file yet, so its roles are picked first (Init then
// starts its probe).
func New(env Env) Model {
	m := Model{env: env, sys: env.Detect(), view: viewport.New(), width: 100, height: 40}
	if m.sys.HostFile == "" {
		m.menu = menuProfiles
		m, _ = m.openProfiles()
	}
	return m
}

// Init implements tea.Model.
func (m Model) Init() tea.Cmd {
	if m.probing {
		return m.probeInstalled()
	}
	return nil
}

// Update implements tea.Model.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.refreshPlanView()
		return m, nil
	case planMsg:
		if msg.gen != m.gen {
			return m, nil // answers an earlier request; a newer one is pending
		}
		m.loading = false
		m.plan, m.warn, m.planErr = &msg.plan, msg.warn, msg.err
		if msg.err != nil {
			m.plan = nil
		}
		names := m.skippable()
		for name := range m.skips {
			if !slices.Contains(names, name) {
				delete(m.skips, name)
			}
		}
		m.skipCursor = max(min(m.skipCursor, len(names)-1), 0)
		m.refreshPlanView()
		m.view.GotoTop()
		m.showCursor()
		return m, nil
	case installedMsg:
		if msg.epoch != m.epoch {
			return m, nil // probed before an installation
		}
		m.probing = false
		m.installed, m.installedWarn, m.installedErr = msg.installed, msg.warn, msg.err
		if m.screen == screenProfiles {
			m.replan()
			m.view.GotoTop()
		}
		return m, nil
	case rollbackMsg:
		if msg.gen != m.gen || m.screen != screenRollback {
			return m, nil // answers an earlier opening, or the screen was left
		}
		m.loading = false
		m.rollbackErr = msg.err
		if msg.err == nil {
			m.rollbacks, m.summaries = msg.plans, make([]summary, len(msg.plans))
			for i, p := range msg.plans {
				m.summaries[i] = summarize(p, msg.apps)
			}
			m.scope = min(1, max(len(m.rollbacks)-1, 0)) // the first role, when there is one
		}
		m.refreshPlanView()
		m.view.GotoTop()
		return m, nil
	case applyDoneMsg:
		m.installing = false
		m.epoch++
		m.installed, m.installedWarn, m.installedErr, m.probing = nil, "", nil, false
		m.sys = m.env.Detect()
		if msg.rollback {
			m.result = m.rollbackResult(msg.err)
		} else {
			m.result = m.installResult(msg.err)
		}
		m.screen = screenMain
		m.status = ""
		return m, nil
	case tea.KeyPressMsg:
		if m.installing {
			return m, nil
		}
		if msg.String() == "ctrl+c" {
			return m, tea.Quit
		}
		switch m.screen {
		case screenMain:
			return m.updateMain(msg)
		case screenProfiles:
			return m.updateProfiles(msg)
		case screenApply:
			return m.updateApply(msg)
		case screenDisplay:
			return m.updateDisplay(msg)
		case screenRollback:
			return m.updateRollback(msg)
		}
	}
	return m, nil
}

// installResult is the result of an installation from the current screen.
func (m Model) installResult(err error) *result {
	r := &result{ok: true, title: "Installation finished", detail: "Everything in the plan is in place."}
	if err != nil {
		r = failedRun("Installation failed", "What did finish stays. Open Review installation to see what's left and retry.", err)
	}
	switch m.screen {
	case screenProfiles:
		// The roles were saved before it ran.
		r.detail = "Roles saved: " + rolesText(m.chosen()) + ". " + strings.Replace(r.detail, nothingChanged, "Nothing else was changed.", 1)
	case screenApply: // the only screen that skips items
		if names := m.skipped(); r.ok && len(names) > 0 {
			r.detail += " Skipped: " + joinComma(names) + "."
		}
	}
	return r
}

// rollbackResult is the result of rolling back the highlighted scope; m.sys is
// the machine after it.
func (m Model) rollbackResult(err error) *result {
	s := m.summaries[m.scope]
	scope := scopeName(m.rollbacks[m.scope])
	if err != nil {
		return failedRun("Rollback of "+scope+" failed", "What was undone stays undone. Open Rollback to see what's left and retry.", err)
	}
	r := &result{ok: true, title: "Rolled back " + scope, detail: "Everything the plan listed was undone."}
	off := slices.DeleteFunc(slices.Clone(s.off), func(role string) bool { return slices.Contains(m.sys.Roles, role) })
	switch {
	case m.sys.HostFile == "" || len(off) == 0: // without a host file the roles are not known
	case s.role == "":
		r.detail += " Roles now off: " + joinComma(off) + "."
	default:
		r.detail += " The role is now off."
	}
	return r
}

const nothingChanged = "Nothing was changed."

// failedRun is the result of a command that failed: what it reported, or the
// error when it could not. stays says what is left and how to retry.
func failedRun(title, stays string, err error) *result {
	var run *runError
	switch {
	case !errors.As(err, &run):
		return &result{title: title, detail: "It stopped before finishing. " + stays + " Error: " + err.Error()}
	case len(run.report.Failed) > 0:
		return &result{title: title, failed: run.report.Failed, detail: stays}
	}
	return &result{title: title, detail: nothingChanged + " Error: " + run.report.Error}
}

func (m Model) updateMain(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch {
	case key.Matches(msg, keys.Up):
		m.menu = step(m.menu, -1)
	case key.Matches(msg, keys.Down):
		m.menu = step(m.menu, +1)
	case key.Matches(msg, keys.Quit):
		return m, tea.Quit
	case key.Matches(msg, keys.Apply):
		return m.openApply()
	case key.Matches(msg, keys.Profiles):
		return m.openProfiles()
	case key.Matches(msg, keys.Display):
		return m.openDisplay(), nil
	case key.Matches(msg, keys.Rollback):
		return m.openRollback()
	case key.Matches(msg, keys.Enter):
		switch m.menu {
		case menuApply:
			return m.openApply()
		case menuProfiles:
			return m.openProfiles()
		case menuDisplay:
			return m.openDisplay(), nil
		case menuRollback:
			return m.openRollback()
		case menuQuit:
			return m, tea.Quit
		}
	}
	return m, nil
}

// step moves the menu cursor by dir, skipping disabled items and stopping at
// the ends.
func step(cur, dir int) int {
	for i := cur + dir; i >= 0 && i < len(menu); i += dir {
		if !menu[i].disabled {
			return i
		}
	}
	return cur
}

// openProfiles shows Profiles with the saved roles ticked. It reads the
// config, dotfiles and display file again, and probes what is installed
// only when no probe is kept or running.
func (m Model) openProfiles() (Model, tea.Cmd) {
	m.screen = screenProfiles
	m.result = nil
	m.cursor = 0
	m.showOK = false
	m.selected = map[string]bool{}
	for _, r := range m.sys.Roles {
		m.selected[r] = true
	}
	m.gen++ // a Review installation plan still coming is ignored
	m.planner, m.loadErr = m.env.LoadProfiles()
	var cmd tea.Cmd
	if m.installed == nil && !m.probing {
		m.probing, m.installedErr = true, nil
		cmd = m.probeInstalled()
	}
	m.replan()
	m.view.GotoTop()
	return m, cmd
}

// probeInstalled probes what is installed, for the current epoch.
func (m Model) probeInstalled() tea.Cmd {
	probe, epoch := m.env.ProbeInstalled, m.epoch
	return func() tea.Msg {
		installed, warn, err := probe()
		return installedMsg{epoch: epoch, installed: installed, warn: warn, err: err}
	}
}

// chosen returns the selected roles in the repo's role order.
func (m Model) chosen() []string {
	roles := []string{}
	for _, r := range m.env.Roles {
		if m.selected[r] {
			roles = append(roles, r)
		}
	}
	return roles
}

// replan shows the plan of the drafted roles, once the probe is done.
func (m *Model) replan() {
	m.plan, m.previewErr, m.warn = nil, nil, m.installedWarn
	if m.planner != nil && m.installed != nil {
		if p, err := m.planner(m.chosen(), m.installed); err != nil {
			m.previewErr = err
		} else {
			m.plan = &p
		}
	}
	m.refreshPlanView()
}

// notSaved shows why what (Roles, Skips) were not saved, still on the screen.
func (m *Model) notSaved(what string, err error) {
	m.status = ""
	m.result = &result{title: what + " not saved", detail: nothingChanged + " Error: " + err.Error()}
	m.refreshPlanView() // the result takes lines from the plan
}

func (m Model) updateProfiles(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch {
	case key.Matches(msg, keys.Up):
		m.cursor = max(m.cursor-1, 0)
	case key.Matches(msg, keys.Down):
		m.cursor = min(m.cursor+1, len(m.env.Roles)-1)
	case key.Matches(msg, keys.Toggle):
		if len(m.env.Roles) > 0 {
			r := m.env.Roles[m.cursor]
			m.selected[r] = !m.selected[r]
			m.result = nil // it was about the draft before
			m.replan()
		}
	case key.Matches(msg, keys.ShowOK):
		m.showOK = !m.showOK
		m.refreshPlanView()
	case key.Matches(msg, keys.Enter):
		if m.previewErr != nil {
			m.notSaved("Roles", m.previewErr)
			return m, nil
		}
		if m.plan == nil {
			return m, nil // not ready: probing, or reading or probing failed
		}
		roles := m.chosen()
		if err := m.env.Save(roles); err != nil {
			m.notSaved("Roles", err)
			return m, nil
		}
		m.sys = m.env.Detect()
		if pending(m.plan.Items) == 0 {
			m.screen = screenMain
			m.result = &result{ok: true, title: "Roles saved: " + rolesText(roles), detail: "Everything they need is already in place."}
			return m, nil
		}
		m.result = nil
		m.installing = true
		return m, m.install(m.env.ApplyArgv)
	case key.Matches(msg, keys.Back):
		m.screen = screenMain
		m.result = nil
	case key.Matches(msg, keys.Quit):
		return m, tea.Quit
	default:
		var cmd tea.Cmd
		m.view, cmd = m.view.Update(msg)
		return m, cmd
	}
	return m, nil
}

// install suspends the TUI to run argv (cdots apply) in the terminal; the
// main menu comes back with the result.
func (m Model) install(argv []string) tea.Cmd {
	return tea.Exec(newApplyCommand("installation", argv), func(err error) tea.Msg { return applyDoneMsg{err: err} })
}

// openDisplay shows the Display screen with the cursor on the current size,
// else the suggested one, else medium.
func (m Model) openDisplay() Model {
	m.screen = screenDisplay
	m.result = nil
	m.display = m.env.Display()
	m.displayCursor = 0
	for _, name := range []string{m.display.Current, m.display.Suggested, "medium"} {
		if i := slices.IndexFunc(display.Sizes, func(s display.Size) bool { return s.Name == name }); i >= 0 {
			m.displayCursor = i
			break
		}
	}
	return m
}

func (m Model) updateDisplay(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch {
	case key.Matches(msg, keys.Up):
		m.displayCursor = max(m.displayCursor-1, 0)
	case key.Matches(msg, keys.Down):
		m.displayCursor = min(m.displayCursor+1, len(display.Sizes)-1)
	case key.Matches(msg, keys.Enter):
		size := display.Sizes[m.displayCursor]
		if err := m.env.SaveDisplay(size.Name); err != nil {
			m.result = &result{title: "Display not saved", detail: nothingChanged + " Error: " + err.Error()}
			return m, nil
		}
		active, err := m.env.WriteDisplay()
		switch {
		case err != nil:
			m.result = &result{title: "Display not applied",
				detail: size.Title + " is saved, but Alacritty's file could not be updated. Set it again to retry. Error: " + err.Error()}
		case !active:
			m.result = &result{ok: true, title: "Display saved as " + size.Title,
				detail: "Not active yet. It takes effect once an installation links Alacritty's config."}
		default:
			m.result = &result{ok: true, title: "Display set to " + size.Title,
				detail: fmt.Sprintf("Font %g, padding %d. Applied right now.", size.Font, size.Padding)}
		}
		m.sys = m.env.Detect()
		m.screen = screenMain
		return m, nil
	case key.Matches(msg, keys.Back):
		m.screen = screenMain
		m.result = nil
	case key.Matches(msg, keys.Quit):
		return m, tea.Quit
	}
	return m, nil
}

// openRollback shows the Rollback screen and starts planning every scope.
func (m Model) openRollback() (Model, tea.Cmd) {
	m.screen = screenRollback
	m.result = nil
	m.loading = true
	m.gen++
	m.showOK = false
	m.rollbacks, m.summaries, m.scope, m.rollbackErr = nil, nil, 0, nil
	m.refreshPlanView()
	plansFn, gen := m.env.Rollbacks, m.gen
	return m, func() tea.Msg {
		plans, apps, err := plansFn()
		return rollbackMsg{gen: gen, plans: plans, apps: apps, err: err}
	}
}

// canRollBack reports whether the highlighted scope's plan is loaded and has
// something to undo.
func (m Model) canRollBack() bool {
	return len(m.rollbacks) > 0 && !m.rollbacks[m.scope].Empty()
}

// updateRollback: only y starts a rollback, so a double enter on the menu
// cannot remove software.
func (m Model) updateRollback(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch {
	case key.Matches(msg, keys.Back):
		m.screen = screenMain
		m.status = ""
	case key.Matches(msg, keys.Quit):
		return m, tea.Quit
	case len(m.rollbacks) == 0: // planning, or it failed
	case key.Matches(msg, keys.Up):
		m.moveScope(-1)
	case key.Matches(msg, keys.Down):
		m.moveScope(+1)
	case key.Matches(msg, keys.ShowOK):
		m.showOK = !m.showOK
		m.refreshPlanView()
		if m.showOK {
			m.showCursor()
		}
	case key.Matches(msg, keys.Confirm):
		if !m.canRollBack() {
			return m, nil
		}
		m.status = ""
		m.installing = true
		command := newApplyCommand("rollback", m.env.RollbackArgv(m.rollbacks[m.scope].Role))
		return m, tea.Exec(command, func(err error) tea.Msg { return applyDoneMsg{rollback: true, err: err} })
	case key.Matches(msg, keys.Enter):
		if m.canRollBack() {
			m.status = "press y to roll back"
			m.refreshPlanView() // the status line takes one from the plan
		}
	default:
		var cmd tea.Cmd
		m.view, cmd = m.view.Update(msg)
		return m, cmd
	}
	return m, nil
}

// moveScope highlights the scope dir away and shows its plan from the top.
func (m *Model) moveScope(dir int) {
	m.scope = max(min(m.scope+dir, len(m.rollbacks)-1), 0)
	m.status = ""
	m.refreshPlanView()
	m.view.GotoTop()
}

// openApply shows the Review installation screen and starts building the plan.
func (m Model) openApply() (Model, tea.Cmd) {
	m.screen = screenApply
	m.result = nil
	m.loading = true
	m.gen++
	m.plan, m.warn, m.planErr = nil, "", nil
	m.refreshPlanView()
	planFn, gen := m.env.Plan, m.gen
	return m, func() tea.Msg {
		p, warn, err := planFn()
		return planMsg{gen: gen, plan: p, warn: warn, err: err}
	}
}

func (m Model) updateApply(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch {
	case key.Matches(msg, keys.Back):
		m.screen = screenMain
		m.status = ""
		return m, nil
	case key.Matches(msg, keys.Quit):
		return m, tea.Quit
	case key.Matches(msg, keys.Refresh):
		if !m.loading {
			return m.openApply()
		}
	case key.Matches(msg, keys.Enter):
		if m.loading || m.plan == nil {
			return m, nil
		}
		return m, m.install(m.applyArgv())
	case key.Matches(msg, keys.SaveSkips):
		if m.loading || m.plan == nil {
			return m, nil
		}
		names := m.skipped()
		if len(names) == 0 {
			m.status = "nothing to save: untick items to skip them"
			return m, nil
		}
		if err := m.env.SaveSkips(names); err != nil {
			m.notSaved("Skips", err)
			m.showCursor()
			return m, nil
		}
		m.sys = m.env.Detect()
		m.status = "skip saved to " + m.sys.HostFile + ": " + joinComma(names)
		return m.openApply()
	case len(m.skippable()) > 0 && key.Matches(msg, keys.Toggle):
		name := m.skippable()[m.skipCursor]
		if m.skips == nil {
			m.skips = map[string]bool{}
		}
		if m.skips[name] {
			delete(m.skips, name)
		} else {
			m.skips[name] = true
		}
		m.result = nil // it was about the skips before
		m.refreshPlanView()
	case len(m.skippable()) > 0 && (key.Matches(msg, keys.Up) || key.Matches(msg, keys.Down)):
		dir := 1
		if key.Matches(msg, keys.Up) {
			dir = -1
		}
		m.skipCursor = max(min(m.skipCursor+dir, len(m.skippable())-1), 0)
		m.refreshPlanView()
		m.showCursor()
	default:
		var cmd tea.Cmd
		m.view, cmd = m.view.Update(msg)
		return m, cmd
	}
	return m, nil
}

// skippable returns the names of the plan items that can be skipped, in
// groupPlan order: the pending ones except the Flathub remote and stale-link
// removals.
func (m Model) skippable() []string {
	if m.plan == nil {
		return nil
	}
	var names []string
	for _, g := range groupPlan(*m.plan) {
		for _, it := range g.items {
			if canSkip(it) {
				names = append(names, it.Name)
			}
		}
	}
	return names
}

// canSkip: pending items, except the Flathub remote, stale-link removals and
// generated files (Display controls those; the host skip key cannot name them).
func canSkip(it plan.Item) bool {
	return it.Status != plan.StatusOK && it.Status != plan.StatusUnlink && it.Kind != "remote" && it.Kind != "file"
}

// skipped returns the skipped names in skippable order.
func (m Model) skipped() []string {
	var names []string
	for _, name := range m.skippable() {
		if m.skips[name] {
			names = append(names, name)
		}
	}
	return names
}

// applyCounts counts the plan's items to do (not skipped), skipped and ok.
func (m Model) applyCounts() (todo, skipped, ok int) {
	if m.plan == nil {
		return 0, 0, 0
	}
	skipped = len(m.skipped())
	todo = pending(m.plan.Items)
	return todo - skipped, skipped, len(m.plan.Items) - todo
}

// applyArgv is the apply command, with --skip when items are skipped.
func (m Model) applyArgv() []string {
	argv := slices.Clone(m.env.ApplyArgv)
	if names := m.skipped(); len(names) > 0 {
		argv = append(argv, "--skip", strings.Join(names, ","))
	}
	return argv
}

// showCursor scrolls the plan viewport so what cursorLine says is visible.
func (m *Model) showCursor() {
	top, height := m.cursorLine[0], m.cursorLine[1]
	switch {
	case top < m.view.YOffset():
		m.view.SetYOffset(top)
	case top+height > m.view.YOffset()+m.view.Height():
		m.view.SetYOffset(top + height - m.view.Height())
	}
}

// group is one section of the plan on Review installation and Profiles.
type group struct {
	title string
	items []plan.Item
}

// groupPlan sorts the plan's items into sections: the native package
// manager, AUR, Flatpak (the Flathub remote too), scripts and dotfiles (the
// generated files too), in that order, each keeping the plan's order. Empty
// sections are left out.
func groupPlan(p plan.Plan) []group {
	titles := []string{"", "AUR (paru)", "Flatpak", "Scripts", "Dotfiles"}
	sections := make([][]plan.Item, len(titles))
	for _, it := range p.Items {
		i := 0
		switch it.Kind {
		case "aur":
			i = 1
		case "remote", "flatpak":
			i = 2
		case "script":
			i = 3
		case "link", "file":
			i = 4
		default:
			titles[0] = "Packages (" + it.Kind + ")"
		}
		sections[i] = append(sections[i], it)
	}
	var groups []group
	for i, items := range sections {
		if len(items) > 0 {
			groups = append(groups, group{title: titles[i], items: items})
		}
	}
	return groups
}

// pending counts the items that are not ok.
func pending(items []plan.Item) int {
	n := 0
	for _, it := range items {
		if it.Status != plan.StatusOK {
			n++
		}
	}
	return n
}

func rolesText(roles []string) string {
	if len(roles) == 0 {
		return "none (base only)"
	}
	return joinComma(roles)
}

func joinComma(items []string) string { return strings.Join(items, ", ") }
