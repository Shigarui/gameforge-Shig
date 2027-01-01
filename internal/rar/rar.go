// Package rar reads RAR archives (versions 1.5 to 7), also in several parts,
// through nwaples/rardecode. It has no writer: the format's license allows
// only WinRAR to create them.
package rar

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"

	"github.com/nwaples/rardecode/v2"

	"romsmith/internal/sevenzip"
)

// ErrEncrypted is returned for archives that need a password.
var ErrEncrypted = errors.New("password-protected RAR")

// maxDictionary is the most memory a file may ask for. WinRAR's largest
// choice for ordinary archives is 1 GB.
const maxDictionary = 1 << 30

var partName = regexp.MustCompile(`(?i)\.part(\d+)\.rar$`)

// LaterPart tells, by its name, whether a file is the second or a later
// part of an archive (game.part2.rar), which is read through the first.
func LaterPart(name string) bool {
	m := partName.FindStringSubmatch(name)
	if m == nil {
		return false
	}
	n, err := strconv.Atoi(m[1])
	return err != nil || n > 1
}

// Stem is an archive's name without its extension: "game" for game.rar and
// for game.part1.rar.
func Stem(name string) string {
	if loc := partName.FindStringIndex(name); loc != nil {
		return name[:loc[0]]
	}
	return name[:len(name)-len(filepath.Ext(name))]
}

// volumes opens the parts of an archive for the decoder and keeps their
// names. An archive that is not in parts gets none but itself: the decoder
// would otherwise take "Game 2.rar" for a part of an old "Game 1.rar",
// which has no mark at its end.
type volumes struct {
	multi  bool
	opened []string
}

func (v *volumes) Open(name string) (fs.File, error) {
	if len(v.opened) > 0 && !v.multi {
		return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrNotExist}
	}
	f, err := os.Open(name)
	if err != nil {
		return nil, err
	}
	if !slices.Contains(v.opened, name) {
		v.opened = append(v.opened, name)
	}
	return f, nil
}

// isVolume reads from the archive's header whether it is in several parts.
func isVolume(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	b := make([]byte, 64)
	n, _ := io.ReadFull(f, b)
	b = b[:n]
	if h, ok := bytes.CutPrefix(b, []byte("Rar!\x1a\x07\x00")); ok { // version 4 and older
		return len(h) >= 5 && h[2] == 0x73 && h[3]&1 != 0
	}
	h, ok := bytes.CutPrefix(b, []byte("Rar!\x1a\x07\x01\x00"))
	if !ok || len(h) < 4 {
		return false
	}
	h = h[4:] // the header's CRC
	num := func() uint64 {
		var v uint64
		for shift := 0; len(h) > 0 && shift < 64; shift += 7 {
			c := h[0]
			h = h[1:]
			v |= uint64(c&0x7f) << shift
			if c&0x80 == 0 {
				break
			}
		}
		return v
	}
	num() // header size
	if num() != 1 {
		return false
	}
	if num()&1 != 0 {
		num() // size of the extra area
	}
	return num()&1 != 0
}

// Reader reads the files of an archive in order: Next goes to the next one,
// Read reads it. The end of each file is reached only if its checksum is right.
type Reader struct {
	rc   *rardecode.ReadCloser
	vols *volumes
	seen map[string]bool
}

// Open opens the archive at path, the first part if there are several.
func Open(path string) (r *Reader, err error) {
	defer guard(&err)
	vols := &volumes{multi: isVolume(path)}
	rc, err := rardecode.OpenReader(path, rardecode.FileSystem(vols), rardecode.MaxDictionarySize(maxDictionary))
	if err != nil {
		return nil, readError(err)
	}
	return &Reader{rc: rc, vols: vols, seen: map[string]bool{}}, nil
}

// guard turns a panic on a damaged archive into an error.
func guard(err *error) {
	if p := recover(); p != nil {
		*err = fmt.Errorf("damaged RAR: %v", p)
	}
}

func readError(err error) error {
	if errors.Is(err, rardecode.ErrArchiveEncrypted) || errors.Is(err, rardecode.ErrArchivedFileEncrypted) {
		return ErrEncrypted
	}
	return err
}

// Next goes to the next file or folder; io.EOF is the end of the archive.
// Entries that stand for data elsewhere (links, identical files stored once)
// are refused, since leaving them out could lose a file.
func (r *Reader) Next() (e sevenzip.Entry, err error) {
	defer guard(&err)
	h, err := r.rc.Next()
	if err != nil {
		return e, readError(err)
	}
	e = sevenzip.Entry{Name: h.Name, Size: h.UnPackedSize, Modified: h.ModificationTime, Dir: h.IsDir}
	switch {
	case h.Encrypted || h.HeaderEncrypted:
		return e, ErrEncrypted
	case h.IsDir:
		e.Size = 0
		return e, nil
	case h.LinkType != rardecode.LinkTypeNone || h.Mode()&fs.ModeSymlink != 0:
		return e, fmt.Errorf("%s: links in a RAR are not supported", h.Name)
	case h.UnKnownSize:
		return e, fmt.Errorf("%s: the RAR does not state the file's size", h.Name)
	case r.seen[h.Name]:
		return e, fmt.Errorf("%s: twice in the RAR", h.Name)
	}
	r.seen[h.Name] = true
	return e, nil
}

func (r *Reader) Read(p []byte) (n int, err error) {
	defer guard(&err)
	n, err = r.rc.Read(p)
	if err != nil && err != io.EOF {
		err = readError(err)
	}
	return n, err
}

func (r *Reader) Close() error { return r.rc.Close() }

// walk reads the headers of the whole archive.
func walk(path string) ([]sevenzip.Entry, []string, error) {
	r, err := Open(path)
	if err != nil {
		return nil, nil, err
	}
	defer r.Close()
	var out []sevenzip.Entry
	for {
		e, err := r.Next()
		if err == io.EOF {
			return out, r.vols.opened, nil
		}
		if err != nil {
			return nil, nil, err
		}
		out = append(out, e)
	}
}

// List returns the files of the archive, without decompressing them. The
// CRC is left at 0: the decoder checks it, but does not tell it.
func List(path string) ([]sevenzip.Entry, error) {
	entries, _, err := walk(path)
	return entries, err
}

// Parts returns the files the archive is made of, path first.
func Parts(path string) ([]string, error) {
	_, parts, err := walk(path)
	return parts, err
}

// Extract writes the files to the writers want returns for them, as
// sevenzip.Extract does: want is not asked for empty files, and a nil writer
// skips the file. The entries of the files written carry their CRC.
func Extract(ctx context.Context, path string, want func(name string, size int64) io.Writer, progress func(done, total int64)) ([]sevenzip.Entry, error) {
	entries, err := List(path)
	if err != nil {
		return nil, err
	}
	var total, done int64
	for _, e := range entries {
		total += e.Size
	}
	r, err := Open(path)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	buf := make([]byte, 1<<20)
	for i := range entries {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		e, err := r.Next()
		if err != nil {
			return nil, err
		}
		if e.Size == 0 {
			continue
		}
		start := done
		if out := want(e.Name, e.Size); out != nil {
			h := crc32.NewIEEE()
			for {
				if err := ctx.Err(); err != nil {
					return nil, err
				}
				n, rerr := r.Read(buf)
				h.Write(buf[:n])
				if _, err := out.Write(buf[:n]); err != nil {
					return nil, err
				}
				done += int64(n)
				if progress != nil {
					progress(done, total)
				}
				if rerr == io.EOF {
					break
				}
				if rerr != nil {
					return nil, fmt.Errorf("%s: %w", e.Name, rerr)
				}
			}
			if done-start != e.Size {
				return nil, fmt.Errorf("%s: %w", e.Name, io.ErrUnexpectedEOF)
			}
			entries[i].CRC = h.Sum32()
		}
		done = start + e.Size
		if progress != nil {
			progress(done, total)
		}
	}
	return entries, nil
}
