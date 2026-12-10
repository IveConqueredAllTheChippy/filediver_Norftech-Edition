// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package vehicle_scene

import (
	"math"
	"testing"

	"github.com/xypwn/filediver/stingray/state_machine"
)

const (
	fnAdd        = uint32(state_machine.CustomBlendFunctionType_Add)
	fnMul        = uint32(state_machine.CustomBlendFunctionType_Mult)
	fnMatch      = uint32(state_machine.CustomBlendFunctionType_Match)
	fnMatch2d    = uint32(state_machine.CustomBlendFunctionType_Match2d)
	fnMatchRange = uint32(state_machine.CustomBlendFunctionType_MatchRange)
	fnClamp      = uint32(state_machine.CustomBlendFunctionType_Clamp)
)

func f32(x float32) uint32 { return math.Float32bits(x) }
func v(i int) uint32       { return tokVar | uint32(i) }

func near(a, b float32) bool { return math.Abs(float64(a-b)) < 1e-5 }

// The examples of Autodesk's custom blend state documentation.
func TestBlendFormulaStingrayExamples(t *testing.T) {
	// walk match(speed, 0) jog match(speed, 1) run match(speed, 2): speed 1.3 = 70% jog, 30% run
	f := newBlendFormula([][]uint32{
		{v(0), f32(0), fnMatch},
		{v(0), f32(1), fnMatch},
		{v(0), f32(2), fnMatch},
	}, 3)
	w, speed, err := f.Eval([]float32{1.3})
	if err != nil || speed != 1 {
		t.Fatal(err, speed)
	}
	if !near(w[0], 0) || !near(w[1], 0.7) || !near(w[2], 0.3) {
		t.Fatalf("match: %v", w)
	}
	// match(x, t) == match_range(x, t-1, t, t+1)
	for _, x := range []float32{-0.5, 0.25, 1, 1.6, 2.2, 3} {
		a, _ := EvalBlend([]uint32{f32(x), f32(1), fnMatch}, nil)
		b, _ := EvalBlend([]uint32{f32(x), f32(0), f32(1), f32(2), fnMatchRange}, nil)
		if !near(a, b) {
			t.Fatalf("x=%v: match %v, match_range %v", x, a, b)
		}
	}
	// match_range is 0 at t0, 1 at t1, 0 at t2, linear between, asymmetric
	for _, c := range []struct{ x, want float32 }{{0, 0}, {1, 0.5}, {2, 1}, {4, 0.5}, {6, 0}, {7, 0}} {
		got, _ := EvalBlend([]uint32{f32(c.x), f32(0), f32(2), f32(6), fnMatchRange}, nil)
		if !near(got, c.want) {
			t.Fatalf("match_range(%v, 0, 2, 6) = %v, want %v", c.x, got, c.want)
		}
	}
	// match_2d (1.3, 0.5): jog 35%, right jog 35%, run 15%, right run 15%
	grid := [][2]float32{{1, 0}, {1, 1}, {2, 0}, {2, 1}}
	want := []float32{0.35, 0.35, 0.15, 0.15}
	for i, g := range grid {
		got, _ := EvalBlend([]uint32{v(0), f32(g[0]), v(1), f32(g[1]), fnMatch2d}, []float32{1.3, 0.5})
		if !near(got, want[i]) {
			t.Fatalf("match_2d cell %v: %v, want %v", g, got, want[i])
		}
	}
}

func TestBlendFormulaSpeedAndRanges(t *testing.T) {
	exprs := [][]uint32{
		{v(1), f32(2), fnMul}, // speed = 2 * var1
		{v(0), f32(-1), f32(0), f32(1), fnMatchRange},
		{v(0), f32(0), f32(1), f32(3), fnMatchRange},
	}
	f := newBlendFormula(exprs, 2)
	if f == nil || len(f.Speed) == 0 || len(f.Weights) != 2 {
		t.Fatalf("formula: %+v", f)
	}
	w, speed, err := f.Eval([]float32{0.5, 0.75})
	if err != nil || !near(speed, 1.5) || !near(w[0], 0.5) || !near(w[1], 0.5) {
		t.Fatalf("eval: %v %v %v", w, speed, err)
	}
	vars := []BlendVar{{Name: "x", Default: 0}, {Name: "y", Default: 1, Min: 1, Max: 1}}
	widenRanges(vars, f.Weights)
	if vars[0].Min != -1 || vars[0].Max != 3 {
		t.Fatalf("range of x: %v..%v", vars[0].Min, vars[0].Max)
	}
	if newBlendFormula(exprs, 5) != nil {
		t.Fatal("a formula with the wrong count must not be used")
	}
	if _, err := EvalBlend([]uint32{v(3)}, []float32{1}); err == nil {
		t.Fatal("variable out of range must fail")
	}
	if _, err := EvalBlend([]uint32{f32(1), fnAdd}, nil); err == nil {
		t.Fatal("missing operand must fail")
	}
	if got, _ := EvalBlend([]uint32{f32(5), f32(0), f32(1), fnClamp}, nil); got != 1 {
		t.Fatalf("clamp: %v", got)
	}
}
