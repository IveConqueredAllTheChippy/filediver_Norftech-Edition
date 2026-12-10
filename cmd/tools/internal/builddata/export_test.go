// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package builddata

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/xypwn/filediver/buildarchive/buildarchivetest"
)

type toy struct {
	Value string
	Build string
	Sums  []string
}

// Builds with the same data share one file named after the first; the index keeps old entries.
func TestExport(t *testing.T) {
	root := t.TempDir()
	for build, v := range map[string]string{"2024-01": "a", "2024-02": "a", "2024-03": "b", "skipme": "c"} {
		os.MkdirAll(filepath.Join(root, build, "data", "game"), 0o755)
		os.WriteFile(filepath.Join(root, build, "data", "game", "t"), []byte(v), 0o644)
	}
	out := filepath.Join(root, "out")
	os.MkdirAll(out, 0o755)
	os.WriteFile(filepath.Join(out, "index.json"), []byte(`{"old":"old.bin"}`), 0o644)
	read := func(dataFS fs.FS) string { b, _ := fs.ReadFile(dataFS, "game/t"); return string(b) }
	k := Kind[toy]{
		IndexName: "index.json", FilePrefix: "toy-", FileExt: ".json",
		Skip:        func(dataFS fs.FS) (bool, error) { return read(dataFS) == "c", nil },
		TableSHA256: func(dataFS fs.FS) (string, error) { return "sum-" + read(dataFS), nil },
		Extract:     func(dataFS fs.FS) (*toy, error) { return &toy{Value: read(dataFS)}, nil },
		Encode:      func(d *toy) ([]byte, error) { return json.Marshal(d) },
		Name:        func(d *toy, build string, sums []string) { d.Build, d.Sums = build, sums },
		Summary:     func(d *toy) string { return d.Value },
	}
	dirs := []string{filepath.Join(root, "2024-03"), filepath.Join(root, "2024-02"), filepath.Join(root, "2024-01"), filepath.Join(root, "skipme")}
	if err := Export(k, out, dirs); err != nil {
		t.Fatal(err)
	}
	var idx map[string]string
	b, _ := os.ReadFile(filepath.Join(out, "index.json"))
	json.Unmarshal(b, &idx)
	if len(idx) != 3 || idx["old"] != "old.bin" || idx["sum-a"] != "toy-2024-01.json" || idx["sum-b"] != "toy-2024-03.json" {
		t.Errorf("index: %v", idx)
	}
	var d toy
	b, _ = os.ReadFile(filepath.Join(out, "toy-2024-01.json"))
	json.Unmarshal(b, &d)
	if d.Build != "2024-01 .. 2024-02" || len(d.Sums) != 2 {
		t.Errorf("group file: %+v", d)
	}
}

// Builds are read straight from a chunk store with -store (no unpacked build folder).
func TestExportFromStore(t *testing.T) {
	store := buildarchivetest.WriteStore(t, map[string]map[string][]byte{
		"2024-05-08": {"data/game/t": []byte("a")},
		"2024-05-14": {"data/game/t": []byte("b")},
	}, 1<<20)
	read := func(dataFS fs.FS) string { b, _ := fs.ReadFile(dataFS, "game/t"); return string(b) }
	k := Kind[toy]{
		IndexName: "index.json", FilePrefix: "toy-", FileExt: ".json",
		TableSHA256: func(dataFS fs.FS) (string, error) { return "sum-" + read(dataFS), nil },
		Extract:     func(dataFS fs.FS) (*toy, error) { return &toy{Value: read(dataFS)}, nil },
		Encode:      func(d *toy) ([]byte, error) { return json.Marshal(d) },
		Name:        func(d *toy, build string, sums []string) { d.Build, d.Sums = build, sums },
		Summary:     func(d *toy) string { return d.Value },
	}
	srcs, err := StoreSources(store, []string{"2024-05-14"})
	if err != nil {
		t.Fatal(err)
	}
	out := t.TempDir()
	if err := ExportSources(k, out, srcs); err != nil {
		t.Fatal(err)
	}
	var d toy
	b, _ := os.ReadFile(filepath.Join(out, "toy-2024-05-14.json"))
	json.Unmarshal(b, &d)
	if d.Value != "b" || d.Build != "2024-05-14" {
		t.Errorf("from store: %+v", d)
	}
	if _, err := StoreSources(store, []string{"2023"}); err == nil {
		t.Error("a build not in the store must fail")
	}
}
