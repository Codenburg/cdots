package plan_test

import (
	"bytes"
	"reflect"
	"strings"
	"testing"

	"github.com/Codenburg/cdots/internal/plan"
)

func skipPlan() plan.Plan {
	return plan.Plan{Distro: "cachyos", Host: "box", Profile: "box", Roles: []string{}, Items: []plan.Item{
		{Kind: "pacman", Name: "git", Status: plan.StatusOK},
		{Kind: "pacman", Name: "vim", Status: plan.StatusInstall},
		{Kind: "flatpak", Name: "org.telegram.desktop", Status: plan.StatusInstall},
		{Kind: "link", Name: "~/.bashrc", Status: plan.StatusReplace},
	}}
}

// S1: skipped items leave the plan, are listed in Skipped and in the summary.
func TestSkip(t *testing.T) {
	p, err := plan.Skip(skipPlan(), []string{"~/.bashrc", "vim"})
	if err != nil {
		t.Fatalf("Skip() unexpected error: %v", err)
	}
	want := []plan.Item{
		{Kind: "pacman", Name: "git", Status: plan.StatusOK},
		{Kind: "flatpak", Name: "org.telegram.desktop", Status: plan.StatusInstall},
	}
	if !reflect.DeepEqual(p.Items, want) {
		t.Errorf("Items = %v, want %v", p.Items, want)
	}
	if want := []string{"vim", "~/.bashrc"}; !reflect.DeepEqual(p.Skipped, want) {
		t.Errorf("Skipped = %v, want %v (plan order)", p.Skipped, want)
	}
	var buf bytes.Buffer
	if err := plan.Render(&buf, p); err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(buf.String(), "\n1 ok, 1 to install, 0 to link, 0 to replace, 2 skipped (vim, ~/.bashrc)\n") {
		t.Errorf("Render() summary:\n%s", buf.String())
	}

	// No names leaves the plan as it is.
	if p, err := plan.Skip(skipPlan(), nil); err != nil || !reflect.DeepEqual(p, skipPlan()) {
		t.Errorf("Skip(nil) = %+v, %v; want the plan unchanged", p, err)
	}
}

func TestSkip_MustMatchAPendingItem(t *testing.T) {
	for _, name := range []string{"git", "nope"} {
		_, err := plan.Skip(skipPlan(), []string{"vim", name})
		want := `--skip "` + name + `" matches no pending item in the plan`
		if err == nil || err.Error() != want {
			t.Errorf("Skip(%q) error = %v, want %q", name, err, want)
		}
	}
}
