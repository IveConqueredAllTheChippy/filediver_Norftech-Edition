// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package app

import (
	"os"
	"path/filepath"
	"testing"

	datalib "github.com/xypwn/filediver/datalibrary"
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
	p, err := tablekey.ReadGameFile(os.DirFS(filepath.Join(dir, "data")), "generated_customization_passive_bonuses.dl_bin", keys)
	if err != nil {
		t.Fatal(err)
	}
	a, err := tablekey.ReadGameFile(os.DirFS(filepath.Join(dir, "data")), "generated_customization_armor_sets.dl_bin", keys)
	if err != nil {
		t.Fatal(err)
	}
	noStr := func(uint32) string { return "" }
	pieceSize, passiveSize := datalib.PieceInfoSize, datalib.PassiveBonusSettingsSize
	if tl, terr := tablekey.ReadGameFile(os.DirFS(filepath.Join(dir, "data")), "dl_library.dl_typelib", keys); terr == nil {
		if n, ok := typeSizeFromTypelib(tl, uint32(datalib.Sum("HelldiverCustomizationPieceInfo"))); ok {
			pieceSize = n
		}
		if n, ok := typeSizeFromTypelib(tl, uint32(datalib.Sum("HelldiverCustomizationPassiveBonusSettings"))); ok {
			passiveSize = n
		}
	}
	passives, err := datalib.LoadPassiveBonusDefinitionsFromData(p, func(h stingray.Hash) string { return h.String() }, func(h stingray.ThinHash) string { return h.String() }, noStr, passiveSize)
	if err != nil {
		t.Fatal(err)
	}
	sets, err := datalib.LoadArmorSetDefinitionsFromData(a, map[uint32]string{}, passives, pieceSize)
	if err != nil {
		t.Fatal(err)
	}
	pieces := 0
	for _, s := range sets {
		pieces += len(s.UnitMetadata)
	}
	t.Logf("%v: %d passives, %d kits, %d pieces, piece size %d, passive size %d (plain=%v)", filepath.Base(dir), len(passives), len(sets), pieces, pieceSize, passiveSize, tablekey.LooksPlain(a))
}
