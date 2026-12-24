// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package previews

// Mounted-part assemblies: an entity whose unit carries other entities on named nodes
// (MountComponent), e.g. a vehicle and its gun, a combat walker and its two arms, the
// GATER and its turret. Read from the entity tables filediver embeds (live game).

import (
	"encoding/binary"
	"path"
	"slices"
	"strings"

	datalib "github.com/xypwn/filediver/datalibrary"
	"github.com/xypwn/filediver/stingray"
)

const maxMountDepth = 4

// MountAssembly is an entity with its unit and every unit mounted on it.
type MountAssembly struct {
	Entity stingray.Hash
	Name   string         // entity path (or hash)
	Parts  []AssemblyPart // Parts[0] is the entity's own unit
	// per part, for display
	PartEntity []stingray.Hash
	MountName  []string
	AttachName []string
	NoUnit     int // mounted entities without a unit (left out)
	// Related are attachable entities from the base's folder that no data links to the
	// base (the game attaches them from scripts, e.g. the oil rig's tank). Optional.
	Related []RelatedPart
	// Options lists, per part index, the other parts seen on the same mount of the same
	// base unit in other assemblies (e.g. every combat walker arm for left_gun).
	Options map[int][]PartOption
}

// RelatedPart is an optional part (see MountAssembly.Related).
type RelatedPart struct {
	Entity stingray.Hash
	Part   AssemblyPart // Parent 0, with the attachable entity's offsets
}

// PartOption is another part that fits a mount.
type PartOption struct {
	From   string // assembly it comes from
	Entity stingray.Hash
	Part   AssemblyPart
}

// MountAssemblies lists the entities that have at least one mounted unit, sorted by name.
func MountAssemblies(lookupHash func(stingray.Hash) string, lookupThinHash func(stingray.ThinHash) string) ([]MountAssembly, error) {
	return MountAssembliesOf(nil, nil, lookupHash, lookupThinHash)
}

// MountAssembliesOf is MountAssemblies for another build than the opened one: d holds that
// build's mounts and units (nil: the opened build's), and has (may be nil) tells whether a
// file is in that build. Material swaps and related parts come from the live tables, so
// with has set, swaps to materials and related parts whose unit the build lacks are left out.
func MountAssembliesOf(d *datalib.BuildEntityData, has func(stingray.FileID) bool, lookupHash func(stingray.Hash) string, lookupThinHash func(stingray.ThinHash) string) ([]MountAssembly, error) {
	var mounts map[stingray.Hash]datalib.MountComponent
	var units map[stingray.Hash]datalib.UnitComponent
	if d != nil {
		mounts, units = d.Mounts, d.Units
	} else {
		var err error
		if mounts, err = datalib.ParseMountComponents(); err != nil {
			return nil, err
		}
		if units, err = datalib.ParseUnitComponents(); err != nil {
			return nil, err
		}
	}
	if has == nil {
		has = func(stingray.FileID) bool { return true }
	}
	materialType := stingray.Sum("material")
	unitOf := func(e stingray.Hash) stingray.Hash {
		if u, ok := units[e]; ok {
			return u.UnitPath
		}
		return stingray.Hash{}
	}
	swaps := func(e stingray.Hash) map[stingray.ThinHash]stingray.Hash {
		d, err := datalib.GetMaterialSwapComponentDataForHash(e)
		if err != nil {
			return nil
		}
		var ms datalib.MaterialSwapComponent
		if _, err := binary.Decode(d, binary.LittleEndian, &ms); err != nil {
			return nil
		}
		out := map[stingray.ThinHash]stingray.Hash{}
		for _, slot := range ms.MaterialSlots {
			for _, sw := range slot.SwapSettings {
				if sw.Name.Value != 0 && sw.Material.Value != 0 && slices.Contains(ms.DefaultOverrides[:], sw.Name) &&
					has(stingray.NewFileID(sw.Material, materialType)) {
					out[slot.MaterialSlotName] = sw.Material
				}
			}
		}
		if len(out) == 0 {
			return nil
		}
		return out
	}
	attachables, _ := datalib.ParseAttachableComponents()
	var list []MountAssembly
	for entity, mc := range mounts {
		base := unitOf(entity)
		if base.Value == 0 {
			continue
		}
		asm := MountAssembly{Entity: entity, Name: lookupHash(entity)}
		asm.Parts = append(asm.Parts, AssemblyPart{Unit: base, Parent: -1, Label: "base: " + path.Base(lookupHash(base)), MaterialSwaps: swaps(entity)})
		asm.PartEntity = append(asm.PartEntity, entity)
		asm.MountName = append(asm.MountName, "")
		asm.AttachName = append(asm.AttachName, "")
		var addMounts func(parent int, mc datalib.MountComponent, depth int, seen map[stingray.Hash]bool)
		addMounts = func(parent int, mc datalib.MountComponent, depth int, seen map[stingray.Hash]bool) {
			for _, mi := range mc.Infos {
				if mi.Path.Value == 0 {
					continue
				}
				u := unitOf(mi.Path)
				if u.Value == 0 {
					asm.NoUnit++
					continue
				}
				mountName := lookupThinHash(mi.Name)
				attach := lookupThinHash(mi.AttachNode)
				idx := len(asm.Parts)
				asm.Parts = append(asm.Parts, AssemblyPart{Unit: u, Parent: parent, AttachNode: mi.AttachNode,
					Label: mountName + " @ " + attach + ": " + path.Base(lookupHash(u)), MaterialSwaps: swaps(mi.Path)})
				asm.PartEntity = append(asm.PartEntity, mi.Path)
				asm.MountName = append(asm.MountName, mountName)
				asm.AttachName = append(asm.AttachName, attach)
				if sub, ok := mounts[mi.Path]; ok && depth < maxMountDepth && !seen[mi.Path] {
					seen[mi.Path] = true
					addMounts(idx, sub, depth+1, seen)
					delete(seen, mi.Path)
				}
			}
		}
		addMounts(0, mc, 1, map[stingray.Hash]bool{entity: true})
		if len(asm.Parts) < 2 {
			continue
		}
		list = append(list, asm)
	}
	slices.SortFunc(list, func(a, b MountAssembly) int { return strings.Compare(a.Name, b.Name) })

	// related parts: attachable entities with a unit in the base entity's or base unit's folder
	byDir := map[string][]stingray.Hash{}
	for e := range attachables {
		u := unitOf(e)
		name := lookupHash(e)
		if u.Value == 0 || !strings.Contains(name, "/") || !has(stingray.NewFileID(u, UNIT)) {
			continue
		}
		if _, isBase := mounts[e]; isBase {
			continue
		}
		byDir[path.Dir(name)] = append(byDir[path.Dir(name)], e)
	}
	for i := range list {
		asm := &list[i]
		inAsm := map[stingray.Hash]bool{}
		for _, e := range asm.PartEntity {
			inAsm[e] = true
		}
		dirs := []string{path.Dir(asm.Name), path.Dir(lookupHash(asm.Parts[0].Unit))}
		seen := map[stingray.Hash]bool{}
		for _, d := range dirs {
			for _, e := range byDir[d] {
				if inAsm[e] || seen[e] {
					continue
				}
				seen[e] = true
				ac := attachables[e]
				u := unitOf(e)
				var hints []string
				if ac.OffsetNode.Value == 0 {
					hints = relatedNodeHints(lookupHash(e), asm.Name)
				}
				asm.Related = append(asm.Related, RelatedPart{Entity: e, Part: AssemblyPart{Unit: u, Parent: 0,
					AttachNode: ac.OffsetNode, Offset: ac.Offset, RotationOffset: ac.RotationOffset, NodeHints: hints,
					Label: "related: " + path.Base(lookupHash(u)), MaterialSwaps: swaps(e)}})
			}
		}
		slices.SortFunc(asm.Related, func(a, b RelatedPart) int { return strings.Compare(lookupHash(a.Entity), lookupHash(b.Entity)) })
	}

	addMountOptions(list)
	return list, nil
}

// addMountOptions fills in the Options of each assembly.
func addMountOptions(list []MountAssembly) {
	// options: parts on the same mount name of the same base unit, across assemblies
	type key struct {
		base  stingray.Hash
		mount string
	}
	opts := map[key][]PartOption{}
	for _, asm := range list {
		for i, p := range asm.Parts {
			if p.Parent != 0 {
				continue
			}
			k := key{asm.Parts[0].Unit, asm.MountName[i]}
			if slices.ContainsFunc(opts[k], func(o PartOption) bool { return o.Part.Unit == p.Unit && o.Part.AttachNode == p.AttachNode }) {
				continue
			}
			opts[k] = append(opts[k], PartOption{From: asm.Name, Entity: asm.PartEntity[i], Part: p})
		}
	}
	for i := range list {
		asm := &list[i]
		for j, p := range asm.Parts {
			if p.Parent != 0 {
				continue
			}
			if o := opts[key{asm.Parts[0].Unit, asm.MountName[j]}]; len(o) > 1 {
				if asm.Options == nil {
					asm.Options = map[int][]PartOption{}
				}
				asm.Options[j] = o
			}
		}
	}
}

// relatedNodeHints gives the words of a related entity's name that are not the base's
// (oilrig_tank on oil_rig: oilrig is the base, tank is left), to find the node the game
// attaches it to from scripts (attach_tanks). Never nil, so a part without words is not
// placed at the origin either.
func relatedNodeHints(entity, base string) []string {
	baseName := strings.ToLower(path.Base(base))
	skip := map[string]bool{strings.ReplaceAll(baseName, "_", ""): true}
	for _, w := range strings.Split(baseName, "_") {
		skip[w] = true
	}
	hints := []string{}
	for _, w := range strings.Split(strings.ToLower(path.Base(entity)), "_") {
		if w != "" && !skip[w] && (len(w) > 1 && !strings.ContainsAny(w[:1], "0123456789")) {
			hints = append(hints, w)
		}
	}
	return hints
}
