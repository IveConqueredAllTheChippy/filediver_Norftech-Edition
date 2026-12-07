// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package buildarchive

import (
	"bytes"
	"compress/gzip"
	"crypto/sha1"
	"encoding/hex"
	"io"
	"io/fs"
	"math/rand"
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"
	"time"

	"github.com/xypwn/filediver/buildarchive/buildarchivetest"
)

func writeStore(t *testing.T, builds map[string]map[string][]byte, chunkSize int) string {
	return buildarchivetest.WriteStore(t, builds, chunkSize)
}

func randBytes(n int, seed int64) []byte {
	b := make([]byte, n)
	rand.New(rand.NewSource(seed)).Read(b)
	return b
}

func TestBuildFS(t *testing.T) {
	files := map[string][]byte{
		"data/9ba626afa44a3aa3":            randBytes(10000, 1),
		"data/9ba626afa44a3aa3.stream":     randBytes(1, 2),
		"data/game/generated_x.dl_bin":     randBytes(4096, 3),
		"data/game/sub/deeper.bin":         randBytes(5000, 4),
		"data/bundles.nxa":                 {},
		"tools/something_outside_data.txt": []byte("hello"),
	}
	dir := writeStore(t, map[string]map[string][]byte{
		"2024-02-08": files,
		"2024-03-06": {"data/a": []byte("x")},
	}, 1000)

	s, err := Open(dir, 3000) // small cache: forces evictions
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Builds) != 2 || s.Builds[0].Date != "2024-02-08" {
		t.Fatalf("builds: %v", s.Builds)
	}
	b, err := s.Find("2024-02")
	if err != nil {
		t.Fatal(err)
	}
	if b.Title() != "test 2024-02-08" {
		t.Errorf("title %q", b.Title())
	}
	if _, err := s.Find("2024"); err == nil {
		t.Error("ambiguous Find succeeded")
	}
	if nb, _ := s.Find(""); nb != s.Builds[1] {
		t.Error("Find(\"\") is not the newest build")
	}

	list, err := b.Files()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != len(files) {
		t.Errorf("Files: %v entries, want %v", len(list), len(files))
	}
	for _, f := range list {
		sum := sha1.Sum(files[f.Name])
		if f.SHA != hex.EncodeToString(sum[:]) || f.Size != int64(len(files[f.Name])) {
			t.Errorf("Files: wrong entry %+v", f)
		}
	}

	fsys, err := b.DataFS()
	if err != nil {
		t.Fatal(err)
	}
	if err := fstest.TestFS(fsys, "9ba626afa44a3aa3", "9ba626afa44a3aa3.stream", "game/generated_x.dl_bin", "game/sub/deeper.bin", "bundles.nxa"); err != nil {
		t.Fatal(err)
	}
	for name, want := range files {
		if filepath.Dir(name) == "tools" {
			continue
		}
		got, err := fs.ReadFile(fsys, name[len("data/"):])
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, want) {
			t.Errorf("%v: contents differ", name)
		}
	}
	if _, err := fsys.Open("tools/something_outside_data.txt"); err == nil {
		t.Error("file outside data/ visible in DataFS")
	}

	// seeking and reading across chunk borders
	f, err := fsys.Open("9ba626afa44a3aa3")
	if err != nil {
		t.Fatal(err)
	}
	rs := f.(io.ReadSeeker)
	if _, err := rs.Seek(995, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 2010)
	if _, err := io.ReadFull(rs, buf); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(buf, files["data/9ba626afa44a3aa3"][995:995+2010]) {
		t.Error("read across chunks differs")
	}
	if _, err := rs.Seek(-5, io.SeekEnd); err != nil {
		t.Fatal(err)
	}
	rest, _ := io.ReadAll(rs)
	if len(rest) != 5 {
		t.Errorf("read %v bytes at end, want 5", len(rest))
	}
}

func TestCorruptChunk(t *testing.T) {
	defer func(w time.Duration) { firstRetryWait = w }(firstRetryWait)
	firstRetryWait = time.Millisecond
	data := randBytes(3000, 9)
	dir := writeStore(t, map[string]map[string][]byte{"2024-02-08": {"data/x": data}}, 1000)
	// flip a byte in the middle chunk (stored raw or zlib, replace it raw)
	sum := sha1.Sum(data[1000:2000])
	sha := hex.EncodeToString(sum[:])
	base := filepath.Join(dir, "chunks", sha[:2], sha)
	os.Remove(base + ".z")
	bad := append([]byte(nil), data[1000:2000]...)
	bad[10] ^= 1
	os.WriteFile(base+".raw", bad, 0o644)

	s, err := Open(dir, 0)
	if err != nil {
		t.Fatal(err)
	}
	fsys, err := s.Builds[0].DataFS()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fs.ReadFile(fsys, "x"); err == nil {
		t.Fatal("corrupt chunk was not detected")
	}
	// the chunks before it still read
	f, _ := fsys.Open("x")
	buf := make([]byte, 1000)
	if _, err := io.ReadFull(f, buf); err != nil || !bytes.Equal(buf, data[:1000]) {
		t.Errorf("first chunk: %v", err)
	}
}

func TestNotAStore(t *testing.T) {
	if _, err := Open(t.TempDir(), 0); err == nil {
		t.Error("empty folder opened as a store")
	}
	if IsStore(t.TempDir()) {
		t.Error("IsStore true for an empty folder")
	}
}

func TestTitlePeek(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "index"), 0o755)
	os.MkdirAll(filepath.Join(dir, "chunks"), 0o755)
	// "title" before "files", as the archive scripts write it
	var b bytes.Buffer
	zw := gzip.NewWriter(&b)
	zw.Write([]byte(`{"date": "2025-12-02", "branch": "prod_slim", "pairs": [[1, 2]], "title": "Peeked é", "files": [{"name": "data/x", "size": 0, "sha": "", "chunks": []}]}`))
	zw.Close()
	os.WriteFile(filepath.Join(dir, "index", "2025-12-02_prod_slim.json.gz"), b.Bytes(), 0o644)
	s, err := Open(dir, 0)
	if err != nil {
		t.Fatal(err)
	}
	bd := s.Builds[0]
	if bd.Label() != "2025-12-02 prod_slim" {
		t.Errorf("label %q", bd.Label())
	}
	if got := bd.Title(); got != "Peeked é" {
		t.Errorf("title %q", got)
	}
	if bd.files != nil {
		t.Error("Title loaded the whole index")
	}
	if _, err := bd.SubFS("data"); err != nil {
		t.Fatal(err)
	}
}

func TestRangeID(t *testing.T) {
	base := randBytes(5000, 7)
	shifted := append([]byte("x"), base...) // same bytes, one byte later
	changed := append([]byte(nil), base...)
	changed[2500] ^= 1
	dir := writeStore(t, map[string]map[string][]byte{
		"2024-01-01": {"data/a": base},
		"2024-01-02": {"data/a": base, "data/b": shifted},
		"2024-01-03": {"data/a": changed},
	}, 1000)
	s, err := Open(dir, 0)
	if err != nil {
		t.Fatal(err)
	}
	id := func(build int, name string, off, size int64) [20]byte {
		t.Helper()
		v, err := s.Builds[build].RangeID(name, off, size)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	if id(0, "data/a", 1200, 2000) != id(1, "data/a", 1200, 2000) {
		t.Error("same file in two builds: IDs differ")
	}
	if id(0, "data/a", 1200, 2000) == id(0, "data/a", 1200, 2001) {
		t.Error("different sizes: same ID")
	}
	if id(0, "data/a", 1200, 2000) == id(0, "data/a", 1201, 2000) {
		t.Error("different offsets in the same chunks: same ID")
	}
	if id(0, "data/a", 1500, 1500) == id(2, "data/a", 1500, 1500) {
		t.Error("range holding the changed byte has the same ID")
	}
	if id(0, "data/a", 0, 1000) != id(2, "data/a", 0, 1000) {
		t.Error("unchanged first chunk: IDs differ")
	}
	if id(0, "data/a", 4999, 1) != id(0, "DATA/A", 4999, 1) {
		t.Error("name lookup is not case-insensitive")
	}
	if _, err := s.Builds[0].RangeID("data/a", 4000, 1001); err == nil {
		t.Error("range past the end accepted")
	}
	if _, err := s.Builds[0].RangeID("data/missing", 0, 0); err == nil {
		t.Error("missing file accepted")
	}
	_ = id(1, "data/b", 1, 5000) // shifted copy: allowed to differ, must not fail
}
