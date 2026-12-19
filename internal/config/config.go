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

	"github.com/Codenburg/cdots/internal/display"
)

// Script is a script name with its resolved file.
type Script struct {
	Name string
	Path string
}

// Config is the merged configuration for one distro, host and its roles.
type Config struct {
	Distro    string
	Host      string
	Profile   string   // host profile file, or "" when the host has none
	Roles     []string // roles the host file picks, in its order; never nil
	Dir       string   // repo dir
	Packages  []string
	Flatpaks  []string
	AUR       []string
	Scripts   []Script
	SkipLinks []string // ~/... dotfiles the host file skips; nil when none
	Display   string   // host display size (display.Sizes name); "" when unset
}

// kind is what a config file is; it decides which keys it accepts.
type kind int

const (
	kindBase   kind = iota // base.toml and roles/<role>.toml: the item lists
	kindDistro             // <distro>.toml: the item lists plus one table per role
	kindHost               // hosts/<host>.toml: the item lists plus roles, skip and display
)

// layer is one config file (or one role table of a distro file).
type layer struct {
	Packages []string `toml:"packages"`
	Flatpaks []string `toml:"flatpaks"`
	Scripts  []string `toml:"scripts"`
	AUR      []string `toml:"aur"`
	Skip     []string `toml:"skip"`  // host files only
	Roles    []string `toml:"roles"` // host files only
	Display  string   // host files only

	tables map[string]*layer // distro files only: role name -> its table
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

// Load merges, in order: base, each role the host file picks, the distro
// file's top level, the distro file's table for each picked role, and the
// host file. A host without a host file gets no roles.
func Load(dir, distro, host string) (*Config, error) {
	return load(dir, distro, host, nil)
}

// LoadRoles is Load with roles in place of the host file's roles; the host
// file's other keys still apply. It previews a machine with other roles.
func LoadRoles(dir, distro, host string, roles []string) (*Config, error) {
	if roles == nil {
		roles = []string{}
	}
	return load(dir, distro, host, roles)
}

// load merges the config; roles, when not nil, replaces the host file's roles.
func load(dir, distro, host string, roles []string) (*Config, error) {
	conf := filepath.Join(dir, "config")
	base, err := readLayer(filepath.Join(conf, "base.toml"), kindBase)
	if err != nil {
		return nil, err
	}
	dist, err := readLayer(filepath.Join(conf, distro+".toml"), kindDistro)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(dist.tables))
	for name := range dist.tables {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		if !validRole(name) {
			return nil, fmt.Errorf("%s: [%s] is not a role: invalid role name %q", filepath.Join(conf, distro+".toml"), name, name)
		}
		if !isFile(roleFile(dir, name)) {
			return nil, fmt.Errorf("%s: [%s] is not a role: missing %s", filepath.Join(conf, distro+".toml"), name, roleFile(dir, name))
		}
	}

	cfg := &Config{Distro: distro, Host: host, Dir: dir, Roles: []string{}}
	var hostLayer *layer
	for _, name := range hostCandidates(host) {
		path := filepath.Join(conf, "hosts", name+".toml")
		if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if hostLayer, err = readLayer(path, kindHost); err != nil {
			return nil, err
		}
		cfg.Profile = path
		cfg.Roles = dedupe(hostLayer.Roles)
		cfg.Display = hostLayer.Display
		break
	}
	if roles != nil {
		cfg.Roles = dedupe(roles)
	}

	layers := []*layer{base}
	for _, role := range cfg.Roles {
		if !validRole(role) {
			return nil, fmt.Errorf("%s: invalid role name %q", cfg.Profile, role)
		}
		if !isFile(roleFile(dir, role)) {
			return nil, fmt.Errorf("%s: role %q: missing required config file %s", cfg.Profile, role, roleFile(dir, role))
		}
		l, err := readLayer(roleFile(dir, role), kindBase)
		if err != nil {
			return nil, err
		}
		layers = append(layers, l)
	}
	layers = append(layers, dist)
	for _, role := range cfg.Roles {
		if t := dist.tables[role]; t != nil {
			layers = append(layers, t)
		}
	}
	if hostLayer != nil {
		layers = append(layers, hostLayer)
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
			if strings.HasPrefix(skip, "~/") {
				if !isDotfile(dir, cfg.Roles, skip) {
					return nil, fmt.Errorf("%s: skip entry %q matches nothing", cfg.Profile, skip)
				}
				cfg.SkipLinks = append(cfg.SkipLinks, skip)
				continue
			}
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

func roleFile(dir, role string) string {
	return filepath.Join(dir, "config", "roles", role+".toml")
}

// validRole accepts plain names only, so a role maps to one file and one
// home/<role> dir. "base" is taken by home/base.
func validRole(name string) bool {
	return name != "" && name != "base" && !strings.ContainsAny(name, `/\.`)
}

func isFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

// listKeys are the keys every config file accepts.
var listKeys = []string{"packages", "flatpaks", "scripts", "aur"}

// readLayer decodes one config file, rejecting keys its kind does not accept.
func readLayer(path string, k kind) (*layer, error) {
	var raw map[string]toml.Primitive
	md, err := toml.DecodeFile(path, &raw)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("missing required config file %s", path)
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	l := &layer{}
	fields := map[string]*[]string{
		"packages": &l.Packages, "flatpaks": &l.Flatpaks, "scripts": &l.Scripts, "aur": &l.AUR,
		"skip": &l.Skip, "roles": &l.Roles,
	}
	for _, key := range md.Keys() {
		if len(key) != 1 {
			continue // keys inside a role table are checked with their table
		}
		name := key[0]
		switch {
		case slices.Contains(listKeys, name) || (k == kindHost && (name == "skip" || name == "roles")):
			if err := md.PrimitiveDecode(raw[name], fields[name]); err != nil {
				return nil, fmt.Errorf("%s: %s: %w", path, name, err)
			}
		case k == kindHost && name == "display":
			if err := md.PrimitiveDecode(raw[name], &l.Display); err != nil {
				return nil, fmt.Errorf("%s: %s: %w", path, name, err)
			}
			if _, ok := display.Lookup(l.Display); !ok {
				return nil, fmt.Errorf("%s: display %q: want %s", path, l.Display, sizeNames())
			}
		case k == kindDistro && md.Type(name) == "Hash":
			t := &layer{}
			tfields := map[string]*[]string{"packages": &t.Packages, "flatpaks": &t.Flatpaks, "scripts": &t.Scripts, "aur": &t.AUR}
			var inner map[string]toml.Primitive
			if err := md.PrimitiveDecode(raw[name], &inner); err != nil {
				return nil, fmt.Errorf("%s: [%s]: %w", path, name, err)
			}
			subs := make([]string, 0, len(inner))
			for sub := range inner {
				subs = append(subs, sub)
			}
			slices.Sort(subs)
			for _, sub := range subs {
				if !slices.Contains(listKeys, sub) {
					return nil, fmt.Errorf("%s: unknown key %q", path, name+"."+sub)
				}
				if err := md.PrimitiveDecode(inner[sub], tfields[sub]); err != nil {
					return nil, fmt.Errorf("%s: %s.%s: %w", path, name, sub, err)
				}
			}
			if l.tables == nil {
				l.tables = map[string]*layer{}
			}
			l.tables[name] = t
		default:
			return nil, fmt.Errorf("%s: unknown key %q", path, name)
		}
	}
	return l, nil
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
