// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

// Package buildarchivetest writes small game version archives (chunk
// stores, see package buildarchive) for tests.
package buildarchivetest

import (
	"bytes"
	"compress/gzip"
	"compress/zlib"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"testing"
)

// WriteStore writes a chunk store into a new temporary folder and returns
// it. builds maps a build label in index file name form (e.g. "2024-02-08",
// "2025-12-02_prod_slim"; branch "None" when none is given) to the
// build's files (slash separated name, e.g. "data/9ba626afa44a3aa3", to
// contents). Files are cut into chunks of chunkSize bytes; every second
// chunk written is zlib-compressed, the others are stored raw.
var labelRe = regexp.MustCompile(`^(\d{4}-\d{2}-\d{2}(?:_\d{2}-\d{2}-\d{2})?)(?:_(.+))?$`)

func WriteStore(t testing.TB, builds map[string]map[string][]byte, chunkSize int) string {
	t.Helper()
	dir := t.TempDir()
	for _, sub := range []string{"index", "chunks"} {
		if err := os.MkdirAll(filepath.Join(dir, sub), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	type fileEntry struct {
		Name   string  `json:"name"`
		Size   int     `json:"size"`
		SHA    string  `json:"sha"`
		Chunks [][]any `json:"chunks"`
	}
	n := 0
	labels := make([]string, 0, len(builds))
	for label := range builds {
		labels = append(labels, label)
	}
	slices.Sort(labels) // deterministic raw/zlib choice
	for _, label := range labels {
		files := builds[label]
		names := make([]string, 0, len(files))
		for name := range files {
			names = append(names, name)
		}
		slices.Sort(names)
		var list []fileEntry
		for _, name := range names {
			data := files[name]
			whole := sha1.Sum(data)
			e := fileEntry{Name: name, Size: len(data), SHA: hex.EncodeToString(whole[:]), Chunks: [][]any{}}
			for off := 0; off < len(data); off += chunkSize {
				part := data[off:min(off+chunkSize, len(data))]
				sum := sha1.Sum(part)
				sha := hex.EncodeToString(sum[:])
				p := filepath.Join(dir, "chunks", sha[:2], sha)
				if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
					t.Fatal(err)
				}
				n++
				var err error
				if n%2 == 0 {
					var b bytes.Buffer
					zw := zlib.NewWriter(&b)
					zw.Write(part)
					zw.Close()
					err = os.WriteFile(p+".z", b.Bytes(), 0o644)
				} else {
					err = os.WriteFile(p+".raw", part, 0o644)
				}
				if err != nil {
					t.Fatal(err)
				}
				e.Chunks = append(e.Chunks, []any{sha, off, len(part)})
			}
			list = append(list, e)
		}
		m := labelRe.FindStringSubmatch(label)
		if m == nil {
			t.Fatalf("bad build label %q", label)
		}
		date, branch := m[1], m[2]
		if branch == "" {
			branch = "None"
		}
		var b bytes.Buffer
		zw := gzip.NewWriter(&b)
		json.NewEncoder(zw).Encode(map[string]any{"date": date, "branch": branch, "title": "test " + label, "files": list})
		zw.Close()
		if err := os.WriteFile(filepath.Join(dir, "index", date+"_"+branch+".json.gz"), b.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}
