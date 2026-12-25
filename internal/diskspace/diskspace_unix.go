//go:build unix

package diskspace

import (
	"fmt"
	"os"
	"syscall"

	"golang.org/x/sys/unix"
)

// Free returns the bytes the current user can still write on the drive
// that holds dir.
func Free(dir string) (int64, error) {
	var st unix.Statfs_t
	if err := unix.Statfs(dir, &st); err != nil {
		return 0, err
	}
	return int64(uint64(st.Bavail) * uint64(st.Bsize)), nil
}

// Volume names the drive that holds dir: folders with the same name
// share their free space.
func Volume(dir string) string {
	if fi, err := os.Stat(dir); err == nil {
		if st, ok := fi.Sys().(*syscall.Stat_t); ok {
			return fmt.Sprint(st.Dev)
		}
	}
	return dir
}
