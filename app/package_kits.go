// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package app

// Armour kits the armour set table does not know yet.
//
// The armour set table of a new game build is sealed; without a key file
// filediver uses its embedded live copy, which lacks the kits a new build
// adds (2026-12-08, 8.0.0: armor/helmet_warbond_sting_1/2). Each kit ships as
// its own package, packages/generated/armor_kits/<armor|helmet|cape>_<id>,
// holding the kit's piece units, and the pieces follow fixed names
// (torso_female, shoulder_l_male, leg_undergarment_r, helmet...). So a kit
// that is missing from the table can be put together from its package: the
// slot, piece type and body type come from each unit's file name. What the
// table alone holds is missing: the kit's display name, passive, rarity, and
// the LUT and decal textures of each piece (so such kits preview unpainted).

import (
	"path"
	"slices"
	"strings"

	datalib "github.com/xypwn/filediver/datalibrary"
	"github.com/xypwn/filediver/stingray"
)

const kitPackagePrefix = "packages/generated/armor_kits/"

const packageKitDescription = "Not in the armour set table filediver has for this build (new kit?): put together from its package by file names. No passive, rarity or paint (LUT) data."

// addPackageKits adds to sets every armour kit package of dataDir that sets
// does not have. It returns how many kits it added.
func addPackageKits(dataDir *stingray.DataDir, sets map[stingray.Hash]datalib.ArmorSet, lookupHash func(stingray.Hash) string) int {
	unitType := stingray.Sum("unit")
	byArchive := map[stingray.Hash][]stingray.Hash{}
	for id, infos := range dataDir.Files {
		if id.Type != unitType {
			continue
		}
		for _, fi := range infos {
			byArchive[fi.ArchiveID] = append(byArchive[fi.ArchiveID], id.Name)
		}
	}
	added := 0
	for archive, units := range byArchive {
		if _, ok := sets[archive]; ok {
			continue
		}
		pkg := lookupHash(archive)
		if !strings.HasPrefix(pkg, kitPackagePrefix) {
			continue
		}
		kitName := strings.TrimPrefix(pkg, kitPackagePrefix)
		kitType, setName, ok := splitKitPackageName(kitName)
		if !ok {
			continue
		}
		set := datalib.ArmorSet{
			Id:           stingray.Sum(pkg).Thin(),
			SetId:        stingray.Sum("package_kit/"+setName).Thin().Value | 1, // never 0: 0 means "stands alone"
			Name:         prettyKitName(setName) + " (new: from package)",
			Description:  packageKitDescription,
			Type:         kitType,
			Archive:      archive,
			UnitMetadata: map[stingray.Hash]datalib.UnitData{},
		}
		for _, u := range units {
			if d, ok := pieceFromUnitName(lookupHash(u), kitType); ok {
				set.UnitMetadata[u] = d
			}
		}
		if len(set.UnitMetadata) == 0 {
			continue
		}
		sets[archive] = set
		added++
	}
	return added
}

// splitKitPackageName splits "armor_warbond_sting_1" into the kit type and
// the set name shared by the set's armour, helmet and cape ("warbond_sting_1").
func splitKitPackageName(name string) (datalib.CustomizationKitType, string, bool) {
	for prefix, t := range map[string]datalib.CustomizationKitType{
		"armor_": datalib.KitArmor, "helmet_": datalib.KitHelmet, "cape_": datalib.KitCape,
	} {
		if rest, ok := strings.CutPrefix(name, prefix); ok && rest != "" {
			return t, rest, true
		}
	}
	return 0, "", false
}

func prettyKitName(set string) string {
	words := strings.Split(set, "_")
	for i, w := range words {
		if w != "" {
			words[i] = strings.ToUpper(w[:1]) + w[1:]
		}
	}
	return strings.Join(words, " ")
}

// pieceFromUnitName reads slot, piece type and body type from an armour
// unit's file name, following the names the game's own kits use:
// torso[_kit|_undergarment][_female|_male], torso_arm_l_*, legs_hips[_kits|_undergarment]_*,
// arm_l, leg_l, leg_undergarment_l, shoulder_l_*, helmet, cape. ok is false
// for names it cannot place (unnamed units included).
func pieceFromUnitName(unitPath string, kit datalib.CustomizationKitType) (d datalib.UnitData, ok bool) {
	if strings.HasPrefix(unitPath, "0x") {
		return d, false
	}
	n := path.Base(unitPath)
	inKitsFolder := path.Base(path.Dir(unitPath)) == "kits" || path.Base(path.Dir(unitPath)) == "kit"
	tokens := strings.Split(n, "_")
	has := func(t string) bool { return slices.Contains(tokens, t) }

	d.BodyType = datalib.BodyTypeAny
	d.Weight = datalib.WeightMedium
	switch {
	case has("female"):
		d.BodyType = datalib.BodyTypeSlim
	case has("male"):
		d.BodyType = datalib.BodyTypeStocky
	}
	d.Type = datalib.TypeArmor
	switch {
	case inKitsFolder || has("kit") || has("kits"):
		d.Type = datalib.TypeAccessory
	case has("undergarment"):
		d.Type = datalib.TypeUndergarment
	}
	side := func(l, r datalib.CustomizationKitSlot) datalib.CustomizationKitSlot {
		if has("r") {
			return r
		}
		return l
	}
	switch {
	case kit == datalib.KitCape || has("cape"):
		d.Slot = datalib.SlotCape
	case kit == datalib.KitHelmet || tokens[0] == "helmet":
		d.Slot = datalib.SlotHelmet
	case tokens[0] == "torso" && len(tokens) > 1 && tokens[1] == "arm":
		// Undergarment sleeves sit in the arm slots.
		d.Slot = side(datalib.SlotLeftArm, datalib.SlotRightArm)
		if d.Type == datalib.TypeArmor {
			d.Type = datalib.TypeUndergarment
		}
	case tokens[0] == "torso":
		d.Slot = datalib.SlotTorso
	case tokens[0] == "legs" || tokens[0] == "hips":
		d.Slot = datalib.SlotHips
	case tokens[0] == "shoulder":
		d.Slot = side(datalib.SlotLeftShoulder, datalib.SlotRightShoulder)
	case tokens[0] == "arm":
		d.Slot = side(datalib.SlotLeftArm, datalib.SlotRightArm)
	case tokens[0] == "leg":
		d.Slot = side(datalib.SlotLeftLeg, datalib.SlotRightLeg)
	default:
		return d, false
	}
	return d, true
}
