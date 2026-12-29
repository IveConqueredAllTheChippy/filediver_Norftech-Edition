package fileutil

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/xypwn/filediver/util"
)

func TestDownload(t *testing.T) {
	want := make([]byte, 200_000)
	for i := range want {
		want[i] = byte(i * 7)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ok":
			http.ServeContent(w, r, "x", time.Time{}, bytes.NewReader(want))
		case "/cut": // promises more than it sends
			w.Header().Set("Content-Length", "200000")
			w.Write(want[:1000])
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	ctx := util.NewNopProgressContext(context.Background())
	dir := t.TempDir()

	dest := filepath.Join(dir, "ok")
	if err := Download(ctx, dest, srv.URL+"/ok", 0666, true); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(dest); string(got) != string(want) {
		t.Errorf("got %d bytes, want %d", len(got), len(want))
	}
	for _, p := range []string{"/cut", "/missing"} {
		dest := filepath.Join(dir, p)
		if err := Download(ctx, dest, srv.URL+p, 0666, true); err == nil {
			t.Errorf("%v: no error", p)
		}
		if _, err := os.Stat(dest); err == nil {
			t.Errorf("%v: left a broken file behind", p)
		}
	}
}
