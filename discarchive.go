package main

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"romsmith/internal/chd"
	"romsmith/internal/discinfo"
	"romsmith/internal/i18n"
	"romsmith/internal/rar"
	"romsmith/internal/xiso"
)

// The Discs tab also reads disc images that need no unpacking by hand:
// raw images compressed with ECM (game.bin.ecm, with or without a CUE
// sheet), Nero's NRG and DiscJuggler's CDI images, and ZIP, 7z and RAR
// files holding a disc image, which are unpacked into a temporary folder for the
// conversion and removed afterwards.

// discImageExts are the extensions of the disc images looked for inside a
// ZIP, 7z or RAR, in order of preference: a CUE or GDI sheet first, since it
// names the other files.
var discImageExts = []string{".cue", ".gdi", ".cdi", ".nrg", ".iso", ".gcm", ".ecm"}

// isCDImage reports whether a file is read through its tracks: a CUE
// sheet, a GDI file, an NRG or CDI image, or an ECM file.
func isCDImage(p string) bool { return hasExt(p, chd.ImageExts) }

// discStem is a disc image's name without its extension (and without the
// .ecm of game.bin.ecm, or the .part1 of game.part1.rar).
func discStem(p string) string {
	name := filepath.Base(p)
	if isRAR(name) {
		return rar.Stem(name)
	}
	if hasExt(name, []string{".ecm"}) {
		name = strings.TrimSuffix(name, filepath.Ext(name))
	}
	return strings.TrimSuffix(name, filepath.Ext(name))
}

// ecmListed tells whether an ECM file is listed by itself: not when a CUE
// sheet in its folder names it (game.cue naming game.bin for game.bin.ecm),
// since the sheet is listed instead.
func ecmListed(p string) bool {
	inner := strings.TrimSuffix(filepath.Base(p), filepath.Ext(p))
	sheets, _ := filepath.Glob(filepath.Join(filepath.Dir(p), "*.cue"))
	for _, s := range sheets {
		if b, err := os.ReadFile(s); err == nil && len(b) < 1<<20 && strings.Contains(strings.ToLower(string(b)), strings.ToLower(inner)) {
			return false
		}
	}
	return true
}

// archiveEntry is a file inside a ZIP, 7z or RAR.
type archiveEntry struct {
	name string
	size int64
}

// archiveEntries lists the files of a ZIP, 7z or RAR.
func archiveEntries(p string) ([]archiveEntry, error) {
	var out []archiveEntry
	if hasExt(p, []string{".zip"}) {
		zr, files, err := openZip(p)
		if err != nil {
			return nil, err
		}
		zr.Close()
		for _, f := range files {
			out = append(out, archiveEntry{f.Name, int64(f.UncompressedSize64)})
		}
		return out, nil
	}
	entries, err := listArchive(p)
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		if !e.Dir {
			out = append(out, archiveEntry{e.Name, e.Size})
		}
	}
	return out, nil
}

// archiveDisc finds the disc image inside a ZIP, 7z or RAR: its name, the
// number of files and their total size. It returns "" if there is none.
func archiveDisc(p string) (string, int, int64) {
	entries, err := archiveEntries(p)
	if err != nil {
		return "", 0, 0
	}
	var size int64
	for _, e := range entries {
		size += e.size
	}
	names := make([]string, len(entries))
	for i, e := range entries {
		names[i] = e.name
	}
	return discImageIn(names), len(entries), size
}

// discImageIn is the disc image among the names of an archive's files, or "".
func discImageIn(names []string) string {
	for _, ext := range discImageExts {
		for _, n := range names {
			if hasExt(n, []string{ext}) {
				return n
			}
		}
	}
	return ""
}

// findArchiveConsole shows the console of the disc image in a ZIP, 7z or RAR,
// read in the background the first time, as the archive has to be
// decompressed up to the disc's data.
func findArchiveConsole(it *convItem) {
	if it.disc != "" {
		it.platform = it.disc
		return
	}
	it.later = func() func() {
		p := archiveConsole(it.path)
		if p == "" {
			return nil
		}
		return func() { it.disc, it.platform = p, p }
	}
}

// probeLimit is how much of an archive is decompressed to find its disc's
// console: a PC Engine CD starts with a minute of audio (8 MB) or so.
const probeLimit = 64 << 20

var errProbed = errors.New("probed")

// consoleProbe looks for a console's marks at the start of the files
// written to it, checking more of them as they come. Writes fail with
// errProbed once the console is found or probeLimit is reached.
type consoleProbe struct {
	buf     []byte // the current file, from its start
	next    int    // size of buf to check at
	seen    int
	console string
}

func (p *consoleProbe) Write(b []byte) (int, error) {
	p.buf = append(p.buf, b...)
	p.seen += len(b)
	if len(p.buf) >= p.next {
		p.console = discinfo.FromPrefix(p.buf)
		p.next = 2 * len(p.buf)
	}
	if p.console != "" || p.seen >= probeLimit {
		return 0, errProbed
	}
	return len(b), nil
}

// end checks what is left of the current file and gets ready for another.
func (p *consoleProbe) end() {
	if p.console == "" {
		p.console = discinfo.FromPrefix(p.buf)
	}
	p.buf, p.next = p.buf[:0], 4<<20
}

// archiveConsole reads the console of the disc image in a ZIP, 7z or RAR from
// the start of its image files, or returns "".
func archiveConsole(path string) string {
	p := &consoleProbe{next: 4 << 20}
	image := func(name string) bool { return hasExt(name, []string{".bin", ".img", ".iso", ".gcm"}) }
	if hasExt(path, []string{".zip"}) {
		zr, files, err := openZip(path)
		if err != nil {
			return ""
		}
		defer zr.Close()
		for _, f := range files {
			if !image(f.Name) {
				continue
			}
			r, err := f.Open()
			if err != nil {
				return ""
			}
			_, err = io.Copy(p, r)
			r.Close()
			p.end()
			if err != nil || p.console != "" {
				break
			}
		}
		return p.console
	}
	// Cancelled if other files of the archive come first and are large.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	extractArchive(ctx, path, func(name string, _ int64) io.Writer {
		p.end()
		if p.console != "" {
			cancel()
		}
		if !image(name) {
			return nil
		}
		return p
	}, func(done, _ int64) {
		if done > 2*probeLimit {
			cancel()
		}
	})
	p.end()
	return p.console
}

// describeDiscArchive tells what disc image a ZIP, 7z or RAR holds.
func describeDiscArchive(it *convItem) {
	inner, n, size := archiveDisc(it.path)
	if inner == "" {
		it.detail = msg("chd.row_archive_none")
		return
	}
	it.ok, it.kind, it.size = true, "archive", size
	it.platform = map[string]string{".zip": "ZIP", ".7z": "7z", ".rar": "RAR"}[extOf(it.path)]
	findArchiveConsole(it)
	if read := it.later; it.disc == "" && read != nil {
		// What the disc becomes depends on its console: tell it again then.
		it.later = func() func() {
			apply := read()
			if apply == nil {
				return nil
			}
			return func() {
				apply()
				describeDisc(it)
			}
		}
	}
	if it.disc == discinfo.Wii && wiiKeys == nil {
		it.ok, it.detail = false, msg("rvz.need_key")
		return
	}
	it.detail = msg("chd.row_archive", path.Base(inner), n-1, humanSize(size), strings.ToUpper(archiveTarget(inner, it.disc)))
}

// archiveTarget is the format, as an extension without the dot, that the
// disc image inner of an archive becomes, given its console ("" if unknown).
func archiveTarget(inner, console string) string {
	switch {
	case console == discinfo.GameCube || console == discinfo.Wii:
		return "rvz"
	case hasExt(inner, []string{".iso"}) && isoTarget != "":
		return isoTarget
	}
	return "chd"
}

// archiveOutName is the name of what an archive of a disc becomes. The
// console is read here if the list has not told it yet.
func archiveOutName(it *convItem) string {
	inner, _, _ := archiveDisc(it.path)
	console := it.disc
	if console == "" && hasExt(inner, []string{".iso", ".gcm"}) {
		console = archiveConsole(it.path)
	}
	return discStem(it.path) + "." + archiveTarget(inner, console)
}

// unpackPrefix starts the name of the folder a ZIP, 7z or RAR is unpacked into.
// It holds no app name, so it outlives a rename.
const unpackPrefix = ".disc-unpack-"

// oldUnpackPrefix is the one versions up to 2.24.3 used; their folders are
// removed too.
const oldUnpackPrefix = ".gameforge-"

// removeStaleTemp removes the unpack folders that an earlier run left in
// dir (after a crash, or when a file in it could not be removed). Only
// folders a day old: a newer one may belong to a conversion still running.
func removeStaleTemp(dir string) {
	old, _ := filepath.Glob(filepath.Join(dir, unpackPrefix+"*"))
	older, _ := filepath.Glob(filepath.Join(dir, oldUnpackPrefix+"*"))
	for _, p := range append(old, older...) {
		if st, err := os.Stat(p); err == nil && st.IsDir() && time.Since(st.ModTime()) > 24*time.Hour {
			os.RemoveAll(p)
		}
	}
}

// convertDiscArchive unpacks a ZIP, 7z or RAR into a temporary folder next to
// the output, converts the disc image inside, and removes the folder.
func convertDiscArchive(ctx context.Context, u *ui, it *convItem, out string, verify bool,
	progress func(bool, int64, int64)) (int64, int64, error) {
	inner, _, _ := archiveDisc(it.path)
	if inner == "" {
		return 0, 0, errors.New(T("chd.row_archive_none"))
	}
	removeStaleTemp(filepath.Dir(out))
	tmp, err := os.MkdirTemp(filepath.Dir(out), unpackPrefix)
	if err != nil {
		return 0, 0, err
	}
	defer func() {
		// It may hold gigabytes: say so if it stays (an antivirus holding
		// a file, for example); the next run removes it.
		if err := os.RemoveAll(tmp); err != nil {
			u.logf("chd.archive_tmp_left", tmp, err)
		}
	}()
	u.logf("chd.archive_unpack", filepath.Base(it.path))
	if err := unpackArchive(ctx, it.path, tmp, func(done, total int64) { progress(false, done, total) }); err != nil {
		return 0, 0, err
	}
	img := filepath.Join(tmp, filepath.FromSlash(inner))
	sub := &convItem{path: img}
	describeDisc(sub)
	switch {
	case sub.ok && (sub.kind == "rvz") != hasExt(out, []string{".rvz"}),
		sub.kind == "xiso", sub.platform == discinfo.PS3, xiso.IsXbox(img):
		return 0, 0, i18n.Errorf("chd.archive_other", path.Base(inner))
	case !sub.ok:
		return 0, 0, fmt.Errorf("%s: %s", path.Base(inner), stringOf(sub.detail))
	}
	_, outSize, err := convertDisc(ctx, u, sub, out, verify, progress)
	if err != nil {
		return 0, 0, err
	}
	return filesSize(fileParts(it.path)), outSize, nil
}

// unpackArchive writes the files of a ZIP, 7z or RAR into dir. Names that
// would leave dir are refused.
func unpackArchive(ctx context.Context, p, dir string, progress func(done, total int64)) error {
	target := func(name string) (string, error) {
		if !filepath.IsLocal(filepath.FromSlash(name)) {
			return "", fmt.Errorf("%s: unsafe name in the archive", name)
		}
		dst := filepath.Join(dir, filepath.FromSlash(name))
		return dst, os.MkdirAll(filepath.Dir(dst), 0o755)
	}
	if hasExt(p, []string{".zip"}) {
		zr, files, err := openZip(p)
		if err != nil {
			return err
		}
		defer zr.Close()
		var total, done int64
		for _, f := range files {
			total += int64(f.UncompressedSize64)
		}
		for _, f := range files {
			if err := ctx.Err(); err != nil {
				return err
			}
			if err := unpackZipFile(ctx, f, target, func(n int64) {
				done += n
				progress(done, total)
			}); err != nil {
				return err
			}
		}
		return nil
	}
	var open []*os.File
	defer func() {
		for _, f := range open {
			f.Close()
		}
	}()
	var werr error
	_, err := extractArchive(ctx, p, func(name string, size int64) io.Writer {
		dst, err := target(name)
		if err == nil {
			var f *os.File
			if f, err = os.Create(dst); err == nil {
				open = append(open, f)
				return f
			}
		}
		if werr == nil {
			werr = err
		}
		return nil
	}, progress)
	if err == nil {
		err = werr
	}
	for _, f := range open {
		if cerr := f.Close(); err == nil {
			err = cerr
		}
	}
	open = nil
	return err
}

func unpackZipFile(ctx context.Context, f *zip.File, target func(string) (string, error), progress func(int64)) error {
	dst, err := target(f.Name)
	if err != nil {
		return err
	}
	r, err := f.Open()
	if err != nil {
		return err
	}
	defer r.Close()
	w, err := os.Create(dst)
	if err != nil {
		return err
	}
	buf := make([]byte, 1<<20)
	for {
		if err := ctx.Err(); err != nil {
			w.Close()
			return err
		}
		n, rerr := r.Read(buf)
		if n > 0 {
			if _, err := w.Write(buf[:n]); err != nil {
				w.Close()
				return err
			}
			progress(int64(n))
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			w.Close()
			return rerr
		}
	}
	return w.Close()
}
