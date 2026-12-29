// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package previews

import (
	"encoding/binary"
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/xypwn/filediver/stingray/level"
	"github.com/xypwn/filediver/stingray/unit"
)

func TestStandOnTerrain(t *testing.T) {
	info := unit.TerrainInfo{Textures: []unit.TerrainTexture{{Resolution: 2}}}
	info.Min, info.Max = [3]float32{-1, -1, -1}, [3]float32{1, 1, 1}
	for _, h := range []uint16{0, 65535, 0, 65535} { // 45 degrees up along the file's +x
		info.HeightmapData = binary.LittleEndian.AppendUint16(info.HeightmapData, h)
	}
	ground := sceneGround{info: info, matrix: mgl32.Translate3D(10, 0, 5)}
	object := mgl32.Translate3D(10.5, 0, 5)

	m, ok := ground.stand(object, level.Grounding{Mode: level.GroundHeight})
	if !ok || m.Col(3).Vec3().Sub(mgl32.Vec3{10.5, 0, 5.5}).Len() > 0.001 {
		t.Errorf("stands at %v", m.Col(3))
	}
	m, ok = ground.stand(object, level.Grounding{Mode: level.GroundHeight | level.GroundTilt})
	up := m.Col(2).Vec3()
	if s := float32(math.Sqrt2 / 2); !ok || up.Sub(mgl32.Vec3{-s, 0, s}).Len() > 0.001 {
		t.Errorf("tilted up is %v", up)
	}
	if _, ok := ground.stand(mgl32.Translate3D(20, 0, 0), level.Grounding{Mode: level.GroundHeight}); ok {
		t.Error("stood on ground that is not there")
	}
}
