// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package unit

import (
	"regexp"
	"strings"

	"github.com/xypwn/filediver/stingray"
)

// Bits of a mesh header's flags (MeshHeader.MeshType). fork (FORK.md 151): worked out from
// the meshes' names, checked on every unit of the test levels.
const (
	MeshFlagVisible MeshHeaderType = 0x001 // drawn in the picture
	MeshFlagShadow  MeshHeaderType = 0x002 // casts a shadow; without MeshFlagVisible: only that
	MeshFlagVolume  MeshHeaderType = 0x004 // boxes around things (trigger and avoidance volumes, fog, the sky dome)
	MeshFlagTrample MeshHeaderType = 0x100 // tramples grass and snow and stirs the wind (from the 2023 engine)
)

// MeshRole is what a mesh of a unit is for.
type MeshRole uint8

const (
	MeshVisual    MeshRole = iota // the intact thing
	MeshDestroyed                 // the wreck and its pieces, hidden until the thing breaks
	MeshShadow                    // only casts a shadow
	MeshTrample                   // only tramples grass and stirs the wind
	MeshHelper                    // neither drawn nor casting a shadow
)

func (r MeshRole) String() string {
	switch r {
	case MeshVisual:
		return "visual"
	case MeshDestroyed:
		return "destroyed"
	case MeshShadow:
		return "shadow"
	case MeshTrample:
		return "trample"
	default:
		return "helper"
	}
}

// MeshUse is what a mesh is for, and whether it is a simpler version for use far away.
type MeshUse struct {
	Role MeshRole
	Far  bool
}

var destroyedGroups = func() map[stingray.ThinHash]bool {
	m := map[stingray.ThinHash]bool{}
	for _, name := range []string{"destroyed", "debris", "destroyed_0", "destroyed_1", "destroyed_2", "destroyed_3", "destroyed_01", "destroyed_02", "destroyed_03", "destroyed_04"} {
		m[stingray.Sum(name).Thin()] = true
	}
	return m
}()

var (
	wholeGroup = stingray.Sum("whole").Thin()
	lodSuffix  = regexp.MustCompile(`(?i)_?lod[1-9]$`)
)

// IsHelperShader says from a base material's name whether the game never draws what uses it:
// collision and shadow shapes, and shapes that keep the ground from being dented (FORK.md 156).
func IsHelperShader(name string) bool {
	switch name[strings.LastIndexByte(name, '/')+1:] {
	case "m_collision", "m_shadow", "deformable_terrain_prevention", "deformable_terrain_prevention_water", "water_height_generator":
		return true
	}
	return false
}

// ShaderName is the name a material's look goes by: its base material's, or its own where the
// game puts a base material straight on a model.
func ShaderName(own, base string) string {
	if IsHelperShader(own) {
		return own
	}
	return base
}

// OnlyHelperShaders says whether every material of a mesh is one the game never draws.
// baseOf returns a material's ShaderName, "" if unknown.
func (info *Info) OnlyHelperShaders(slots []stingray.ThinHash, baseOf func(material stingray.Hash) string) bool {
	for _, slot := range slots {
		mat, ok := info.Materials[slot]
		if !ok || !IsHelperShader(baseOf(mat)) {
			return false
		}
	}
	return len(slots) != 0
}

// MeshUses tells what each mesh of the unit's own mesh list is for, from the file's flags,
// visibility groups and distance table (fork, FORK.md 151). Many mesh names are not known,
// so names are only used for one thing: some units keep a left-over far version that no
// distance table lists (ruin_cover_straight_1m_02's _LOD3 and _LOD4), and only its name
// tells. name may be nil.
func (info *Info) MeshUses(name func(stingray.ThinHash) string) []MeshUse {
	uses := make([]MeshUse, len(info.MeshInfos))
	broken := make([]bool, len(uses))
	mark := func(name func(stingray.ThinHash) bool, to bool) {
		for _, g := range info.VisibilityGroups {
			if name(g.Name) {
				for _, m := range g.Meshes {
					if int(m) < len(broken) {
						broken[m] = to
					}
				}
			}
		}
	}
	mark(func(h stingray.ThinHash) bool { return destroyedGroups[h] }, true)
	// A mesh listed under both belongs to the intact thing.
	mark(func(h stingray.ThinHash) bool { return h == wholeGroup }, false)

	near, listed := make([]bool, len(uses)), make([]bool, len(uses))
	for _, g := range info.LODGroups {
		best := -1
		for e := range g.Entries {
			for _, m := range g.Entries[e].Indices {
				if int(m) < len(uses) {
					listed[m] = true
				}
			}
			if len(g.Entries[e].Indices) != 0 && (best < 0 || g.Entries[e].Detail.Max > g.Entries[best].Detail.Max) {
				best = e
			}
		}
		if best >= 0 {
			for _, m := range g.Entries[best].Indices {
				if int(m) < len(uses) {
					near[m] = true
				}
			}
		}
	}
	for i := range uses {
		flags := info.MeshInfos[i].Header.MeshType
		switch {
		case flags&MeshFlagVisible != 0 && (broken[i] || info.HiddenAtSpawn != nil && info.HiddenAtSpawn[i]):
			uses[i].Role = MeshDestroyed
		case flags&MeshFlagVisible != 0:
			uses[i].Role = MeshVisual
		case flags&MeshFlagShadow != 0:
			uses[i].Role = MeshShadow
		case flags&MeshFlagTrample != 0:
			uses[i].Role = MeshTrample
		default:
			uses[i].Role = MeshHelper
		}
		uses[i].Far = listed[i] && !near[i]
	}
	if name != nil {
		nearNames := map[string]bool{}
		for i := range uses {
			if !uses[i].Far {
				nearNames[name(info.MeshInfos[i].Header.MeshName)] = true
			}
		}
		for i := range uses {
			n := name(info.MeshInfos[i].Header.MeshName)
			if base := lodSuffix.ReplaceAllString(n, ""); !listed[i] && base != n && nearNames[base] {
				uses[i].Far = true
			}
		}
	}
	return uses
}

// MeshUsesOf is MeshUses for the unit's meshes in its geometry group, by their names. A
// mesh the unit does not list is a helper. nil: the unit does not say.
func (info *Info) MeshUsesOf(meshes []stingray.ThinHash, name func(stingray.ThinHash) string) []MeshUse {
	byName := make(map[stingray.ThinHash]MeshUse, len(info.MeshInfos))
	for i, u := range info.MeshUses(name) {
		byName[info.MeshInfos[i].Header.MeshName] = u
	}
	uses := make([]MeshUse, len(meshes))
	found := false
	for i, m := range meshes {
		u, ok := byName[m]
		if !ok {
			u.Role = MeshHelper
		}
		uses[i], found = u, found || ok
	}
	if !found {
		return nil
	}
	return uses
}
