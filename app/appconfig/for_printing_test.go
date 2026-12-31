// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package appconfig

import "testing"

func TestForPrinting(t *testing.T) {
	var c Config
	c.Unit.SingleFile, c.Model.IncludeLODS = true, true
	c.Model.Format = "glb"
	if c.ForPrinting() != c {
		t.Error("changed the settings of a .glb export")
	}
	c.Model.Format = "stl"
	if p := c.ForPrinting(); p.Unit.SingleFile || p.Model.IncludeLODS {
		t.Error("left on what an .stl can't have")
	}
}
