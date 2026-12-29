// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package hd1

import (
	_ "embed"
	"fmt"
	"strings"
	"sync"

	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/unit/material"
)

//go:embed shaders.txt
var shadersText string

// Blend is how a material is drawn over what is behind it.
type Blend uint8

const (
	BlendOpaque Blend = iota
	BlendCutout       // opaque, with holes where the diffuse map's opacity is below a half
	BlendAlpha        // mixed by its opacity
	BlendGlow         // added to what is behind it
)

var blendNames = [...]string{"opaque", "cutout", "alpha", "glow"}

func (b Blend) String() string { return blendNames[b] }

// Traits are what a shader does beyond drawing its maps.
type Traits uint8

const (
	TraitTint         Traits = 1 << iota // vertex colours tint it
	TraitWater                           // a water surface
	TraitMoveDiffuse                     // uv_speed or uv_rotation_speed move the diffuse map ...
	TraitMoveNormal                      // ... the normal map
	TraitMoveMaterial                    // ... the material map
	TraitMoveLight                       // ... the self illumination map
	TraitProjector                       // a box that lays its map on what is inside, along its y axis
)

var traitNames = map[string]Traits{
	"tint":                   TraitTint,
	"water":                  TraitWater,
	"move_diffuse":           TraitMoveDiffuse,
	"move_normal":            TraitMoveNormal,
	"move_material":          TraitMoveMaterial,
	"move_self_illumination": TraitMoveLight,
	"projector":              TraitProjector,
}

type shader struct {
	number stingray.ThinHash
	file   stingray.Hash
	blend  Blend
	traits Traits
}

var shaders = sync.OnceValue(func() (res struct {
	byNumber map[stingray.ThinHash]shader
	byFile   map[stingray.Hash]shader
}) {
	res.byNumber = make(map[stingray.ThinHash]shader)
	res.byFile = make(map[stingray.Hash]shader)
	for line := range strings.Lines(shadersText) {
		if strings.HasPrefix(line, "//") {
			continue
		}
		var s shader
		var blend string
		if _, err := fmt.Sscanf(line, "%x %x %s", &s.number.Value, &s.file.Value, &blend); err != nil {
			panic(fmt.Sprintf("hd1: shaders.txt: %q: %v", line, err))
		}
		for _, name := range strings.Fields(line)[3:] {
			s.traits |= traitNames[name]
		}
		for i, name := range blendNames {
			if name == blend {
				s.blend = Blend(i)
			}
		}
		res.byNumber[s.number] = s
		res.byFile[s.file] = s
	}
	return res
})

// shaderFile returns the shader file a material's shader number stands for, or
// the number in the upper half of a hash if it isn't known.
func shaderFile(number stingray.ThinHash) stingray.Hash {
	if s, ok := shaders().byNumber[number]; ok {
		return s.file
	}
	return stingray.Hash{Value: uint64(number.Value) << 32}
}

// ShaderNumber is the reverse of what a converted material's BaseMaterial is made with.
func ShaderNumber(base stingray.Hash) uint32 {
	if s, ok := shaders().byFile[base]; ok {
		return s.number.Value
	}
	return uint32(base.Value >> 32)
}

// MaterialBlend returns how a converted material is drawn. Materials with an
// unknown shader (none in the game) are opaque.
func MaterialBlend(mat *material.Material) Blend {
	return shaders().byFile[mat.BaseMaterial].blend
}

// MaterialTraits returns what a converted material's shader does beyond drawing its maps.
func MaterialTraits(mat *material.Material) Traits {
	return shaders().byFile[mat.BaseMaterial].traits
}
