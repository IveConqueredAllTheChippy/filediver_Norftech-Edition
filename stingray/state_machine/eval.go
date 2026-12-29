// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package state_machine

import (
	"fmt"
	"math"
)

// oneOperand holds the functions of one number that Eval does not spell out.
var oneOperand = map[CustomBlendFunctionType]func(float64) float64{
	CustomBlendFunctionType_Acos:     math.Acos,
	CustomBlendFunctionType_Asin:     math.Asin,
	CustomBlendFunctionType_Ceil:     math.Ceil,
	CustomBlendFunctionType_Floor:    math.Floor,
	CustomBlendFunctionType_Fraction: func(x float64) float64 { return x - math.Floor(x) },
	CustomBlendFunctionType_Sqrt:     math.Sqrt,
	CustomBlendFunctionType_Tan:      math.Tan,
	CustomBlendFunctionType_D2r:      func(x float64) float64 { return x * math.Pi / 180 },
	CustomBlendFunctionType_R2d:      func(x float64) float64 { return x * 180 / math.Pi },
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

// Eval works the expression out with the given variable values. rand gives the middle of its
// range, so that a preview is steady.
func (f CustomBlendFunction) Eval(vars []float32) (float32, error) {
	var st []float32
	for _, tok := range f.Postfix {
		if i := getVariableIdx(tok); i != 0xFFFFFFFF {
			if i >= uint32(len(vars)) {
				return 0, fmt.Errorf("variable %d of %d", i, len(vars))
			}
			st = append(st, vars[i])
			continue
		}
		if CustomBlendToken(tok)&Token_Mask != Token_Function {
			st = append(st, math.Float32frombits(tok))
			continue
		}
		n := CustomBlendFunctionType(tok).OperandCount()
		if n < 0 {
			return 0, fmt.Errorf("unknown blend function %08x", tok)
		}
		if len(st) < n {
			return 0, fmt.Errorf("blend function %08x: %d operands, needs %d", tok, len(st), n)
		}
		a := st[len(st)-n:]
		st = st[:len(st)-n]
		var r float32
		switch CustomBlendFunctionType(tok) {
		case CustomBlendFunctionType_Add:
			r = a[0] + a[1]
		case CustomBlendFunctionType_Sub:
			r = a[0] - a[1]
		case CustomBlendFunctionType_Mult:
			r = a[0] * a[1]
		case CustomBlendFunctionType_Divide:
			if a[1] != 0 {
				r = a[0] / a[1]
			}
		case CustomBlendFunctionType_Negate:
			r = -a[0]
		case CustomBlendFunctionType_UnaryPlus:
			r = a[0]
		case CustomBlendFunctionType_Sin:
			r = float32(math.Sin(float64(a[0])))
		case CustomBlendFunctionType_Cos:
			r = float32(math.Cos(float64(a[0])))
		case CustomBlendFunctionType_Abs:
			r = float32(math.Abs(float64(a[0])))
		case CustomBlendFunctionType_Match:
			r = match(a[0], a[1])
		case CustomBlendFunctionType_MatchRange:
			r = matchRange(a[0], a[1], a[2], a[3])
		case CustomBlendFunctionType_Match2d:
			r = match(a[0], a[1]) * match(a[2], a[3])
		case CustomBlendFunctionType_MatchRange2d:
			r = matchRange(a[0], a[1], a[2], a[3]) * matchRange(a[4], a[5], a[6], a[7])
		case CustomBlendFunctionType_Rand:
			r = (a[0] + a[1]) / 2
		case CustomBlendFunctionType_Clamp:
			lo, hi := min(a[1], a[2]), max(a[1], a[2])
			r = min(max(a[0], lo), hi)
		case CustomBlendFunctionType_Lerp:
			r = a[0] + (a[1]-a[0])*a[2]
		case CustomBlendFunctionType_Min:
			r = min(a[0], a[1])
		case CustomBlendFunctionType_Max:
			r = max(a[0], a[1])
		case CustomBlendFunctionType_Square:
			r = a[0] * a[0]
		case CustomBlendFunctionType_Atan2:
			r = float32(math.Atan2(float64(a[0]), float64(a[1])))
		case CustomBlendFunctionType_Mod, CustomBlendFunctionType_Percent:
			if a[1] != 0 {
				r = float32(math.Mod(float64(a[0]), float64(a[1])))
			}
		default:
			fn, ok := oneOperand[CustomBlendFunctionType(tok)]
			if !ok {
				return 0, fmt.Errorf("blend function %v cannot be worked out", CustomBlendFunctionType(tok))
			}
			r = float32(fn(float64(a[0])))
		}
		st = append(st, r)
	}
	if len(st) != 1 {
		return 0, fmt.Errorf("blend expression leaves %d values", len(st))
	}
	return st[0], nil
}
