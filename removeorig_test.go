package main

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// TestRemoveOriginals: an original goes only once the file written from it
// is on the disk, and stays when that cannot be made sure.
func TestRemoveOriginals(t *testing.T) {
	out := filepath.Join(t.TempDir(), "Game.chd")
	if err := os.WriteFile(out, []byte("new"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := syncToDisk(out); err != nil {
		t.Fatalf("sync: %v", err)
	}
	var calls []string
	var syncErr error
	syncFile = func(p string) error { calls = append(calls, "sync "+filepath.Base(p)); return syncErr }
	removeFile = func(p string) error { calls = append(calls, "remove "+p); return nil }
	defer func() { syncFile, removeFile = syncToDisk, removeOriginal }()

	u := &ui{}
	u.removeOriginals(out, "disc.delete_error", "a.cue", "a.bin")
	if want := []string{"sync Game.chd", "remove a.cue", "remove a.bin"}; !slices.Equal(calls, want) {
		t.Errorf("calls %q, want %q", calls, want)
	}
	calls, syncErr = nil, errors.New("disk error")
	u.removeOriginals(out, "disc.delete_error", "a.cue", "a.bin")
	if want := []string{"sync Game.chd"}; !slices.Equal(calls, want) {
		t.Errorf("after a failed sync: %q, want %q", calls, want)
	}
}
