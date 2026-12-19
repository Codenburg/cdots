package display

import (
	"os"
	"path/filepath"
	"strings"
)

// Monitors reads the EDID of each connected screen under <root>/class/drm
// (root is "/sys" outside tests); screens whose EDID cannot be read are left
// out.
func Monitors(root string) []Monitor {
	statuses, _ := filepath.Glob(filepath.Join(root, "class", "drm", "*", "status"))
	var list []Monitor
	for _, status := range statuses {
		if b, err := os.ReadFile(status); err != nil || strings.TrimSpace(string(b)) != "connected" {
			continue
		}
		dir := filepath.Dir(status)
		edid, err := os.ReadFile(filepath.Join(dir, "edid"))
		if err != nil {
			continue
		}
		m, ok := ParseEDID(edid)
		if !ok {
			continue
		}
		m.Name = filepath.Base(dir) // card1-eDP-1 -> eDP-1
		if card, connector, found := strings.Cut(m.Name, "-"); found && strings.HasPrefix(card, "card") {
			m.Name = connector
		}
		list = append(list, m)
	}
	return list
}
