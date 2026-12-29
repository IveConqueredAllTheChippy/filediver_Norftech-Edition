// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package previews

// Whole weapons for the Model Grid's Weapons tab: a weapon's unit with its default
// attachments (optics, muzzle, magazine, underbarrel) on their nodes.

import (
	"bytes"
	"encoding/binary"
	"math"
	"path"

	"github.com/go-gl/mathgl/mgl32"
	datalib "github.com/xypwn/filediver/datalibrary"
	"github.com/xypwn/filediver/datalibrary/enum"
	"github.com/xypwn/filediver/stingray"
)

// WeaponParts returns the parts of the weapon entity e: its unit first, then its default
// attachments. items are the game's weapon customizations by id (WeaponItems).
// nil: no unit.
func WeaponParts(e stingray.Hash, units map[stingray.Hash]datalib.UnitComponent, items map[stingray.ThinHash]stingray.Hash, lookupHash func(stingray.Hash) string) []AssemblyPart {
	base := units[e].UnitPath
	if base.Value == 0 {
		return nil
	}
	parts := []AssemblyPart{{Unit: base, Parent: -1, Label: path.Base(lookupHash(base))}}
	data, err := datalib.GetWeaponCustomizationComponentDataForHash(e)
	if err != nil {
		return parts // not customizable: one unit
	}
	var c datalib.WeaponCustomizationComponent
	if _, err := binary.Decode(data, binary.LittleEndian, &c); err != nil {
		return parts
	}
	// Each default attachment is a change to this component that sets its unit's path.
	if deltas, err := datalib.ParseEntityDeltas(); err == nil {
		for _, d := range c.DefaultCustomizations {
			delta, ok := deltas[items[d.Customization]]
			if d.Customization.Value == 0 || d.Slot == enum.WeaponCustomizationSlot_PaintScheme || !ok {
				continue
			}
			if p, err := datalib.PatchComponent(datalib.Sum("WeaponCustomizationComponentData"), data, delta); err == nil {
				data = p
			}
		}
		var patched datalib.WeaponCustomizationComponent
		if err := binary.Read(bytes.NewReader(data), binary.LittleEndian, &patched); err == nil {
			c = patched
		}
	}
	add := func(u stingray.Hash, what string, hints ...string) {
		if u.Value == 0 || u == base {
			return
		}
		if un, ok := units[u]; ok && un.UnitPath.Value != 0 { // an entity (underbarrel)
			u = un.UnitPath
		}
		parts = append(parts, AssemblyPart{Unit: u, Parent: 0, NodeHints: hints, Label: what + ": " + path.Base(lookupHash(u))})
	}
	add(c.OpticsPath, "optics", "optics", "optic", "scope")
	add(c.MuzzlePath, "muzzle", "muzzle")
	add(c.MagazinePath, "magazine", "mag", "magazine")
	add(c.MagazineSecondaryPath, "second magazine", "mag", "2")
	add(c.UnderbarrelPath, "underbarrel", "underbarrel", "under")
	return parts
}

// WeaponItems maps the id of every weapon customization to the entity change it makes.
func WeaponItems(settings []datalib.WeaponCustomizationSettings) map[stingray.ThinHash]stingray.Hash {
	out := map[stingray.ThinHash]stingray.Hash{}
	for _, s := range settings {
		for _, it := range s.Items {
			if it.AddPath.Value != 0 {
				out[it.ID] = it.AddPath
			}
		}
	}
	return out
}

// LookFrom turns the camera of the unit preview to yaw and pitch (0, 0: from the front)
// and fits what is shown into the view.
func (pv *AutoPreview) LookFrom(yaw, pitch float32) {
	u := pv.previews.unit
	u.viewRotation = mgl32.Vec2{math.Pi + yaw, pitch}
	u.modelPos = mgl32.Vec4{0, 0, 0, 1}
	u.doAutoZoomNextFrame = true
}
