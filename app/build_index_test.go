// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package app

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/xypwn/filediver/buildarchive"
	"github.com/xypwn/filediver/buildarchive/buildarchivetest"
	"github.com/xypwn/filediver/stingray"
)

func TestBuildIndex(t *testing.T) {
	unit, tex := stingray.Sum("unit"), stingray.Sum("texture")
	idA := stingray.NewFileID(stingray.Sum("a"), unit)
	idB := stingray.NewFileID(stingray.Sum("b"), tex)
	idC := stingray.NewFileID(stingray.Sum("c"), unit)
	data := func(n int) []byte { return bytes.Repeat([]byte("x"), n) }
	build := func(files []stingray.FileID, sizes ...int) map[string][]byte {
		var d [][]byte
		for _, n := range sizes {
			d = append(d, data(n))
		}
		return map[string][]byte{
			"data/9ba626afa44a3aa3": makeArchive(t, []stingray.FileID{idC}, [][]byte{data(10)}),
			// also holds C, with another size: the first archive counts
			"data/a000000000000001":        makeArchive(t, append([]stingray.FileID{idC}, files...), append([][]byte{data(11)}, d...)),
			"data/a000000000000001.stream": data(5),
		}
	}
	builds := map[string]map[string][]byte{
		"2024-01-01": build([]stingray.FileID{idA, idB}, 300, 200),
		"2024-01-02": build([]stingray.FileID{idA, idB}, 300, 200),
		"2024-01-03": build([]stingray.FileID{idA}, 301),
		"2024-01-04": build([]stingray.FileID{idA, idB}, 301, 200),
	}
	open := func(labels ...string) *buildarchive.Store {
		t.Helper()
		some := map[string]map[string][]byte{}
		for _, l := range labels {
			some[l] = builds[l]
		}
		store, err := buildarchive.Open(buildarchivetest.WriteStore(t, some, 64), 0)
		if err != nil {
			t.Fatal(err)
		}
		return store
	}
	ctx := context.Background()
	update := func(store *buildarchive.Store, prev *BuildIndex) *BuildIndex {
		t.Helper()
		x, err := UpdateBuildIndex(ctx, store, prev, 3, nil)
		if err != nil {
			t.Fatal(err)
		}
		if !x.Covers(store) {
			t.Error("index does not cover the store")
		}
		return x
	}

	store := open("2024-01-01", "2024-01-02", "2024-01-03", "2024-01-04")
	x := update(store, nil)
	sz := func(n uint32) [3]uint32 { return [3]uint32{n} }
	want := map[stingray.FileID][]BuildRun{
		idA: {{0, 1, sz(300)}, {2, 3, sz(301)}},
		idB: {{0, 1, sz(200)}, {3, 3, sz(200)}},
		idC: {{0, 3, sz(10)}},
	}
	if !reflect.DeepEqual(x.Files, want) {
		t.Fatalf("index: %+v", x.Files)
	}
	if p := x.Presence(x.Files[idA]); p != (BuildPresence{First: 0, Last: 3, Count: 4, SizeChanges: 1}) {
		t.Errorf("A: %+v", p)
	}
	if p := x.Presence(x.Files[idB]); p != (BuildPresence{First: 0, Last: 3, Count: 3, Gaps: 1}) {
		t.Errorf("B: %+v", p)
	}
	if In(x.Files[idB], 2) != nil || In(x.Files[idB], 3) == nil {
		t.Error("In is wrong for B")
	}

	// The same as asking each build's file tables.
	for i, b := range store.Builds {
		dd, _, err := OpenArchivedDataDir(ctx, store.Dir, b.Label(), nil)
		if err != nil {
			t.Fatal(err)
		}
		got := x.buildFiles(i)
		if len(got) != len(dd.Files) {
			t.Errorf("%v: %v files, want %v", b.Label(), len(got), len(dd.Files))
		}
		for id, infos := range dd.Files {
			if got[id][0] != infos[0].Files[0].Size {
				t.Errorf("%v: %v has size %v, want %v", b.Label(), id, got[id][0], infos[0].Files[0].Size)
			}
		}
	}

	// New builds at the end, and an old build archived later, give the same index.
	for _, some := range [][]string{{"2024-01-01", "2024-01-02"}, {"2024-01-01", "2024-01-03", "2024-01-04"}, {"2024-01-04"}} {
		prev := update(open(some...), nil)
		before := prev.buildFiles(0)
		if got := update(store, prev); !reflect.DeepEqual(got, x) {
			t.Errorf("updated from %v: %+v", some, got.Files)
		}
		if !reflect.DeepEqual(prev.buildFiles(0), before) || len(prev.Builds) != len(some) {
			t.Error("updating changed the index it started from")
		}
	}
	// Builds taken from the old index are not read again.
	if err := os.RemoveAll(filepath.Join(store.Dir, "chunks")); err != nil {
		t.Fatal(err)
	}
	if got := update(store, x); !reflect.DeepEqual(got, x) {
		t.Error("index changed without new builds")
	}
	if part, err := UpdateBuildIndex(ctx, store, nil, 2, nil); err == nil || part == nil || len(part.Builds) != 0 {
		t.Errorf("unreadable store: %+v, %v", part, err)
	}

	file := filepath.Join(t.TempDir(), "sub", "x.gob.zst")
	if got, err := LoadBuildIndex(file); got != nil || err != nil {
		t.Errorf("missing file: %v, %v", got, err)
	}
	if err := SaveBuildIndex(file, x); err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadBuildIndex(file)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(loaded, x) {
		t.Errorf("loaded index differs: %+v", loaded)
	}
	b, _ := os.ReadFile(file)
	os.WriteFile(file, b[:len(b)-8], 0o644)
	if _, err := LoadBuildIndex(file); err == nil {
		t.Error("cut-off index was loaded")
	}

	ctx, cancel := context.WithCancel(ctx)
	cancel()
	if part, err := UpdateBuildIndex(ctx, open("2024-01-01"), nil, 2, nil); err == nil || len(part.Builds) != 0 {
		t.Errorf("cancelled: %+v, %v", part, err)
	}
}

func TestPresenceTestBuilds(t *testing.T) {
	x := &BuildIndex{Builds: []VersionHistoryBuild{
		{Label: "2025-11-18"}, {Label: "2025-12-02 prod_slim"}, {Label: "2025-12-05 prod_slim"}, {Label: "2026-01-22"}, {Label: "2026-02-03"},
	}}
	for _, c := range []struct{ last, first, gaps int }{{0, 3, 0}, {1, 3, 0}, {0, 4, 1}, {2, 4, 1}, {0, 1, 0}} {
		runs := []BuildRun{{First: 0, Last: uint16(c.last)}, {First: uint16(c.first), Last: 4}}
		if p := x.Presence(runs); p.Gaps != c.gaps {
			t.Errorf("gone after %v, back in %v: %v gaps, want %v", c.last, c.first, p.Gaps, c.gaps)
		}
	}
}
