// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package main

// Kit Assembler capes (FORK.md 97-99).

import (
	"github.com/AllenDang/cimgui-go/imgui"
)

// drawCapeToggle draws the "Show cape" checkbox. It hides or shows the Cape group of the
// assembly in Preview at once and is remembered for the next assembly.
func (a *guiApp) drawCapeToggle(w *kitAssemblerWindow) {
	show := !w.hideCape
	if imgui.Checkbox("Show cape", &show) {
		w.hideCape = !show
		a.preview.Unit().SetCapeShown(show)
	}
	imgui.SetItemTooltip("Show or hide the cape of the assembled kit (its own group in Tree View).\nThe armour decides the cape's shape (most use medium_cape, a few shock_trooper_cape).")
}
