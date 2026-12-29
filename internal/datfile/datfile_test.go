package datfile

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

// TestEach: a list that is gone does not stop the others; a server that
// cannot be reached, or Cancel, does.
func TestEach(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/gone" {
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	down := httptest.NewServer(nil)
	down.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var asked []string
	fetch := func(u string) error {
		asked = append(asked, u)
		_, err := Fetch(ctx, u, "list", "", nil, func(r io.Reader) error { _, err := io.Copy(io.Discard, r); return err })
		return err
	}
	gone, ok := srv.URL+"/gone", srv.URL+"/ok"

	n, err := Each(ctx, []string{ok, gone, ok}, Offline, fetch)
	if n != 2 || err == nil || !strings.Contains(err.Error(), "404") || len(asked) != 3 {
		t.Errorf("one gone: %d done, err %v, asked %d", n, err, len(asked))
	}
	asked = nil
	n, err = Each(ctx, []string{ok, down.URL, ok}, Offline, fetch)
	if n != 1 || err == nil || !slices.Equal(asked, []string{ok, down.URL}) {
		t.Errorf("server down: %d done, err %v, asked %v", n, err, asked)
	}
	n, err = Each(ctx, []string{ok, ok}, Offline, func(u string) error { cancel(); return fetch(u) })
	if n != 0 || !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled: %d done, err %v", n, err)
	}
}
