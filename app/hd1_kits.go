// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package app

// Kits of the first Helldivers game for the Kit Assembler (FORK.md 128). They are read
// from the game's settings scripts by package stingray/hd1.

import (
	"fmt"
	"os"

	datalib "github.com/xypwn/filediver/datalibrary"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/hd1"
)

const hd1KitSource = "the game's settings scripts (Helldivers 1)"

// loadHD1Kits fills in the armour kits and the assemblies of a. Without
// the scripts it needs, the Kit Assembler stays empty.
func (a *App) loadHD1Kits() {
	// Nothing of Helldivers 2's mount and unit tables applies here.
	datalib.UseEntityData(&datalib.BuildEntityData{})
	kits, err := hd1.LoadKits(a.DataDir, func(h stingray.Hash) (string, bool) {
		name, ok := a.Hashes[h]
		return name, ok
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "[WARNING] Helldivers 1 kits: %v\n", err)
		return
	}
	a.ArmorSets = hd1ArmorSets(kits.Wearables, a.LanguageMap)
	a.ArmorSetsSource = hd1KitSource
	a.EntitySource = hd1KitSource
	a.HD1Assemblies = kits.Assemblies
	for _, asm := range kits.Assemblies {
		a.Hashes[stingray.Sum(asm.Name)] = asm.Name
		for _, m := range asm.Mounts {
			a.ThinHashes[stingray.Sum(m.Node).Thin()] = m.Node
		}
	}
}

// hd1ArmorSets gives each wearable piece as a kit. The game has no kit archives, so kits
// go by a made up hash, and by an id that says what they are: 1xx armour, 2xx helmets,
// 3xx capes, 4xx and 5xx perks, each with the number in the game's own list.
func hd1ArmorSets(wearables []hd1.Wearable, texts map[uint32]string) map[stingray.Hash]datalib.ArmorSet {
	sets := make(map[stingray.Hash]datalib.ArmorSet, len(wearables))
	for _, w := range wearables {
		set := datalib.ArmorSet{
			Id:           stingray.ThinHash{Value: uint32(100*(int(w.Kind)+1) + w.Index)},
			SetId:        uint32(w.Set),
			Name:         texts[stingray.Sum(w.Name).Thin().Value],
			Description:  w.Name,
			Archive:      stingray.Sum(fmt.Sprintf("hd1_kit/%v/%v", w.Kind, w.Index)),
			UnitMetadata: map[stingray.Hash]datalib.UnitData{},
		}
		if set.Name == "" {
			set.Name = w.Name
		}
		piece := datalib.UnitData{BodyType: datalib.BodyTypeAny}
		switch w.Kind {
		case hd1.WearHelmet:
			set.Type, piece.Slot = datalib.KitHelmet, datalib.SlotHelmet
		case hd1.WearCape:
			set.Type, piece.Slot = datalib.KitCape, datalib.SlotCape
		case hd1.WearHeavyArmour:
			set.Type, piece.Slot, piece.Type = datalib.KitArmor, datalib.SlotTorso, datalib.TypeAccessory
		case hd1.WearTerrainBoots:
			set.Type, piece.Slot, piece.Type = datalib.KitArmor, datalib.SlotLeftLeg, datalib.TypeAccessory
		default:
			set.Type, piece.Slot = datalib.KitArmor, datalib.SlotTorso
		}
		add := func(unit string, body datalib.CustomizationKitBodyType) {
			if unit != "" {
				piece.BodyType = body
				set.UnitMetadata[stingray.Sum(unit)] = piece
			}
		}
		if w.Male == w.Female {
			add(w.Male, datalib.BodyTypeAny)
		} else {
			add(w.Male, datalib.BodyTypeStocky)
			add(w.Female, datalib.BodyTypeSlim)
		}
		sets[set.Archive] = set
	}
	return sets
}
