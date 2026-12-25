package diskspace

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFree(t *testing.T) {
	dir := t.TempDir()
	free, err := Free(dir)
	if err != nil || free <= 0 {
		t.Fatalf("Free(%s) = %d, %v", dir, free, err)
	}
	sub := filepath.Join(dir, "sub")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if Volume(dir) != Volume(sub) {
		t.Errorf("a folder and its subfolder are on different drives: %q, %q", Volume(dir), Volume(sub))
	}
	if _, err := Free(filepath.Join(dir, "missing")); err == nil {
		t.Error("Free of a missing folder: no error")
	}
}
