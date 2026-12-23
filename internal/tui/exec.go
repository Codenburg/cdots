package tui

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"

	tea "charm.land/bubbletea/v2"
)

// ReportEnv names the file where a failed `cdots apply` or `cdots rollback`
// writes its Report. The TUI sets it for the command it runs: that command has
// the terminal, so its output cannot be read.
const ReportEnv = "CDOTS_REPORT"

// Failure is one thing that could not be done, e.g. install balenaEtcher.
type Failure struct{ Verb, Name string }

// Report is what a failed run tells the TUI: what failed, or the error that
// stopped it before any step.
type Report struct {
	Failed []Failure
	Error  string
}

// Write writes the report to path.
func (r Report) Write(path string) error {
	data, err := json.Marshal(r)
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o600)
}

// runError is the error of a command that wrote a report.
type runError struct {
	error
	report Report
}

// withReport adds the report at path to err, when there is one.
func withReport(err error, path string) error {
	data, readErr := os.ReadFile(path)
	if readErr != nil {
		return err
	}
	var r Report
	if json.Unmarshal(data, &r) != nil || len(r.Failed) == 0 && r.Error == "" {
		return err
	}
	return &runError{err, r}
}

// applyCommand runs `cdots apply` or `cdots rollback` in the normal terminal while the TUI is
// suspended, so sudo, pacman and paru can prompt, then waits for Enter so the
// output can be read before the TUI's main menu comes back.
type applyCommand struct {
	action string // "installation" or "rollback", for the prompt
	argv   []string
	stdin  io.Reader
	stdout io.Writer
	stderr io.Writer
}

var _ tea.ExecCommand = (*applyCommand)(nil)

func newApplyCommand(action string, argv []string) *applyCommand {
	return &applyCommand{action: action, argv: argv, stdin: os.Stdin, stdout: os.Stdout, stderr: os.Stderr}
}

func (c *applyCommand) SetStdin(r io.Reader)  { c.stdin = r }
func (c *applyCommand) SetStdout(w io.Writer) { c.stdout = w }
func (c *applyCommand) SetStderr(w io.Writer) { c.stderr = w }

// Run runs the command and returns its error, with its report when it wrote
// one, after the user pressed Enter.
func (c *applyCommand) Run() error {
	cmd := exec.Command(c.argv[0], c.argv[1:]...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = c.stdin, c.stdout, c.stderr
	report := "" // stays so when there is no temp file: the command still runs
	if f, err := os.CreateTemp("", "cdots-report-*"); err == nil {
		report = f.Name()
		f.Close()
		defer os.Remove(report)
		cmd.Env = append(os.Environ(), ReportEnv+"="+report)
	}
	err := cmd.Run()
	if err != nil {
		fmt.Fprintf(c.stdout, "\ncdots: %s failed (%v). Press Enter to return to the menu.", c.action, err)
	} else {
		fmt.Fprintf(c.stdout, "\ncdots: %s finished. Press Enter to return to the menu.", c.action)
	}
	_, _ = bufio.NewReader(c.stdin).ReadString('\n')
	if err != nil {
		return withReport(err, report)
	}
	return nil
}

// Run starts the TUI and blocks until the user quits.
func Run(env Env) error {
	_, err := tea.NewProgram(New(env)).Run()
	return err
}
