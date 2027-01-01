// Package rartest builds small RAR files for the tests: files stored without
// compression, which is all the tests need and all that anyone but WinRAR
// may write.
package rartest

import (
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// File is a file of the archive.
type File struct {
	Name string
	Data []byte
}

// When is the modification time of every file.
var When = time.Date(1996, 6, 23, 10, 0, 0, 0, time.UTC)

const signature = "Rar!\x1a\x07\x01\x00"

func vint(v ...uint64) []byte {
	var b []byte
	for _, n := range v {
		b = binary.AppendUvarint(b, n)
	}
	return b
}

func block(body []byte) []byte {
	b := append(vint(uint64(len(body))), body...)
	return append(binary.LittleEndian.AppendUint32(nil, crc32.ChecksumIEEE(b)), b...)
}

// file is a file block holding data, a piece of f from the start or not, up
// to its end or not.
func file(f File, data []byte, first, last bool) []byte {
	flags, sum := uint64(2), crc32.ChecksumIEEE(f.Data)
	if !first {
		flags |= 8
	}
	if !last {
		flags |= 16
		sum = crc32.ChecksumIEEE(data)
	}
	b := vint(2, flags, uint64(len(data)), 2|4, uint64(len(f.Data)), 0x20)
	b = binary.LittleEndian.AppendUint32(b, uint32(When.Unix()))
	b = binary.LittleEndian.AppendUint32(b, sum)
	b = append(b, vint(0, 0, uint64(len(f.Name)))...)
	return append(block(append(b, f.Name...)), data...)
}

// Write writes a RAR 5 archive.
func Write(t testing.TB, path string, files ...File) {
	t.Helper()
	b := append([]byte(signature), block(vint(1, 0, 0))...)
	for _, f := range files {
		b = append(b, file(f, f.Data, true, true)...)
	}
	write(t, path, append(b, block(vint(5, 0, 0))...))
}

// WriteParts writes a RAR 5 archive of one file in n parts,
// dir/stem.part1.rar and so on, and returns their paths.
func WriteParts(t testing.TB, dir, stem string, f File, n int) []string {
	t.Helper()
	var paths []string
	for i := range n {
		data := f.Data[len(f.Data)*i/n : len(f.Data)*(i+1)/n]
		first, last := i == 0, i == n-1
		b := []byte(signature)
		if first {
			b = append(b, block(vint(1, 0, 1))...)
		} else {
			b = append(b, block(vint(1, 0, 1|2, uint64(i)))...)
		}
		b = append(b, file(f, data, first, last)...)
		end := uint64(1)
		if last {
			end = 0
		}
		paths = append(paths, filepath.Join(dir, fmt.Sprintf("%s.part%d.rar", stem, i+1)))
		write(t, paths[i], append(b, block(vint(5, 0, end))...))
	}
	return paths
}

// WriteEncrypted writes an archive that needs a password even for its list
// of files.
func WriteEncrypted(t testing.TB, path string) {
	t.Helper()
	b := append(vint(4, 0, 0, 0), 15)
	write(t, path, append([]byte(signature), block(append(b, make([]byte, 16)...))...))
}

// WriteOld writes an archive as RAR 2 did, without a mark at its end.
func WriteOld(t testing.TB, path string, f File) {
	t.Helper()
	le := binary.LittleEndian
	head := func(kind byte, flags uint16, rest []byte) []byte {
		b := le.AppendUint16([]byte{kind}, flags)
		b = append(le.AppendUint16(b, uint16(7+len(rest))), rest...)
		return append(le.AppendUint16(nil, uint16(crc32.ChecksumIEEE(b))), b...)
	}
	b := append([]byte("Rar!\x1a\x07\x00"), head(0x73, 0, make([]byte, 6))...)
	h := le.AppendUint32(nil, uint32(len(f.Data)))
	h = append(le.AppendUint32(h, uint32(len(f.Data))), 2)
	h = le.AppendUint32(h, crc32.ChecksumIEEE(f.Data))
	h = append(le.AppendUint32(h, 0x20d75000), 20, 0x30)
	h = le.AppendUint16(h, uint16(len(f.Name)))
	h = append(le.AppendUint32(h, 0x20), f.Name...)
	b = append(append(b, head(0x74, 0x8000, h)...), f.Data...)
	write(t, path, b)
}

func write(t testing.TB, path string, b []byte) {
	t.Helper()
	if err := os.WriteFile(path, b, 0o644); err != nil {
		t.Fatal(err)
	}
}
