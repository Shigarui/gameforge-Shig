package update

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

// release makes the files of a release, signed with priv, holding program
// as the program of the given archive.
func release(t *testing.T, priv ed25519.PrivateKey, version, goos string, program []byte) map[string][]byte {
	t.Helper()
	archive, name, err := asset(version, goos, "amd64")
	if err != nil {
		t.Fatal(err)
	}
	path := "romsmith-" + version + "/" + name
	var buf bytes.Buffer
	if goos == "windows" {
		z := zip.NewWriter(&buf)
		z.Create("romsmith-" + version + "/README.md")
		w, _ := z.Create(path)
		w.Write(program)
		z.Close()
	} else {
		gz := gzip.NewWriter(&buf)
		tw := tar.NewWriter(gz)
		tw.WriteHeader(&tar.Header{Name: "romsmith-" + version + "/", Typeflag: tar.TypeDir, Mode: 0o755})
		tw.WriteHeader(&tar.Header{Name: path, Typeflag: tar.TypeReg, Mode: 0o755, Size: int64(len(program))})
		tw.Write(program)
		tw.Close()
		gz.Close()
	}
	sum := sha256.Sum256(buf.Bytes())
	sums := []byte(hex.EncodeToString(sum[:]) + "  " + archive + "\n" +
		"0000000000000000000000000000000000000000000000000000000000000000  other.zip\n")
	return map[string][]byte{
		"/v" + version + "/" + archive:         buf.Bytes(),
		"/v" + version + "/SHA256SUMS.txt":     sums,
		"/v" + version + "/SHA256SUMS.txt.sig": []byte(base64.StdEncoding.EncodeToString(ed25519.Sign(priv, sums)) + "\n"),
	}
}

func TestInstall(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	_, otherPriv, _ := ed25519.GenerateKey(rand.Reader)
	files := map[string][]byte{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, ok := files[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Write(b)
	}))
	defer srv.Close()
	oldKey, oldURL := PublicKey, DownloadURL
	PublicKey, DownloadURL = pub, srv.URL+"/"
	defer func() { PublicKey, DownloadURL = oldKey, oldURL }()

	newProgram := []byte("new program")
	for _, tc := range []struct {
		name, goos string
		change     func(map[string][]byte)
		err        bool
	}{
		{name: "linux", goos: "linux"},
		{name: "windows", goos: "windows"},
		{name: "wrong key", goos: "linux", err: true, change: func(f map[string][]byte) {
			for k, v := range release(t, otherPriv, "9.0.0", "linux", newProgram) {
				if filepath.Base(k) == "SHA256SUMS.txt.sig" {
					f[k] = v
				}
			}
		}},
		{name: "changed checksums", goos: "linux", err: true, change: func(f map[string][]byte) {
			f["/v9.0.0/SHA256SUMS.txt"] = append(f["/v9.0.0/SHA256SUMS.txt"], '\n')
		}},
		{name: "changed archive", goos: "linux", err: true, change: func(f map[string][]byte) {
			a := "/v9.0.0/romsmith-9.0.0-linux-amd64.tar.gz"
			f[a] = append(bytes.Clone(f[a]), 0)
		}},
		{name: "no signature", goos: "linux", err: true, change: func(f map[string][]byte) {
			delete(f, "/v9.0.0/SHA256SUMS.txt.sig")
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			clear(files)
			for k, v := range release(t, priv, "9.0.0", tc.goos, newProgram) {
				files[k] = v
			}
			if tc.change != nil {
				tc.change(files)
			}
			exe := filepath.Join(t.TempDir(), "romsmith")
			os.WriteFile(exe, []byte("old program"), 0o755)
			var done int64
			err := install(context.Background(), "9.0.0", exe, tc.goos, "amd64", func(d, _ int64) { done = d })
			got, _ := os.ReadFile(exe)
			if tc.err {
				if err == nil {
					t.Fatal("no error")
				}
				if string(got) != "old program" {
					t.Errorf("program replaced after %v", err)
				}
				if _, err := os.Stat(exe + ".new"); err == nil {
					t.Error(".new left behind")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != string(newProgram) {
				t.Errorf("program is %q", got)
			}
			if old, _ := os.ReadFile(exe + ".old"); string(old) != "old program" {
				t.Errorf(".old is %q", old)
			}
			if done == 0 {
				t.Error("no progress")
			}
			Cleanup(exe)
			if _, err := os.Stat(exe + ".old"); err == nil {
				t.Error(".old not cleaned up")
			}
		})
	}
	if err := install(context.Background(), "9.0.0", "x", "darwin", "arm64", nil); !errors.Is(err, ErrUnsupported) {
		t.Errorf("macOS: %v", err)
	}
}
