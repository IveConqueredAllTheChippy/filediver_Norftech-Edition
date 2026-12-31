// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package previews

// Skins and entities of a single unit (FORK.md 280). The idea and the reading of the tables are
// upstream's (ryanjsims, pull requests #349 and #354); here they are read once, when the unit is
// first drawn, and only for a unit shown on its own: vehicles and weapons put together from
// parts have their skins in the Kit Assembler.

import (
	"encoding/binary"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/AllenDang/cimgui-go/imgui"
	datalib "github.com/xypwn/filediver/datalibrary"
	"github.com/xypwn/filediver/datalibrary/enum"
	"github.com/xypwn/filediver/stingray"
)

// unitPaint is a skin: other textures for some material slots.
type unitPaint struct {
	name string
	skin datalib.UnitSkinOverride
}

// unitSwap is another material for one slot.
type unitSwap struct {
	name     string
	material stingray.Hash
}

// unitSkins is what the shown unit can wear, and what it wears now.
type unitSkins struct {
	unit     stingray.FileID // what the rest belongs to
	entities []stingray.Hash // the game things that use this unit
	entity   int
	paints   []unitPaint
	paint    int                              // -1 until one is picked
	slots    []stingray.ThinHash              // slots with other materials, by name
	swaps    map[stingray.ThinHash][]unitSwap // the first is the unit's own
	swap     map[stingray.ThinHash]int
	original map[string][]stingray.FileID // materials as loaded, by mesh and group
	picked   bool                         // the entity was picked by hand, exports of the unit take it
}

// singleUnit says whether the preview shows one unit and nothing else.
func (pv *UnitPreviewState) singleUnit() bool {
	if pv.rootHash.Type != UNIT || len(pv.objects) != 1 || pv.scene != nil || pv.asm != nil {
		return false
	}
	_, ok := pv.objects[pv.rootHash]
	return ok
}

// skinsOfUnit returns the skins of the shown unit, nil if it is not on its own.
func (pv *UnitPreviewState) skinsOfUnit() *unitSkins {
	if !pv.singleUnit() {
		return nil
	}
	if pv.unitSkins != nil && pv.unitSkins.unit == pv.rootHash {
		return pv.unitSkins
	}
	s := &unitSkins{unit: pv.rootHash, original: map[string][]stingray.FileID{}}
	for mesh, object := range pv.objects[s.unit] {
		for _, m := range object.materials {
			s.original[mesh] = append(s.original[mesh], m.ID())
		}
	}
	s.entities = pv.entitiesOf(s.unit.Name)
	s.entity = max(slices.Index(s.entities, s.unit.Name), 0)
	pv.unitSkins = s
	pv.loadEntitySkins(s)
	return s
}

// dropSkins forgets the shown unit's skins and the entity picked for it.
func (pv *UnitPreviewState) dropSkins() { pv.unitSkins = nil }

// ExportEntity returns the shown unit and the entity picked for it, "" if none was. Exports of
// that unit take the entity's skins and masks. It is not the export's own entity setting: that
// one counts for every file and is saved (FORK.md 283).
func (pv *UnitPreviewState) ExportEntity() (unit stingray.FileID, entity string) {
	if s := pv.unitSkins; s != nil && s.picked {
		return s.unit, pv.lookupHash(s.entities[s.entity])
	}
	return stingray.FileID{}, ""
}

// entitiesOf returns the entities that use a unit in the opened build, by name.
func (pv *UnitPreviewState) entitiesOf(name stingray.Hash) []stingray.Hash {
	var res []stingray.Hash
	if d := pv.openedEntityData(); d != nil {
		for e, u := range d.Units {
			if u.UnitPath == name {
				res = append(res, e)
			}
		}
	} else {
		res = slices.Clone(datalib.UnitsToEntities(name))
	}
	if len(res) == 0 {
		return []stingray.Hash{name}
	}
	slices.SortFunc(res, func(a, b stingray.Hash) int {
		if c := strings.Compare(pv.lookupHash(a), pv.lookupHash(b)); c != 0 {
			return c
		}
		return a.Cmp(b)
	})
	return res
}

// slotOf is the slot a material of the unit sits in; slots without a known name show their number.
func slotOf(name string) stingray.ThinHash {
	slot, err := stingray.ParseThinOrSum(name)
	if err != nil {
		return stingray.Sum(name).Thin()
	}
	return slot
}

// openedEntityData is the tables of the build the preview reads, nil for the live game's.
func (pv *UnitPreviewState) openedEntityData() *datalib.BuildEntityData {
	if pv.entityData == nil {
		return nil
	}
	return pv.entityData()
}

// loadEntitySkins reads what the chosen entity can wear.
func (pv *UnitPreviewState) loadEntitySkins(s *unitSkins) {
	s.paint, s.paints = -1, nil
	s.slots, s.swaps, s.swap = nil, map[stingray.ThinHash][]unitSwap{}, map[stingray.ThinHash]int{}
	entity := s.entities[s.entity]

	slots := map[stingray.ThinHash]stingray.Hash{} // the unit's slots and what they hold
	for mesh, object := range pv.objects[s.unit] {
		for i, m := range object.materials {
			slots[slotOf(m.Name())] = s.original[mesh][i].Name
		}
	}

	if all, err := datalib.ParseMaterialSwapComponents(); err == nil {
		if comp, ok := all[entity]; ok {
			for _, slot := range comp.MaterialSlots {
				id := slot.MaterialSlotName
				own, ok := slots[id]
				if id.Value == 0 || !ok {
					continue
				}
				if s.swaps[id] == nil {
					s.slots = append(s.slots, id)
					s.swaps[id] = []unitSwap{{name: "as loaded", material: own}}
				}
				for _, swap := range slot.SwapSettings {
					if swap.Name.Value == 0 {
						break
					}
					if pv.hasFile(stingray.NewFileID(swap.Material, MATERIAL)) {
						s.swaps[id] = append(s.swaps[id], unitSwap{name: pv.lookupThinHash(swap.Name), material: swap.Material})
					}
				}
			}
			s.slots = slices.DeleteFunc(s.slots, func(id stingray.ThinHash) bool { return len(s.swaps[id]) < 2 })
			slices.SortFunc(s.slots, func(a, b stingray.ThinHash) int {
				return strings.Compare(pv.lookupThinHash(a), pv.lookupThinHash(b))
			})
		}
	}

	paints := pv.weaponPaints(entity)
	if len(paints) == 0 {
		paints = pv.vehiclePaints(entity)
	}
	texture := stingray.Sum("texture")
	for _, p := range paints {
		// an older build does not have the skins that came later
		there := true
		for _, overrides := range p.skin.Overrides {
			for _, o := range overrides {
				there = there && (o.MaterialLut.Value == 0 || pv.hasFile(stingray.NewFileID(o.MaterialLut, texture)))
			}
		}
		if there {
			s.paints = append(s.paints, p)
		}
	}
	slices.SortStableFunc(s.paints, func(a, b unitPaint) int { return strings.Compare(a.name, b.name) })
}

func (pv *UnitPreviewState) hasFile(id stingray.FileID) bool {
	_, ok, err := pv.getResource(id, stingray.DataMain)
	return ok && err == nil
}

func (pv *UnitPreviewState) paintName(archive stingray.Hash) string {
	if archive.Value == 0 {
		return "default"
	}
	return filepath.Base(pv.lookupHash(archive))
}

// vehiclePaints are the skins of a vehicle.
func (pv *UnitPreviewState) vehiclePaints(entity stingray.Hash) (res []unitPaint) {
	comps, err := datalib.ParseUnitCustomizationComponents()
	if err != nil {
		return nil
	}
	if _, ok := comps[entity]; !ok {
		return nil
	}
	settings, err := datalib.ParseUnitCustomizationSettings(datalib.GetResourceFunc(pv.getResource), map[uint32]string{})
	if err != nil {
		return nil
	}
	for _, set := range settings {
		if unit, err := set.CollectionType.Unit(); err != nil || unit != entity {
			continue
		}
		for _, skin := range set.Skins {
			overrides := skin.Customization.MaterialsTexturesOverrides
			if skin.Archive.Value == 0 {
				overrides = nil
			}
			res = append(res, unitPaint{name: pv.paintName(skin.Archive), skin: skinOf(overrides)})
		}
		break
	}
	return res
}

// weaponPaints are the paint schemes of a weapon.
func (pv *UnitPreviewState) weaponPaints(entity stingray.Hash) (res []unitPaint) {
	getResource := datalib.GetResourceFunc(pv.getResource)
	comps, err := datalib.ParseWeaponCustomizationComponents(getResource, map[uint32]string{})
	if err != nil {
		return nil
	}
	comp, ok := comps[entity]
	if !ok || !slices.Contains(comp.CustomizationSlots[:], enum.WeaponCustomizationSlot_PaintScheme) {
		return nil
	}
	settings, err := datalib.ParseWeaponCustomizationSettings(getResource, map[uint32]string{})
	if err != nil {
		return nil
	}
	deltas, err := datalib.ParseEntityDeltas()
	if err != nil {
		return nil
	}
	data, err := datalib.GetWeaponCustomizationComponentDataForHash(entity)
	if err != nil {
		return nil
	}
	for _, set := range settings {
		if len(set.Items) == 0 || len(set.Items[0].Slots) == 0 || set.Items[0].Slots[0] != enum.WeaponCustomizationSlot_PaintScheme {
			continue
		}
		for _, item := range set.Items {
			delta, ok := deltas[item.AddPath]
			if !ok {
				continue
			}
			patched, err := datalib.PatchComponent(datalib.Sum("WeaponCustomizationComponentData"), data, delta)
			if err != nil {
				continue
			}
			var c datalib.WeaponCustomizationComponent
			if _, err := binary.Decode(patched, binary.LittleEndian, &c); err != nil {
				continue
			}
			res = append(res, unitPaint{name: pv.paintName(item.Archive), skin: skinOf(c.MaterialOverride.DefaultWeaponSlotMaterial[:])})
		}
		break
	}
	return res
}

func skinOf(overrides []datalib.UnitCustomizationMaterialOverrides) datalib.UnitSkinOverride {
	skin := datalib.UnitSkinOverride{Overrides: map[stingray.ThinHash][]datalib.UnitCustomizationMaterialOverrides{}}
	for _, o := range overrides {
		if o.MaterialID.Value != 0 {
			skin.Overrides[o.MaterialID] = append(skin.Overrides[o.MaterialID], o)
		}
	}
	return skin
}

// wearSkins loads the unit's materials again with the chosen skin and materials.
func (pv *UnitPreviewState) wearSkins(s *unitSkins) error {
	var skin *datalib.UnitSkinOverride
	if s.paint >= 0 && s.paint < len(s.paints) {
		skin = &s.paints[s.paint].skin
	}
	for mesh, object := range pv.objects[s.unit] {
		for i, m := range object.materials {
			slot := slotOf(m.Name())
			id := s.original[mesh][i]
			if swaps := s.swaps[slot]; s.swap[slot] > 0 && s.swap[slot] < len(swaps) {
				id = stingray.NewFileID(swaps[s.swap[slot]].material, MATERIAL)
			}
			mat, err := loadMaterialInfo(pv.getResource, id)
			if err != nil {
				continue // a missing material stays as it was drawn
			}
			overrideLUTMaterial(mat, pv.getArmorInfo(object.name), pv.selectedCamo)
			applySkin(mat, skin, slot)
			object.materials[i] = pv.ml.LoadMaterial(id, m.Name(), m.Shown(), mat, m, s.unit)
			if object.hasVisibilityMasks != 0 {
				masks := object.hasVisibilityMasks
				object.materials[i].SetUniform("hasVisibilityMasks", 1, &masks)
			}
		}
	}
	return pv.finalizeObjectMaterials()
}

// setEntity shows the unit as another of the entities that use it.
func (pv *UnitPreviewState) setEntity(s *unitSkins, i int) {
	s.entity = i
	entity := s.entities[i]
	pv.loadEntitySkins(s)
	if err := pv.wearSkins(s); err != nil {
		fmt.Printf("[error] entity %v: %v\n", pv.lookupHash(entity), err)
	}
	var mask datalib.VisibilityMaskComponent
	var ok bool
	if d := pv.openedEntityData(); d != nil {
		mask, ok = d.Masks[entity]
	} else if masks, err := datalib.ParseVisibilityMasks(); err == nil {
		mask, ok = masks[entity]
	}
	if ok {
		pv.resetVisibilityMasks()
		pv.updateVisibilityMasks(s.unit, mask)
		pv.udimsSelected = pv.udimsShownDefault
		pv.recordUnitMasks(s.unit)
	}
	s.picked = true
}

// drawEntityCombo picks the entity in the settings tree.
func (pv *UnitPreviewState) drawEntityCombo() {
	s := pv.skinsOfUnit()
	if s == nil || len(s.entities) < 2 {
		return
	}
	if imgui.BeginCombo("Entity", filepath.Base(pv.lookupHash(s.entities[s.entity]))) {
		for i, e := range s.entities {
			if imgui.SelectableBoolV(fmt.Sprintf("%v##%v", filepath.Base(pv.lookupHash(e)), i), i == s.entity, 0, imgui.Vec2{}) && i != s.entity {
				pv.setEntity(s, i)
			}
			if i == s.entity {
				imgui.SetItemDefaultFocus()
			}
		}
		imgui.EndCombo()
	}
	imgui.SetItemTooltip("The things in the game that use this model.\nThey can have other skins, materials and hidden parts. Exports of this model use the one you pick.")
}

// drawSkinsCombo picks a skin or other materials next to the preview's buttons.
func (pv *UnitPreviewState) drawSkinsCombo() {
	s := pv.skinsOfUnit()
	if s == nil || len(s.paints) == 0 && len(s.slots) == 0 {
		return
	}
	imgui.SameLine()
	changed := false
	if imgui.BeginComboV("Skins", "", imgui.ComboFlagsNoPreview) {
		for i, p := range s.paints {
			if imgui.SelectableBoolV(fmt.Sprintf("%v##paint%v", p.name, i), i == s.paint, imgui.SelectableFlagsNoAutoClosePopups, imgui.Vec2{}) {
				s.paint, changed = i, true
			}
		}
		for _, slot := range s.slots {
			imgui.SeparatorText(pv.lookupThinHash(slot))
			for i, swap := range s.swaps[slot] {
				if imgui.SelectableBoolV(fmt.Sprintf("%v##%v%v", swap.name, slot, i), i == s.swap[slot], imgui.SelectableFlagsNoAutoClosePopups, imgui.Vec2{}) {
					s.swap[slot], changed = i, true
				}
			}
		}
		imgui.EndCombo()
	}
	imgui.SetItemTooltip("Skins and other materials for this model.\nOnly for the preview: an exported model carries all of them, as material variants.")
	if changed {
		if err := pv.wearSkins(s); err != nil {
			fmt.Printf("[error] skins: %v\n", err)
		}
	}
}

// HarnessSkin is for pictures without a window: it puts skin number n on the shown unit and
// returns the names of all of them ("slot/name" for other materials, after the skins).
func (pv *UnitPreviewState) HarnessSkin(n int) (names []string) {
	s := pv.skinsOfUnit()
	if s == nil {
		return nil
	}
	for _, p := range s.paints {
		names = append(names, p.name)
	}
	clear(s.swap)
	s.paint = -1
	if n < len(s.paints) {
		s.paint = n
	}
	for _, slot := range s.slots {
		for i := range s.swaps[slot] {
			if len(names) == n {
				s.swap[slot] = i
			}
			names = append(names, pv.lookupThinHash(slot)+"/"+s.swaps[slot][i].name)
		}
	}
	if n >= 0 {
		pv.wearSkins(s)
	}
	return names
}
