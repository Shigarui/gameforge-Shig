package redump

import (
	"errors"
	"strings"
	"testing"
)

func testDB(t *testing.T, platform, dat string) *DB {
	t.Helper()
	l, err := Parse(platform, strings.NewReader(dat))
	if err != nil {
		t.Fatal(err)
	}
	db := &DB{Lists: map[string]*List{platform: l}}
	db.build()
	return db
}

// TestSegaCodes: the discs state codes that Redump writes another way.
func TestSegaCodes(t *testing.T) {
	game := func(name, serial string) string {
		return "game (\n\tname \"" + name + "\"\n\tserial \"" + serial + "\"\n\trom ( name \"" + name + " (Track 1).bin\" size 1 crc 2 )\n)\n"
	}
	db := testDB(t, "Saturn", game("Astal (USA)", "81019")+
		game("Toshinden Remix (USA)", "81029")+game("Toshinden Remix (Europe)", "MK81029-50")+
		game("Casper (USA)", "T-12512H")+game("Casper (Europe) (En,Fr,De)", "T-12512H-50")+
		game("Creature Shock (USA)", "T-1304H"))
	// A cache saved before the codes lost their "MK".
	for i, g := range db.Lists["Saturn"].Games {
		if g.Name == "Toshinden Remix (Europe)" {
			db.Lists["Saturn"].Games[i].Codes = []string{"MK8102950"}
		}
	}
	db.build()
	for _, c := range []struct{ code, region, want string }{
		{"MK-81019", "USA", "Astal (USA)"},
		{"MK-81029V1", "USA", "Toshinden Remix (USA)"},
		{"MK-81029", "USA", "Toshinden Remix (USA)"},
		{"MK-81029", "Europe", "Toshinden Remix (Europe)"},
		{"12512H", "USA", "Casper (USA)"},
		{"T-01304H", "USA", "Creature Shock (USA)"},
		{"999999999", "USA", ""},
	} {
		name, amb, err := db.Match("Saturn", c.code, Track{Regions: []string{c.region}, Rev: -1})
		if name != c.want || len(amb) > 0 || err != nil {
			t.Errorf("%s %s: %q %v %v, want %q", c.code, c.region, name, amb, err, c.want)
		}
	}
}

// TestMatchData finds discs without a code by their data track.
func TestMatchData(t *testing.T) {
	db := testDB(t, "PC Engine CD", `game (
	name "A (Japan)"
	rom ( name "A (Japan) (Track 02).bin" size 4704 crc 0000000A )
)
game (
	name "A (Japan) (Rev 1)"
	rom ( name "A (Japan) (Rev 1) (Track 02).bin" size 4704 crc 0000000B )
)
game (
	name "B (USA)"
	rom ( name "B (USA) (Track 3).bin" size 9408 crc 0000000C )
)
`)
	sizes := map[int]int64{1: 100, 2: 4704}
	calls := 0
	track := func(crc uint32, err error) Track {
		calls = 0
		return Track{Rev: -1, Size: func(n int) (int64, bool) { s, ok := sizes[n]; return s, ok },
			CRC: func(n int) (uint32, error) { calls++; return crc, err }}
	}
	if name, err := db.MatchData("PC Engine CD", track(0xB, nil)); name != "A (Japan) (Rev 1)" || err != nil || calls != 1 {
		t.Errorf("%q %v, %d CRCs", name, err, calls)
	}
	// A translated disc keeps the size, not the CRC.
	if name, err := db.MatchData("PC Engine CD", track(0xF, nil)); name != "" || err != nil {
		t.Errorf("modified disc: %q %v", name, err)
	}
	if _, err := db.MatchData("PC Engine CD", track(0, errors.New("read"))); err == nil {
		t.Error("read error lost")
	}
	sizes[2] = 1
	if name, _ := db.MatchData("PC Engine CD", track(0xA, nil)); name != "" || calls != 0 {
		t.Errorf("unlisted size: %q, %d CRCs", name, calls)
	}
	if name, err := db.MatchData("PC Engine CD", Track{Rev: -1}); name != "" || err != nil {
		t.Errorf("no track data: %q %v", name, err)
	}
}
