package tui

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// The prompt after the command names what ran.
func TestApplyCommand_Run(t *testing.T) {
	for _, tc := range []struct{ action, program, want string }{
		{"installation", "true", "\ncdots: installation finished. Press Enter to return to the menu."},
		{"installation", "false", "\ncdots: installation failed (exit status 1). Press Enter to return to the menu."},
		{"rollback", "true", "\ncdots: rollback finished. Press Enter to return to the menu."},
		{"rollback", "false", "\ncdots: rollback failed (exit status 1). Press Enter to return to the menu."},
	} {
		var out strings.Builder
		c := newApplyCommand(tc.action, []string{tc.program})
		c.SetStdin(strings.NewReader("\n"))
		c.SetStdout(&out)
		c.SetStderr(io.Discard)
		if err := c.Run(); out.String() != tc.want || (err != nil) != (tc.program == "false") {
			t.Errorf("%s %s: printed %q, %v; want %q", tc.action, tc.program, out.String(), err, tc.want)
		}
	}
}

// A failed command's error carries what it reported in a file, gone
// afterwards; without a report it is the plain error.
func TestApplyCommand_Report(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	run := func(script string) error {
		c := newApplyCommand("installation", []string{"sh", "-c", script})
		c.SetStdin(strings.NewReader("\n"))
		c.SetStdout(io.Discard)
		c.SetStderr(io.Discard)
		return c.Run()
	}
	want := Report{Failed: []Failure{{"install", "Zed"}}}
	written := filepath.Join(t.TempDir(), "report")
	if err := want.Write(written); err != nil {
		t.Fatal(err)
	}
	err := run(`cat "` + written + `" >"$CDOTS_REPORT"; exit 1`)
	var got *runError
	if !errors.As(err, &got) || !reflect.DeepEqual(got.report, want) || err.Error() != "exit status 1" {
		t.Errorf("reported: %#v", err)
	}
	for _, script := range []string{"exit 1", `echo '{' >"$CDOTS_REPORT"; exit 1`} {
		if err := run(script); err == nil || errors.As(err, &got) {
			t.Errorf("%s: %#v, want the plain error", script, err)
		}
	}
	if left, err := os.ReadDir(tmp); err != nil || len(left) > 0 {
		t.Errorf("left behind: %v, %v", left, err)
	}
	t.Setenv("TMPDIR", filepath.Join(tmp, "missing"))
	if err := run("exit 0"); err != nil {
		t.Errorf("without a temp file: %v", err)
	}
}
