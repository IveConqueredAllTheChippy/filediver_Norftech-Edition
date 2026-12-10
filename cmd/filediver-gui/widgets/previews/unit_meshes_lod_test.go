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

// The cut dune_walker rifle (2024-07-10): its LODs and shadow meshes have no
// known names, only its two collision meshes do.
func TestPickUnitMeshesLOD(t *testing.T) {
	names := map[stingray.ThinHash]string{}
	name := func(s string) stingray.ThinHash {
		h := stingray.Sum(s).Thin()
		names[h] = s
		return h
	}
	lookup := func(h stingray.ThinHash) string {
		if s, ok := names[h]; ok {
			return s
		}
		return fmt.Sprintf("0x%08x", h.Value)
	}
	bones := []unit.Bone{
		{NameHash: name("root"), ParentIndex: 0},
		{NameHash: name("shadow_mesh"), ParentIndex: 0},
		{NameHash: stingray.ThinHash{Value: 0x84fbe4d9}, ParentIndex: 1}, // 2: shadow LOD0
		{NameHash: name("game_mesh"), ParentIndex: 0},
		{NameHash: stingray.ThinHash{Value: 0x31fc377d}, ParentIndex: 3}, // 4: body LOD0
		{NameHash: stingray.ThinHash{Value: 0x3692fd01}, ParentIndex: 3}, // 5: body LOD1
		{NameHash: name("collision"), ParentIndex: 0},
		{NameHash: name("c_body"), ParentIndex: 6}, // 7
	}
	mesh := func(n stingray.ThinHash, node uint32, tris uint32) unit.MeshInfo {
		return unit.MeshInfo{Header: unit.MeshHeader{MeshName: n, MeshType: unit.MeshTypeUnknown01, TransformIdx: node},
			Groups: []unit.MeshGroup{{NumIndices: tris * 3}}}
	}
	meshes := []unit.MeshInfo{
		mesh(stingray.ThinHash{Value: 0x84fbe4d9}, 2, 2860),
		mesh(stingray.ThinHash{Value: 0x3692fd01}, 5, 9538),
		mesh(stingray.ThinHash{Value: 0x31fc377d}, 4, 19077),
		mesh(name("c_body"), 7, 82),
	}
	lod := unit.LODGroup{Entries: []unit.LODEntry{{Indices: []uint32{1}}, {Indices: []uint32{2, 0}}}}
	lod.Entries[0].Detail.Min, lod.Entries[0].Detail.Max = 0.25, 0.5
	lod.Entries[1].Detail.Min, lod.Entries[1].Detail.Max = 0.5, 1
	info := &unit.Info{Bones: bones, MeshInfos: meshes, LODGroups: []unit.LODGroup{lod}}

	picks, shown, err := pickUnitMeshes(info, meshes, lookup)
	if err != nil {
		t.Fatal(err)
	}
	var on []int
	for obj, idx := range picks {
		if shown[obj] {
			on = append(on, idx)
		}
	}
	if len(on) != 1 || on[0] != 2 {
		t.Fatalf("shown meshes %v, want only the body LOD0 (2); picks %v shown %v", on, picks, shown)
	}

	// Without LOD groups the largest unnamed mesh wins over the named collision
	// mesh (fork item 58), so the rifle still shows its body.
	picks, shown, _ = pickUnitMeshes(&unit.Info{Bones: bones, MeshInfos: meshes}, meshes, lookup)
	if shown["c_body"] || !shown["highest-detail"] || picks["highest-detail"] != 2 {
		t.Fatalf("no LOD groups: picks %v shown %v", picks, shown)
	}
}
