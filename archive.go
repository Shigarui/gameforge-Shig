package main

import (
	"context"
	"errors"
	"io"
	"os"

	"romsmith/internal/i18n"
	"romsmith/internal/rar"
	"romsmith/internal/sevenzip"
)

// The archives the app reads: ZIP (see openZip), 7z and RAR. RAR is only
// read: it is converted from, never written.

// isArchive reports whether a file is a ZIP, a 7z or a RAR.
func isArchive(path string) bool { return isSetArchive(path) || isRAR(path) }

func isRAR(path string) bool { return hasExt(path, []string{".rar"}) }

// listArchive lists the files of a 7z or RAR from its headers.
func listArchive(path string) ([]sevenzip.Entry, error) {
	if !isRAR(path) {
		return sevenzip.List(path)
	}
	entries, err := rar.List(path)
	return entries, rarError(err)
}

// extractArchive unpacks a 7z or RAR to the writers want returns: see
// sevenzip.Extract.
func extractArchive(ctx context.Context, path string, want func(name string, size int64) io.Writer, progress func(done, total int64)) ([]sevenzip.Entry, error) {
	if !isRAR(path) {
		return sevenzip.Extract(ctx, path, want, progress)
	}
	entries, err := rar.Extract(ctx, path, want, progress)
	if ctx.Err() == nil {
		err = rarError(err)
	}
	return entries, err
}

func rarError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, rar.ErrEncrypted):
		return i18n.Errorf("sz.rar_encrypted")
	}
	return i18n.Errorf("sz.bad_rar", err)
}

// fileParts lists the files an item is made of: the parts of a RAR
// (game.part1.rar, game.part2.rar… or game.rar, game.r00…), else the file.
func fileParts(path string) []string {
	if isRAR(path) {
		if parts, err := rar.Parts(path); err == nil {
			return parts
		}
	}
	return []string{path}
}

// filesSize is the size of files together.
func filesSize(paths []string) int64 {
	var size int64
	for _, p := range paths {
		if st, err := os.Stat(p); err == nil {
			size += st.Size()
		}
	}
	return size
}

// rarSources are the files of a RAR for sevenzip.Write, which opens them in
// order: a single reader goes through the archive once, as a solid one
// cannot be read from the middle. The caller closes it.
func rarSources(path string) (*rar.Reader, []sevenzip.Source, error) {
	entries, err := listArchive(path)
	if err != nil {
		return nil, nil, err
	}
	r, err := rar.Open(path)
	if err != nil {
		return nil, nil, rarError(err)
	}
	var srcs []sevenzip.Source
	for _, e := range entries {
		if e.Dir {
			continue
		}
		srcs = append(srcs, sevenzip.Source{Name: e.Name, Size: e.Size, Modified: e.Modified, Open: func() (io.ReadCloser, error) {
			for {
				got, err := r.Next()
				if err == io.EOF {
					err = io.ErrUnexpectedEOF
				}
				if err != nil {
					return nil, rarError(err)
				}
				if got.Name == e.Name && !got.Dir {
					return io.NopCloser(r), nil
				}
			}
		}})
	}
	return r, srcs, nil
}
