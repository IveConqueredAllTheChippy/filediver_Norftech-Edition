// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package previews

import (
	"fmt"
	"testing"

	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/unit"
)

func testMesh(name string, typ unit.MeshHeaderType, tris uint32) unit.MeshInfo {
	var mi unit.MeshInfo
	mi.Header.MeshName = stingray.Sum(name).Thin()
	mi.Header.MeshType = typ
	mi.Groups = []unit.MeshGroup{{NumIndices: tris * 3}}
	return mi
}

func TestPickUnitMeshesUnnamedBeatsHelpers(t *testing.T) {
	known := map[stingray.ThinHash]string{}
	for _, n := range []string{"c_body", "c_bipod", "medi_c"} {
		known[stingray.Sum(n).Thin()] = n
	}
	lookup := func(h stingray.ThinHash) string {
		if n, ok := known[h]; ok {
			return n
		}
		return fmt.Sprintf("0x%08x", h.Value)
	}
	// Like the cut dune_walker rifle: two named collision meshes, unnamed LODs.
	rifle := []unit.MeshInfo{
		testMesh("lod0?", 0x109, 19077), testMesh("lod1?", 0x109, 9538),
		testMesh("c_bipod", 0x100, 12), testMesh("c_body", 0x100, 82),
	}
	picks, shown, err := pickUnitMeshes(nil, rifle, lookup)
	if err != nil {
		t.Fatal(err)
	}
	if len(picks) != 1 || picks["highest-detail"] != 0 || !shown["highest-detail"] {
		t.Fatalf("rifle: picks %v shown %v", picks, shown)
	}
	// Like the SEAF medic backpack: one weak-rule named mesh, no unnamed one.
	medic := []unit.MeshInfo{testMesh("medi_c", 0x109, 500)}
	picks, shown, err = pickUnitMeshes(nil, medic, lookup)
	if err != nil || !shown["medi_c"] || len(picks) != 1 {
		t.Fatalf("medic: picks %v shown %v err %v", picks, shown, err)
	}
}
