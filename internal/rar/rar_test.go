package rar

import (
	"bytes"
	"context"
	"errors"
	"hash/crc32"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"

	"romsmith/internal/rar/rartest"
)

func data(n int) []byte {
	b := make([]byte, n)
	for i := range b {
		b[i] = byte(i * 7 >> 3)
	}
	return b
}

func extract(path string) (map[string][]byte, error) {
	out := map[string]*bytes.Buffer{}
	_, err := Extract(context.Background(), path, func(name string, _ int64) io.Writer {
		out[name] = &bytes.Buffer{}
		return out[name]
	}, nil)
	got := map[string][]byte{}
	for name, b := range out {
		got[name] = b.Bytes()
	}
	return got, err
}

func TestExtract(t *testing.T) {
	dir := t.TempDir()
	rom, note := data(3<<20), []byte("note")
	one := filepath.Join(dir, "one.rar")
	rartest.Write(t, one, rartest.File{Name: "a/é.txt", Data: note}, rartest.File{Name: "empty"}, rartest.File{Name: "g.gba", Data: rom})
	entries, err := List(one)
	if err != nil || len(entries) != 3 || entries[0].Name != "a/é.txt" || entries[2].Size != int64(len(rom)) || !entries[2].Modified.Equal(rartest.When) {
		t.Fatalf("%+v %v", entries, err)
	}
	got, err := extract(one)
	if err != nil || !bytes.Equal(got["g.gba"], rom) || !bytes.Equal(got["a/é.txt"], note) || len(got) != 2 {
		t.Fatalf("%d files, %v", len(got), err)
	}
	// A file left out still counts as progress; the one written has its CRC.
	var done, total int64
	entries, err = Extract(context.Background(), one, func(name string, _ int64) io.Writer {
		if name == "g.gba" {
			return io.Discard
		}
		return nil
	}, func(d, n int64) { done, total = d, n })
	if err != nil || done != total || total != int64(len(rom)+len(note)) || entries[2].CRC != crc32.ChecksumIEEE(rom) {
		t.Errorf("%d of %d, %+v, %v", done, total, entries, err)
	}

	parts := rartest.WriteParts(t, dir, "Game", rartest.File{Name: "g.gba", Data: rom}, 3)
	if got, err := extract(parts[0]); err != nil || !bytes.Equal(got["g.gba"], rom) {
		t.Errorf("in parts: %v", err)
	}
	if p, err := Parts(parts[0]); err != nil || !slices.Equal(p, parts) {
		t.Errorf("parts %v %v", p, err)
	}

	if exe := os.Getenv("UNRAR"); exe != "" {
		rartest.WriteOld(t, filepath.Join(dir, "old.rar"), rartest.File{Name: "g.gba", Data: rom})
		for _, p := range []string{one, parts[0], filepath.Join(dir, "old.rar")} {
			if b, err := exec.Command(exe, "t", "-p-", p).CombinedOutput(); err != nil {
				t.Errorf("unrar t %s: %v\n%s", p, err, b)
			}
		}
	}
}

func TestDamaged(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "g.rar")
	rartest.Write(t, p, rartest.File{Name: "g.gba", Data: data(5000)})
	good, _ := os.ReadFile(p)

	bad := bytes.Clone(good)
	bad[2000] ^= 1
	os.WriteFile(p, bad, 0o644)
	if _, err := extract(p); err == nil {
		t.Error("a wrong checksum was accepted")
	}
	os.WriteFile(p, good[:3000], 0o644)
	if _, err := extract(p); err == nil {
		t.Error("a cut archive was accepted")
	}
	for i := range 200 { // no panic, whatever the damage
		b := bytes.Clone(good)
		b[i%120] ^= byte(i + 1)
		os.WriteFile(p, b, 0o644)
		extract(p)
	}

	rartest.WriteEncrypted(t, p)
	if _, err := List(p); !errors.Is(err, ErrEncrypted) {
		t.Errorf("encrypted: %v", err)
	}
	rartest.Write(t, p, rartest.File{Name: "a", Data: data(5)}, rartest.File{Name: "a", Data: data(6)})
	if _, err := List(p); err == nil {
		t.Error("two files of one name were accepted")
	}

	parts := rartest.WriteParts(t, dir, "Game", rartest.File{Name: "g.gba", Data: data(9000)}, 3)
	os.Remove(parts[2])
	if _, err := List(parts[0]); err == nil {
		t.Error("a missing part went unnoticed")
	}
	if _, err := extract(parts[0]); err == nil {
		t.Error("a missing part went unnoticed when extracting")
	}
}

// An old archive has no mark at its end: the next one by number is another
// game, not its second part, and must not be read or deleted with it.
func TestNotAPart(t *testing.T) {
	dir := t.TempDir()
	one, two := filepath.Join(dir, "Game 1.rar"), filepath.Join(dir, "Game 2.rar")
	rartest.WriteOld(t, one, rartest.File{Name: "1.gb", Data: data(1000)})
	rartest.WriteOld(t, two, rartest.File{Name: "2.gb", Data: data(2000)})
	if p, err := Parts(one); err != nil || !slices.Equal(p, []string{one}) {
		t.Errorf("parts %v %v", p, err)
	}
	if e, err := List(one); err != nil || len(e) != 1 || e[0].Name != "1.gb" {
		t.Errorf("%+v %v", e, err)
	}
}

func TestNames(t *testing.T) {
	for name, want := range map[string]struct {
		later bool
		stem  string
	}{
		"Game (USA).rar":     {false, "Game (USA)"},
		"Game.part1.rar":     {false, "Game"},
		"Game.part01.RAR":    {false, "Game"},
		"Game.part2.rar":     {true, "Game"},
		"Game.part010.rar":   {true, "Game"},
		"Game part 2.rar":    {false, "Game part 2"},
		"Mr. Do (Japan).rar": {false, "Mr. Do (Japan)"},
	} {
		if LaterPart(name) != want.later || Stem(name) != want.stem {
			t.Errorf("%s: %v %q", name, LaterPart(name), Stem(name))
		}
	}
}
