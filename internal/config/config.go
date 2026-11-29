// Package config loads the user's theme and scope settings.
package config

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/BurntSushi/toml"

	"github.com/nchandar/rex-agent-status/internal/model"
	"github.com/nchandar/rex-agent-status/internal/obs"
	"github.com/nchandar/rex-agent-status/internal/theme"
	"github.com/nchandar/rex-agent-status/internal/ui"
)

// Config is the resolved user configuration.
type Config struct {
	Theme   string
	Scope   model.Scope
	Layout  ui.LayoutMode
	Outline ui.Outline
	Surface ui.Surface
}

// Default is the configuration used when no file or value is present.
func Default() Config {
	return Config{
		Theme:   theme.DefaultName,
		Scope:   model.ScopeSession,
		Layout:  ui.LayoutAuto,
		Outline: ui.OutlineNeutral,
		Surface: ui.SurfaceTransparent,
	}
}

// Parse reads config.toml contents. Unknown keys are ignored; a malformed or
// invalid file returns the defaults with the error.
func Parse(data []byte) (Config, error) {
	var raw struct {
		Theme   string `toml:"theme"`
		Scope   string `toml:"scope"`
		Layout  string `toml:"layout"`
		Outline string `toml:"outline"`
		Surface string `toml:"surface"`
	}
	if err := toml.Unmarshal(data, &raw); err != nil {
		return Default(), fmt.Errorf("config: %w", err)
	}

	c := Default()
	if raw.Theme != "" {
		if !theme.ValidName(raw.Theme) {
			return Default(), fmt.Errorf("config: theme %q: want name matching [a-z0-9-]+", raw.Theme)
		}
		c.Theme = raw.Theme
	}
	switch raw.Scope {
	case "", "session":
		c.Scope = model.ScopeSession
	case "all":
		c.Scope = model.ScopeAll
	default:
		return Default(), fmt.Errorf("config: scope %q: want session or all", raw.Scope)
	}
	layout, err := ui.ParseLayout(raw.Layout)
	if err != nil {
		return Default(), fmt.Errorf("config: %w", err)
	}
	c.Layout = layout
	outline, err := ui.ParseOutline(raw.Outline)
	if err != nil {
		return Default(), fmt.Errorf("config: %w", err)
	}
	c.Outline = outline
	surface, err := ui.ParseSurface(raw.Surface)
	if err != nil {
		return Default(), fmt.Errorf("config: %w", err)
	}
	c.Surface = surface
	return c, nil
}

// maxConfigFile caps config.toml so a hostile file cannot exhaust memory.
const maxConfigFile = 64 << 10

// Load reads the config file, treating a missing file as defaults.
func Load() (cfg Config, err error) {
	path := filepath.Join(theme.ConfigDir(), "config.toml")
	defer func() { obs.ConfigLoaded(path, err) }()
	data, err := readConfigFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return Default(), nil
	}
	if err != nil {
		return Default(), fmt.Errorf("config: %w", err)
	}
	return Parse(data)
}

// readConfigFile requires a regular file: opening a FIFO would block forever
// and a device can feed unbounded data. The read is capped at 64 KiB.
func readConfigFile(path string) ([]byte, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s: not a regular file", path)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if info, err := f.Stat(); err != nil {
		return nil, err
	} else if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s: not a regular file", path)
	}
	data, err := io.ReadAll(io.LimitReader(f, maxConfigFile+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxConfigFile {
		return nil, fmt.Errorf("%s exceeds %d bytes", path, maxConfigFile)
	}
	return data, nil
}
