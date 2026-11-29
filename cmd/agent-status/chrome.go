package main

import (
	"github.com/nchandar/rex-agent-status/internal/config"
	"github.com/nchandar/rex-agent-status/internal/ui"
)

// resolveChrome lets flags override the config file for layout, outline and surface.
func resolveChrome(layout, outline, surface string, cfg config.Config) (ui.LayoutMode, ui.Outline, ui.Surface, error) {
	l, o, s := cfg.Layout, cfg.Outline, cfg.Surface
	var err error
	if layout != "" {
		if l, err = ui.ParseLayout(layout); err != nil {
			return l, o, s, err
		}
	}
	if outline != "" {
		if o, err = ui.ParseOutline(outline); err != nil {
			return l, o, s, err
		}
	}
	if surface != "" {
		if s, err = ui.ParseSurface(surface); err != nil {
			return l, o, s, err
		}
	}
	return l, o, s, nil
}
