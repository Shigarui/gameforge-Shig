package main

import (
	"context"
	"fmt"
	"hash/crc32"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"romsmith/internal/chd"
	"romsmith/internal/redump"
)

func TestUpdatePlaylists(t *testing.T) {
	dir := t.TempDir()
	m3u := filepath.Join(dir, "Game.m3u")
	os.WriteFile(m3u, []byte("game (disc 1).chd\r\nGame (Disc 2).chd\r\nOther.chd\r\n"), 0o644)
	untouched := filepath.Join(dir, "Other.m3u")
	os.WriteFile(untouched, []byte("Other.chd\n"), 0o644)
	changed := updatePlaylists(map[string]string{
		filepath.Join(dir, "Game (Disc 1).chd"): filepath.Join(dir, "Game (USA) (Disc 1).chd"),
		filepath.Join(dir, "Game (Disc 2).chd"): filepath.Join(dir, "Game (USA) (Disc 2).chd"),
	})
	if len(changed) != 1 || changed[0] != m3u {
		t.Fatalf("changed %v", changed)
	}
	b, _ := os.ReadFile(m3u)
	if want := "Game (USA) (Disc 1).chd\r\nGame (USA) (Disc 2).chd\r\nOther.chd\r\n"; string(b) != want {
		t.Errorf("playlist:\n%q\nwant\n%q", b, want)
	}
}

func TestCompanions(t *testing.T) {
	dir := t.TempDir()
	for _, n := range []string{
		"Ridge Racer.chd", "Ridge Racer.state.auto", "Ridge Racer.state1", "ridge racer.PNG", "Ridge Racer.srm",
		"Ridge Racer.cue", "Ridge Racer Revolution.png", "Ridge Racer.m3u", "Other.png",
	} {
		os.WriteFile(filepath.Join(dir, n), nil, 0o644)
	}
	game := filepath.Join(dir, "Ridge Racer.chd")
	got := map[string]string{}
	for _, c := range companions(game) {
		got[filepath.Base(c)] = filepath.Base(companionName(c, game, filepath.Join(dir, "Ridge Racer (Europe).chd")))
	}
	want := map[string]string{
		"Ridge Racer.state.auto": "Ridge Racer (Europe).state.auto",
		"Ridge Racer.state1":     "Ridge Racer (Europe).state1",
		"ridge racer.PNG":        "Ridge Racer (Europe).PNG",
		"Ridge Racer.srm":        "Ridge Racer (Europe).srm",
	}
	if len(got) != len(want) {
		t.Fatalf("companions %v", got)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s → %q, want %q", k, got[k], v)
		}
	}
}

func TestFileSafe(t *testing.T) {
	for in, want := range map[string]string{
		"Ridge Racer (Europe)":           "Ridge Racer (Europe)",
		"Grand Theft Auto: Liberty City": "Grand Theft Auto - Liberty City",
		`What?/Why* "Now"`:               `What__Why_ _Now_`,
		"Trailing dot.":                  "Trailing dot",
	} {
		if got := fileSafe(in); got != want {
			t.Errorf("fileSafe(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestDiscNameByData names discs that state no code: a PC Engine CD, whose
// game is in the second track, after a pregap, and a CD-i disc.
func TestDiscNameByData(t *testing.T) {
	const sector = 2352
	disc := func(name, cue string, tracks ...[]byte) *convItem {
		dir := t.TempDir()
		for i, b := range tracks {
			os.WriteFile(filepath.Join(dir, fmt.Sprintf("%d.bin", i+1)), b, 0o644)
		}
		in := filepath.Join(dir, "disc.cue")
		os.WriteFile(in, []byte(cue), 0o644)
		it := &convItem{path: filepath.Join(dir, name)}
		if _, err := chd.ConvertImage(context.Background(), in, it.path, chd.Options{}); err != nil {
			t.Fatal(err)
		}
		describeCHD(it)
		return it
	}
	db := func(platform, name string, data []byte) *redump.DB {
		l, err := redump.Parse(platform, strings.NewReader(fmt.Sprintf(
			"game (\n\tname \"Some Game (Japan)\"\n\trom ( name \"%s\" size %d crc %08X )\n)\n", name, len(data), crc32.ChecksumIEEE(data))))
		if err != nil {
			t.Fatal(err)
		}
		return &redump.DB{Lists: map[string]*redump.List{platform: l}}
	}
	u := &ui{}

	data := make([]byte, (225+300)*sector)
	copy(data[(225+1)*sector+16+32:], "PC Engine CD-ROM SYSTEM")
	pce := disc("tg.chd", "FILE \"1.bin\" BINARY\n TRACK 01 AUDIO\n  INDEX 01 00:00:00\n"+
		"FILE \"2.bin\" BINARY\n TRACK 02 MODE1/2352\n  INDEX 00 00:00:00\n  INDEX 01 00:03:00\n", make([]byte, 300*sector), data)
	if pce.platform != "PC Engine CD" {
		t.Fatalf("platform %q", pce.platform)
	}
	pceDB := db("PC Engine CD", "Some Game (Japan) (Track 2).bin", data)
	if name, skip := discName(context.Background(), u, pceDB, pce); name != "Some Game (Japan).chd" || skip != nil {
		t.Errorf("PC Engine CD: %q %v", name, skip)
	}
	data[len(data)-1] = 1 // a modified disc
	if name, skip := discName(context.Background(), u, db("PC Engine CD", "Some Game (Japan) (Track 2).bin", data), pce); name != "" || skip == nil {
		t.Errorf("modified disc: %q %v", name, skip)
	}

	cdi := make([]byte, 300*sector)
	copy(cdi[16*sector+24:], "\x01CD-I \x01")
	item := disc("cdi.chd", "FILE \"1.bin\" BINARY\n TRACK 01 CDI/2352\n  INDEX 01 00:00:00\n", cdi)
	if item.platform != "CD-i" {
		t.Fatalf("platform %q", item.platform)
	}
	if name, skip := discName(context.Background(), u, db("CD-i", "Some Game (Japan).bin", cdi), item); name != "Some Game (Japan).chd" || skip != nil {
		t.Errorf("CD-i: %q %v", name, skip)
	}
}
