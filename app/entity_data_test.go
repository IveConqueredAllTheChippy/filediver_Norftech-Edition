// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	datalib "github.com/xypwn/filediver/datalibrary"
	"github.com/xypwn/filediver/stingray"
)

// TestUseBuildEntityData opens builds' tables from HD2_BUILD_TABLES_DIR, which holds
// <build>_dl_library.dl_typelib and <build>_generated_entities.dl_bin files, without a key:
// plain builds are read directly, sealed ones come from the embedded entity data.
func TestUseBuildEntityData(t *testing.T) {
	dir := os.Getenv("HD2_BUILD_TABLES_DIR")
	if dir == "" {
		t.Skip("HD2_BUILD_TABLES_DIR not set")
	}
	defer datalib.UseEntityData(nil)
	ents, _ := filepath.Glob(filepath.Join(dir, "*_generated_entities.dl_bin"))
	for _, e := range ents {
		build := strings.TrimSuffix(filepath.Base(e), "_generated_entities.dl_bin")
		tl, _ := os.ReadFile(filepath.Join(dir, build+"_dl_library.dl_typelib"))
		eb, _ := os.ReadFile(e)
		fsys := fstest.MapFS{
			"game/dl_library.dl_typelib":     {Data: tl},
			"game/generated_entities.dl_bin": {Data: eb},
		}
		source := useBuildEntityData(fsys, nil)
		mounts, _ := datalib.ParseMountComponents()
		masks, _ := datalib.ParseVisibilityMasks()
		_, lav := mounts[stingray.Sum("content/fac_helldivers/vehicles/lav/lav")]
		t.Logf("%v: source %q, %d mounts, %d masks, lav %v", build, source, len(mounts), len(masks), lav)
		if source == "" {
			t.Errorf("%v: no entity data", build)
		}
	}
}
