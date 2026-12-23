package apply

import (
	"bytes"
	"errors"
	"reflect"
	"testing"
)

func TestNeedsSudo(t *testing.T) {
	tests := []struct {
		name string
		step Step
		want bool
	}{
		{name: "pacman batch", step: batchStep("pacman", []string{"git", "go"}), want: true},
		{name: "dnf", step: batchStep("dnf", []string{"gh"}), want: true},
		{name: "apt update then install", step: batchStep("apt", []string{"gh"}), want: true},
		{name: "paru runs as the user", step: batchStep("aur", []string{"herdr-bin"}), want: false},
		{name: "flatpak runs as the user", step: batchStep("flatpak", []string{"org.telegram.desktop"}), want: false},
		{name: "script", step: Step{Name: "script brave", Commands: [][]string{{"bash", "-euo", "pipefail", "-c", `source "$0"; install`, "/r/brave.sh"}}}, want: false},
		{name: "link", step: Step{Name: "link ~/.x"}, want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := needsSudo(tt.step); got != tt.want {
				t.Errorf("needsSudo() = %v, want %v", got, tt.want)
			}
		})
	}
}

// fakeRun records what the runner did instead of running anything.
type fakeRun struct {
	authErr  error
	auths    int
	ran      []string
	failStep map[string]bool // step name -> its install fails
}

func (f *fakeRun) runner(stderr *bytes.Buffer) *runner {
	return &runner{
		auth: func() error { f.auths++; return f.authErr },
		step: func(s Step) (bool, error) {
			f.ran = append(f.ran, s.Name)
			if f.failStep[s.Name] {
				return len(s.Retry) > 0, errors.New("exit status 1")
			}
			return false, nil
		},
		stderr: stderr,
	}
}

// stepNames are the names of steps, nil without any.
func stepNames(steps []Step) []string {
	var names []string
	for _, s := range steps {
		names = append(names, s.Name)
	}
	return names
}

func TestRunner(t *testing.T) {
	link := Step{Name: "link ~/.x"}
	pacman := batchStep("pacman", []string{"git", "go"})
	aur := batchStep("aur", []string{"herdr-bin"})
	flat := batchStep("flatpak", []string{"org.telegram.desktop"})
	script := Step{Name: "script fnm", Commands: [][]string{{"bash", "/r/fnm.sh"}}}
	apt := batchStep("apt", []string{"gh"})

	tests := []struct {
		name       string
		steps      []Step
		fake       fakeRun
		wantAuths  int
		wantRan    []string
		wantFailed []string
		wantStderr string
	}{
		{
			name:      "no sudo step: sudo is never called",
			steps:     []Step{aur, flat, script, link},
			wantAuths: 0,
			wantRan:   []string{"aur herdr-bin", "flatpak org.telegram.desktop", "script fnm", "link ~/.x"},
		},
		{
			name:      "sudo checked once before the first sudo step, then everything runs",
			steps:     []Step{link, pacman, aur, apt},
			wantAuths: 1,
			wantRan:   []string{"link ~/.x", "pacman git go", "aur herdr-bin", "apt gh"},
		},
		{
			name:       "auth failure: sudo steps skipped without retry, the rest still run",
			steps:      []Step{link, pacman, aur, apt, flat, script},
			fake:       fakeRun{authErr: errors.New(`sudo: exec: "sudo": executable file not found in $PATH`)},
			wantAuths:  1,
			wantRan:    []string{"link ~/.x", "aur herdr-bin", "flatpak org.telegram.desktop", "script fnm"},
			wantFailed: []string{"pacman git go", "apt gh"},
			wantStderr: "cdots: sudo authentication failed (sudo: exec: \"sudo\": executable file not found in $PATH); skipped: \"pacman git go\", \"apt gh\"\n",
		},
		{
			name:       "non-auth batch failure is still retried name by name, sudo not re-checked",
			steps:      []Step{pacman, aur},
			fake:       fakeRun{failStep: map[string]bool{"pacman git go": true, "pacman go": true}},
			wantAuths:  1,
			wantRan:    []string{"pacman git go", "pacman git", "pacman go", "aur herdr-bin"},
			wantFailed: []string{"pacman go"},
			wantStderr: "cdots: step \"pacman git go\" failed: exit status 1; retrying each name on its own\n" +
				"cdots: step \"pacman go\" failed: exit status 1\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stderr bytes.Buffer
			f := tt.fake
			failed := stepNames(f.runner(&stderr).run(tt.steps))
			if f.auths != tt.wantAuths {
				t.Errorf("sudo -v calls = %d, want %d", f.auths, tt.wantAuths)
			}
			if !reflect.DeepEqual(f.ran, tt.wantRan) {
				t.Errorf("ran = %q, want %q", f.ran, tt.wantRan)
			}
			if !reflect.DeepEqual(failed, tt.wantFailed) {
				t.Errorf("failed = %q, want %q", failed, tt.wantFailed)
			}
			if stderr.String() != tt.wantStderr {
				t.Errorf("stderr = %q, want %q", stderr.String(), tt.wantStderr)
			}
		})
	}
}
