// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package material

import "testing"

func TestEmissiveLight(t *testing.T) {
	if f, s := emissiveLight([]float32{4, 2, 0}, 3); f != [3]float32{1, 0.5, 0} || s != 12 {
		t.Error(f, s)
	}
	if f, s := emissiveLight([]float32{0.5, 0.25, 0}, 3); f != [3]float32{0.5, 0.25, 0} || s != 3 {
		t.Error("a colour in range must stay", f, s)
	}
}
