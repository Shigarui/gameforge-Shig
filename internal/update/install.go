package update

import (
	"archive/tar"
	"archive/zip"
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"romsmith/internal/brand"
)

// Self-update: the release's archive for this system is downloaded from
// GitHub, checked against the release's SHA256SUMS.txt, whose signature
// (SHA256SUMS.txt.sig, made with tools/sign) is checked with PublicKey,
// and the program's file is replaced by the one in the archive. Only on
// the user's request; the app restarts afterwards.

// PublicKey checks the signature of a release's SHA256SUMS.txt.
// DownloadURL is where the releases' files are, followed by
// "v<version>/<file>". Tests replace both.
var (
	PublicKey   = mustKey("BvkBu+Uelso4tX3+a05Ws1FE5i7HlzI+lWxpah9zK30=")
	DownloadURL = brand.RepoURL + "/releases/download/"
)

// ErrUnsupported means there is no build to install for this system: the
// macOS builds are not updated in place.
var ErrUnsupported = errors.New("no self-update for this system")

func mustKey(s string) ed25519.PublicKey {
	k, err := base64.StdEncoding.DecodeString(s)
	if err != nil || len(k) != ed25519.PublicKeySize {
		panic("update: bad public key")
	}
	return k
}

// Limits of what is downloaded.
const (
	maxSums    = 64 << 10
	maxSig     = 1 << 10
	maxArchive = 256 << 20
)

// asset is the name of the release's archive for a system, and the name
// of the program inside it.
func asset(version, goos, goarch string) (archive, program string, err error) {
	if goarch != "amd64" {
		return "", "", ErrUnsupported
	}
	switch goos {
	case "windows":
		return fmt.Sprintf("%s-%s-windows-amd64.zip", brand.ID, version), brand.ID + ".exe", nil
	case "linux":
		return fmt.Sprintf("%s-%s-linux-amd64.tar.gz", brand.ID, version), brand.ID, nil
	}
	return "", "", ErrUnsupported
}

// Executable returns the path of the running program if it can update
// itself: a build is published for this system and the program's folder
// can be written.
func Executable() (string, error) {
	if _, _, err := asset("0.0.0", runtime.GOOS, runtime.GOARCH); err != nil {
		return "", err
	}
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	if exe, err = filepath.EvalSymlinks(exe); err != nil {
		return "", err
	}
	f, err := os.CreateTemp(filepath.Dir(exe), "."+brand.ID+"-*")
	if err != nil {
		return "", err
	}
	f.Close()
	os.Remove(f.Name())
	return exe, nil
}

// Cleanup removes what an update left next to exe: the previous program,
// which Windows does not let the update delete while it runs.
func Cleanup(exe string) {
	os.Remove(exe + ".old")
	os.Remove(exe + ".new")
}

// Install downloads version (such as "2.27.0") for this system, checks it
// and replaces the program at exe, keeping the previous one as exe.old
// until Cleanup. progress receives the bytes of the archive downloaded and
// the total (0 if unknown).
func Install(ctx context.Context, version, exe string, progress func(done, total int64)) error {
	return install(ctx, version, exe, runtime.GOOS, runtime.GOARCH, progress)
}

func install(ctx context.Context, version, exe, goos, goarch string, progress func(done, total int64)) error {
	if _, ok := parse(version); !ok {
		return fmt.Errorf("not a version: %q", version)
	}
	archive, program, err := asset(version, goos, goarch)
	if err != nil {
		return err
	}
	base := DownloadURL + "v" + version + "/"
	sums, err := get(ctx, base+"SHA256SUMS.txt", maxSums, nil)
	if err != nil {
		return err
	}
	sig, err := get(ctx, base+"SHA256SUMS.txt.sig", maxSig, nil)
	if err != nil {
		return err
	}
	s, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(sig)))
	if err != nil || !ed25519.Verify(PublicKey, sums, s) {
		return errors.New("the release's signature is not valid")
	}
	want, err := checksum(sums, archive)
	if err != nil {
		return err
	}
	data, err := get(ctx, base+archive, maxArchive, progress)
	if err != nil {
		return err
	}
	if got := sha256.Sum256(data); !bytes.Equal(got[:], want) {
		return fmt.Errorf("%s: the checksum does not match", archive)
	}
	bin, err := extract(data, archive, brand.ID+"-"+version+"/"+program)
	if err != nil {
		return err
	}
	return replace(exe, bin)
}

// get downloads address, refusing more than limit bytes.
func get(ctx context.Context, address string, limit int64, progress func(done, total int64)) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", brand.Name)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: %s", filepath.Base(req.URL.Path), resp.Status)
	}
	if resp.ContentLength > limit {
		return nil, fmt.Errorf("%s: too large", filepath.Base(req.URL.Path))
	}
	var r io.Reader = io.LimitReader(resp.Body, limit+1)
	if progress != nil {
		r = &counter{r: r, total: max(resp.ContentLength, 0), progress: progress}
	}
	b, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > limit {
		return nil, fmt.Errorf("%s: too large", filepath.Base(req.URL.Path))
	}
	return b, nil
}

type counter struct {
	r        io.Reader
	done     int64
	total    int64
	progress func(done, total int64)
}

func (c *counter) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.done += int64(n)
	c.progress(c.done, c.total)
	return n, err
}

// checksum finds the SHA-256 of name in a SHA256SUMS.txt.
func checksum(sums []byte, name string) ([]byte, error) {
	sc := bufio.NewScanner(bytes.NewReader(sums))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) == 2 && strings.TrimPrefix(f[1], "*") == name {
			if h, err := hex.DecodeString(f[0]); err == nil && len(h) == sha256.Size {
				return h, nil
			}
		}
	}
	return nil, fmt.Errorf("%s is not in the release's checksums", name)
}

// extract returns the file named path from a .zip or .tar.gz archive.
func extract(data []byte, archive, path string) ([]byte, error) {
	if strings.HasSuffix(archive, ".zip") {
		z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			return nil, err
		}
		for _, f := range z.File {
			if f.Name == path && !f.FileInfo().IsDir() {
				r, err := f.Open()
				if err != nil {
					return nil, err
				}
				defer r.Close()
				return io.ReadAll(io.LimitReader(r, maxArchive))
			}
		}
	} else {
		gz, err := gzip.NewReader(bytes.NewReader(data))
		if err != nil {
			return nil, err
		}
		t := tar.NewReader(gz)
		for {
			h, err := t.Next()
			if err == io.EOF {
				break
			}
			if err != nil {
				return nil, err
			}
			if h.Name == path && h.Typeflag == tar.TypeReg {
				return io.ReadAll(io.LimitReader(t, maxArchive))
			}
		}
	}
	return nil, fmt.Errorf("%s: %s is missing", archive, path)
}

// replace puts bin in place of the program at exe. The running program is
// renamed to exe.old first (Windows lets a running program be renamed, not
// replaced), and put back if the new one cannot take its place.
func replace(exe string, bin []byte) error {
	tmp := exe + ".new"
	os.Remove(tmp)
	if err := os.WriteFile(tmp, bin, 0o755); err != nil {
		os.Remove(tmp)
		return err
	}
	old := exe + ".old"
	os.Remove(old)
	if err := os.Rename(exe, old); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, exe); err != nil {
		os.Rename(old, exe)
		os.Remove(tmp)
		return err
	}
	return nil
}
