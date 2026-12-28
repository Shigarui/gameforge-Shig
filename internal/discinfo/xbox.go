package discinfo

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode/utf16"

	"romsmith/internal/xiso"
)

// Xbox platforms.
const (
	Xbox    = "Xbox"
	Xbox360 = "Xbox 360"
)

// InfoFromXbox reads the game information of an Xbox or Xbox 360 disc
// image (a disc dump or an XISO). For an Xbox game it comes from the
// certificate of default.xbe; for an Xbox 360 game, from the headers of
// default.xex, which do not have the title.
func InfoFromXbox(path string) (Info, error) {
	im, err := xiso.Open(path)
	if err != nil {
		return Info{}, err
	}
	defer im.Close()
	if im.Xbox360 {
		r, size, ok := im.RootFile("default.xex")
		if !ok {
			return Info{Platform: Xbox360}, nil
		}
		info, err := XEXInfo(r, size)
		info.Platform = Xbox360
		return info, err
	}
	r, size, ok := im.RootFile("default.xbe")
	if !ok {
		return Info{Platform: Xbox}, nil
	}
	info, err := XBEInfo(r, size)
	info.Platform = Xbox
	return info, err
}

// XBEInfo reads the certificate of an Xbox executable: the title ID as
// the product code (publisher letters and number, e.g. EA-091), the title
// (often shortened, sometimes empty) and the regions it runs in.
func XBEInfo(r io.ReaderAt, size int64) (Info, error) {
	le := binary.LittleEndian
	hdr := make([]byte, 0x120)
	if _, err := r.ReadAt(hdr, 0); err != nil {
		return Info{}, err
	}
	if string(hdr[:4]) != "XBEH" {
		return Info{}, errors.New("not an XBE")
	}
	at := int64(le.Uint32(hdr[0x118:])) - int64(le.Uint32(hdr[0x104:]))
	cert := make([]byte, 0xB0)
	if at < 0 || at+int64(len(cert)) > size {
		return Info{}, errors.New("invalid XBE certificate address")
	}
	if _, err := r.ReadAt(cert, at); err != nil {
		return Info{}, err
	}
	var info Info
	info.Serial = titleCode(le.Uint32(cert[8:]))
	name := make([]uint16, 40)
	for i := range name {
		name[i] = le.Uint16(cert[0x0C+2*i:])
	}
	for i, c := range name {
		if c == 0 {
			name = name[:i]
			break
		}
	}
	info.Title = strings.TrimSpace(string(utf16.Decode(name)))
	regions := le.Uint32(cert[0xA0:])
	for _, r := range []struct {
		flag uint32
		name string
	}{{1, "USA"}, {2, "Japan"}, {4, "Europe"}} {
		if regions&r.flag != 0 {
			info.Regions = append(info.Regions, r.name)
		}
	}
	return info, nil
}

// titleCode is the product code of a title ID: the publisher's letters and
// a number.
func titleCode(id uint32) string {
	pub := []byte{byte(id >> 24), byte(id >> 16)}
	if !isCodeChar(pub[0]) || !isCodeChar(pub[1]) {
		return ""
	}
	return fmt.Sprintf("%s-%03d", pub, id&0xffff)
}

// XEXInfo reads the headers of an Xbox 360 executable: the title ID as the
// product code (e.g. AV-2079) and the regions it runs in.
func XEXInfo(r io.ReaderAt, size int64) (Info, error) {
	be := binary.BigEndian
	hdr := make([]byte, 0x18)
	if _, err := r.ReadAt(hdr, 0); err != nil {
		return Info{}, err
	}
	if string(hdr[:4]) != "XEX2" {
		return Info{}, errors.New("not an XEX")
	}
	field := func(at int64) (uint32, error) {
		if at < 0 || at+4 > size {
			return 0, errors.New("invalid XEX header address")
		}
		b := make([]byte, 4)
		_, err := r.ReadAt(b, at)
		return be.Uint32(b), err
	}
	const executionInfo = 0x00040006 // the optional header with the title ID
	var info Info
	for i := range int64(min(be.Uint32(hdr[0x14:]), 256)) {
		key, err := field(0x18 + 8*i)
		if err != nil {
			return info, err
		}
		if key != executionInfo {
			continue
		}
		at, err := field(0x18 + 8*i + 4)
		if err != nil {
			return info, err
		}
		id, err := field(int64(at) + 0x0C)
		if err != nil {
			return info, err
		}
		info.Serial = titleCode(id)
		break
	}
	regions, err := field(int64(be.Uint32(hdr[0x10:])) + 0x178)
	if err != nil {
		return info, nil // the code is enough
	}
	for _, r := range []struct {
		mask uint32
		name string
	}{{0x000000FF, "USA"}, {0x00000100, "Japan"}, {0x0000FE00, "Asia"}, {0x00FF0000, "Europe"}} {
		if regions&r.mask != 0 {
			info.Regions = append(info.Regions, r.name)
		}
	}
	return info, nil
}

func isCodeChar(c byte) bool { return c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' }
