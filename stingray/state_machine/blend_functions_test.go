// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package state_machine

import (
	"math"
	"testing"
)

func TestBlendFunctionsFloorFractionMax(t *testing.T) {
	varA := uint32(CustomBlendVariableType_VariableBase) + 0
	varB := uint32(CustomBlendVariableType_VariableBase) + 1
	two := math.Float32bits(2)
	// max(floor(a), fraction(b) * 2)
	f := CustomBlendFunction{Postfix: []uint32{
		varA, uint32(CustomBlendFunctionType_Floor),
		varB, uint32(CustomBlendFunctionType_Fraction), two, uint32(CustomBlendFunctionType_Mult),
		uint32(CustomBlendFunctionType_Max),
	}}
	text, err := f.MarshalText()
	if err != nil {
		t.Fatal(err)
	}
	if want := "max(floor(animation_variables[0]), multiply(fraction(animation_variables[1]), 2.000))"; string(text) != want {
		t.Errorf("text %q, want %q", text, want)
	}
	d, err := f.ToDriver([]string{"speed", "angle"})
	if err != nil {
		t.Fatal(err)
	}
	if want := "max(floor(speed),(((angle)-floor(angle)))*(2.0))"; d.Expression != want {
		t.Errorf("driver %q, want %q", d.Expression, want)
	}
}

func TestBlendFunctionCodesKnown(t *testing.T) {
	for c := CustomBlendFunctionType_Add; c <= CustomBlendFunctionType_Percent; c++ {
		if c.OperandCount() < 1 {
			t.Errorf("code %d has no operand count", uint32(c)&0xffff)
		}
	}
}

func TestMatchDriverIsATent(t *testing.T) {
	f := CustomBlendFunction{Postfix: []uint32{uint32(CustomBlendVariableType_VariableBase), math.Float32bits(3), uint32(CustomBlendFunctionType_Match)}}
	d, err := f.ToDriver([]string{"x"})
	if err != nil {
		t.Fatal(err)
	}
	if want := "1.0-clamp(abs((x)-(3.0)),0.0,1.0)"; d.Expression != want {
		t.Errorf("driver %q, want %q", d.Expression, want)
	}
}

func TestWeightsJSONNaN(t *testing.T) {
	b, err := Weights{float32(math.NaN()), 0.5, 1}.MarshalJSON()
	if err != nil || string(b) != "[null,0.5,1]" {
		t.Errorf("got %s, %v", b, err)
	}
}
