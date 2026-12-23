package tui

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"os/exec"

	tea "charm.land/bubbletea/v2"
)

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

// Run runs the command and returns its error after the user pressed Enter.
func (c *applyCommand) Run() error {
	cmd := exec.Command(c.argv[0], c.argv[1:]...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = c.stdin, c.stdout, c.stderr
	err := cmd.Run()
	if err != nil {
		fmt.Fprintf(c.stdout, "\ncdots: %s failed (%v). Press Enter to return to the menu.", c.action, err)
	} else {
		fmt.Fprintf(c.stdout, "\ncdots: %s finished. Press Enter to return to the menu.", c.action)
	}
	_, _ = bufio.NewReader(c.stdin).ReadString('\n')
	return err
}

// Run starts the TUI and blocks until the user quits.
func Run(env Env) error {
	_, err := tea.NewProgram(New(env)).Run()
	return err
}
