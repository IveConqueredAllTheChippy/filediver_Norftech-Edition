// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package buildarchive

import (
	"os"
	"path/filepath"
	"testing"
)

func TestHeldInLeanStore(t *testing.T) {
	dir := writeStore(t, map[string]map[string][]byte{
		"2024-02-08": {"data/a": randBytes(5000, 1)},
		"2026-12-08": {"data/b": []byte("x")},
	}, 1000)
	s, err := Open(dir, 0)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := s.Find("2024-02-08")
	if b.IsLean() {
		t.Fatal("lean without state.json")
	}
	// BuildArchiver's key "2024-02-08|None" names index 2024-02-08_None.json.gz.
	os.WriteFile(filepath.Join(dir, "state.json"), []byte(`{"done":[],"lean":["2024-02-08|None"]}`), 0o644)
	if !b.IsLean() {
		t.Fatal("not lean")
	}
	if nb, _ := s.Find("2026-12-08"); nb.IsLean() {
		t.Fatal("the other build is lean")
	}
	// Drop the chunk that holds bytes 2000..2999 of data/a.
	have, err := s.StoredChunks()
	if err != nil || len(have) == 0 {
		t.Fatal(err)
	}
	fe := b.files["data/a"]
	if fe == nil {
		b.load()
		fe = b.files["data/a"]
	}
	delete(have, fe.Chunks[2].SHA)
	if !b.Holds(have, "data/a", 0, 2000) || !b.Holds(have, "data/a", 3000, 2000) {
		t.Fatal("ranges with their chunks are not held")
	}
	if b.Holds(have, "data/a", 1500, 1000) || b.Holds(have, "data/a", 0, 5000) {
		t.Fatal("a range with a missing chunk is held")
	}
	if b.Holds(have, "data/nope", 0, 1) || b.Holds(have, "data/a", 4000, 2000) {
		t.Fatal("missing file or range past the end is held")
	}
}

func TestHeldInMixedStore(t *testing.T) {
	dir := writeStore(t, map[string]map[string][]byte{
		"2024-02-08": {"data/a": randBytes(5000, 1)},
		"2026-12-08": {"data/b": []byte("x")},
	}, 1000)
	os.WriteFile(filepath.Join(dir, "state.json"), []byte(`{"done":[],"lean":["2024-02-08|None"]}`), 0o644)
	s, err := Open(dir, 0)
	if err != nil {
		t.Fatal(err)
	}
	have, err := s.Chunks()
	if err != nil {
		t.Fatal(err)
	}
	if _, listed := have.(ListedChunks); listed {
		t.Fatal("a store with a full build is listed")
	}
	b, _ := s.Find("2024-02-08")
	if !b.Holds(have, "data/a", 0, 5000) {
		t.Fatal("stored file not held")
	}
	b.load()
	sha := b.files["data/a"].Chunks[2].SHA
	base := filepath.Join(dir, "chunks", sha[:2], sha)
	os.Remove(base + ".z")
	os.Remove(base + ".raw")
	have, _ = s.Chunks()
	if b.Holds(have, "data/a", 0, 5000) || !b.Holds(have, "data/a", 0, 2000) {
		t.Fatal("missing chunk not seen")
	}
}
