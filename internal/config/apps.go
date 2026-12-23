package config

import (
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"

	"github.com/BurntSushi/toml"
)

// App is how the Rollback screen shows an item.
type App struct {
	ID       string `toml:"-"` // package, Flatpak, script or ~/... dotfile
	Name     string `toml:"name"`
	About    string `toml:"about"`    // what it is, in a few words
	Internal bool   `toml:"internal"` // support for other items, not something the user uses
}

// Apps reads config/apps.toml, in file order.
func Apps(dir string) ([]App, error) {
	path := filepath.Join(dir, "config", "apps.toml")
	var byID map[string]App
	md, err := toml.DecodeFile(path, &byID)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("missing required config file %s", path)
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if unknown := md.Undecoded(); len(unknown) > 0 {
		return nil, fmt.Errorf("%s: unknown key %q", path, unknown[0])
	}
	var apps []App
	for _, key := range md.Keys() {
		if len(key) == 1 {
			app := byID[key[0]]
			app.ID = key[0]
			apps = append(apps, app)
		}
	}
	return apps, nil
}
