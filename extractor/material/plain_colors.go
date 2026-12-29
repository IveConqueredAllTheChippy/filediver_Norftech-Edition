// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package material

import (
	"github.com/qmuntal/gltf"

	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/unit/material"
)

// addPlainColors gives a material without a colour picture the one colour in its settings:
// lamps, warning lights and fences (FORK.md 159). They came out white.
func addPlainColors(mat *material.Material, out *gltf.Material) {
	pick := func(names ...string) (c [3]float32, ok bool) {
		for _, name := range names {
			if v := mat.Settings[stingray.Sum(name).Thin()]; len(v) >= 3 {
				for i := range c {
					c[i] = min(max(v[i], 0), 1)
				}
				return c, true
			}
		}
		return c, false
	}
	pbr := out.PBRMetallicRoughness
	if pbr == nil || pbr.BaseColorTexture != nil {
		return
	}
	if c, ok := pick("albedo_color", "base_color", "color"); ok && pbr.BaseColorFactor == nil {
		pbr.BaseColorFactor = &[4]float32{c[0], c[1], c[2], 1}
	}
	if c, ok := pick("emissive_color", "emissivebasecolor"); ok && out.EmissiveTexture == nil && out.EmissiveFactor == [3]float32{} {
		out.EmissiveFactor = c
	}
}
