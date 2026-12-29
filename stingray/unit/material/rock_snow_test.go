// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package material

import (
	"testing"

	"github.com/xypwn/filediver/stingray"
)

func TestSnowOnRocks(t *testing.T) {
	for cover, want := range map[string]bool{
		"content/art_shared/textures/dummy_weathering_albedo_graded":                          true, // no planet
		"content/env_shared_arctic/assets/weathering/arctic_weathering_albedo_graded":         true,
		"content/planet_forest_moor/assets/rocks/textures/moor_rock_weathering_albedo_graded": false,
	} {
		got := SnowOnRocks(func(id stingray.FileID) stingray.FileID { return stingray.NewFileID(stingray.Sum(cover), id.Type) })
		if got != want {
			t.Errorf("%v: snow %v, want %v", cover, got, want)
		}
	}
}
