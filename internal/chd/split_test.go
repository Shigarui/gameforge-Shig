package chd

import (
	"context"
	"encoding/binary"
	"hash/crc32"
	"math/rand/v2"
	"os"
	"path/filepath"
	"testing"
)

func openTestDisc(t *testing.T, name, cue string, data []byte) *Disc {
	t.Helper()
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, name), data, 0o644)
	in := filepath.Join(dir, "disc.cue")
	os.WriteFile(in, []byte("FILE \""+name+"\" BINARY\n"+cue), 0o644)
	out := filepath.Join(dir, "disc.chd")
	if _, err := ConvertImage(context.Background(), in, out, Options{}); err != nil {
		t.Fatal(err)
	}
	d, err := OpenDisc(out)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	return d
}

// A disc made from an ISO of 2048-byte sectors has the size and CRC of the
// raw image.
func TestCookedCRC(t *testing.T) {
	rng := rand.New(rand.NewPCG(31, 32))
	var raw, iso []byte
	for i := range 4600 { // past one minute: the address is in BCD
		s := mode1Sector(rng, i+150)
		at := i + 150
		for k, n := range []int{at / 4500, at / 75 % 60, at % 75} {
			s[12+k] = byte(n/10*16 + n%10)
		}
		binary.LittleEndian.PutUint32(s[0x810:], edcUpdate(0, s[:0x810]))
		eccGenerate(s)
		raw = append(raw, s...)
		iso = append(iso, s[16:16+2048]...)
	}
	d := openTestDisc(t, "disc.iso", " TRACK 01 MODE1/2048\n  INDEX 01 00:00:00\n", iso)
	size, _ := d.Size(1)
	crc, err := d.CRC(context.Background(), 1, nil)
	if size != int64(len(raw)) || crc != crc32.ChecksumIEEE(raw) || err != nil {
		t.Errorf("size %d, CRC %08X, %v", size, crc, err)
	}
}

// A single-file image without gaps in its CUE sheet has the data track of
// the one-file-per-track image: 225 frames from before it, and 150 fewer
// at its end, with or without an INDEX 00 there.
func TestSplitCRC(t *testing.T) {
	rng := rand.New(rand.NewPCG(33, 34))
	img := randomBytes(rng, 1501*SectorSize)
	want := img[(601-225)*SectorSize : (1201-150)*SectorSize]
	head := " TRACK 01 AUDIO\n  INDEX 01 00:00:00\n TRACK 02 MODE1/2352\n  INDEX 01 00:08:01\n TRACK 03 AUDIO\n"
	for _, gap := range []string{"", "  INDEX 00 00:14:01\n"} {
		d := openTestDisc(t, "disc.img", head+gap+"  INDEX 01 00:16:01\n", img)
		size, ok := d.SplitSize(2)
		crc, err := d.SplitCRC(context.Background(), 2, nil)
		if !ok || size != int64(len(want)) || crc != crc32.ChecksumIEEE(want) || err != nil {
			t.Errorf("gap %q: size %d (want %d), CRC %08X, %v", gap, size, len(want), crc, err)
		}
		for _, n := range []int{0, 1, 3, 4} {
			if _, ok := d.SplitSize(n); ok {
				t.Errorf("track %d has another cut", n)
			}
		}
	}
}
