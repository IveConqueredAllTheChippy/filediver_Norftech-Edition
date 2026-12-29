// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package material

import (
	"encoding/binary"
	"testing"
)

// madeUpLibrary builds a shader_library with one variant (a texture, a constant buffer with one
// value, one pass that is drawn additively from both sides) and one pixel shader. The render
// states start with number 14: the old reader took the first one for a list length.
func madeUpLibrary(passSize, passList int) []byte {
	le := binary.LittleEndian
	b := make([]byte, gpuLibraryHeaderSize)
	block := func(n int) []byte {
		for len(b)%8 != 0 {
			b = append(b, 0)
		}
		at := len(b)
		b = append(b, make([]byte, n)...)
		return b[at:]
	}
	u32 := func(p []byte, at int, v uint32) { le.PutUint32(p[at:], v) }
	u32(b, 0x08, 1) // variants
	u32(b, 0x18, 1) // shader names
	u32(b, 0x30, 1) // program blocks

	v := block(gpuVariantSize)
	u32(v, 0, 100)
	u32(v, 0x10, 2) // bindings
	u32(v, 0x28, 1) // constant buffers
	u32(v, 0x50, 1) // passes
	c := block(gpuConditionSize)
	u32(c, 0, 200)
	u32(c, 0x10, 1)

	cb := block(0x18)
	u32(cb, 8, 1)
	u32(cb, 0x10, 16)
	pass := block(passSize)
	u32(pass, 0, 300)
	u32(pass, passList, 0)
	bind := block(2 * 0xc)
	u32(bind, 0, 401)
	u32(bind, 4, uint32(BindingTexture))
	u32(bind, 0xc, 402)
	val := block(0x14)
	u32(val, 0, 3)
	u32(val, 8, 403)
	u32(val, 16, 16)

	ctx := block(0x18)
	u32(ctx, 0, contextDefault.Value)
	u32(ctx, 0x10, 1)
	rule := block(0x18)
	u32(rule, 0, 100)

	pb := block(0x10)
	u32(pb, 8, 1)
	p := block(gpuProgramSize)
	states := [][2]uint32{{14, 0}, {StateCull, 1}, {StateDepthWrite, 0}, {StateBlendOn, 1}, {StateSrcBlend, 2}, {StateDstBlend, 2}}
	u32(p, 8, uint32(len(states)))
	stage := 0x20 + int(StagePixel)*gpuStageSize
	u32(p, stage+8, 32)
	u32(p, stage+0xc, 500)
	u32(p, stage+0x18, 1)
	st := block(len(states) * 0x10)
	for i, s := range states {
		u32(st, i*0x10, s[0])
		u32(st, i*0x10+8, s[1])
	}
	for k := range NumStages {
		if k == StagePixel {
			copy(block(32), "DXBC")
		}
		block(4) // the shader id again
		if k == StagePixel {
			slot := block(0x10)
			u32(slot, 0, 1) // second binding
			u32(slot, 4, 16)
		}
		block(0)
	}
	return b
}

func TestShaderLibrary(t *testing.T) {
	for _, l := range passLayouts {
		data := madeUpLibrary(l[0], l[1])
		lib, err := ParseShaderLibrary(data)
		if err != nil {
			t.Fatalf("pass size 0x%x: %v", l[0], err)
		}
		v := lib.DefaultVariant()
		if v == nil || v.ID.Value != 100 || len(v.Textures()) != 1 || v.Textures()[0].Value != 401 {
			t.Fatalf("variant %+v", v)
		}
		sh := v.Passes[0].Stages[StagePixel]
		if sh == nil || sh.ID != 500 || len(sh.Code) != 32 {
			t.Fatalf("shader %+v", sh)
		}
		// a slot counts textures too: 1 is the second binding, the only constant buffer
		if cb := v.BoundBuffer(sh.ConstantBuffers[0]); cb == nil || cb.Name.Value != 402 || cb.Variables[0].Name.Value != 403 {
			t.Fatalf("buffer %+v", cb)
		}
		if p := &v.Passes[0]; p.Blend() != BlendAdditive || !p.TwoSided() || p.WritesDepth() {
			t.Fatalf("blend %v, two sided %v, depth %v", p.Blend(), p.TwoSided(), p.WritesDepth())
		}
		// damaged files give an error, never a crash
		for n := range data[:len(data)-8] {
			if _, err := ParseShaderLibrary(data[:n]); err == nil {
				t.Fatalf("no error with only %d of %d bytes", n, len(data))
			}
		}
		for i := 0; i < len(data); i += 4 {
			bad := append([]byte{}, data...)
			binary.LittleEndian.PutUint32(bad[i:], 0xfffffff0)
			_, _ = ParseShaderLibrary(bad)
		}
	}
}
