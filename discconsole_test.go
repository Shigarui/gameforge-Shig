package main

import (
	"archive/zip"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"romsmith/internal/sevenzip"
)

// The console of a disc inside a ZIP or 7z is read from its image file,
// here a PC Engine CD whose data follows audio.
func TestArchiveConsole(t *testing.T) {
	const sector = 2352
	img := make([]byte, 3000*sector)
	for n := 2000; n < 3000; n++ {
		copy(img[n*sector:], "\x00\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\x00\x00\x00\x00\x01")
	}
	copy(img[2151*sector+16+32:], "PC Engine CD-ROM SYSTEM")
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "g.img"), img, 0o644)

	zp := filepath.Join(dir, "g.zip")
	f, _ := os.Create(zp)
	zw := zip.NewWriter(f)
	for name, b := range map[string][]byte{"g.img": img, "g.cue": []byte("x")} {
		w, _ := zw.Create(name)
		w.Write(b)
	}
	zw.Close()
	f.Close()

	sz := filepath.Join(dir, "g.7z")
	st, _ := os.Stat(zp)
	if _, err := writeSevenZip(context.Background(), &ui{}, zp, st, sz, func(bool, int64, int64) {}); err != nil {
		t.Fatal(err)
	}
	if _, err := sevenzip.List(sz); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{zp, sz} {
		for tab, describe := range map[string]func(*convItem){"Discs": describeDisc, "ROMs": describeROM} {
			it := &convItem{path: p}
			describe(it)
			if it.later == nil {
				t.Fatalf("%s, %s: nothing to read later", tab, filepath.Base(p))
			}
			apply := it.later()
			if apply == nil {
				t.Fatalf("%s, %s: console not found", tab, filepath.Base(p))
			}
			apply()
			if it.platform != "PC Engine CD" {
				t.Errorf("%s, %s: platform %q", tab, filepath.Base(p), it.platform)
			}
			describe(it) // again, as when the format changes
			if it.platform != "PC Engine CD" {
				t.Errorf("%s, %s: platform lost: %q", tab, filepath.Base(p), it.platform)
			}
			if tab == "ROMs" && !strings.Contains(it.detail.String(), T("sz.disc")) {
				t.Errorf("detail %q", it.detail)
			}
		}
	}
}
