// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package unit

import "math"

// fullWeights makes a vertex's bone weights add up to exactly 1. They are stored as half
// floats or 10 bit numbers, so the sum is off by up to a few thousandths. That is nothing near
// the origin, but it scales the vertex's distance from it: the ships of the far background
// fly 7 to 15 km out, where an error of 0.0001 moves a corner by more than a metre and tears the
// hull (FORK.md 176). Weights that are off by more than rounding are left as they are.
func fullWeights(w [4]float32) [4]float32 {
	sum := w[0] + w[1] + w[2] + w[3]
	if sum == 1 || math.Abs(float64(sum)-1) > 0.02 {
		return w
	}
	for i := range w {
		w[i] /= sum
	}
	return w
}
