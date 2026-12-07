// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package app

import (
	"bytes"
	"context"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/xypwn/filediver/buildarchive"
	"github.com/xypwn/filediver/buildarchive/buildarchivetest"
	"github.com/xypwn/filediver/stingray"
)

// makeArchive returns the main file of a loose-edition archive holding files
// (main data only).
func makeArchive(t *testing.T, files []stingray.FileID, data [][]byte) []byte {
	t.Helper()
	var ar stingray.Archive
	for i, id := range files {
		ar.AddFile(id, uint32(len(data[i])), 16)
	}
	toc, err := ar.MarshalBinary()
	if err != nil {
		t.Fatal(err)
	}
	out := bytes.NewBuffer(toc)
	for i, fd := range ar.Files {
		for uint64(out.Len()) < fd.Offsets[stingray.DataMain] {
			out.WriteByte(0)
		}
		out.Write(data[i])
	}
	return out.Bytes()
}

func TestVersionHistory(t *testing.T) {
	unit := stingray.Sum("unit")
	idA := stingray.NewFileID(stingray.Sum("a"), unit)
	idB := stingray.NewFileID(stingray.Sum("b"), unit)
	idC := stingray.NewFileID(stingray.Sum("c"), unit)
	a1 := bytes.Repeat([]byte("a"), 300)
	a2 := bytes.Repeat([]byte("A"), 300)
	b1 := bytes.Repeat([]byte("b"), 200)
	c1 := []byte("boot archive file")

	build := func(files []stingray.FileID, data ...[]byte) map[string][]byte {
		return map[string][]byte{
			"data/9ba626afa44a3aa3": makeArchive(t, []stingray.FileID{idC}, [][]byte{c1}),
			"data/0000000000000001": makeArchive(t, files, data),
		}
	}
	builds := map[string]map[string][]byte{
		"2024-01-01": build([]stingray.FileID{idA, idB}, a1, b1),
		"2024-01-02": build([]stingray.FileID{idA, idB}, a1, b1),
		"2024-01-03": build([]stingray.FileID{idA}, a2),
		"2024-01-04": build([]stingray.FileID{idA, idB}, a2, b1),
	}
	store, err := buildarchive.Open(buildarchivetest.WriteStore(t, builds, 64), 0)
	if err != nil {
		t.Fatal(err)
	}
	var calls int
	h, err := ScanVersionHistory(context.Background(), store, nil, 0, 3, func(done, total int) {
		calls++
		if total != 4 || done != calls {
			t.Errorf("progress %v/%v at call %v", done, total, calls)
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(h.Builds) != 4 || calls != 4 {
		t.Fatalf("%v builds scanned, %v progress calls", len(h.Builds), calls)
	}

	// A changes in build 2; in build 3 its bytes only move within the archive.
	ra := h.Versions(idA)
	if len(ra) != 2 || ra[0].First != 0 || ra[0].Last != 1 || ra[1].First != 2 || ra[1].Last != 3 || ra[0].ContentID == ra[1].ContentID {
		t.Errorf("A: %+v", ra)
	}
	rb := h.Versions(idB)
	if len(rb) != 2 || rb[0].First != 0 || rb[0].Last != 1 || rb[1].First != 3 || rb[1].Last != 3 || rb[0].ContentID != rb[1].ContentID {
		t.Errorf("B: %+v", rb)
	}
	rc := h.Versions(idC)
	if len(rc) != 1 || rc[0].First != 0 || rc[0].Last != 3 {
		t.Errorf("C: %+v", rc)
	}
	if h.Versions(stingray.NewFileID(stingray.Sum("nothing"), unit)) != nil {
		t.Error("history for a file that never existed")
	}

	// Resuming from a history of the first two builds gives the same result.
	firstTwo := map[string]map[string][]byte{"2024-01-01": builds["2024-01-01"], "2024-01-02": builds["2024-01-02"]}
	store2, err := buildarchive.Open(buildarchivetest.WriteStore(t, firstTwo, 64), 0)
	if err != nil {
		t.Fatal(err)
	}
	prev, err := ScanVersionHistory(context.Background(), store2, nil, 0, 1, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !prev.Matches(store) {
		t.Fatal("history of the first two builds does not match the full store")
	}
	prevCopy := prev.clone()
	resumed, err := ScanVersionHistory(context.Background(), store, prev, 0, 1, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(prev, prevCopy) {
		t.Error("scan changed the history it resumed from")
	}
	// The same in steps of one build.
	stepped := (*VersionHistory)(nil)
	for range 4 {
		if stepped, err = ScanVersionHistory(context.Background(), store, stepped, 1, 2, nil); err != nil {
			t.Fatal(err)
		}
	}
	if !reflect.DeepEqual(stepped, h) {
		t.Error("history scanned one build at a time differs from a full scan")
	}
	if !reflect.DeepEqual(resumed, h) {
		t.Error("resumed history differs from a full scan")
	}

	// Saving and loading.
	path := filepath.Join(t.TempDir(), "sub", "history.gob")
	if got, err := LoadVersionHistory(path); got != nil || err != nil {
		t.Errorf("missing file: %v, %v", got, err)
	}
	if err := SaveVersionHistory(path, h); err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadVersionHistory(path)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(loaded, h) {
		t.Error("loaded history differs")
	}

	// A history that does not fit the store is not reused.
	other := &VersionHistory{Builds: []VersionHistoryBuild{{Label: "2023-01-01", IndexSize: 1}}, Files: map[stingray.FileID][]VersionRun{}}
	fresh, err := ScanVersionHistory(context.Background(), store, other, 0, 2, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(fresh, h) {
		t.Error("history from another store was reused")
	}

	// Canceling keeps nothing half done.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	part, err := ScanVersionHistory(ctx, store, nil, 0, 2, nil)
	if err == nil {
		t.Error("canceled scan reported no error")
	}
	if part == nil || len(part.Builds) != 0 {
		t.Errorf("canceled scan: %+v", part)
	}
}
