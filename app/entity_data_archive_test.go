// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package app

import (
	"errors"
	"os"
	"testing"

	"github.com/xypwn/filediver/buildarchive/buildarchivetest"
	datalib "github.com/xypwn/filediver/datalibrary"
	"github.com/xypwn/filediver/tablekey"
)

// TestEntityDataFromArchivedBuild reads a build's mounts and units straight from a chunk
// store (the Kit Assembler's "parts from build" picker), without opening the build: a
// synthetic store whose one build carries filediver's plain live tables, and a second
// build whose entity table is not plain (sealed, unknown: no data, ErrSealed).
func TestEntityDataFromArchivedBuild(t *testing.T) {
	tl, err := os.ReadFile("../datalibrary/dl_library.dl_typelib")
	if err != nil {
		t.Skip(err)
	}
	ents, err := os.ReadFile("../datalibrary/generated_entities.dl_bin")
	if err != nil {
		t.Skip(err)
	}
	sealed := append([]byte("not a plain table"), make([]byte, 64)...)
	dir := buildarchivetest.WriteStore(t, map[string]map[string][]byte{
		"2024-02-08": {"data/game/dl_library.dl_typelib": tl, "data/game/generated_entities.dl_bin": ents},
		"2024-05-14": {"data/game/dl_library.dl_typelib": sealed, "data/game/generated_entities.dl_bin": sealed},
	}, 1<<20)
	s, err := OpenArchiveStore(dir)
	if err != nil {
		t.Fatal(err)
	}

	b, err := s.Find("2024-02-08")
	if err != nil {
		t.Fatal(err)
	}
	fsys, err := b.DataFS()
	if err != nil {
		t.Fatal(err)
	}
	gotTL, gotEnts, err := ReadEntityTables(fsys, nil)
	if err != nil {
		t.Fatal(err)
	}
	d, err := ExtractEntityTables(gotTL, gotEnts)
	if err != nil {
		t.Fatal(err)
	}
	live, err := datalib.ParseMountComponents()
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Mounts) == 0 || len(d.Mounts) != len(live) || len(d.Units) == 0 {
		t.Fatalf("archived build: %d mounts (live %d), %d units", len(d.Mounts), len(live), len(d.Units))
	}
	// LoadBuildEntityData leaves the global parsers alone
	d2, source, err := LoadBuildEntityData(fsys, nil)
	if err != nil || d2 == nil || source != "this game build's tables" {
		t.Fatalf("LoadBuildEntityData: %v %q %v", d2 != nil, source, err)
	}

	b, err = s.Find("2024-05-14")
	if err != nil {
		t.Fatal(err)
	}
	fsys, _ = b.DataFS()
	if _, _, err := ReadEntityTables(fsys, nil); !errors.Is(err, tablekey.ErrSealed) {
		t.Fatalf("sealed build: want ErrSealed, got %v", err)
	}
	if d, err := EmbeddedEntityData(fsys); d != nil || err != nil {
		t.Fatalf("unknown sealed build: want no data, got %v %v", d != nil, err)
	}
}
