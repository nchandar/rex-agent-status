package main

import (
	"testing"

	"github.com/nchandar/rex-agent-status/internal/config"
	"github.com/nchandar/rex-agent-status/internal/ui"
)

func TestResolveChromeFlagsOverrideConfig(t *testing.T) {
	cfg := config.Config{Layout: ui.LayoutAuto, Outline: ui.OutlineNeutral, Surface: ui.SurfaceTransparent}
	l, o, s, err := resolveChrome("board", "state", "solid", cfg)
	if err != nil {
		t.Fatal(err)
	}
	if l != ui.LayoutBoard || o != ui.OutlineState || s != ui.SurfaceSolid {
		t.Fatalf("resolveChrome = %v/%v/%v", l, o, s)
	}
	l, o, s, err = resolveChrome("", "", "", cfg)
	if err != nil {
		t.Fatal(err)
	}
	if l != ui.LayoutAuto || o != ui.OutlineNeutral || s != ui.SurfaceTransparent {
		t.Fatalf("empty flags did not keep config: %v/%v/%v", l, o, s)
	}
	for _, bad := range [][3]string{{"grid", "", ""}, {"", "rainbow", ""}, {"", "", "glass"}} {
		if _, _, _, err := resolveChrome(bad[0], bad[1], bad[2], cfg); err == nil {
			t.Fatalf("resolveChrome accepted %v", bad)
		}
	}
}
