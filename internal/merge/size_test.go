package merge

import (
	"path/filepath"
	"testing"

	"romsmith/internal/nx"
)

func TestMaxSize(t *testing.T) {
	sel := []*NSP{
		{Path: filepath.Join(t.TempDir(), "missing.nsz"), Entries: []nx.PFS0Entry{
			{Name: "a.nca", Size: 100}, {Name: "b.ncz", Size: 40}, {Name: "c.cnmt.nca", Size: 5},
		}},
		{Entries: []nx.PFS0Entry{{Name: "d.nca", Size: 1000}}},
	}
	// An NCZ whose table cannot be read counts at its own size.
	for _, compress := range []bool{true, false} {
		if got := MaxSize(sel, compress); got != 1145 {
			t.Errorf("MaxSize(compress %v) = %d, want 1145", compress, got)
		}
	}
}
