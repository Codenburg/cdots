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
	in, err := readInputs(dir, distro, host, roles)
	if err != nil {
		return nil, err
	}
	return in.merge(roles)
}

// Inputs is what Load reads from disk for one distro and host, with the
// role files of a set of candidate roles. Config merges it without I/O.
type Inputs struct {
	dir, distro, host string
	base, dist        *layer
	hostLayer         *layer // nil when the host has no host file
	profile           string
	roles             map[string]roleInput   // candidate roles with a valid name
	dotfiles          map[[2]string]bool     // {layer, ~/ skip entry}: a regular file there
	scripts           map[string]scriptInput // every script name of the layers read
}

type roleInput struct {
	missing bool // no config/roles/<role>.toml
	l       *layer
	err     error
}

type scriptInput struct {
	path string
	err  error
}

// ReadInputs reads what Config needs for any set of roles: the base,
// distro and host files, and the role files of roles.
func ReadInputs(dir, distro, host string, roles []string) (*Inputs, error) {
	if roles == nil {
		roles = []string{}
	}
	return readInputs(dir, distro, host, roles)
}

// Config is LoadRoles from the inputs: roles (nil is none) replace the host
// file's roles. A role ReadInputs was not given is an error.
func (in *Inputs) Config(roles []string) (*Config, error) {
	if roles == nil {
		roles = []string{}
	}
	return in.merge(roles)
}

// readInputs reads the files load merges, failing in load's order on what
// does not depend on the roles; roles nil reads the host file's roles.
func readInputs(dir, distro, host string, roles []string) (*Inputs, error) {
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

	in := &Inputs{dir: dir, distro: distro, host: host, base: base, dist: dist,
		roles: map[string]roleInput{}, dotfiles: map[[2]string]bool{}, scripts: map[string]scriptInput{}}
	for _, name := range hostCandidates(host) {
		path := filepath.Join(conf, "hosts", name+".toml")
		if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if in.hostLayer, err = readLayer(path, kindHost); err != nil {
			return nil, err
		}
		in.profile = path
		break
	}
	if roles == nil {
		roles = []string{}
		if in.hostLayer != nil {
			roles = in.hostLayer.Roles
		}
	}

	read := []*layer{base, dist}
	layers := []string{"base"}
	for _, role := range dedupe(roles) {
		if !validRole(role) {
			continue // merge reports it
		}
		layers = append(layers, role)
		if t := dist.tables[role]; t != nil {
			read = append(read, t)
		}
		if !isFile(roleFile(dir, role)) {
			in.roles[role] = roleInput{missing: true}
			continue
		}
		l, err := readLayer(roleFile(dir, role), kindBase)
		in.roles[role] = roleInput{l: l, err: err}
		if l != nil {
			read = append(read, l)
		}
	}
	if in.hostLayer != nil {
		read = append(read, in.hostLayer)
		for _, skip := range in.hostLayer.Skip {
			if strings.HasPrefix(skip, "~/") {
				for _, layer := range layers {
					in.dotfiles[[2]string{layer, skip}] = isDotfile(dir, layer, skip)
				}
			}
		}
	}
	for _, l := range read {
		for _, name := range l.Scripts {
			if _, ok := in.scripts[name]; !ok {
				path, err := resolveScript(dir, name, distro)
				in.scripts[name] = scriptInput{path: path, err: err}
			}
		}
	}
	return in, nil
}

// merge merges, in order: base, each role, the distro file's top level, its
// table for each role, and the host file, without I/O. roles, when not nil,
// replaces the host file's roles.
func (in *Inputs) merge(roles []string) (*Config, error) {
	cfg := &Config{Distro: in.distro, Host: in.host, Dir: in.dir, Roles: []string{}}
	hostLayer := in.hostLayer
	if hostLayer != nil {
		cfg.Profile = in.profile
		cfg.Roles = dedupe(hostLayer.Roles)
		cfg.Display = hostLayer.Display
	}
	if roles != nil {
		cfg.Roles = dedupe(roles)
	}

	layers := []*layer{in.base}
	for _, role := range cfg.Roles {
		if !validRole(role) {
			return nil, fmt.Errorf("%s: invalid role name %q", cfg.Profile, role)
		}
		r, ok := in.roles[role]
		switch {
		case !ok:
			return nil, fmt.Errorf("role %q: its config was not read", role)
		case r.missing:
			return nil, fmt.Errorf("%s: role %q: missing required config file %s", cfg.Profile, role, roleFile(in.dir, role))
		case r.err != nil:
			return nil, r.err
		}
		layers = append(layers, r.l)
	}
	layers = append(layers, in.dist)
	for _, role := range cfg.Roles {
		if t := in.dist.tables[role]; t != nil {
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
				found := slices.ContainsFunc(append([]string{"base"}, cfg.Roles...), func(layer string) bool {
					return in.dotfiles[[2]string{layer, skip}]
				})
				if !found {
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

	if in.distro != "cachyos" && len(cfg.AUR) > 0 {
		return nil, fmt.Errorf("aur is only supported on cachyos, but %s has: %s", in.distro, strings.Join(cfg.AUR, ", "))
	}

	cfg.Scripts = []Script{}
	for _, name := range scripts {
		sc, ok := in.scripts[name]
		if !ok {
			return nil, fmt.Errorf("script %q: not read", name)
		}
		if sc.err != nil {
			return nil, sc.err
		}
		cfg.Scripts = append(cfg.Scripts, Script{Name: name, Path: sc.path})
	}
	return cfg, nil
}

// ProbeConfig is what probe.Run needs so one probe covers every set of the
// read roles: the items of base, each role whose file reads, the distro file
// with those roles' tables, and the host file, deduplicated. Unlike Config it
// validates nothing: a role that does not read and a script that does not
// resolve are left out (Config reports them when picked), and host skips stay
// in (probing them is harmless).
func (in *Inputs) ProbeConfig() *Config {
	names := make([]string, 0, len(in.roles))
	for name := range in.roles {
		names = append(names, name)
	}
	slices.Sort(names)
	layers := []*layer{in.base}
	var tables []*layer
	for _, name := range names {
		if r := in.roles[name]; r.l != nil && r.err == nil {
			layers = append(layers, r.l)
			if t := in.dist.tables[name]; t != nil {
				tables = append(tables, t)
			}
		}
	}
	layers = append(append(layers, in.dist), tables...)
	if in.hostLayer != nil {
		layers = append(layers, in.hostLayer)
	}
	cfg := &Config{Distro: in.distro}
	var scripts []string
	for _, l := range layers {
		cfg.Packages = append(cfg.Packages, l.Packages...)
		cfg.Flatpaks = append(cfg.Flatpaks, l.Flatpaks...)
		cfg.AUR = append(cfg.AUR, l.AUR...)
		scripts = append(scripts, l.Scripts...)
	}
	cfg.Packages, cfg.Flatpaks, cfg.AUR = dedupe(cfg.Packages), dedupe(cfg.Flatpaks), dedupe(cfg.AUR)
	for _, name := range dedupe(scripts) {
		if sc := in.scripts[name]; sc.err == nil && sc.path != "" {
			cfg.Scripts = append(cfg.Scripts, Script{Name: name, Path: sc.path})
		}
	}
	return cfg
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
