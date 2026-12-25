package merge

import (
	"os"
	"strings"

	"romsmith/internal/nsz"
)

// MaxSize is at most how big the file written from sel is: the contents of
// the files, each NCZ at the size of its NCA when an NSP is written
// (compress false). It is an estimate for the free space check: an NCZ
// whose table cannot be read counts at its own size.
func MaxSize(sel []*NSP, compress bool) int64 {
	var size int64
	for _, n := range sel {
		var f *os.File
		for _, e := range n.Entries {
			s := e.Size
			if !compress && strings.HasSuffix(strings.ToLower(e.Name), ".ncz") {
				if f == nil {
					f, _ = os.Open(n.Path)
				}
				if f != nil {
					if nca, err := nsz.NCASize(f, e.Offset); err == nil {
						s = nca
					}
				}
			}
			size += s
		}
		if f != nil {
			f.Close()
		}
	}
	return size
}
