// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package app

// Kit data and entity data read through the build's own typelib (package dltables) instead
// of datalib's fixed Go structs. datalib reads a table with struct layouts of known builds;
// a build whose layout is one of a kind (2024-05-14) does not fit any of them. dltables
// decodes any layout from the build's typelib, and members are found by name (names
// carried over from the 2024 typelibs) or, failing that, by their position in the struct.
// The fallback of ExtractEntityTables and ExtractBuildKitData; on the live tables both ways
// give the same result (see the tests).

import (
	"fmt"
	"testing/fstest"

	datalib "github.com/xypwn/filediver/datalibrary"
	"github.com/xypwn/filediver/datalibrary/enum"
	"github.com/xypwn/filediver/dltables"
	"github.com/xypwn/filediver/stingray"
)

// openTypelibBuild opens plaintext tables (typelib first, then name -> bytes) with dltables.
func openTypelibBuild(tl []byte, tables map[string][]byte) (*dltables.Build, error) {
	fsys := fstest.MapFS{"game/dl_library.dl_typelib": {Data: tl}}
	for name, b := range tables {
		fsys["game/"+name] = &fstest.MapFile{Data: b}
	}
	names, err := dltables.EmbeddedNames()
	if err != nil {
		return nil, err
	}
	return dltables.OpenBuild(fsys, nil, names, nil, dltables.Resolver{})
}

// field returns member name of n, or the member at position pos when no member has that
// name (a stripped typelib whose names could not be carried over).
func field(n *dltables.Node, name string, pos int) *dltables.Node {
	if n == nil {
		return nil
	}
	if c := n.Child(name); c != nil {
		return c
	}
	if pos >= 0 && pos < len(n.Children) && n.Kind == dltables.KindStruct {
		return n.Children[pos]
	}
	return nil
}

func elems(n *dltables.Node) []*dltables.Node {
	if n == nil || n.Kind != dltables.KindArray {
		return nil
	}
	return n.Children
}

func hash64(n *dltables.Node) stingray.Hash        { return stingray.Hash{Value: n.Uint()} }
func hash32(n *dltables.Node) stingray.ThinHash    { return stingray.ThinHash{Value: uint32(n.Uint())} }
func kitHash(n *dltables.Node) datalib.KitHash     { return datalib.KitHash(n.Uint()) }
func kitThin(n *dltables.Node) datalib.KitThinHash { return datalib.KitThinHash(uint32(n.Uint())) }
func f32(n *dltables.Node) float32                 { return float32(n.Float()) }

// ExtractEntityDataByTypelib reads the mount, unit and visibility mask components of a
// build's plaintext typelib and generated_entities table through the typelib.
func ExtractEntityDataByTypelib(tl, ents []byte) (d *datalib.BuildEntityData, err error) {
	defer func() {
		if r := recover(); r != nil {
			d, err = nil, fmt.Errorf("panic: %v", r)
		}
	}()
	b, err := openTypelibBuild(tl, map[string][]byte{entityDataTable: ents})
	if err != nil {
		return nil, err
	}
	e, err := b.Entities()
	if err != nil {
		return nil, err
	}
	d = &datalib.BuildEntityData{Format: datalib.EntityDataFormat,
		Mounts: map[stingray.Hash]datalib.MountComponent{},
		Units:  map[stingray.Hash]datalib.UnitComponent{},
		Masks:  map[stingray.Hash]datalib.VisibilityMaskComponent{}}
	for _, res := range e.With("MountComponent") {
		n := e.ComponentBase(res, "MountComponent")
		var mc datalib.MountComponent
		for i, in := range elems(field(n, "infos", 0)) {
			if i >= len(mc.Infos) {
				break
			}
			mc.Infos[i] = datalib.MountInfo{Path: hash64(field(in, "path", 0)), AttachNode: hash32(field(in, "attach_node", 1)),
				MountSide: enum.MountSide(field(in, "mount_side", 2).Uint()), Name: hash32(field(in, "name", 3))}
		}
		d.Mounts[stingray.Hash{Value: res}] = mc
	}
	for _, res := range e.With("UnitComponent") {
		n := e.ComponentBase(res, "UnitComponent")
		uc := datalib.UnitComponent{UnitPath: hash64(field(n, "unit_path", 0)), ScaleMin: f32(field(n, "scale_min", 1)),
			ScaleMax: f32(field(n, "scale_max", 2)), Radius: f32(field(n, "radius", 3)),
			OnHotjoinCorpseRepairAbilityPatch: enum.AbilityId(field(n, "on_hotjoin_corpse_repair_ability_patch", 6).Uint())}
		for i, g := range elems(field(n, "hidden_visibility_groups", 4)) {
			if i < len(uc.HiddenVisibilityGroups) {
				uc.HiddenVisibilityGroups[i] = hash32(g)
			}
		}
		for i, g := range elems(field(n, "show_random_visibility_group", 5)) {
			if i < len(uc.ShowRandomVisibilityGroup) {
				uc.ShowRandomVisibilityGroup[i] = hash32(g)
			}
		}
		d.Units[stingray.Hash{Value: res}] = uc
	}
	for _, res := range e.With("VisibilityMaskComponent") {
		n := e.ComponentBase(res, "VisibilityMaskComponent")
		var vm datalib.VisibilityMaskComponent
		for i, m := range elems(field(n, "mask_infos", 0)) {
			if i >= len(vm.MaskInfos) {
				break
			}
			vm.MaskInfos[i] = datalib.VisibilityMaskInfo{Name: hash32(field(m, "name", 0)),
				Index: uint16(field(m, "mask_index", 1).Uint()), StartHidden: uint8(field(m, "start_hidden", 2).Uint())}
		}
		for i, r := range elems(field(n, "randomizations", 1)) {
			if i >= len(vm.Randomizations) {
				break
			}
			vm.Randomizations[i].Identifier = hash32(field(r, "identifier", 0))
			for k, x := range elems(field(r, "mask_index_names", 1)) {
				if k < len(vm.Randomizations[i].MaskIndexNames) {
					vm.Randomizations[i].MaskIndexNames[k] = hash32(x)
				}
			}
		}
		d.Masks[stingray.Hash{Value: res}] = vm
	}
	if len(d.Mounts) == 0 || len(d.Units) == 0 {
		return nil, fmt.Errorf("typelib read: %d mounts, %d units", len(d.Mounts), len(d.Units))
	}
	return d, nil
}

const passivesTable = "generated_customization_passive_bonuses.dl_bin"

// ExtractKitDataByTypelib reads a build's plaintext armour set and passive tables through
// its typelib.
func ExtractKitDataByTypelib(tl, armorSets, passives []byte) (d *datalib.KitData, err error) {
	defer func() {
		if r := recover(); r != nil {
			d, err = nil, fmt.Errorf("panic: %v", r)
		}
	}()
	b, err := openTypelibBuild(tl, map[string][]byte{kitDataTable: armorSets, passivesTable: passives})
	if err != nil {
		return nil, err
	}
	d = &datalib.KitData{Format: datalib.KitDataFormat}
	ps, err := b.Decode(passivesTable)
	if err != nil {
		return nil, fmt.Errorf("passives: %w", err)
	}
	for _, p := range ps {
		rec := datalib.PassiveRecord{Id: uint32(field(p, "passive_bonus", 0).Uint()), Name: kitThin(field(p, "name_loc", 1)),
			Icon: kitHash(field(p, "icon", 2)), SomeHash: kitThin(field(p, "field_30", 5))}
		for _, m := range elems(field(p, "modifiers", 3)) {
			rec.Modifiers = append(rec.Modifiers, datalib.PassiveModifierRecord{Id: kitThin(field(m, "modifier_id", 0)),
				Type: uint32(field(m, "modifier_type", 1).Uint()), Value: f32(field(m, "value", 2)), Description: kitThin(field(m, "desc_loc", 3))})
		}
		for _, st := range elems(field(p, "stat_modifiers", 4)) {
			rec.Stats = append(rec.Stats, datalib.StatModifierRecord{Stat: uint32(field(st, "type", 0).Uint()),
				UnkFloat1: f32(field(st, "add_value", 1)), UnkFloat2: f32(field(st, "mul_value", 2))})
		}
		d.Passives = append(d.Passives, rec)
	}
	ks, err := b.Decode(kitDataTable)
	if err != nil {
		return nil, fmt.Errorf("armor sets: %w", err)
	}
	for _, k := range ks {
		rec := datalib.KitRecord{Id: kitThin(field(k, "id", 0)), DlcId: uint32(field(k, "dlc_id", 1).Uint()),
			SetId: uint32(field(k, "set_id", 2).Uint()), NameUpper: kitThin(field(k, "name_upper", 3)),
			NameCased: kitThin(field(k, "name_cased", 4)), Description: kitThin(field(k, "desc", 5)),
			Rarity: uint32(field(k, "rarity", 6).Uint()), Passive: uint32(field(k, "passive_bonus", 7).Uint()),
			Archive: kitHash(field(k, "package", 8)), Type: uint32(field(k, "type", 9).Uint())}
		bodies := k.Child("body_types")
		if bodies == nil && len(k.Children) > 0 {
			bodies = k.Children[len(k.Children)-1] // the body array is the kit's last member
		}
		for _, body := range elems(bodies) {
			bt := uint32(field(body, "type", 0).Uint())
			for _, pc := range elems(field(body, "pieces", 1)) {
				pr := datalib.PieceRecord{Path: kitHash(field(pc, "path", 0)), Body: bt, Slot: uint32(field(pc, "slot", 1).Uint()),
					Type: uint32(field(pc, "type", 2).Uint()), Weight: uint32(field(pc, "weight", 3).Uint()),
					MaterialLut: kitHash(field(pc, "material_lut", 4)), PatternLut: kitHash(field(pc, "pattern_lut", 5)),
					CapeLut: kitHash(field(pc, "cape_lut", 6)), CapeGradient: kitHash(field(pc, "cape_gradient", 7)),
					CapeNac: kitHash(field(pc, "cape_nac", 8)), DecalScalarFields: kitHash(field(pc, "decal_scalar_fields", 9)),
					BaseData: kitHash(field(pc, "base_data", 10)), DecalSheet: kitHash(field(pc, "decal_sheet", 11)),
					ToneVariations: uint8(field(pc, "tone_variations", 12).Uint())}
				for _, c := range elems(field(pc, "camouflage_pieces", 13)) {
					pr.Camo = append(pr.Camo, datalib.CamoRecord{Type: uint32(field(c, "type", 0).Uint()), MaterialLut: kitHash(field(c, "material_lut", 1))})
				}
				rec.Pieces = append(rec.Pieces, pr)
			}
		}
		d.Kits = append(d.Kits, rec)
	}
	if len(d.Kits) == 0 {
		return nil, fmt.Errorf("typelib read: no kits")
	}
	return d, nil
}
