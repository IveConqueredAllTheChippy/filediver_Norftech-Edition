// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package unit

import "testing"

func TestReadTerrainPaint(t *testing.T) {
	// 12 with 40/255 of 5; the low byte is unused
	v := uint32(12)<<26 | 5<<21 | 40<<8 | 0xff
	got := ReadTerrainPaint([]byte{byte(v), byte(v >> 8), byte(v >> 16), byte(v >> 24), 0, 0, 0, 0xfc})
	if len(got) != 2 || got[0] != (TerrainPaint{12, 5, 40}) || got[1].A != PaintNone {
		t.Errorf("got %v", got)
	}
}
