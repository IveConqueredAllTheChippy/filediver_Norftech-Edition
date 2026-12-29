// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package d3dops

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"slices"
	"strings"
)

// Register, view dimension and return type of a declared texture (FORK.md 162). Shaders without
// a resource definition chunk still declare their inputs in the code.
func (s *DclResource) Declared() (register uint32, dim ShaderResourceViewDimension, ret ShaderResourceReturnType, ok bool) {
	r := bytes.NewReader(s.data)
	operand, err := ParseOperand(r, ShaderOpcodeType(s.opcode&TYPE_MASK))
	if err != nil || len(operand.Indices) == 0 {
		return 0, 0, 0, false
	}
	var token ResourceReturnToken
	if err := binary.Read(r, binary.LittleEndian, &token); err != nil {
		return 0, 0, 0, false
	}
	switch RESOURCE_DIMENSION((s.opcode & RESOURCE_DIMENSION_MASK) >> RESOURCE_DIMENSION_SHIFT) {
	case RESOURCE_DIMENSION_BUFFER:
		dim = BUFFER
	case RESOURCE_DIMENSION_TEXTURE1D:
		dim = TEXTURE_1D
	case RESOURCE_DIMENSION_TEXTURE2D:
		dim = TEXTURE_2D
	case RESOURCE_DIMENSION_TEXTURE2DMS, RESOURCE_DIMENSION_TEXTURE2DMSARRAY:
		dim = TEXTURE_2D_MULTISAMPLED
	case RESOURCE_DIMENSION_TEXTURE3D:
		dim = TEXTURE_3D
	case RESOURCE_DIMENSION_TEXTURECUBE:
		dim = TEXTURE_CUBE
	case RESOURCE_DIMENSION_TEXTURE1DARRAY:
		dim = TEXTURE_1D_ARRAY
	case RESOURCE_DIMENSION_TEXTURE2DARRAY:
		dim = TEXTURE_2D_ARRAY
	case RESOURCE_DIMENSION_TEXTURECUBEARRAY:
		dim = TEXTURE_CUBE_ARRAY
	}
	return uint32(operand.Indices[0].Value), dim, ShaderResourceReturnType(token.X()), true
}

// Declared gives the register and size (in vec4s) of a declared constant buffer.
func (cb *DclConstantBuffer) Declared() (register, vec4s uint32, ok bool) {
	operand, err := ParseOperand(bytes.NewReader(cb.data), ShaderOpcodeType(cb.opcode&TYPE_MASK))
	if err != nil || len(operand.Indices) < 2 {
		return 0, 0, false
	}
	return uint32(operand.Indices[0].Value), uint32(operand.Indices[1].Value), true
}

// DclOther is a declaration without its own type (compute outputs, structured buffers...).
type DclOther struct {
	opcode uint32
}

func (d *DclOther) ToGLSL(_ []ConstantBuffer, _, _ []Element, _ []ResourceBinding) string {
	return fmt.Sprintf("// Declaration %v\n", ShaderOpcodeType(d.opcode&TYPE_MASK).ToString())
}

// memoryOpText writes an instruction on compute outputs and buffers as a call with the
// instruction's own name, e.g. STORE_UAV_TYPED(u0.xyzw, r1.xyyy, r0.xyzw), result first. GLSL has
// no direct counterpart; for reading it is enough.
func (tok *InstructionToken) memoryOpText(op ShaderOpcodeType, cbs []ConstantBuffer, isg, osg []Element, res []ResourceBinding) (string, bool) {
	name := op.ToString()
	if !slices.ContainsFunc([]string{"STORE_", "LD_UAV_", "LD_RAW", "LD_STRUCTURED", "ATOMIC_", "IMM_ATOMIC_"}, func(p string) bool { return strings.HasPrefix(name, p) }) {
		return "", false
	}
	args := make([]string, len(tok.operands))
	for i := range tok.operands {
		o := &tok.operands[i]
		mask := uint8(0xf)
		if i == 0 && !strings.HasPrefix(name, "ATOMIC_") {
			mask = o.Mask()
		}
		args[i] = o.ToGLSL(cbs, isg, osg, res, mask, i == 0, false)
	}
	return fmt.Sprintf("%s(%s);\n", name, strings.Join(args, ", ")), true
}

// IsDiscard says whether the instruction throws the pixel away.
func (tok *InstructionToken) IsDiscard() bool {
	return ShaderOpcodeType(tok.opcode&TYPE_MASK) == OPCODE_DISCARD
}
