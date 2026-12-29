// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package previews

// Kit Assembler for Helldivers 1 (FORK.md 128). Its capes are models of their own, not
// colours for a shared one, and two perks show as extra pieces on top of the armour.

import (
	"math"
	"path"
	"slices"

	"github.com/go-gl/mathgl/mgl32"
	datalib "github.com/xypwn/filediver/datalibrary"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/hd1"
)

var hd1Helldiver = stingray.Sum(hd1.HelldiverUnit)

// kitAvatar is the unit whose skeleton and state machine move an assembled kit.
func (pv *UnitPreviewState) kitAvatar() stingray.Hash {
	if pv.isHD1() {
		return hd1Helldiver
	}
	return stingray.Sum("content/fac_helldivers/cha_avatar/avatar_helldiver")
}

func (pv *UnitPreviewState) isHD1() bool {
	_, ok, err := pv.getResource(stingray.NewFileID(hd1Helldiver, UNIT), stingray.DataMain)
	return ok && err == nil
}

// kitFrontYaw is the camera angle that shows a kit from the front: Helldivers 1's
// characters face the other way.
func (pv *UnitPreviewState) kitFrontYaw() float32 {
	if pv.isHD1() {
		return 0
	}
	return math.Pi
}

// faceKit turns the camera to the kit's front, unless the user has turned it.
func (pv *UnitPreviewState) faceKit() {
	if pv.viewRotation == (mgl32.Vec2{math.Pi, 0}) {
		pv.viewRotation[0] = pv.kitFrontYaw()
	}
}

// hd1Dress is what the Kit Assembler puts on an assembled Helldivers 1 kit.
type hd1Dress struct {
	cape  *datalib.ArmorSet // instead of the set's own; nil: the set's own
	extra []datalib.ArmorSet
}

// SetHD1Dress chooses the cape (nil: the set's own) and extra kits that Helldivers 1
// kits are assembled with. A kit that is shown is assembled again.
func (pv *UnitPreviewState) SetHD1Dress(cape *datalib.ArmorSet, extra []datalib.ArmorSet) {
	pv.hd1Dress = hd1Dress{cape: cape, extra: extra}
	if pv.reloadKit != nil {
		pv.reloadKit()
	}
}

func (pv *UnitPreviewState) hd1DressedKits(kits []datalib.ArmorSet) []datalib.ArmorSet {
	if !pv.isHD1() {
		return kits
	}
	return HD1DressedKits(pv.armorSets, kits, pv.hd1Dress.cape, pv.hd1Dress.extra)
}

// HD1DressedKits returns the kits with the cape and the extra kits. If cape is nil, the
// armour's own cape is used. Without an armour nothing is added: a single piece stays one.
func HD1DressedKits(all map[stingray.Hash]datalib.ArmorSet, kits []datalib.ArmorSet, cape *datalib.ArmorSet, extra []datalib.ArmorSet) []datalib.ArmorSet {
	armour := slices.IndexFunc(kits, func(k datalib.ArmorSet) bool { return k.Type == datalib.KitArmor && !IsHD1Perk(k) })
	if armour < 0 {
		return kits
	}
	setID := kits[armour].SetId
	if cape == nil {
		for _, k := range datalib.KitPartners(all, kits[armour]) {
			if k.Type == datalib.KitCape {
				cape = &k
			}
		}
	}
	res := slices.DeleteFunc(slices.Clone(kits), func(k datalib.ArmorSet) bool { return k.Type == datalib.KitCape })
	add := slices.Clone(extra)
	if cape != nil {
		add = append(add, *cape)
	}
	for _, k := range add {
		k.SetId = setID // only kits of one set are assembled together
		res = append(res, k)
	}
	return res
}

// IsHD1Perk tells the pieces worn on top of an armour from the armours.
func IsHD1Perk(k datalib.ArmorSet) bool {
	if k.Type != datalib.KitArmor || len(k.UnitMetadata) == 0 {
		return false
	}
	for _, d := range k.UnitMetadata {
		if d.Type != datalib.TypeAccessory {
			return false
		}
	}
	return true
}

// HD1Assemblies gives the units of Helldivers 1 that have others mounted on them.
func HD1Assemblies(list []hd1.Assembly) []MountAssembly {
	res := make([]MountAssembly, 0, len(list))
	for _, a := range list {
		unit := stingray.Sum(a.Unit)
		asm := MountAssembly{
			Entity:     stingray.Sum(a.Name),
			Name:       a.Name,
			Parts:      []AssemblyPart{{Unit: unit, Parent: -1, Label: "base: " + path.Base(a.Unit)}},
			PartEntity: []stingray.Hash{unit},
			MountName:  []string{""},
			AttachName: []string{""},
		}
		for _, m := range a.Mounts {
			asm.Parts = append(asm.Parts, AssemblyPart{
				Unit: stingray.Sum(m.Unit), Parent: 0, AttachNode: stingray.Sum(m.Node).Thin(),
				Offset: m.Offset, RotationOffset: m.Rotation,
				Label: m.Name + ": " + path.Base(m.Unit),
			})
			asm.PartEntity = append(asm.PartEntity, stingray.Sum(m.Unit))
			asm.MountName = append(asm.MountName, m.Name)
			asm.AttachName = append(asm.AttachName, m.Node)
		}
		res = append(res, asm)
	}
	addMountOptions(res)
	return res
}
