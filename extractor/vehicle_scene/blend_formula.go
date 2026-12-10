// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package vehicle_scene

// Blend weights from a blend state's own formula. A state machine blend state stores, per
// clip, a weight expression over the state machine's animation variables (plus one more
// expression in front when the count says so: the playback speed). Expressions are stored
// in postfix form: float constants, variables as NaN-boxed indexes (0x7f90xxxx) and
// functions (0x7f80xxxx), terminated by 0x7fa00000.
//
// The functions follow Autodesk Stingray's documentation of custom blend states:
//   - match(v, c): 1 when v == c, falling linearly to 0 at a distance of 1, 0 beyond.
//   - match_range(v, t0, t1, t2): 0 at t0, rising linearly to 1 at t1, back to 0 at t2;
//     match(v, t) == match_range(v, t-1, t, t+1).
//   - match_2d(v1, c1, v2, c2) = match(v1, c1) * match(v2, c2);
//     match_range_2d(v1, t0, t1, t2, v2, s0, s1, s2) likewise.
//   - +, -, *, /, unary -, unary +, sin, cos, abs.
// Two functions the docs do not name are guessed: 0x7f80000d "rand(a, b)" (evaluated as the
// middle of the range, so the preview is steady) and 0x7f800012 "clamp(x, lo, hi)".

import (
	"errors"
	"fmt"
	"math"

	"github.com/xypwn/filediver/stingray/state_machine"
)

// Variable tokens (state_machine.Token_Variable) keep their index in the low 16 bits.
const (
	tokVarMask = 0xffff0000
	tokVar     = uint32(state_machine.Token_Variable)
)

// BlendVar is an animation variable of a unit's state machine.
type BlendVar struct {
	Name    string
	Default float32
	// Min and Max is the range the blend formulas look at (from their match constants);
	// equal when unknown.
	Min, Max float32
}

// BlendFormula is a blend state's own weight formula.
type BlendFormula struct {
	Speed   []uint32   // postfix of the playback speed expression (nil: none)
	Weights [][]uint32 // postfix of each clip's weight expression, one per clip
	Vars    []int      // variables the weight expressions use (indexes into Info.Vars)
}

func arity(fn uint32) int { return state_machine.CustomBlendFunctionType(fn).OperandCount() }

// IsVar tells whether a postfix token is a variable; idx is its index.
func isVar(tok uint32) (idx int, ok bool) {
	if tok&tokVarMask == tokVar {
		return int(tok &^ tokVarMask), true
	}
	return 0, false
}

func isFunc(tok uint32) bool {
	return state_machine.CustomBlendToken(tok)&state_machine.Token_Mask == state_machine.Token_Function
}

func match(v, c float32) float32 { return max(0, 1-float32(math.Abs(float64(v-c)))) }

func matchRange(v, t0, t1, t2 float32) float32 {
	switch {
	case v == t1:
		return 1
	case v < t1:
		if t1 <= t0 {
			return 0
		}
		return max(0, (v-t0)/(t1-t0))
	default:
		if t2 <= t1 {
			return 0
		}
		return max(0, (t2-v)/(t2-t1))
	}
}

// EvalBlend evaluates one postfix expression with the given variable values.
func EvalBlend(post []uint32, vars []float32) (float32, error) {
	var st []float32
	for _, tok := range post {
		if i, ok := isVar(tok); ok {
			if i >= len(vars) {
				return 0, fmt.Errorf("variable %d of %d", i, len(vars))
			}
			st = append(st, vars[i])
			continue
		}
		if !isFunc(tok) {
			st = append(st, math.Float32frombits(tok))
			continue
		}
		n := arity(tok)
		if n < 0 {
			return 0, fmt.Errorf("unknown blend function %08x", tok)
		}
		if len(st) < n {
			return 0, fmt.Errorf("blend function %08x: %d operands, needs %d", tok, len(st), n)
		}
		a := st[len(st)-n:]
		st = st[:len(st)-n]
		var r float32
		switch state_machine.CustomBlendFunctionType(tok) {
		case state_machine.CustomBlendFunctionType_Add:
			r = a[0] + a[1]
		case state_machine.CustomBlendFunctionType_Sub:
			r = a[0] - a[1]
		case state_machine.CustomBlendFunctionType_Mult:
			r = a[0] * a[1]
		case state_machine.CustomBlendFunctionType_Divide:
			if a[1] != 0 {
				r = a[0] / a[1]
			}
		case state_machine.CustomBlendFunctionType_Negate:
			r = -a[0]
		case state_machine.CustomBlendFunctionType_UnaryPlus:
			r = a[0]
		case state_machine.CustomBlendFunctionType_Sin:
			r = float32(math.Sin(float64(a[0])))
		case state_machine.CustomBlendFunctionType_Cos:
			r = float32(math.Cos(float64(a[0])))
		case state_machine.CustomBlendFunctionType_Abs:
			r = float32(math.Abs(float64(a[0])))
		case state_machine.CustomBlendFunctionType_Match:
			r = match(a[0], a[1])
		case state_machine.CustomBlendFunctionType_MatchRange:
			r = matchRange(a[0], a[1], a[2], a[3])
		case state_machine.CustomBlendFunctionType_Match2d:
			r = match(a[0], a[1]) * match(a[2], a[3])
		case state_machine.CustomBlendFunctionType_MatchRange2d:
			r = matchRange(a[0], a[1], a[2], a[3]) * matchRange(a[4], a[5], a[6], a[7])
		case state_machine.CustomBlendFunctionType_Rand:
			r = (a[0] + a[1]) / 2
		case state_machine.CustomBlendFunctionType_Clamp:
			lo, hi := min(a[1], a[2]), max(a[1], a[2])
			r = min(max(a[0], lo), hi)
		}
		st = append(st, r)
	}
	if len(st) != 1 {
		return 0, fmt.Errorf("blend expression leaves %d values", len(st))
	}
	return st[0], nil
}

// splitBlendFuncs cuts a state's raw custom blend function data into expressions.
func splitBlendFuncs(fns []state_machine.CustomBlendFunction) [][]uint32 {
	var out [][]uint32
	for _, f := range fns {
		out = append(out, f.Postfix)
	}
	return out
}

// newBlendFormula matches a state's expressions to its clips: one per clip, or one more in
// front (the playback speed). Anything else is not understood (nil).
func newBlendFormula(exprs [][]uint32, clips int) *BlendFormula {
	var f BlendFormula
	switch len(exprs) {
	case clips:
		f.Weights = exprs
	case clips + 1:
		f.Speed, f.Weights = exprs[0], exprs[1:]
	default:
		return nil
	}
	seen := map[int]bool{}
	for _, e := range f.Weights {
		for _, tok := range e {
			if i, ok := isVar(tok); ok && !seen[i] {
				seen[i] = true
				f.Vars = append(f.Vars, i)
			}
		}
	}
	return &f
}

// Eval returns the clip weights (and the playback speed, 1 without a speed expression) for
// the given variable values.
func (f *BlendFormula) Eval(vars []float32) (weights []float32, speed float32, err error) {
	if f == nil {
		return nil, 1, errors.New("no formula")
	}
	weights = make([]float32, len(f.Weights))
	for i, e := range f.Weights {
		if weights[i], err = EvalBlend(e, vars); err != nil {
			return nil, 1, err
		}
		if math.IsNaN(float64(weights[i])) || weights[i] < 0 {
			weights[i] = 0
		}
	}
	speed = 1
	if len(f.Speed) > 0 {
		if s, err := EvalBlend(f.Speed, vars); err == nil && !math.IsNaN(float64(s)) {
			speed = s
		}
	}
	return weights, speed, nil
}

// widenRanges sets each variable's Min/Max to cover the constants its match functions use.
func widenRanges(vars []BlendVar, exprs [][]uint32) {
	type item struct {
		v     int // variable index, -1 if not a plain variable
		c     float32
		isNum bool
	}
	see := func(i int, lo, hi float32) {
		if i < 0 || i >= len(vars) {
			return
		}
		if vars[i].Min == vars[i].Max && vars[i].Min == vars[i].Default {
			vars[i].Min, vars[i].Max = min(lo, vars[i].Default), max(hi, vars[i].Default)
			return
		}
		vars[i].Min, vars[i].Max = min(vars[i].Min, lo), max(vars[i].Max, hi)
	}
	for _, e := range exprs {
		var st []item
		for _, tok := range e {
			if i, ok := isVar(tok); ok {
				st = append(st, item{v: i})
				continue
			}
			if !isFunc(tok) {
				st = append(st, item{v: -1, c: math.Float32frombits(tok), isNum: true})
				continue
			}
			n := arity(tok)
			if n < 0 || len(st) < n {
				break
			}
			a := st[len(st)-n:]
			switch state_machine.CustomBlendFunctionType(tok) {
			case state_machine.CustomBlendFunctionType_Match:
				if a[1].isNum {
					see(a[0].v, a[1].c-1, a[1].c+1)
				}
			case state_machine.CustomBlendFunctionType_Match2d:
				if a[1].isNum {
					see(a[0].v, a[1].c-1, a[1].c+1)
				}
				if a[3].isNum {
					see(a[2].v, a[3].c-1, a[3].c+1)
				}
			case state_machine.CustomBlendFunctionType_MatchRange:
				if a[1].isNum && a[3].isNum {
					see(a[0].v, a[1].c, a[3].c)
				}
			case state_machine.CustomBlendFunctionType_MatchRange2d:
				if a[1].isNum && a[3].isNum {
					see(a[0].v, a[1].c, a[3].c)
				}
				if a[5].isNum && a[7].isNum {
					see(a[4].v, a[5].c, a[7].c)
				}
			}
			st = append(st[:len(st)-n], item{v: -1})
		}
	}
}
