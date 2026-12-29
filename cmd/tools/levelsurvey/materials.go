// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package main

import (
	"bytes"
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/deps"
	"github.com/xypwn/filediver/stingray/level"
	"github.com/xypwn/filediver/stingray/prefab"
	"github.com/xypwn/filediver/stingray/unit"
	"github.com/xypwn/filediver/stingray/unit/material"
)

// listMaterials counts the units placed in all levels and prefab files (UNIT rows) and the
// shaders their materials use (SHADER rows, with the texture slots and an example).
func listMaterials(dd *stingray.DataDir, name func(stingray.Hash) string, tname func(stingray.ThinHash) string) {
	read := func(h stingray.Hash, typ string) []byte {
		data, _ := dd.Read(stingray.NewFileID(h, stingray.Sum(typ)), stingray.DataMain)
		return data
	}
	units := map[stingray.Hash]int{}
	mats := map[stingray.Hash]int{}
	slots := map[stingray.Hash]map[stingray.ThinHash]stingray.Hash{}
	user := map[stingray.Hash]stingray.Hash{}
	place := func(u stingray.Hash, swaps map[stingray.ThinHash]stingray.Hash, all stingray.Hash) {
		units[u]++
		if _, ok := slots[u]; !ok {
			slots[u] = nil
			if info, err := unit.LoadInfo(bytes.NewReader(read(u, "unit"))); err == nil {
				slots[u] = info.Materials
			}
		}
		for slot, m := range slots[u] {
			m = cmp.Or(swaps[slot], all, m)
			mats[m]++
			user[m] = u
		}
	}
	spawn := func(p *prefab.Prefab) {
		for i := range p.Units {
			if m := p.Units[i].Unk02; m != 0 {
				fmt.Printf("PUNIT\t%s\t%s\t%d\n", name(p.Units[i].Hash), name(stingray.Hash{Value: m}), len(p.Swaps[i]))
			}
			place(p.Units[i].Hash, p.Swaps[i], stingray.Hash{})
		}
	}
	for id := range dd.Files {
		switch id.Type {
		case deps.TypeLevel:
			lv, err := level.LoadLevel(bytes.NewReader(read(id.Name, "level")), nil)
			if err != nil {
				continue
			}
			for i := range lv.Units {
				place(lv.Units[i].Hash, lv.MaterialOverrides[i], lv.Units[i].Material)
			}
			for i := range lv.EmbeddedPrefabs {
				spawn(&lv.EmbeddedPrefabs[i].Prefab)
			}
		case stingray.Sum("prefab"):
			if p, err := prefab.Load(bytes.NewReader(read(id.Name, "prefab"))); err == nil {
				spawn(p)
			}
		}
	}
	for _, u := range slices.SortedFunc(maps.Keys(units), func(a, b stingray.Hash) int { return cmp.Or(units[b]-units[a], a.Cmp(b)) }) {
		fmt.Printf("UNIT\t%d\t%s\n", units[u], name(u))
	}
	type shader struct {
		placed, materials int
		slots             map[string]bool
		example           stingray.Hash
	}
	shaders := map[stingray.Hash]*shader{}
	for m, n := range mats {
		base := stingray.Hash{}
		var textures map[stingray.ThinHash]stingray.Hash
		if mat, err := material.LoadMain(bytes.NewReader(read(m, "material"))); err == nil {
			base, textures = mat.BaseMaterial, mat.Textures
		}
		s := shaders[base]
		if s == nil {
			s = &shader{slots: map[string]bool{}}
			shaders[base] = s
		}
		if s.placed += n; s.example.Value == 0 || n > mats[s.example] {
			s.example = m
		}
		s.materials++
		for t := range textures {
			s.slots[tname(t)] = true
		}
	}
	for _, b := range slices.SortedFunc(maps.Keys(shaders), func(a, b stingray.Hash) int { return cmp.Or(shaders[b].placed-shaders[a].placed, a.Cmp(b)) }) {
		s := shaders[b]
		fmt.Printf("SHADER\t%d\t%d\t%s\t%s on %s\t%s\n", s.placed, s.materials, name(b), name(s.example), name(user[s.example]), strings.Join(slices.Sorted(maps.Keys(s.slots)), ","))
	}
}
