package config

import (
	"os"
	"path"
	"path/filepath"
	"slices"
)

// isDotfile reports whether name (~/<rel>) is a regular file under
// home/base/ or home/<role>/ for one of roles.
func isDotfile(dir string, roles []string, name string) bool {
	rel := name[len("~/"):]
	if rel == "" || !filepath.IsLocal(rel) || path.Clean(rel) != rel {
		return false
	}
	for _, layer := range append([]string{"base"}, roles...) {
		info, err := os.Lstat(filepath.Join(dir, "home", layer, filepath.FromSlash(rel)))
		if err == nil && info.Mode().IsRegular() {
			return true
		}
	}
	return false
}

// WriteSkip adds names to the skip key of the host file at path, after the
// entries it already has (deduplicated, order kept). It writes like
// WriteRoles.
func WriteSkip(path, host string, names []string) error {
	var skip []string
	if isFile(path) {
		l, err := readLayer(path, kindHost)
		if err != nil {
			return err
		}
		skip = l.Skip
	}
	skip = dedupe(slices.Concat(skip, names))
	return writeHostKey(path, host, "skip", tomlList(skip), func(l *layer) bool { return slices.Equal(l.Skip, skip) })
}
