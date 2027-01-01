package main

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"romsmith/internal/chd"
	"romsmith/internal/config"
	"romsmith/internal/discinfo"
	"romsmith/internal/i18n"
	"romsmith/internal/rar/rartest"
	"romsmith/internal/rvz"
	"romsmith/internal/sevenzip"
)

func noProgress(bool, int64, int64) {}

func gameCubeISO() []byte {
	img := make([]byte, 5<<20)
	copy(img, "GTSE01")
	binary.BigEndian.PutUint32(img[0x1c:], 0xc2339f3d)
	copy(img[0x20:], "Test Game")
	for i := 1 << 20; i < 2<<20; i++ {
		img[i] = byte(i * 31 >> 4)
	}
	return img
}

// A GameCube ISO in a RAR (whole or in parts) or a ZIP becomes the RVZ of
// the ISO itself, and "delete the originals" removes every part.
func TestArchivedGameCube(t *testing.T) {
	i18n.Set("en")
	ctx := context.Background()
	dir, img := t.TempDir(), gameCubeISO()
	iso := filepath.Join(dir, "ref.iso")
	os.WriteFile(iso, img, 0o644)
	u := &ui{cfg: &config.Config{DiscDelete: true}}
	ref := &convItem{path: iso}
	describeDisc(ref)
	refOut := filepath.Join(dir, "ref.rvz")
	if _, _, err := convertDisc(ctx, u, ref, refOut, true, noProgress); err != nil {
		t.Fatal(err)
	}
	want, _ := os.ReadFile(refOut)

	f := rartest.File{Name: "Game/disc.iso", Data: img}
	one := filepath.Join(dir, "One (USA).rar")
	rartest.Write(t, one, rartest.File{Name: "readme.txt", Data: []byte("hi")}, f)
	parts := rartest.WriteParts(t, dir, "Parts (USA)", f, 3)
	zipped := filepath.Join(dir, "Zip (USA).zip")
	zf, _ := os.Create(zipped)
	zw := zip.NewWriter(zf)
	w, _ := zw.Create("disc.gcm")
	w.Write(img)
	zw.Close()
	zf.Close()

	var removed []string
	removeFile = func(p string) error { removed = append(removed, filepath.Base(p)); return nil }
	defer func() { removeFile = removeOriginal }()
	if !chdConverter.accept(parts[0]) || chdConverter.accept(parts[1]) {
		t.Error("only the first part is to be listed")
	}
	for _, c := range []struct {
		path, out string
		size      int64
		removed   []string
		read      bool // the console was read before converting
	}{
		{one, "One (USA).rvz", 0, []string{"One (USA).rar"}, true},
		{parts[0], "Parts (USA).rvz", filesSize(parts), []string{"Parts (USA).part1.rar", "Parts (USA).part2.rar", "Parts (USA).part3.rar"}, false},
		{zipped, "Zip (USA).rvz", 0, []string{"Zip (USA).zip"}, true},
	} {
		removed = nil
		it := &convItem{path: c.path}
		describeDisc(it)
		if !it.ok || it.kind != "archive" {
			t.Fatalf("%s: %s", c.path, stringOf(it.detail))
		}
		if c.read {
			it.later()()
			if it.platform != discinfo.GameCube || !strings.HasSuffix(stringOf(it.detail), "→ RVZ") {
				t.Errorf("%s: %s, %s", c.path, it.platform, stringOf(it.detail))
			}
		}
		name := chdConverter.outName(it)
		if name != c.out {
			t.Fatalf("name %q, want %q", name, c.out)
		}
		out := filepath.Join(t.TempDir(), name)
		in, _, err := chdConverter.run(ctx, u, it, out, true, noProgress)
		if err != nil {
			t.Fatal(err)
		}
		if got, _ := os.ReadFile(out); !bytes.Equal(got, want) {
			t.Errorf("%s: another RVZ than the ISO's", c.out)
		}
		if h, err := rvz.ReadHeader(out); err != nil || h.ISOSize != int64(len(img)) {
			t.Errorf("%s: %v", c.out, err)
		}
		if !slices.Equal(removed, c.removed) || c.size != 0 && in != c.size {
			t.Errorf("%s: removed %v, input %d", c.out, removed, in)
		}
	}
}

// A Wii disc in an archive needs the key, which is told before unpacking.
func TestArchivedWiiNeedsKey(t *testing.T) {
	keys := wiiKeys
	wiiKeys = nil
	defer func() { wiiKeys = keys }()
	img := make([]byte, 1<<20)
	binary.BigEndian.PutUint32(img[0x18:], 0x5d1c9ea3)
	p := filepath.Join(t.TempDir(), "w.rar")
	rartest.Write(t, p, rartest.File{Name: "w.iso", Data: img})
	it := &convItem{path: p}
	describeDisc(it)
	it.later()()
	if it.ok || it.platform != discinfo.Wii || stringOf(it.detail) != T("rvz.need_key") {
		t.Errorf("%v %s %s", it.ok, it.platform, stringOf(it.detail))
	}
}

// A CD in a RAR becomes the CHD of its CUE sheet.
func TestArchivedCD(t *testing.T) {
	dir := t.TempDir()
	bin := make([]byte, 100*2352)
	for s := 0; s < len(bin); s += 2352 {
		copy(bin[s:], "\x00\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\x00")
		bin[s+15] = 1
	}
	cue := []byte("FILE \"g.bin\" BINARY\n  TRACK 01 MODE1/2352\n    INDEX 01 00:00:00\n")
	os.WriteFile(filepath.Join(dir, "g.bin"), bin, 0o644)
	os.WriteFile(filepath.Join(dir, "g.cue"), cue, 0o644)
	ref := filepath.Join(dir, "ref.chd")
	if _, err := chd.ConvertImage(context.Background(), filepath.Join(dir, "g.cue"), ref, chd.Options{}); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, "Game.rar")
	rartest.Write(t, p, rartest.File{Name: "g.bin", Data: bin}, rartest.File{Name: "g.cue", Data: cue})
	it := &convItem{path: p}
	describeDisc(it)
	out := filepath.Join(dir, chdConverter.outName(it))
	if _, _, err := convertDisc(context.Background(), &ui{cfg: &config.Config{}}, it, out, true, noProgress); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(out)
	want, _ := os.ReadFile(ref)
	if filepath.Base(out) != "Game.chd" || !bytes.Equal(got, want) {
		t.Errorf("%s differs", out)
	}
}

// The ROMs tab turns a RAR into a 7z or a ZIP with the same files, and
// reads the ROM inside for its CRC.
func TestRarROMs(t *testing.T) {
	i18n.Set("en")
	ctx := context.Background()
	dir := t.TempDir()
	rom := bytes.Repeat([]byte("GBA ROM "), 40_000)
	p := filepath.Join(dir, "Game.rar")
	rartest.Write(t, p, rartest.File{Name: "info/note.txt", Data: []byte("note")}, rartest.File{Name: "empty.nfo"}, rartest.File{Name: "Game.gba", Data: rom})
	parts := rartest.WriteParts(t, dir, "Big", rartest.File{Name: "Big.gba", Data: rom}, 2)
	u := &ui{cfg: &config.Config{SevenZipDelete: true}}
	sevenZip.ui = u
	var removed []string
	removeFile = func(p string) error { removed = append(removed, p); return nil }
	defer func() { removeFile, sevenZip.ui = removeOriginal, nil }()

	for _, format := range []string{"", "zip"} {
		u.cfg.ROMArchive = format
		tab := &convTab{conv: sevenZipConverter, checked: map[string]bool{}}
		tab.add(u, []string{p, parts[0], parts[1]})
		if len(tab.items) != 2 {
			t.Fatalf("%d files listed", len(tab.items))
		}
		for _, it := range tab.items {
			if !it.ok || it.platform != "Game Boy Advance" {
				t.Fatalf("%s: %v %s", it.path, it.platform, stringOf(it.detail))
			}
			removed = nil
			out := filepath.Join(t.TempDir(), sevenZipConverter.outName(it))
			if _, _, err := sevenZipConverter.run(ctx, u, it, out, true, noProgress); err != nil {
				t.Fatal(err)
			}
			got := map[string][]byte{}
			if format == "" {
				if filepath.Ext(out) != ".7z" {
					t.Errorf("name %s", out)
				}
				bufs := map[string]*bytes.Buffer{}
				entries, err := sevenzip.Extract(ctx, out, func(n string, _ int64) io.Writer { bufs[n] = &bytes.Buffer{}; return bufs[n] }, nil)
				if err != nil {
					t.Fatal(err)
				}
				for _, e := range entries {
					got[e.Name] = nil
					if b := bufs[e.Name]; b != nil {
						got[e.Name] = b.Bytes()
					}
				}
			} else {
				zr, files, err := openZip(out)
				if err != nil {
					t.Fatal(err)
				}
				for _, f := range files {
					r, _ := f.Open()
					got[f.Name], _ = io.ReadAll(r)
				}
				zr.Close()
			}
			if it.path == p {
				if _, ok := got["empty.nfo"]; !ok || len(got) != 3 || !bytes.Equal(got["Game.gba"], rom) || string(got["info/note.txt"]) != "note" {
					t.Errorf("%s: %d files", out, len(got))
				}
			} else if discStem(out) != "Big" || !bytes.Equal(got["Big.gba"], rom) || !slices.Equal(removed, parts) {
				t.Errorf("%s: removed %v", out, removed)
			}
		}
	}

	r := scanRom(&convItem{path: p})
	if r.files != 1 || r.inner != "Game.gba" || r.haveCRC {
		t.Fatalf("%+v", r)
	}
	rc, err := r.open()()
	if err != nil {
		t.Fatal(err)
	}
	if b, err := io.ReadAll(rc); err != nil || !bytes.Equal(b, rom) {
		t.Errorf("read %d bytes, %v", len(b), err)
	}
	rc.Close()
	if data, size, done, err := romReader(ctx, r); err != nil || size != int64(len(rom)) {
		t.Errorf("%d %v", size, err)
	} else {
		b := make([]byte, 8)
		data.ReadAt(b, 8)
		done()
		if string(b) != "GBA ROM " {
			t.Errorf("%q", b)
		}
	}
	// The names of the parts belong together.
	if name, why := romName(ctx, u, nil, scanRom(&convItem{path: parts[0]})); name != "" || !strings.Contains(stringOf(why), "2 parts") {
		t.Errorf("%q %s", name, stringOf(why))
	}
	enc := filepath.Join(dir, "enc.rar")
	rartest.WriteEncrypted(t, enc)
	it := &convItem{path: enc}
	describeROM(it)
	if it.ok || !strings.Contains(stringOf(it.detail), "password-protected") {
		t.Errorf("encrypted: %v %s", it.ok, stringOf(it.detail))
	}
}
