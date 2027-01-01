// Package discinfo tells which console a disc image is for, from the
// marks each platform leaves on its discs: the Sega and 3DO headers in the
// first sector, and the ISO 9660 files of PlayStation, PSP and Neo Geo CD
// discs.
package discinfo

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"strings"
)

// Platforms.
const (
	PS1       = "PS1"
	PS2       = "PS2"
	PSP       = "PSP"
	Saturn    = "Saturn"
	SegaCD    = "Sega CD"
	Dreamcast = "Dreamcast"
	PCEngine  = "PC Engine CD"
	NeoGeoCD  = "Neo Geo CD"
	ThreeDO   = "3DO"
	GameCube  = "GameCube"
	Wii       = "Wii"
	PS3       = "PS3"
	CDi       = "CD-i"
	CD32      = "Amiga CD32"
	AudioCD   = "Audio CD"
)

// MaxCDSize is the size of an 80-minute CD of 2048-byte sectors: ISO
// images up to this size are CD games, larger ones DVDs.
const MaxCDSize = 360000 * 2048

// sectorReader returns the 2048 user data bytes of a sector.
type sectorReader func(lba int) ([]byte, error)

// FromISO detects the platform of a 2048-byte sector image. cd tells
// whether it should become a CD CHD (CD games) rather than a DVD CHD.
func FromISO(path string) (platform string, cd bool, err error) {
	f, err := os.Open(path)
	if err != nil {
		return "", false, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return "", false, err
	}
	head := make([]byte, 0x20)
	if _, err := f.ReadAt(head, 0); err == nil {
		switch {
		case binary.BigEndian.Uint32(head[0x1c:]) == 0xc2339f3d:
			return GameCube, false, nil
		case binary.BigEndian.Uint32(head[0x18:]) == 0x5d1c9ea3:
			return Wii, false, nil
		}
	}
	read := func(lba int) ([]byte, error) {
		b := make([]byte, 2048)
		_, err := f.ReadAt(b, int64(lba)*2048)
		return b, err
	}
	platform = detect(read)
	switch platform {
	case PSP, PS3:
		return platform, false, nil
	case PS1:
		return platform, true, nil
	}
	return platform, st.Size() <= MaxCDSize, nil
}

// Detect tells the platform of a disc from its 2048-byte sectors, read by
// read (for example from a compressed image).
func Detect(read func(lba int) ([]byte, error)) string { return detect(read) }

// FromPrefix detects the platform of a CD image or ISO from its first
// bytes alone, without a CUE sheet: b is the start of a file of 2352-byte
// or 2048-byte sectors, which may begin with audio or a pregap. It returns
// "" if b holds no marks of a console, or ends before them.
func FromPrefix(b []byte) string {
	if len(b) >= 0x20 { // the magic words of Nintendo's discs
		switch {
		case binary.BigEndian.Uint32(b[0x1c:]) == 0xc2339f3d:
			return GameCube
		case binary.BigEndian.Uint32(b[0x18:]) == 0x5d1c9ea3:
			return Wii
		}
	}
	sync := []byte("\x00\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\x00")
	size := 2048
	for off := 0; off+2352 <= len(b); off += 2352 {
		if bytes.HasPrefix(b[off:], sync) {
			size = 2352
			break
		}
	}
	sector := func(n int) []byte { // user data, or nil
		if n < 0 || (n+1)*size > len(b) {
			return nil
		}
		s := b[n*size : (n+1)*size]
		if size == 2048 {
			return s
		}
		switch {
		case !bytes.HasPrefix(s, sync):
			return nil
		case s[15] == 2:
			return s[24 : 24+2048]
		}
		return s[16 : 16+2048]
	}
	for n := 0; (n+1)*size <= len(b); n++ {
		s := sector(n)
		start := n
		switch {
		case s == nil:
			continue
		case bytes.Contains(s[:256], []byte("PC Engine CD-ROM SYSTEM")):
			return PCEngine
		case bytes.HasPrefix(s, []byte("\x01CD001")), bytes.HasPrefix(s, []byte("\x01CD-I ")):
			start = n - 16
		case !bytes.HasPrefix(s, []byte("SEGA")) && !bytes.HasPrefix(s, []byte("\x01ZZZZZ")):
			continue
		}
		p := detect(func(lba int) ([]byte, error) {
			if d := sector(start + lba); d != nil {
				return d, nil
			}
			return nil, io.ErrUnexpectedEOF
		})
		if p != "" {
			return p
		}
	}
	return ""
}

func detect(read sectorReader) string {
	if s0, err := read(0); err == nil {
		switch {
		case bytes.HasPrefix(s0, []byte("SEGADISCSYSTEM")), bytes.HasPrefix(s0, []byte("SEGABOOTDISC")):
			return SegaCD
		case bytes.HasPrefix(s0, []byte("SEGA SEGASATURN")):
			return Saturn
		case bytes.HasPrefix(s0, []byte("SEGA SEGAKATANA")):
			return Dreamcast
		case s0[0] == 0x01 && bytes.Equal(s0[1:6], []byte{0x5a, 0x5a, 0x5a, 0x5a, 0x5a}) && s0[6] == 0x01:
			return ThreeDO
		}
	}
	pvd, err := read(16)
	if err != nil {
		return ""
	}
	if string(pvd[1:6]) == "CD-I " { // a CD-i disc has no ISO 9660 volume
		return CDi
	}
	root, err := rootDir(read)
	if err != nil {
		return ""
	}
	if e, ok := root["SYSTEM.CNF"]; ok {
		cnf, err := readFile(read, e)
		if err == nil {
			txt := strings.ToUpper(string(cnf))
			if strings.Contains(txt, "BOOT2") {
				return PS2
			}
			if strings.Contains(txt, "BOOT") {
				return PS1
			}
		}
	}
	if _, ok := root["UMD_DATA.BIN"]; ok {
		return PSP
	}
	if _, ok := root["PSP_GAME"]; ok {
		return PSP
	}
	if _, ok := root["IPL.TXT"]; ok {
		return NeoGeoCD
	}
	if _, ok := root["PS3_DISC.SFB"]; ok {
		return PS3
	}
	system := string(pvd[8:40])
	if strings.HasPrefix(system, "CD-RTOS") { // a bridge disc, read by a CD-i too
		return CDi
	}
	// CD32 and CDTV discs carry a trademark file, or boot as an Amiga disk.
	if strings.HasPrefix(system, "CDTV") {
		return CD32
	}
	for _, name := range []string{"CD32.TM", "CDTV.TM"} {
		if _, ok := root[name]; ok {
			return CD32
		}
	}
	if s, ok := root["S"]; ok {
		if dir, err := listDir(read, s); err == nil {
			if _, ok := dir["STARTUP-SEQUENCE"]; ok {
				return CD32
			}
		}
	}
	return ""
}

type extent struct{ lba, size int }

// rootDir lists the root directory of an ISO 9660 volume, by upper-case
// name without version.
func rootDir(read sectorReader) (map[string]extent, error) {
	pvd, err := read(16)
	if err != nil {
		return nil, err
	}
	if pvd[0] != 1 || string(pvd[1:6]) != "CD001" {
		return nil, errors.New("no ISO 9660 volume")
	}
	rec := pvd[156:]
	root := extent{int(binary.LittleEndian.Uint32(rec[2:])), int(binary.LittleEndian.Uint32(rec[10:]))}
	return listDir(read, root)
}

func readFile(read sectorReader, e extent) ([]byte, error) {
	if e.size > 64<<10 {
		e.size = 64 << 10
	}
	var out []byte
	for s := 0; len(out) < e.size; s++ {
		b, err := read(e.lba + s)
		if err != nil && !errors.Is(err, io.EOF) {
			return nil, err
		}
		out = append(out, b...)
	}
	return out[:e.size], nil
}
