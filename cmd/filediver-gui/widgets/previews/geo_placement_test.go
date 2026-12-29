// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package previews

import (
	"testing"

	"github.com/xypwn/filediver/cmd/filediver-gui/widgets/previews/materials"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/unit"
	"github.com/xypwn/filediver/stingray/unit/material"
)

func thin(s string) stingray.ThinHash { return stingray.Sum(s).Thin() }

// robotics_module_hellpods' layout (2026-12-08): no own mesh list, the mesh g_ref sits
// on a bone of the same name under game_mesh; another g_ref bone elsewhere must lose.
func TestGeoMeshPlacementByBone(t *testing.T) {
	info := &unit.Info{Bones: []unit.Bone{
		{NameHash: thin("StingrayEntityRoot")},
		{NameHash: thin("g_ref"), ParentIndex: 0},
		{NameHash: thin("game_mesh"), ParentIndex: 0},
		{NameHash: thin("g_ref"), ParentIndex: 2},
	}}
	aabb, aabbIdx, trIdx := geoMeshPlacement(info, thin("g_ref"))
	if aabbIdx != 3 || trIdx != 3 || aabb.Min != aabb.Max {
		t.Fatalf("got box %v bones %d/%d, want no box and bone 3", aabb, aabbIdx, trIdx)
	}
	// listed in the unit's own table: box and both bones from there (FORK.md 164)
	info.MeshInfos = []unit.MeshInfo{{Header: unit.MeshHeader{MeshName: thin("g_ref"), AABBTransformIndex: 1, TransformIdx: 2,
		AABB: unit.AABB{Min: [3]float32{-1, -1, -1}, Max: [3]float32{1, 1, 1}}}}}
	aabb, aabbIdx, trIdx = geoMeshPlacement(info, thin("g_ref"))
	if aabbIdx != 1 || trIdx != 2 || aabb.Max[0] != 1 {
		t.Fatalf("listed mesh: got box %v bones %d/%d", aabb, aabbIdx, trIdx)
	}
	if _, a, tr := geoMeshPlacement(&unit.Info{}, thin("nothing")); a != 0 || tr != 0 {
		t.Fatalf("no bone: got %d/%d, want 0/0", a, tr)
	}
}

func TestShieldKind(t *testing.T) {
	mat := &material.Material{BaseMaterial: stingray.Sum("content/effects/base_shaders/uber_shield_base_skinning")}
	if !materials.IsShieldMaterial(mat) {
		t.Fatal("uber_shield_base_skinning is a shield")
	}
	if k := materialSeeThroughKind("m_shield", stingray.Hash{}, mat, nil); k != seeThroughShield {
		t.Fatalf("kind %v, want shield", k)
	}
	if materials.IsShieldMaterial(&material.Material{BaseMaterial: stingray.Sum("content/art_shared/base_shaders/customization/weapon_customization_decal")}) {
		t.Fatal("a ballistic shield's paint is not an energy shield")
	}
	viewportShields = false
	defer func() { viewportShields = true }()
	if seeThroughShield.active() {
		t.Fatal("shields off must not be active")
	}
}
