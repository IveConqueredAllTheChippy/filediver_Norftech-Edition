// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

// Package deps finds the files a game file uses: a unit's bones, state
// machine, geometry group and materials; a material's base material and
// textures; a state machine's animations; and, by name, the other files the
// game finds through a unit's name (its physics, ragdoll profile...). It is
// the same closure the Norftech HD2 Patch Exporter uses, for exports that
// should carry what a file needs.
package deps

import (
	"bytes"
	"fmt"
	"slices"

	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/level"
	"github.com/xypwn/filediver/stingray/prefab"
	"github.com/xypwn/filediver/stingray/speedtree"
	"github.com/xypwn/filediver/stingray/state_machine"
	"github.com/xypwn/filediver/stingray/unit"
	"github.com/xypwn/filediver/stingray/unit/material"
)

var (
	TypeUnit          = stingray.Sum("unit")
	TypeMaterial      = stingray.Sum("material")
	TypeTexture       = stingray.Sum("texture")
	TypeBones         = stingray.Sum("bones")
	TypeStateMachine  = stingray.Sum("state_machine")
	TypeGeometryGroup = stingray.Sum("geometry_group")
	TypeAnimation     = stingray.Sum("animation")
	TypeLevel         = stingray.Sum("level")
	TypePrefab        = stingray.Sum("prefab")
	TypeSpeedtree     = stingray.Sum("speedtree")

	fibonacciNormalLUT = stingray.Sum("content/art_shared/textures/fibonacci_normal_lut")
)

// ReadMain reads a file's main data.
type ReadMain func(id stingray.FileID) ([]byte, error)

// Refs lists the files a file references, as far as the readers know its type
// (unit, material, state machine, level, prefab, SpeedTree plant); other types reference
// nothing here. A level's references are the units, SpeedTree plants, prefabs and
// levels it places (and their material overrides).
func Refs(read ReadMain, id stingray.FileID) ([]stingray.FileID, error) {
	switch id.Type {
	case TypeUnit, TypeMaterial, TypeStateMachine, TypeLevel, TypePrefab, TypeSpeedtree:
	default:
		return nil, nil
	}
	main, err := read(id)
	if err != nil {
		return nil, err
	}
	var refs []stingray.FileID
	add := func(name, typ stingray.Hash) {
		if name.Value != 0 {
			refs = append(refs, stingray.FileID{Name: name, Type: typ})
		}
	}
	switch id.Type {
	case TypeUnit:
		info, err := unit.LoadInfo(bytes.NewReader(main))
		if err != nil {
			return nil, fmt.Errorf("reading unit: %w", err)
		}
		add(info.BonesHash, TypeBones)
		add(info.StateMachine, TypeStateMachine)
		add(info.GeometryGroup, TypeGeometryGroup)
		for _, m := range info.Materials {
			add(m, TypeMaterial)
		}
		if len(info.TerrainInfos) != 0 { // fork (FORK.md 153): the ground's material has the unit's name
			add(id.Name, TypeMaterial)
			for _, t := range info.TerrainInfos {
				for _, tex := range t.Textures {
					add(tex.Path, TypeTexture)
				}
			}
		}
	case TypeMaterial:
		m, err := material.LoadMain(bytes.NewReader(main))
		if err != nil {
			return nil, fmt.Errorf("reading material: %w", err)
		}
		add(m.BaseMaterial, TypeMaterial)
		for _, t := range m.Textures {
			add(t, TypeTexture)
		}
	case TypeLevel:
		lv, err := level.LoadLevel(bytes.NewReader(main), nil)
		if err != nil {
			return nil, fmt.Errorf("reading level: %w", err)
		}
		for _, u := range lv.Units {
			add(u.Hash, TypeUnit)
			add(u.Material, TypeMaterial)
		}
		for _, n := range lv.NestedLevels {
			add(n.Path, TypeLevel)
		}
		for _, t := range lv.Speedtrees {
			add(t.Hash, TypeSpeedtree)
		}
		for _, p := range lv.Prefabs {
			add(p.Path, TypePrefab)
		}
		for _, p := range lv.EmbeddedPrefabs {
			prefabRefs(&p.Prefab, add)
		}
		for _, slots := range lv.MaterialOverrides {
			for _, m := range slots {
				add(m, TypeMaterial)
			}
		}
	case TypeSpeedtree:
		st, err := speedtree.LoadSpeedTree(bytes.NewReader(main))
		if err != nil {
			return nil, fmt.Errorf("reading speedtree: %w", err)
		}
		for _, m := range st.StingrayMaterials {
			add(m.Path, TypeMaterial)
		}
		// every SpeedTree plant draws with the shared normal table
		add(fibonacciNormalLUT, TypeTexture)
	case TypePrefab:
		p, err := prefab.Load(bytes.NewReader(main))
		if err != nil {
			return nil, fmt.Errorf("reading prefab: %w", err)
		}
		prefabRefs(p, add)
	case TypeStateMachine:
		sm, err := state_machine.LoadStateMachine(bytes.NewReader(main))
		if err != nil {
			return nil, fmt.Errorf("reading state machine: %w", err)
		}
		for _, l := range sm.Layers {
			for _, s := range l.States {
				for _, a := range s.AnimationHashes {
					add(a, TypeAnimation)
				}
			}
		}
	}
	slices.SortFunc(refs, func(a, b stingray.FileID) int { return a.Cmp(b) })
	return slices.Compact(refs), nil
}

func prefabRefs(p *prefab.Prefab, add func(name, typ stingray.Hash)) {
	for _, u := range p.Units {
		add(u.Hash, TypeUnit)
	}
	for _, n := range p.NestedPrefabs {
		add(n.Path, TypePrefab)
	}
	for i := range p.Trees {
		add(p.Trees[i].Path, TypeSpeedtree)
	}
	for _, slots := range p.Swaps {
		for _, m := range slots {
			add(m, TypeMaterial)
		}
	}
}

// Dep is a file added because another one uses it.
type Dep struct {
	ID     stingray.FileID
	Reason string // "texture of material x"
	Depth  int    // 1: used by an asked file directly
}

// Options for Closure.
type Options struct {
	Read ReadMain
	// Has reports whether the build has a file; references to missing files are skipped.
	Has func(stingray.FileID) bool
	// ByName, if set, lists the build's files of a name: a unit's other files
	// of the same name (physics, ragdoll profile...) are taken too.
	ByName func(stingray.Hash) []stingray.FileID
	// MaxDepth limits how far references are followed (0: all the way).
	MaxDepth int
	// Name names a hash in reasons (nil: hex).
	Name func(stingray.Hash) string
}

// Closure returns the files the asked files use, all the way down (asked files
// themselves are not in the result), in the order found, and the references
// that could not be read.
func Closure(asked []stingray.FileID, opt Options) (deps []Dep, notes []string) {
	name := opt.Name
	if name == nil {
		name = func(h stingray.Hash) string { return h.String() }
	}
	seen := make(map[stingray.FileID]bool, len(asked))
	type item struct {
		id    stingray.FileID
		depth int
	}
	var queue []item
	for _, id := range asked {
		if !seen[id] {
			seen[id] = true
			queue = append(queue, item{id, 0})
		}
	}
	push := func(id stingray.FileID, depth int, reason string) {
		if seen[id] {
			return
		}
		seen[id] = true
		queue = append(queue, item{id, depth})
		deps = append(deps, Dep{ID: id, Reason: reason, Depth: depth})
	}
	for i := 0; i < len(queue); i++ {
		it := queue[i]
		if opt.MaxDepth > 0 && it.depth >= opt.MaxDepth {
			continue
		}
		if opt.ByName != nil && it.id.Type == TypeUnit {
			for _, o := range opt.ByName(it.id.Name) {
				if o != it.id {
					push(o, it.depth+1, "same name as unit "+name(it.id.Name))
				}
			}
		}
		refs, err := Refs(opt.Read, it.id)
		if err != nil {
			notes = append(notes, fmt.Sprintf("%v %v: %v", name(it.id.Type), name(it.id.Name), err))
			continue
		}
		for _, r := range refs {
			if opt.Has != nil && !opt.Has(r) {
				continue
			}
			push(r, it.depth+1, name(r.Type)+" of "+name(it.id.Type)+" "+name(it.id.Name))
		}
	}
	return deps, notes
}
