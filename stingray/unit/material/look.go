// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package material

import (
	"bytes"

	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/unit/material/d3d"
	d3dops "github.com/xypwn/filediver/stingray/unit/material/d3d/opcodes"
)

// Look is what a base shader's own render states say about how its materials are drawn
// (FORK.md 161), instead of guessing it from names.
type Look struct {
	Blend      BlendMode
	TwoSided   bool
	DepthWrite bool
	Emissive   bool              // draws light on top of an opaque surface (an extra additive pass)
	Cutout     bool              // the shader throws pixels away (holes in leaves, grilles, decals)
	Layer      stingray.ThinHash // the pass this was read from
}

var (
	contextDefault = stingray.Sum("default").Thin()

	// Passes of the default context that are not the material's own picture.
	helperLayers = map[stingray.ThinHash]bool{
		stingray.Sum("wireframe").Thin():      true,
		stingray.Sum("selection").Thin():      true,
		stingray.Sum("selection_mask").Thin(): true,
		stingray.Sum("shadow_caster").Thin():  true,
		stingray.Sum("depth_prepass").Thin():  true,
		stingray.Sum("velocity").Thin():       true,
	}
)

// DefaultVariant is the variant the game uses for normal drawing: the first rule of the default
// context whose variant exists. nil if there is none.
func (s *ShaderSet) DefaultVariant() *ShaderVariant {
	for _, sh := range s.Shaders {
		for _, c := range sh.Contexts {
			if c.Name != contextDefault {
				continue
			}
			for _, r := range c.Conditions {
				if v := s.Variant(r.Variant); v != nil && len(v.Passes) > 0 {
					return v
				}
			}
		}
	}
	return nil
}

// Look reads the set's look. ok is false when it has no normal drawing pass (shadow-only and
// helper shaders).
func (s *ShaderSet) Look() (look Look, ok bool) {
	v := s.DefaultVariant()
	if v == nil {
		return Look{}, false
	}
	var opaque, blended *Pass
	emissive := false
	for i := range v.Passes {
		p := &v.Passes[i]
		if p.Stages[StagePixel] == nil || helperLayers[p.Layer] {
			continue
		}
		if mask, ok := p.State(StateWriteMask); ok && mask == 0 {
			continue // draws no colour
		}
		if fill, _ := p.State(StateFill); fill == 2 {
			continue // wireframe
		}
		mode := p.Blend()
		switch {
		case mode == BlendOpaque:
			if opaque == nil {
				opaque = p
			}
		case mode == BlendAdditive:
			emissive = true
			fallthrough
		default:
			// a multiply pass prepares the background for another one: any other mode wins
			if blended == nil || blended.Blend() == BlendMultiply {
				blended = p
			}
		}
	}
	main := opaque
	if main == nil {
		main = blended
	}
	if main == nil {
		return Look{}, false
	}
	return Look{
		Blend:      main.Blend(),
		TwoSided:   main.TwoSided(),
		DepthWrite: main.WritesDepth(),
		Emissive:   emissive && opaque != nil,
		Cutout:     main.Stages[StagePixel].discards(),
		Layer:      main.Layer,
	}, true
}

// discards says whether the shader's code has a discard instruction.
func (s *Shader) discards() bool {
	d, err := d3d.ParseDXBC(bytes.NewReader(s.Code))
	if err != nil {
		return false
	}
	for _, op := range d.ShaderCode.Opcodes {
		if t, ok := op.(*d3dops.InstructionToken); ok && t.IsDiscard() {
			return true
		}
	}
	return false
}
