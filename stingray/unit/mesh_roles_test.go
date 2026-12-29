// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package unit

import (
	"encoding/binary"
	"math"
	"testing"

	"github.com/xypwn/filediver/stingray"
)

func TestHeightAt(t *testing.T) {
	const n = 3
	terrain := &TerrainInfo{Textures: []TerrainTexture{{Resolution: n}}}
	terrain.Min, terrain.Max = [3]float32{-1, -1, -2}, [3]float32{1, 1, 2}
	// Rises along +x only: low, middle, top.
	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			terrain.HeightmapData = binary.LittleEndian.AppendUint16(terrain.HeightmapData, uint16(math.Round(float64(x)*65535/2)))
		}
	}
	for _, c := range []struct{ x, y, want float32 }{{-1, 0, -2}, {0, 0, 0}, {0.5, -1, 1}, {1, 1, 2}} {
		h, normal, ok := terrain.HeightAt(c.x, c.y)
		if !ok || math.Abs(float64(h-c.want)) > 0.001 {
			t.Errorf("height at %v, %v: %v %v, want %v", c.x, c.y, h, ok, c.want)
		}
		if normal[0] >= 0 || math.Abs(float64(normal[1])) > 0.001 || normal[2] <= 0 {
			t.Errorf("normal at %v, %v leans the wrong way: %v", c.x, c.y, normal)
		}
	}
	if _, _, ok := terrain.HeightAt(1.01, 0); ok {
		t.Error("a height outside the terrain")
	}
	if _, _, ok := (&TerrainInfo{}).HeightAt(0, 0); ok {
		t.Error("a height without a height map")
	}
}

func TestMeshUses(t *testing.T) {
	names := []string{"g_body", "g_body_LOD1", "g_wreck", "g_shadow", "g_occluder", "g_volume", "g_body_LOD3", "g_hidden"}
	flags := []MeshHeaderType{1 | 2, 1 | 2, 1 | 2, 2, MeshFlagOccluder, MeshFlagVolume, 1, 1}
	info := &Info{HiddenAtSpawn: make([]bool, len(names))}
	byHash := map[stingray.ThinHash]string{}
	for i, name := range names {
		var m MeshInfo
		m.Header.MeshName, m.Header.MeshType = stingray.Sum(name).Thin(), flags[i]
		byHash[m.Header.MeshName] = name
		info.MeshInfos = append(info.MeshInfos, m)
	}
	info.HiddenAtSpawn[7] = true
	info.VisibilityGroups = []VisibilityGroup{{Name: stingray.Sum("destroyed").Thin(), Meshes: []uint32{2, 99}}}
	near, far := LODEntry{Indices: []uint32{0}}, LODEntry{Indices: []uint32{1}}
	near.Detail.Max, far.Detail.Max = 2, 1
	info.LODGroups = []LODGroup{{Entries: []LODEntry{far, near}}}
	want := []MeshUse{{MeshVisual, false}, {MeshVisual, true}, {MeshDestroyed, false}, {MeshShadow, false},
		{MeshOccluder, false}, {MeshHelper, false}, {MeshVisual, true}, {MeshDestroyed, false}}
	for i, got := range info.MeshUses(func(h stingray.ThinHash) string { return byHash[h] }) {
		if got != want[i] {
			t.Errorf("%v: %v, want %v", names[i], got, want[i])
		}
	}
}
