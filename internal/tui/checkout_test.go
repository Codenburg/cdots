package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/Codenburg/cdots/internal/plan"
)

// The main screen shows the checkout the TUI runs from, ~ for $HOME, and
// says when dotfiles are linked from another checkout.
func TestSystemRowsCheckout(t *testing.T) {
	t.Setenv("HOME", "/home/me")
	m := Model{sys: System{Checkout: "/home/me/cdots"}}
	if !slicesContain(m.systemRows(), [2]string{"checkout", "~/cdots"}) {
		t.Errorf("rows = %v, want checkout ~/cdots", m.systemRows())
	}
	m.sys.LinkedFrom = []string{"/home/me/Proyectos/cdots"}
	want := [2]string{"checkout", "~/cdots (your dotfiles are linked from another checkout: ~/Proyectos/cdots)"}
	if !slicesContain(m.systemRows(), want) {
		t.Errorf("rows = %v, want %v", m.systemRows(), want)
	}
	m.sys.Checkout = ""
	m.sys.LinkedFrom = nil
	for _, r := range m.systemRows() {
		if r[0] == "checkout" {
			t.Errorf("rows = %v, want no checkout row when unknown", m.systemRows())
		}
	}
}

// Review installation marks dotfiles linked from another checkout as relink, names
// that checkout, and explains it above the plan (compared without
// whitespace: the notice wraps); ordinary replacements stay
// as they were.
func TestApplyOtherCheckout(t *testing.T) {
	t.Setenv("HOME", "/home/me")
	f := &fakeEnv{checkout: "/home/me/cdots"}
	f.plan.Items = []plan.Item{
		{Kind: "link", Name: "~/.config/fish/config.fish", Status: plan.StatusReplace, From: "/home/me/Proyectos/cdots"},
		{Kind: "link", Name: "~/.bashrc", Status: plan.StatusReplace},
	}
	m := loadedApply(t, f)
	content := ansi.Strip(m.view.GetContent())
	for _, want := range []string{
		"Your dotfiles are linked from another cdots checkout, ~/Proyectos/cdots. Applying from ~/cdots relinks the ones marked relink to ~/cdots (the old links go to the backup dir). To keep ~/Proyectos/cdots, quit and run ./cdots there.",
		"relink  ~/.config/fish/config.fish (linked from ~/Proyectos/cdots)",
		"replace ~/.bashrc",
	} {
		if !strings.Contains(strings.Join(strings.Fields(content), ""), strings.Join(strings.Fields(want), "")) {
			t.Errorf("content missing %q:\n%s", want, content)
		}
	}
}
