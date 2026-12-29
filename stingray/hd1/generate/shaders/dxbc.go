// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package main

import (
	"bytes"
	"iter"
	"slices"
	"strings"
)

// Shader model 4 programs (DXBC), read just far enough to follow where a value goes: which
// textures are looked up with coordinates that move, and whether vertex colours tint the
// surface. Layout from the public Direct3D 10/11 headers (d3d11TokenizedProgramFormat.hpp).

const (
	opSample   = 69
	opSampleB  = 74
	opSincos   = 77
	opFirstDcl = 88
	opLastDcl  = 106
	opCustom   = 53

	operandTemp   = 0
	operandInput  = 1
	operandOutput = 2
	operandImm    = 4
	operandTex    = 7
	operandCB     = 8
)

// vectorOps combine all components of their inputs: dp2, dp3 and dp4.
var vectorOps = []uint32{15, 16, 17}

type operand struct {
	kind   uint32
	index  [3]uint32
	mask   uint8    // for results
	lanes  [4]uint8 // for inputs: which component each lane reads
	scalar bool
}

type instruction struct {
	op       uint32
	operands []operand
}

type program struct {
	kind    uint32 // 0 pixel, 1 vertex
	in, out map[string]uint32
	code    []instruction
	texture map[uint32]string    // by slot
	setting map[[2]uint32]string // by constant buffer slot and register
}

// programs returns the shader model 4 programs in a shader file, in order.
func programs(b []byte) iter.Seq[*program] {
	return func(yield func(*program) bool) {
		for {
			i := bytes.Index(b, []byte("DXBC"))
			if i < 0 || i+32 > len(b) {
				return
			}
			b = b[i:]
			size, chunks := int(le.Uint32(b[24:])), int(le.Uint32(b[28:]))
			if size < 32 || size > len(b) || 32+4*chunks > size {
				b = b[4:]
				continue
			}
			if p := parseProgram(b[:size], chunks); p != nil && !yield(p) {
				return
			}
			b = b[size:]
		}
	}
}

func parseProgram(b []byte, chunks int) (p *program) {
	defer func() {
		if recover() != nil { // cut off or of another layout
			p = nil
		}
	}()
	p = &program{texture: map[uint32]string{}, setting: map[[2]uint32]string{}}
	found := false
	for c := range chunks {
		off := le.Uint32(b[32+4*c:])
		body := b[off+8:][:le.Uint32(b[off+4:])]
		switch string(b[off : off+4]) {
		case "RDEF":
			p.names(body)
		case "ISGN":
			p.in = signature(body)
		case "OSGN":
			p.out = signature(body)
		case "SHDR":
			p.kind = le.Uint32(body) >> 16
			p.parse(body[8:])
			found = true
		}
	}
	if !found || p.kind > 1 {
		return nil
	}
	return p
}

func text(b []byte, at uint32) string {
	s, _, _ := bytes.Cut(b[at:], []byte{0})
	return string(s)
}

// signature returns the register of every input or output by its name.
func signature(b []byte) map[string]uint32 {
	res := make(map[string]uint32)
	for i := range le.Uint32(b) {
		e := b[8+24*i:]
		res[text(b, le.Uint32(e))+string(rune('0'+le.Uint32(e[4:])))] = le.Uint32(e[16:])
	}
	return res
}

// names reads what the program's textures and settings are called.
func (p *program) names(b []byte) {
	buffers := make(map[string]uint32)
	for i := range le.Uint32(b[8:]) {
		e := b[le.Uint32(b[12:])+32*i:]
		switch name, slot := text(b, le.Uint32(e)), le.Uint32(e[20:]); le.Uint32(e[4:]) {
		case 0:
			buffers[name] = slot
		case 2:
			p.texture[slot] = strings.TrimPrefix(name, "__tex_")
		}
	}
	for i := range le.Uint32(b) {
		e := b[le.Uint32(b[4:])+24*i:]
		slot := buffers[text(b, le.Uint32(e))]
		for j := range le.Uint32(e[4:]) {
			v := b[le.Uint32(e[8:])+24*j:]
			name, start, size := text(b, le.Uint32(v)), le.Uint32(v[4:]), le.Uint32(v[8:])
			for at := start / 4; at < (start+size+3)/4; at++ {
				p.setting[[2]uint32{slot, at}] = name
			}
		}
	}
}

func (p *program) parse(code []byte) {
	at := 0
	next := func() uint32 { v := le.Uint32(code[at:]); at += 4; return v }
	var read func() operand
	read = func() (o operand) {
		t := next()
		if t>>31 != 0 {
			next() // sign
		}
		o.kind = t >> 12 & 0xff
		o.mask = 15
		o.scalar = t&3 == 1
		if t&3 == 2 {
			switch t >> 2 & 3 {
			case 0:
				o.mask = uint8(t >> 4 & 15)
				o.lanes = [4]uint8{0, 1, 2, 3}
			case 1:
				for i := range o.lanes {
					o.lanes[i] = uint8(t >> (4 + 2*i) & 3)
				}
			default:
				c := uint8(t >> 4 & 3)
				o.lanes = [4]uint8{c, c, c, c}
			}
		}
		if o.kind == operandImm {
			for range map[uint32]int{1: 1, 2: 4}[t&3] {
				next()
			}
			return o
		}
		for i := range t >> 20 & 3 {
			switch t >> (22 + 3*i) & 7 {
			case 0:
				o.index[i] = next()
			case 2:
				read()
				o.index[i] = ^uint32(0)
			case 3:
				next()
				read()
				o.index[i] = ^uint32(0)
			default:
				panic("index")
			}
		}
		return o
	}
	for at+4 <= len(code) {
		start := at
		t := next()
		op, n := t&0x7ff, int(t>>24&0x7f)
		if op == opCustom {
			at = start + 4*int(next())
			continue
		}
		end := start + 4*max(n, 1)
		if t>>31 != 0 {
			next()
		}
		if op < opFirstDcl || op > opLastDcl {
			ins := instruction{op: op}
			for at < end {
				ins.operands = append(ins.operands, read())
			}
			p.code = append(p.code, ins)
		}
		at = end
	}
}

type lane struct{ kind, register, component uint32 }

// follow marks everything that depends on the values source picks, starting from the
// marked lanes, and calls lookup for each texture lookup with marked coordinates.
func (p *program) follow(marked map[lane]bool, source func(setting string) bool, lookup func(texture string)) {
	hit := func(o operand, i int) bool {
		if o.kind == operandCB {
			name := p.setting[[2]uint32{o.index[0], 4*o.index[1] + uint32(o.lanes[i])}]
			return source != nil && name != "" && source(name)
		}
		return marked[lane{o.kind, o.index[0], uint32(o.lanes[i])}]
	}
	for _, ins := range p.code {
		ops := ins.operands
		results := 1
		if ins.op == opSincos {
			results = 2
		}
		if len(ops) <= results {
			continue
		}
		inputs := ops[results:]
		if ins.op >= opSample && ins.op <= opSampleB {
			if (hit(inputs[0], 0) || hit(inputs[0], 1)) && lookup != nil {
				lookup(p.texture[inputs[1].index[0]])
			}
			inputs = inputs[:1]
		}
		any := false
		for _, o := range inputs {
			for i := range 4 {
				any = any || (o.kind != operandImm && hit(o, i))
			}
		}
		for _, dst := range ops[:results] {
			if dst.kind != operandTemp && dst.kind != operandOutput {
				continue
			}
			for c := range 4 {
				if dst.mask>>c&1 == 0 {
					continue
				}
				on := false
				if slices.Contains(vectorOps, ins.op) || ins.op >= opSample && ins.op <= opSampleB {
					on = any
				} else {
					for _, o := range inputs {
						on = on || o.kind != operandImm && hit(o, c)
					}
				}
				l := lane{dst.kind, dst.index[0], uint32(c)}
				if on {
					marked[l] = true
				} else {
					delete(marked, l)
				}
			}
		}
	}
}

// passOn returns the pixel shader inputs for the marked vertex shader outputs.
func passOn(marked map[lane]bool, vs, ps *program) map[lane]bool {
	res := make(map[lane]bool)
	for l := range marked {
		if l.kind != operandOutput {
			continue
		}
		for name, reg := range ps.in {
			if out, ok := vs.out[name]; ok && out == l.register && !strings.HasPrefix(name, "SV_") {
				res[lane{operandInput, reg, l.component}] = true
			}
		}
	}
	return res
}

// traits says what a shader file does beyond drawing its maps: "tint" if vertex colours
// tint it, "water", "projector", and move_* for the maps that uv_speed or uv_rotation_speed move.
func traits(b []byte) (res []string) {
	if isWater(b) {
		return []string{"water"}
	}
	if isProjector(b) {
		return []string{"projector"}
	}
	var vs, bestVS, bestPS *program
	best := -1
	for p := range programs(b) {
		if p.kind == 1 {
			vs = p
			continue
		}
		// The pass that draws the surface: the most texture lookups, and then the most
		// outputs (a pass for shadows or depth has none).
		score := len(p.out)
		for _, ins := range p.code {
			if ins.op >= opSample && ins.op <= opSampleB {
				score += 100
			}
		}
		_, colour := p.out["SV_TARGET0"]
		if vs != nil && colour && score > best {
			best, bestVS, bestPS = score, vs, p
		}
	}
	if bestPS == nil {
		return nil
	}

	if reg, ok := bestVS.in["COLOR0"]; ok {
		marked := make(map[lane]bool)
		for c := range uint32(4) {
			marked[lane{operandInput, reg, c}] = true
		}
		bestVS.follow(marked, nil, nil)
		// Swaying plants use the colours too, but only for positions.
		tinted := false
		for name, reg := range bestPS.in {
			out, ok := bestVS.out[name]
			if ok && (strings.HasPrefix(name, "COLOR") || name == "TEXCOORD3" && len(bestPS.out) == 1) {
				tinted = tinted || marked[lane{operandOutput, out, 0}] && reg == out
			}
		}
		if tinted {
			res = append(res, "tint")
		}
	}

	marked := make(map[lane]bool)
	bestVS.follow(marked, func(s string) bool { return s == "uv_speed" || s == "uv_rotation_speed" }, nil)
	moved := make(map[string]bool)
	bestPS.follow(passOn(marked, bestVS, bestPS), nil, func(texture string) { moved[texture] = true })
	for _, m := range []string{"diffuse_map", "normal_map", "material_map", "self_illumination_map"} {
		if moved[m] {
			res = append(res, "move_"+strings.TrimSuffix(m, "_map"))
		}
	}
	return res
}
