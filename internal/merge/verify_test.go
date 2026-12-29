package merge

import (
	"context"
	"crypto/sha256"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// TestVerifyCancel: Cancel stops the check of an uncompressed NCA too.
func TestVerifyCancel(t *testing.T) {
	data := make([]byte, 12<<20)
	f, err := os.Create(filepath.Join(t.TempDir(), "out.nsp"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	f.Write(data)
	size := int64(len(data))
	entries := []*outEntry{{name: "a.nca", size: size, outSize: size, hashed: true, hash: sha256.Sum256(data)}}
	if err := verify(context.Background(), f, entries, func(Phase, int64, int64) {}); err != nil {
		t.Fatalf("not cancelled: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	var last int64
	err = verify(ctx, f, entries, func(_ Phase, done, _ int64) { last = done; cancel() })
	if !errors.Is(err, context.Canceled) || last == size {
		t.Errorf("cancelled: err %v after %d of %d bytes", err, last, size)
	}
}
