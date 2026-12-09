// Command cdots sets up a machine: it installs software and links dotfiles,
// adapting to the distro and the host.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/Codenburg/cdots/internal/config"
	"github.com/Codenburg/cdots/internal/system"
)

const usage = `cdots sets up this machine: installs software and links dotfiles.

Usage:
  cdots info [--dir DIR]
        Show the detected distro, host, profile, repo dir and merged lists.
  cdots apply [--dry-run] [--distro cachyos|fedora|mint] [--dir DIR]
        Install what is missing and link dotfiles. --dry-run shows the plan
        (ok / install / link per item); --distro only works with --dry-run.

--dir defaults to the executable's directory when it holds config/base.toml,
else the current directory.
`

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintf(os.Stderr, "cdots: %v\n", err)
		os.Exit(1)
	}
}

func run(args []string, stdout io.Writer) error {
	if len(args) == 0 {
		return errors.New("missing command\n\n" + usage)
	}
	switch args[0] {
	case "help", "-h", "-help", "--help":
		fmt.Fprint(stdout, usage)
		return nil
	case "info":
		return runInfo(args[1:], stdout)
	case "apply":
		return errors.New("apply is not implemented yet")
	default:
		return fmt.Errorf("unknown command %q (run 'cdots help')", args[0])
	}
}

func runInfo(args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("info", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	dirFlag := fs.String("dir", "", "repo dir")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			fmt.Fprint(stdout, usage)
			return nil
		}
		return fmt.Errorf("info: %w", err)
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("info: unexpected argument %q", fs.Arg(0))
	}

	cfg, err := loadConfig(*dirFlag)
	if err != nil {
		return err
	}

	profile := "none"
	if cfg.Profile != "" {
		profile = rel(cfg.Dir, cfg.Profile)
	}
	fmt.Fprintf(stdout, "distro:   %s\nhost:     %s\nprofile:  %s\nrepo dir: %s\n", cfg.Distro, cfg.Host, profile, cfg.Dir)
	printList(stdout, "packages", cfg.Packages)
	printList(stdout, "flatpaks", cfg.Flatpaks)
	printList(stdout, "aur", cfg.AUR)
	fmt.Fprintf(stdout, "\nscripts (%d):\n", len(cfg.Scripts))
	for _, s := range cfg.Scripts {
		fmt.Fprintf(stdout, "  %-16s %s\n", s.Name, rel(cfg.Dir, s.Path))
	}
	return nil
}

// loadConfig finds the repo dir, detects distro and host, and loads the merged config.
func loadConfig(flagDir string) (*config.Config, error) {
	exe, err := os.Executable()
	if err != nil {
		exe = "" // fall back to the current directory
	}
	cwd, err := os.Getwd()
	if err != nil {
		return nil, fmt.Errorf("current directory: %w", err)
	}
	dir, err := config.FindDir(flagDir, exe, cwd)
	if err != nil {
		return nil, err
	}
	distro, err := system.DetectDistro()
	if err != nil {
		return nil, err
	}
	host, err := system.Hostname()
	if err != nil {
		return nil, err
	}
	return config.Load(dir, distro, host)
}

func printList(w io.Writer, name string, items []string) {
	fmt.Fprintf(w, "\n%s (%d):\n", name, len(items))
	for _, item := range items {
		fmt.Fprintf(w, "  %s\n", item)
	}
}

// rel shows path relative to the repo dir when possible.
func rel(dir, path string) string {
	if r, err := filepath.Rel(dir, path); err == nil {
		return r
	}
	return path
}
