// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package previews

import (
	"testing"

	"github.com/xypwn/filediver/stingray"
)

// The walker's body slot has no known name; its skins did nothing because of that.
func TestSlotOf(t *testing.T) {
	unnamed := stingray.ThinHash{Value: 0x546657cb}
	if got := slotOf(unnamed.String()); got != unnamed {
		t.Errorf("slot without a name: %v", got)
	}
	if got := slotOf("m_body"); got != stingray.Sum("m_body").Thin() {
		t.Errorf("slot with a name: %v", got)
	}
}
