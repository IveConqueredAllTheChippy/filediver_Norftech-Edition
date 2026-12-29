// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

// Package decals finds a build's decal sheets: every texture a material puts
// in a decal slot (a texture slot whose name has "decal" in it, such as
// decal_sheet on buildings, vehicles and armour), plus the textures of
// materials made from the game's decal shaders (base_shaders/decals/...).
// Names are not needed: a sheet is found by its hash. For each sheet it
// lists the materials that use it and the units (models) that use those
// materials. It reads main data only, no textures, so it can run over a
// whole build in the background. The game's placeholder textures ("dummy")
// are left out.
package decals

import (
	"bytes"
	"context"
	"slices"
	"strings"

	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/unit"
	"github.com/xypwn/filediver/stingray/unit/material"
)

var (
	materialType = stingray.Sum("material")
	unitType     = stingray.Sum("unit")
	textureType  = stingray.Sum("texture")
)

// Sheet is one decal texture and where it is used.
type Sheet struct {
	Texture   stingray.Hash
	Slots     []string        // slot names it sits in ("decal_sheet", or the thin hash)
	Materials []stingray.Hash // materials using it, sorted
	Units     []stingray.Hash // units using one of those materials, sorted
}

// Index is the decal sheets of one build.
type Index struct {
	Sheets  []*Sheet // by texture name, then hash
	ByHash  map[stingray.Hash]*Sheet
	Scanned int // materials read
}

// Reader reads a file's data; ok false when the file has no such data.
type Reader func(id stingray.FileID, typ stingray.DataType) (data []byte, ok bool, err error)

// Options for Scan.
type Options struct {
	LookupHash     func(stingray.Hash) string     // file names, for the decal shader test and sorting
	LookupThinHash func(stingray.ThinHash) string // slot names
	// Progress, if set, is called now and then with (done, total) steps.
	Progress func(done, total int)
}

// decalSlots are decal slot names known without a name list.
var decalSlots = map[stingray.ThinHash]string{
	stingray.Sum("decal_sheet").Thin(): "decal_sheet",
}

// IsDummy reports whether a texture name is one of the game's placeholder
// textures (black_all_channels_dummy, dummy_nac...), which fill unused decal slots.
func IsDummy(name string) bool {
	return strings.Contains(strings.ToLower(name), "dummy")
}

// IsDecalSlot reports whether a texture slot name is a decal slot.
func IsDecalSlot(name string) bool {
	return strings.Contains(strings.ToLower(name), "decal")
}

// IsDecalShader reports whether a base material is one of the game's decal shaders.
func IsDecalShader(name string) bool {
	return strings.Contains(strings.ToLower(name), "base_shaders/decals/")
}

// Scan reads every material of files (and every unit, to know which models use
// each sheet). Files is the build's file table (DataDir.Files). Only textures
// present in the build are kept.
func Scan(ctx context.Context, files map[stingray.FileID][]stingray.FileInfo, read Reader, opt Options) (*Index, error) {
	lookup := opt.LookupHash
	if lookup == nil {
		lookup = func(h stingray.Hash) string { return h.String() }
	}
	lookupThin := opt.LookupThinHash
	if lookupThin == nil {
		lookupThin = func(h stingray.ThinHash) string { return h.String() }
	}
	var mats, units []stingray.Hash
	for id := range files {
		switch id.Type {
		case materialType:
			mats = append(mats, id.Name)
		case unitType:
			units = append(units, id.Name)
		}
	}
	slices.SortFunc(mats, cmpHash)
	slices.SortFunc(units, cmpHash)
	total := len(mats) + len(units)
	progress := func(n int) {
		if opt.Progress != nil && (n%256 == 0 || n == total) {
			opt.Progress(n, total)
		}
	}

	idx := &Index{ByHash: map[stingray.Hash]*Sheet{}}
	sheetsOfMat := map[stingray.Hash][]*Sheet{}
	slotNames := map[stingray.ThinHash]string{}
	slotName := func(h stingray.ThinHash) string {
		n, ok := slotNames[h]
		if !ok {
			if n, ok = decalSlots[h]; !ok {
				n = lookupThin(h)
			}
			slotNames[h] = n
		}
		return n
	}
	for i, m := range mats {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		progress(i + 1)
		data, ok, err := read(stingray.NewFileID(m, materialType), stingray.DataMain)
		if err != nil || !ok {
			continue
		}
		mat, err := material.LoadMain(bytes.NewReader(data))
		if err != nil {
			continue
		}
		idx.Scanned++
		for slot, tex := range mat.Textures {
			name, ok := decalTexture(mat, slot, tex, files, lookup, slotName)
			if !ok {
				continue
			}
			s := idx.ByHash[tex]
			if s == nil {
				s = &Sheet{Texture: tex}
				idx.ByHash[tex] = s
				idx.Sheets = append(idx.Sheets, s)
			}
			if !slices.Contains(s.Slots, name) {
				s.Slots = append(s.Slots, name)
			}
			if !slices.Contains(s.Materials, m) {
				s.Materials = append(s.Materials, m)
				sheetsOfMat[m] = append(sheetsOfMat[m], s)
			}
		}
	}
	for i, u := range units {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		progress(len(mats) + i + 1)
		data, ok, err := read(stingray.NewFileID(u, unitType), stingray.DataMain)
		if err != nil || !ok {
			continue
		}
		info, err := unit.LoadInfo(bytes.NewReader(data))
		if err != nil {
			continue
		}
		for _, m := range info.Materials {
			for _, s := range sheetsOfMat[m] {
				if n := len(s.Units); n == 0 || s.Units[n-1] != u {
					s.Units = append(s.Units, u)
				}
			}
		}
	}
	for _, s := range idx.Sheets {
		slices.SortFunc(s.Materials, cmpHash)
		slices.SortFunc(s.Units, cmpHash)
		s.Units = slices.Compact(s.Units)
		slices.Sort(s.Slots)
	}
	names := make(map[stingray.Hash]string, len(idx.Sheets))
	for _, s := range idx.Sheets {
		names[s.Texture] = strings.ToLower(lookup(s.Texture))
	}
	slices.SortFunc(idx.Sheets, func(a, b *Sheet) int {
		// named sheets first, by name; then unnamed ones by hash
		na, nb := names[a.Texture], names[b.Texture]
		ua, ub := na == a.Texture.String(), nb == b.Texture.String()
		switch {
		case ua != ub:
			if ua {
				return 1
			}
			return -1
		case na != nb:
			return strings.Compare(na, nb)
		}
		return cmpHash(a.Texture, b.Texture)
	})
	return idx, nil
}

// decalTexture reports whether tex, in slot of mat, is a decal sheet the
// build ships, and the slot's name.
func decalTexture(mat *material.Material, slot stingray.ThinHash, tex stingray.Hash, files map[stingray.FileID][]stingray.FileInfo,
	lookup func(stingray.Hash) string, slotName func(stingray.ThinHash) string) (name string, ok bool) {
	name = slotName(slot)
	if !IsDecalSlot(name) && !IsDecalShader(lookup(mat.BaseMaterial)) {
		return name, false
	}
	if _, ok := files[stingray.NewFileID(tex, textureType)]; !ok {
		return name, false // set per unit at run time (armour decal_sheet), or not shipped
	}
	return name, !IsDummy(lookup(tex)) // a placeholder: no decals
}

// UnitsWithDecals returns the units, of the ones listed, with a material that
// holds a decal sheet. It reads only those units and their materials, so it
// is the cheap way when Scan's index of the whole build is not needed.
func UnitsWithDecals(ctx context.Context, files map[stingray.FileID][]stingray.FileInfo, read Reader, units []stingray.Hash, opt Options) map[stingray.Hash]bool {
	lookup, lookupThin := opt.LookupHash, opt.LookupThinHash
	if lookup == nil {
		lookup = func(h stingray.Hash) string { return h.String() }
	}
	if lookupThin == nil {
		lookupThin = func(h stingray.ThinHash) string { return h.String() }
	}
	slotName := func(h stingray.ThinHash) string {
		if n, ok := decalSlots[h]; ok {
			return n
		}
		return lookupThin(h)
	}
	matHas := map[stingray.Hash]bool{}
	hasDecal := func(m stingray.Hash) bool {
		has, known := matHas[m]
		if known {
			return has
		}
		if data, ok, err := read(stingray.NewFileID(m, materialType), stingray.DataMain); err == nil && ok {
			if mat, err := material.LoadMain(bytes.NewReader(data)); err == nil {
				for slot, tex := range mat.Textures {
					if _, ok := decalTexture(mat, slot, tex, files, lookup, slotName); ok {
						has = true
						break
					}
				}
			}
		}
		matHas[m] = has
		return has
	}
	out := map[stingray.Hash]bool{}
	for i, u := range units {
		if ctx.Err() != nil {
			return out
		}
		if opt.Progress != nil && i%256 == 0 {
			opt.Progress(i, len(units))
		}
		data, ok, err := read(stingray.NewFileID(u, unitType), stingray.DataMain)
		if err != nil || !ok {
			continue
		}
		info, err := unit.LoadInfo(bytes.NewReader(data))
		if err != nil {
			continue
		}
		for _, m := range info.Materials {
			if hasDecal(m) {
				out[u] = true
				break
			}
		}
	}
	return out
}

func cmpHash(a, b stingray.Hash) int {
	switch {
	case a.Value < b.Value:
		return -1
	case a.Value > b.Value:
		return 1
	}
	return 0
}
