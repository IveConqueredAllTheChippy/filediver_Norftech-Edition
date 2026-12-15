//go:build gridharness

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package main

import (
	"bytes"
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	preview_mats "github.com/xypwn/filediver/cmd/filediver-gui/widgets/previews/materials"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/unit"
	"github.com/xypwn/filediver/stingray/unit/material"
)

// materialSurvey reads every unit's materials (no GL) and reports which preview shader each
// gets. Fallback materials (drawn plain grey/white) are grouped by base shader, most used first.
//
//	KIND    <kind> <materials> <units>
//	FALLBACK <base> <units> <materials> <sample unit names>
//	UNIT    <unit> <name> <fallback groups>/<groups> <bases>   (units with a fallback material)
func materialSurvey(units []stingray.Hash, getResource func(stingray.FileID, stingray.DataType) ([]byte, bool, error), lookupHash func(stingray.Hash) string, lookupThin func(stingray.ThinHash) string) {
	start := time.Now()
	type matInfo struct {
		kind   string
		base   stingray.Hash
		colour string   // fallback only: where its colour comes from ("none" = white)
		slots  []string // fallback with no colour: its texture slots
	}
	mats := map[stingray.Hash]matInfo{}
	readMat := func(h stingray.Hash) matInfo {
		if mi, ok := mats[h]; ok {
			return mi
		}
		mi := matInfo{kind: "missing"}
		data, ok, err := getResource(stingray.NewFileID(h, stingray.Sum("material")), stingray.DataMain)
		if err == nil && ok {
			if m, err := material.LoadMain(bytes.NewReader(data)); err == nil && m != nil {
				if m.BaseMaterial.Value == 0 {
					m.BaseMaterial = h // a material with no base is a base shader itself
				}
				mi = matInfo{kind: preview_mats.ShaderKind(m), base: m.BaseMaterial}
				if mi.kind == "fallback" {
					mi.colour = preview_mats.FallbackColourSource(m, lookupThin)
					if mi.colour == "none" {
						mi.kind = "fallback-white"
						for slot := range m.Textures {
							mi.slots = append(mi.slots, lookupThin(slot))
						}
						slices.Sort(mi.slots)
					}
				}
			}
		}
		mats[h] = mi
		return mi
	}
	kindMats := map[string]map[stingray.Hash]bool{}
	kindUnits := map[string]int{}
	baseUnits := map[stingray.Hash][]stingray.Hash{}
	baseMats := map[stingray.Hash]map[stingray.Hash]bool{}
	read := 0
	for _, id := range units {
		data, ok, err := getResource(stingray.NewFileID(id, stingray.Sum("unit")), stingray.DataMain)
		if err != nil || !ok {
			continue
		}
		info, err := unit.LoadInfo(bytes.NewReader(data))
		if err != nil {
			continue
		}
		read++
		seenKind := map[string]bool{}
		var fbBases []stingray.Hash
		fb := 0
		for _, mh := range info.Materials {
			mi := readMat(mh)
			if kindMats[mi.kind] == nil {
				kindMats[mi.kind] = map[stingray.Hash]bool{}
			}
			kindMats[mi.kind][mh] = true
			seenKind[mi.kind] = true
			if mi.kind == "fallback-white" {
				fb++
				if !slices.Contains(fbBases, mi.base) {
					fbBases = append(fbBases, mi.base)
					baseUnits[mi.base] = append(baseUnits[mi.base], id)
				}
				if baseMats[mi.base] == nil {
					baseMats[mi.base] = map[stingray.Hash]bool{}
				}
				baseMats[mi.base][mh] = true
			}
		}
		for k := range seenKind {
			kindUnits[k]++
		}
		if fb > 0 {
			names := make([]string, len(fbBases))
			for i, b := range fbBases {
				names[i] = lookupHash(b)
			}
			fmt.Printf("UNIT\t%v\t%v\t%d/%d\t%v\n", id, lookupHash(id), fb, len(info.Materials), strings.Join(names, ","))
		}
	}
	kinds := slices.Sorted(func(yield func(string) bool) {
		for k := range kindMats {
			if !yield(k) {
				return
			}
		}
	})
	for _, k := range kinds {
		fmt.Printf("KIND\t%v\t%d materials\t%d units\n", k, len(kindMats[k]), kindUnits[k])
	}
	bases := make([]stingray.Hash, 0, len(baseUnits))
	for b := range baseUnits {
		bases = append(bases, b)
	}
	slices.SortFunc(bases, func(a, b stingray.Hash) int {
		if c := cmp.Compare(len(baseUnits[b]), len(baseUnits[a])); c != 0 {
			return c
		}
		return a.Cmp(b)
	})
	for _, b := range bases {
		var sample []string
		for _, u := range baseUnits[b][:min(4, len(baseUnits[b]))] {
			sample = append(sample, lookupHash(u))
		}
		var slots []string
		for mh := range baseMats[b] {
			slots = mats[mh].slots
			break
		}
		fmt.Printf("WHITE\t%v\t%d units\t%d materials\t%v\tslots %v\n", lookupHash(b), len(baseUnits[b]), len(baseMats[b]), strings.Join(sample, " | "), strings.Join(slots, ","))
	}
	slotCount := map[string]int{}
	for _, mi := range mats {
		for _, sl := range mi.slots {
			slotCount[sl]++
		}
	}
	slotNames := make([]string, 0, len(slotCount))
	for sl := range slotCount {
		slotNames = append(slotNames, sl)
	}
	slices.SortFunc(slotNames, func(a, b string) int { return cmp.Compare(slotCount[b], slotCount[a]) })
	for _, sl := range slotNames {
		fmt.Printf("WHITESLOT\t%v\t%d materials\n", sl, slotCount[sl])
	}
	fmt.Printf("SURVEYED\t%d units read\t%d materials\t%v\n", read, len(mats), time.Since(start).Round(time.Millisecond))
}
