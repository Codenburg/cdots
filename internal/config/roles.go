package config

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// Roles returns the role names the repo defines (config/roles/<role>.toml),
// sorted.
func Roles(dir string) ([]string, error) {
	entries, err := os.ReadDir(filepath.Join(dir, "config", "roles"))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("list roles: %w", err)
	}
	roles := []string{}
	for _, e := range entries {
		name, ok := strings.CutSuffix(e.Name(), ".toml")
		if ok && !e.IsDir() && validRole(name) {
			roles = append(roles, name)
		}
	}
	slices.Sort(roles)
	return roles, nil
}

// HostFile returns the host file Load would read for host, or, when there is
// none, config/hosts/<short host>.toml.
func HostFile(dir, host string) string {
	names := hostCandidates(host)
	for _, name := range names {
		path := filepath.Join(dir, "config", "hosts", name+".toml")
		if isFile(path) {
			return path
		}
	}
	return filepath.Join(dir, "config", "hosts", names[len(names)-1]+".toml")
}

// SetRoles returns the host file content with its top-level roles set to
// roles (see SetKey).
func SetRoles(content string, roles []string) string {
	return SetKey(content, "roles", tomlList(roles))
}

// tomlList is a one-line TOML array of quoted strings.
func tomlList(items []string) string {
	quoted := make([]string, len(items))
	for i, it := range items {
		quoted[i] = strconv.Quote(it)
	}
	return "[" + strings.Join(quoted, ", ") + "]"
}

// SetKey returns the host file content with the top-level key set to value,
// a TOML literal. An existing key (one line, or a multi-line array when its
// value starts with "[" and the line has no "]") is replaced in place;
// otherwise the key goes after the leading comments and blank lines.
// Everything else is kept as is.
func SetKey(content, key, value string) string {
	line := key + " = " + value

	lines := strings.SplitAfter(content, "\n")
	if lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	for i, l := range lines {
		if strings.HasPrefix(strings.TrimSpace(l), "[") {
			break // a table: key is a top-level key
		}
		k, v, found := strings.Cut(l, "=")
		if !found || strings.TrimSpace(k) != key {
			continue
		}
		end := i
		if strings.HasPrefix(strings.TrimSpace(v), "[") && !strings.Contains(l, "]") {
			for end < len(lines)-1 && !strings.Contains(lines[end], "]") {
				end++
			}
		}
		out := slices.Concat(lines[:i], []string{line + "\n"}, lines[end+1:])
		return strings.Join(out, "")
	}
	at := 0
	for at < len(lines) {
		t := strings.TrimSpace(lines[at])
		if t != "" && !strings.HasPrefix(t, "#") {
			break
		}
		at++
	}
	if at > 0 && !strings.HasSuffix(lines[at-1], "\n") {
		lines[at-1] += "\n"
	}
	out := slices.Concat(lines[:at], []string{line + "\n"}, lines[at:])
	return strings.Join(out, "")
}

// WriteRoles sets roles in the host file at path, creating it (with a short
// header comment) when missing. The new content must parse as a host file
// with exactly those roles, or nothing is written; the file is replaced
// atomically.
func WriteRoles(path, host string, roles []string) error {
	return writeHostKey(path, host, "roles", roles, func(l *layer) []string { return l.Roles })
}

// writeHostKey sets the top-level list key to values in the host file at
// path, creating it (with a short header comment) when missing. The new
// content must parse as a host file whose key (read by got) is exactly
// values, or nothing is written; the file is replaced atomically.
func writeHostKey(path, host, key string, values []string, got func(*layer) []string) error {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		short, _, _ := strings.Cut(host, ".")
		data = []byte("# Host profile for " + short + ", picked by hostname. roles picks the roles in\n# config/roles/; skip drops inherited items.\n\n")
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return fmt.Errorf("create hosts dir: %w", err)
		}
	} else if err != nil {
		return fmt.Errorf("read host file: %w", err)
	}
	content := SetKey(string(data), key, tomlList(values))

	tmp, err := os.CreateTemp(filepath.Dir(path), ".host-*.toml")
	if err != nil {
		return fmt.Errorf("write host file: %w", err)
	}
	defer os.Remove(tmp.Name()) // no-op after the rename
	if _, err := tmp.WriteString(content); err != nil {
		tmp.Close()
		return fmt.Errorf("write host file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("write host file: %w", err)
	}
	l, err := readLayer(tmp.Name(), kindHost)
	if err != nil || !slices.Equal(got(l), values) {
		return fmt.Errorf("could not set %s in %s automatically (unusual layout); edit it by hand", key, path)
	}
	if err := os.Chmod(tmp.Name(), 0o644); err != nil {
		return fmt.Errorf("write host file: %w", err)
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return fmt.Errorf("write host file: %w", err)
	}
	return nil
}
