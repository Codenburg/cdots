// Package config loads and merges the cdots TOML configuration of a repo.
package config

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/BurntSushi/toml"
)

// Script is a script name with its resolved file.
type Script struct {
	Name string
	Path string
}

// Config is the merged configuration for one distro and host.
type Config struct {
	Distro   string
	Host     string
	Profile  string // host profile file, or "" when the host has none
	Dir      string // repo dir
	Packages []string
	Flatpaks []string
	AUR      []string
	Scripts  []Script
}

// layer is one config file. Skip is only accepted in host files.
type layer struct {
	Packages []string `toml:"packages"`
	Flatpaks []string `toml:"flatpaks"`
	Scripts  []string `toml:"scripts"`
	AUR      []string `toml:"aur"`
	Skip     []string `toml:"skip"`
}

// FindDir picks the repo dir: flagDir if set, else the directory of the
// symlink-resolved executable when it holds config/base.toml, else cwd.
func FindDir(flagDir, exe, cwd string) (string, error) {
	dir := flagDir
	if dir == "" && exe != "" {
		if resolved, err := filepath.EvalSymlinks(exe); err == nil && hasBase(filepath.Dir(resolved)) {
			dir = filepath.Dir(resolved)
		}
	}
	if dir == "" {
		dir = cwd
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", fmt.Errorf("resolve repo dir: %w", err)
	}
	if !hasBase(abs) {
		return "", fmt.Errorf("no config/base.toml in %s; pass --dir with the path to your cdots repo", abs)
	}
	return abs, nil
}

func hasBase(dir string) bool {
	info, err := os.Stat(filepath.Join(dir, "config", "base.toml"))
	return err == nil && !info.IsDir()
}

// Load reads base, distro and optional host files from dir/config and merges them.
func Load(dir, distro, host string) (*Config, error) {
	base, err := readLayer(filepath.Join(dir, "config", "base.toml"), false)
	if err != nil {
		return nil, err
	}
	dist, err := readLayer(filepath.Join(dir, "config", distro+".toml"), false)
	if err != nil {
		return nil, err
	}
	layers := []*layer{base, dist}

	cfg := &Config{Distro: distro, Host: host, Dir: dir}
	var hostLayer *layer
	for _, name := range hostCandidates(host) {
		path := filepath.Join(dir, "config", "hosts", name+".toml")
		if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if hostLayer, err = readLayer(path, true); err != nil {
			return nil, err
		}
		cfg.Profile = path
		layers = append(layers, hostLayer)
		break
	}

	var scripts []string
	for _, l := range layers {
		cfg.Packages = append(cfg.Packages, l.Packages...)
		cfg.Flatpaks = append(cfg.Flatpaks, l.Flatpaks...)
		cfg.AUR = append(cfg.AUR, l.AUR...)
		scripts = append(scripts, l.Scripts...)
	}
	cfg.Packages = dedupe(cfg.Packages)
	cfg.Flatpaks = dedupe(cfg.Flatpaks)
	cfg.AUR = dedupe(cfg.AUR)
	scripts = dedupe(scripts)

	if hostLayer != nil {
		for _, skip := range dedupe(hostLayer.Skip) {
			matched := false
			for _, list := range []*[]string{&cfg.Packages, &cfg.Flatpaks, &cfg.AUR, &scripts} {
				if i := slices.Index(*list, skip); i >= 0 {
					*list = slices.Delete(*list, i, i+1)
					matched = true
				}
			}
			if !matched {
				return nil, fmt.Errorf("%s: skip entry %q matches nothing", cfg.Profile, skip)
			}
		}
	}

	if distro != "cachyos" && len(cfg.AUR) > 0 {
		return nil, fmt.Errorf("aur is only supported on cachyos, but %s has: %s", distro, strings.Join(cfg.AUR, ", "))
	}

	cfg.Scripts = []Script{}
	for _, name := range scripts {
		path, err := resolveScript(dir, name, distro)
		if err != nil {
			return nil, err
		}
		cfg.Scripts = append(cfg.Scripts, Script{Name: name, Path: path})
	}
	return cfg, nil
}

// readLayer decodes one config file, rejecting keys cdots does not know.
func readLayer(path string, isHost bool) (*layer, error) {
	var l layer
	md, err := toml.DecodeFile(path, &l)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("missing required config file %s", path)
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if undecoded := md.Undecoded(); len(undecoded) > 0 {
		return nil, fmt.Errorf("%s: unknown key %q", path, undecoded[0].String())
	}
	if !isHost && md.IsDefined("skip") {
		return nil, fmt.Errorf("%s: unknown key %q", path, "skip")
	}
	return &l, nil
}

// hostCandidates returns the exact hostname, then the short name before the first dot.
func hostCandidates(host string) []string {
	names := []string{host}
	if short, _, found := strings.Cut(host, "."); found && short != "" {
		names = append(names, short)
	}
	return names
}

// dedupe keeps the first occurrence of each item, in order. It never returns nil.
func dedupe(items []string) []string {
	out := []string{}
	for _, item := range items {
		if !slices.Contains(out, item) {
			out = append(out, item)
		}
	}
	return out
}

// resolveScript prefers scripts/<name>.<distro>.sh over scripts/<name>.sh.
func resolveScript(dir, name, distro string) (string, error) {
	specific := filepath.Join(dir, "scripts", name+"."+distro+".sh")
	generic := filepath.Join(dir, "scripts", name+".sh")
	for _, path := range []string{specific, generic} {
		if info, err := os.Stat(path); err == nil && !info.IsDir() {
			return path, nil
		}
	}
	return "", fmt.Errorf("script %q: neither %s nor %s exists", name, specific, generic)
}
