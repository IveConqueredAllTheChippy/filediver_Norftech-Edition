// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package plainlook

import "testing"

// A rock without tints comes out in the colours of its own picture; it was too pale.
func TestLightAndBack(t *testing.T) {
	for i := range 256 {
		v := float32(i) / 255
		c := light(color4{v, v, v, v})
		if got := int(display(c[0])); got < i-4 || got > i+4 { // the table is coarse in the dark
			t.Errorf("%v came back as %v", i, got)
		}
		if c[3] != v {
			t.Errorf("fourth channel %v, want %v", c[3], v)
		}
	}
}
