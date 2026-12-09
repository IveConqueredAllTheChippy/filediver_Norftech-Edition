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
