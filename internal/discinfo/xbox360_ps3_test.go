package discinfo

import (
	"bytes"
	"encoding/binary"
	"slices"
	"testing"
)

// xex is the start of a default.xex with an execution info header.
func xex(id, regions uint32) []byte {
	b := make([]byte, 0x400)
	be := binary.BigEndian
	copy(b, "XEX2")
	const security, execution = 0x100, 0x300
	be.PutUint32(b[0x10:], security)
	be.PutUint32(b[0x14:], 2)
	be.PutUint32(b[0x18:], 0x00010100)
	be.PutUint32(b[0x20:], 0x00040006)
	be.PutUint32(b[0x24:], execution)
	be.PutUint32(b[execution+0x0C:], id)
	be.PutUint32(b[security+0x178:], regions)
	return b
}

func TestXEXInfo(t *testing.T) {
	for _, c := range []struct {
		id, regions uint32
		serial      string
		want        []string
	}{
		{0x4156081F, 0x000000FF, "AV-2079", []string{"USA"}},
		{0x4D5307E6, 0xFFFFFFFF, "MS-2022", []string{"USA", "Japan", "Asia", "Europe"}},
		{0x4541005B, 0x00FF0000, "EA-091", []string{"Europe"}},
		{0x00000001, 0x00000100, "", []string{"Japan"}},
	} {
		b := xex(c.id, c.regions)
		info, err := XEXInfo(bytes.NewReader(b), int64(len(b)))
		if err != nil || info.Serial != c.serial || !slices.Equal(info.Regions, c.want) {
			t.Errorf("%08X: %+v %v", c.id, info, err)
		}
	}
	bad := xex(1, 1)
	binary.BigEndian.PutUint32(bad[0x24:], 0xFFFFFFF0)
	if _, err := XEXInfo(bytes.NewReader(bad), int64(len(bad))); err == nil {
		t.Error("header outside the file")
	}
	if _, err := XEXInfo(bytes.NewReader(make([]byte, 0x400)), 0x400); err == nil {
		t.Error("not an XEX")
	}
}

func TestPS3Info(t *testing.T) {
	sfb := append([]byte(".SFB\x00\x01\x00\x00HYBRID_FLAG\x00TITLE_ID\x00"), "BLES-01017\x00"...)
	files := map[string][]byte{
		"PS3_DISC.SFB":       sfb,
		"PS3_GAME/PARAM.SFO": sfo(map[string]string{"TITLE": "Blood Stone 007", "TITLE_ID": "BLES01017"}, nil),
	}
	info, err := InfoFromISO(writeFile(t, "ps3.iso", isoTree(files, 60)))
	if err != nil || info.Platform != PS3 || info.Serial != "BLES-01017" || info.Title != "Blood Stone 007" || !slices.Equal(info.Regions, []string{"Europe"}) {
		t.Errorf("%+v %v", info, err)
	}
	// The title may be encrypted; the code never is.
	files["PS3_GAME/PARAM.SFO"] = bytes.Repeat([]byte{0xA5}, 300)
	info, _ = InfoFromISO(writeFile(t, "enc.iso", isoTree(files, 60)))
	if info.Serial != "BLES-01017" || info.Title != "" {
		t.Errorf("encrypted: %+v", info)
	}
}
