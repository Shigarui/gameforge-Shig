package diskspace

import (
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
)

// Free returns the bytes the current user can still write on the drive
// that holds dir.
func Free(dir string) (int64, error) {
	p, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return 0, err
	}
	var free uint64
	if err := windows.GetDiskFreeSpaceEx(p, &free, nil, nil); err != nil {
		return 0, err
	}
	return int64(free), nil
}

// Volume names the drive that holds dir: folders with the same name
// share their free space.
func Volume(dir string) string {
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	return strings.ToUpper(filepath.VolumeName(dir))
}
