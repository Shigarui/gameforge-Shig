package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestOutputNeed(t *testing.T) {
	path := filepath.Join(t.TempDir(), "game.iso")
	if err := os.WriteFile(path, make([]byte, 1000), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		it      convItem
		extract bool
		want    int64
	}{
		{convItem{path: path}, false, 1000},                              // compressed: at most the input
		{convItem{path: path, size: 3000}, false, 3000},                  // a CUE sheet's tracks
		{convItem{path: path, kind: "archive", size: 3000}, false, 6000}, // unpacked, then compressed
		{convItem{path: path, unpacked: 5000}, true, 5000},               // extracted
		{convItem{path: path}, true, 1000},                               // extracted, size unknown
	} {
		if got := outputNeed(&c.it, c.extract); got != c.want {
			t.Errorf("outputNeed(%+v, %v) = %d, want %d", c.it, c.extract, got, c.want)
		}
	}
}
