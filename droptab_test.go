package main

import (
	"os"
	"path/filepath"
	"testing"
)

// TestDropTab sends a dropped file to the tab shown if it takes it, else to
// the tab of its format.
func TestDropTab(t *testing.T) {
	dir := t.TempDir()
	tabs := newConvTabs()
	discs, roms := tabs[0], tabs[1]
	for _, c := range []struct {
		name string
		cur  *convTab // nil: the Switch tab
		want *convTab // nil: the Switch tab, or none
	}{
		{"Game.iso", roms, discs},
		{"Game.chd", roms, discs},
		{"Game.gba", roms, roms},
		{"Game.zip", roms, roms},
		{"Game.nsp", roms, nil},
		{"notes.txt", roms, nil},
		{"Game.iso", discs, discs},
		{"Game.gba", discs, nil}, // compressing ROMs needs the tab open
		{"Game.iso", nil, discs},
		{"Game.nsp", nil, nil},
	} {
		p := filepath.Join(dir, c.name)
		os.WriteFile(p, []byte("x"), 0o644)
		if got := dropTab(tabs, c.cur, p); got != c.want {
			t.Errorf("%s with %v shown: %v, want %v", c.name, tabID(c.cur), tabID(got), tabID(c.want))
		}
	}
}

func tabID(t *convTab) string {
	if t == nil {
		return "none"
	}
	return t.conv.id
}

// TestRewriteTemp: what a crash left next to a ROM does not block it.
func TestRewriteTemp(t *testing.T) {
	rom := filepath.Join(t.TempDir(), "Game.smc")
	os.WriteFile(rom, []byte("rom"), 0o644)
	os.WriteFile(rom+".rewrite.tmp", []byte("ro"), 0o644)
	tmp := rewriteTemp(rom)
	if _, err := os.Stat(tmp); !os.IsNotExist(err) {
		t.Errorf("leftover still there: %v", err)
	}
	if b, _ := os.ReadFile(rom); string(b) != "rom" {
		t.Errorf("ROM is now %q", b)
	}
}
