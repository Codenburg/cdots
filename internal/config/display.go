package config

import (
	"strconv"
	"strings"

	"github.com/Codenburg/cdots/internal/display"
)

// WriteDisplay sets display = "<name>" in the host file at path. It writes
// like WriteRoles; a name that is not a display size writes nothing.
func WriteDisplay(path, host, name string) error {
	return writeHostKey(path, host, "display", strconv.Quote(name), func(l *layer) bool { return l.Display == name })
}

// sizeNames lists the display size names for errors: "small, medium or large".
func sizeNames() string {
	names := make([]string, len(display.Sizes))
	for i, s := range display.Sizes {
		names[i] = s.Name
	}
	return strings.Join(names[:len(names)-1], ", ") + " or " + names[len(names)-1]
}
