// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package material

import (
	"encoding/binary"
	"fmt"
	"slices"
	"strings"

	"github.com/xypwn/filediver/stingray"
	d3dops "github.com/xypwn/filediver/stingray/unit/material/d3d/opcodes"
)

// ---- render states ----

// Render state ids the look of a material depends on. The numbers follow Direct3D's structures
// field by field; blend states come in blocks of eight, one per render target.
const (
	StateFill       = 0
	StateCull       = 1
	StateDepthTest  = 10
	StateDepthWrite = 11
	StateDepthFunc  = 12
	StateBlendOn    = 30
	StateSrcBlend   = 38
	StateDstBlend   = 46
	StateBlendOp    = 54
	StateWriteMask  = 94
)

// State returns a render state of the pass. ok is false when the pass doesn't set it, or takes
// it from a setting.
func (p *Pass) State(id int32) (value uint32, ok bool) {
	for _, s := range p.States {
		if s.ID == id {
			return s.Value, !s.FromVariable
		}
	}
	return 0, false
}

// BlendMode is how a pass mixes with what is behind it.
type BlendMode int

const (
	BlendOpaque        BlendMode = iota
	BlendAlpha                   // source alpha over the background
	BlendPremultiplied           // one, inverse source alpha
	BlendAdditive                // added to the background
	BlendMultiply                // darkens the background
	BlendOther
)

func (m BlendMode) String() string {
	return [...]string{"opaque", "alpha blend", "premultiplied blend", "additive", "multiply", "other blend"}[m]
}

// Direct3D blend factors.
const (
	d3dZero         = 1
	d3dOne          = 2
	d3dSrcColor     = 3
	d3dSrcAlpha     = 5
	d3dInvSrcAlpha  = 6
	d3dDestColor    = 9
	d3dSrc1Alpha    = 18
	d3dInvSrc1Alpha = 19
)

// Blend gives the pass's blend mode on its first render target.
func (p *Pass) Blend() BlendMode {
	if on, ok := p.State(StateBlendOn); !ok || on == 0 {
		return BlendOpaque
	}
	src, _ := p.State(StateSrcBlend)
	dst, _ := p.State(StateDstBlend)
	switch {
	case src == d3dOne && dst == d3dZero:
		return BlendOpaque
	case (src == d3dSrcAlpha || src == d3dSrc1Alpha) && (dst == d3dInvSrcAlpha || dst == d3dInvSrc1Alpha):
		return BlendAlpha
	case src == d3dOne && (dst == d3dInvSrcAlpha || dst == d3dInvSrc1Alpha):
		return BlendPremultiplied
	case dst == d3dOne:
		return BlendAdditive
	case src == d3dDestColor || src == d3dZero && dst == d3dSrcColor:
		return BlendMultiply
	}
	return BlendOther
}

// TwoSided says whether the pass draws back faces too.
func (p *Pass) TwoSided() bool {
	v, ok := p.State(StateCull)
	return ok && v == 1
}

// WritesDepth says whether the pass hides what is behind it.
func (p *Pass) WritesDepth() bool {
	v, ok := p.State(StateDepthWrite)
	return !ok || v != 0
}

func (p *Pass) describeStates() string {
	parts := []string{p.Blend().String()}
	switch v, _ := p.State(StateCull); v {
	case 1:
		parts = append(parts, "two-sided")
	case 2:
		parts = append(parts, "front faces hidden")
	}
	if on, ok := p.State(StateDepthTest); ok && on == 0 {
		parts = append(parts, "no depth test")
	}
	if !p.WritesDepth() {
		parts = append(parts, "no depth write")
	}
	if v, _ := p.State(StateFill); v == 2 {
		parts = append(parts, "wireframe")
	}
	return strings.Join(parts, ", ")
}

// ---- conditions ----

// Names lists the names a rule asks about (render_setting and its argument, platforms...).
func (c *Condition) Names() []stingray.ThinHash {
	if len(c.Expression) < 8 {
		return nil
	}
	n := int(binary.LittleEndian.Uint16(c.Expression[6:]))
	var l []stingray.ThinHash
	for i := range n {
		at := 8 + i*4
		if at+4 > len(c.Expression) {
			break
		}
		l = append(l, stingray.ThinHash{Value: binary.LittleEndian.Uint32(c.Expression[at:])})
	}
	return l
}

// ---- text ----

// VariableTypeName names a value's type.
func VariableTypeName(v ShaderVariable) string {
	names := map[uint32]string{0: "float", 1: "vec2", 2: "vec3", 3: "vec4", 4: "matrix", 5: "uint", 7: "bool", 8: "float list", 10: "resource", 12: "matrix list"}
	s, ok := names[v.Type]
	if !ok {
		s = fmt.Sprintf("type %d", v.Type)
	}
	if v.Count > 1 {
		s += fmt.Sprintf("[%d]", v.Count)
	}
	return s
}

// Describe writes the set as text: shader names with their contexts, then each variant with its
// inputs, values and passes. Variants with the same description are listed once.
func (s *ShaderSet) Describe(lookup func(stingray.ThinHash) string) string {
	var b strings.Builder
	for _, sh := range s.Shaders {
		fmt.Fprintf(&b, "shader %s\n", lookup(sh.Name))
		for _, c := range sh.Contexts {
			fmt.Fprintf(&b, "  context %s: %d rules\n", lookup(c.Name), len(c.Conditions))
			for _, r := range c.Conditions {
				var names []string
				for _, n := range r.Names() {
					names = append(names, lookup(n))
				}
				fmt.Fprintf(&b, "    variant %s", lookup(r.Variant))
				if len(names) > 0 {
					fmt.Fprintf(&b, " when (%s)", strings.Join(names, ", "))
				}
				b.WriteByte('\n')
			}
		}
	}
	same := map[string]string{}
	for i := range s.Variants {
		v := &s.Variants[i]
		body := v.describe(lookup)
		title := fmt.Sprintf("%d (%s)", i, lookup(v.ID))
		if first, ok := same[body]; ok {
			fmt.Fprintf(&b, "\nvariant %s: same inputs and passes as %s\n", title, first)
			continue
		}
		same[body] = title
		fmt.Fprintf(&b, "\nvariant %s\n%s", title, body)
	}
	return b.String()
}

func (v *ShaderVariant) describe(lookup func(stingray.ThinHash) string) string {
	var b strings.Builder
	for _, t := range v.Textures() {
		fmt.Fprintf(&b, "  texture %s\n", lookup(t))
	}
	for i, cb := range v.ConstantBuffers {
		fmt.Fprintf(&b, "  constant buffer %d %s, %d bytes\n", i+1, lookup(cb.Name), cb.Size)
		for _, x := range cb.Variables {
			fmt.Fprintf(&b, "    %4d %s %s\n", x.Offset, VariableTypeName(x), lookup(x.Name))
		}
	}
	for i := range v.Passes {
		p := &v.Passes[i]
		layer := "(no layer)"
		if p.Layer.Value != 0 {
			layer = lookup(p.Layer)
		}
		var stages []string
		for _, sh := range p.Stages {
			if sh != nil {
				stages = append(stages, sh.Stage.String())
			}
		}
		fmt.Fprintf(&b, "  pass %d %s: %s; %s\n", i, layer, p.describeStates(), strings.Join(stages, " + "))
	}
	return b.String()
}

// ---- values ----

// ShaderValues lists the constant buffer values called name. Its Used flag comes from the shader's
// own table, or, in shaders without one, from whether the code reads the value.
func (s *ShaderSet) ShaderValues(name stingray.ThinHash) []d3dops.Variable {
	var l []d3dops.Variable
	type key struct{ id, size uint32 }
	seen := map[key]bool{}
	s.AllShaders(func(vi, _ int, sh *Shader) bool {
		k := key{sh.ID, uint32(len(sh.Code))}
		if seen[k] {
			return true
		}
		seen[k] = true
		inTables := slices.ContainsFunc(s.Variants[vi].ConstantBuffers, func(cb ConstantBuffer) bool {
			return slices.ContainsFunc(cb.Variables, func(v ShaderVariable) bool { return v.Name == name })
		})
		if !inTables {
			return true
		}
		d, err := sh.DXBC(nil)
		if err != nil {
			return true
		}
		own := sh.hasOwnNames()
		var code string
		for _, cb := range d.ResourceDefinitions.ConstantBuffers {
			for _, v := range cb.Variables {
				if own {
					if stingray.Sum(v.Name).Thin() == name {
						l = append(l, v)
					}
					continue
				}
				if v.Name != identifier(name.String()) {
					continue
				}
				if code == "" {
					text, err := sh.GLSL(nil)
					if err != nil {
						continue // can't tell: leave it marked as used
					}
					_, code, _ = strings.Cut(text, "void main()")
				}
				if !strings.Contains(code, v.Name) {
					v.Flags &^= d3dops.ShaderVariableFlags_Used
				}
				l = append(l, v)
			}
		}
		return true
	})
	return l
}

// Names calls yield for every hashed name in the set, with what it names.
func (s *ShaderSet) Names(yield func(what string, name stingray.ThinHash)) {
	for _, sh := range s.Shaders {
		yield("shader", sh.Name)
		for _, c := range sh.Contexts {
			yield("context", c.Name)
			for i := range c.Conditions {
				for _, n := range c.Conditions[i].Names() {
					yield("condition", n)
				}
			}
		}
	}
	for i := range s.Variants {
		v := &s.Variants[i]
		for _, b := range v.Bindings {
			if b.Kind == BindingTexture {
				yield("texture", b.Name)
			} else {
				yield("input", b.Name)
			}
		}
		for _, cb := range v.ConstantBuffers {
			for _, x := range cb.Variables {
				yield("value", x.Name)
			}
		}
		for j := range v.Passes {
			p := &v.Passes[j]
			yield("layer", p.Layer)
			yield("flag", p.DebugFlag)
			for _, x := range p.Samplers {
				yield("sampler", x.Name)
			}
			for _, sh := range p.Stages {
				if sh == nil {
					continue
				}
				for _, x := range sh.Textures {
					yield("texture", x.Name)
				}
				for _, x := range sh.Outputs {
					yield("output", x.Name)
				}
			}
		}
	}
}
