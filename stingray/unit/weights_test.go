// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package unit

import (
	"math"
	"testing"
)

func TestFullWeights(t *testing.T) {
	// a corner of the cyborg dropship's hull
	w := fullWeights([4]float32{0.9951172, 0.0031051636, 0.0018672943, 0})
	if d := math.Abs(float64(w[0]) + float64(w[1]) + float64(w[2]) - 1); d > 1e-7 {
		t.Errorf("sum is off by %g", d)
	}
	for _, same := range [][4]float32{{1, 0, 0, 0}, {}, {0.5, 0.2, 0, 0}} {
		if got := fullWeights(same); got != same {
			t.Errorf("fullWeights(%v) = %v, want it unchanged", same, got)
		}
	}
}
