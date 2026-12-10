// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/tablekey"
)

// Every index entry must name a kit data file that lists that sum, and every file must be indexed.
func TestEmbeddedKitDataIndex(t *testing.T) {
	idx, err := kitDataIndex.idx()
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]bool{}
	for sum, name := range idx {
		f, err := kitDataFS.Open("kitdata/" + name)
		if err != nil {
			t.Fatalf("%v: %v", sum, err)
		}
		d, err := DecodeKitData(f)
		f.Close()
		if err != nil {
			t.Fatalf("%v: %v", name, err)
		}
		found := false
		for _, s := range d.SealedSHA256 {
			found = found || s == sum
		}
		if !found {
			t.Errorf("%v does not list %v", name, sum)
		}
		if len(d.Kits) == 0 {
			t.Errorf("%v has no kits", name)
		}
		if !files[name] {
			files[name] = true
			p, sets := d.Resolve(nil, func(h stingray.Hash) string { return "" }, func(stingray.ThinHash) string { return "" }, func(uint32) string { return "" })
			if len(p) == 0 || len(sets) == 0 {
				t.Errorf("%v resolves to %d passives, %d kits", name, len(p), len(sets))
			}
		}
	}
	entries, _ := kitDataFS.ReadDir("kitdata")
	for _, e := range entries {
		if e.Name() != KitDataIndexName && !files[e.Name()] {
			t.Errorf("%v is not in the index", e.Name())
		}
	}
	t.Logf("%d builds in %d files", len(idx), len(files))
}

// Manual check: HD2_TABLE_TEST_DIR=<folder with data/game/...> of a sealed build, no key.
func TestEmbeddedKitDataForBuild(t *testing.T) {
	dir := os.Getenv("HD2_TABLE_TEST_DIR")
	if dir == "" {
		t.Skip("HD2_TABLE_TEST_DIR not set")
	}
	d, err := embeddedKitData(os.DirFS(filepath.Join(dir, "data")))
	if err != nil || d == nil {
		t.Fatalf("no built-in kit data: %v", err)
	}
	t.Logf("%v: %d kits, %d passives", d.Build, len(d.Kits), len(d.Passives))
}

// Manual check against real game files: HD2_TABLE_TEST_DIR=<folder with data/game/...>; optional FILEDIVER_HD2_KEYFILE.
func TestReadGameTables(t *testing.T) {
	dir := os.Getenv("HD2_TABLE_TEST_DIR")
	if dir == "" {
		t.Skip("HD2_TABLE_TEST_DIR not set")
	}
	keys, err := tablekey.FromEnvOptional()
	if err != nil {
		t.Fatal(err)
	}
	d, err := ExtractBuildKitData(os.DirFS(filepath.Join(dir, "data")), keys)
	if err != nil {
		t.Fatal(err)
	}
	passives, sets := d.Resolve(map[uint32]string{}, func(h stingray.Hash) string { return h.String() }, func(h stingray.ThinHash) string { return h.String() }, func(uint32) string { return "" })
	pieces := 0
	for _, s := range sets {
		pieces += len(s.UnitMetadata)
	}
	t.Logf("%v: %d passives, %d kits, %d pieces", filepath.Base(dir), len(passives), len(sets), pieces)
}
