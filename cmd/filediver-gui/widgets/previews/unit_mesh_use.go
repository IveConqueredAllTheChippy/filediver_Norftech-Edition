// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package previews

// fork (FORK.md 151): picks a unit's meshes by what the unit file says they are for (its
// flags, visibility groups and distance table) instead of by their names.

import (
	"fmt"
	"strings"

	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/unit"
)

// unitMeshUses is what each of meshInfos is for, or nil if the unit does not say. meshInfos
// is the unit's own list or its geometry group's; a geometry group's mesh takes the answer
// of the unit's mesh with the same name, and one the unit does not list is a helper.
func unitMeshUses(info *unit.Info, meshInfos []unit.MeshInfo, lookupThinHash func(stingray.ThinHash) string) []unit.MeshUse {
	if info == nil || len(info.MeshInfos) == 0 {
		return nil
	}
	own := info.MeshUses(lookupThinHash)
	if len(meshInfos) == len(info.MeshInfos) && &meshInfos[0] == &info.MeshInfos[0] {
		return own
	}
	byName := make(map[stingray.ThinHash]unit.MeshUse, len(own))
	for i, u := range own {
		byName[info.MeshInfos[i].Header.MeshName] = u
	}
	uses := make([]unit.MeshUse, len(meshInfos))
	found := false
	for i := range meshInfos {
		u, ok := byName[meshInfos[i].Header.MeshName]
		if !ok {
			u.Role = unit.MeshHelper
		}
		uses[i], found = u, found || ok
	}
	if !found {
		return nil
	}
	return uses
}

// meshObjectName is the name of the object a mesh belongs to: the mesh's name without g_
// and its LOD ending, or the bare hash when the name is not known.
func meshObjectName(h stingray.ThinHash, lookupThinHash func(stingray.ThinHash) string) string {
	name := lookupThinHash(h)
	if vistaName, ok := vistaMeshes[h]; ok {
		name = vistaName
	}
	if strings.HasPrefix(name, "0x") {
		return name
	}
	m := objectRegex.FindStringSubmatch(name)
	if m == nil || m[2] == "" {
		return name
	}
	object := m[2]
	for _, part := range m[3:5] {
		if part != "" {
			object += "_" + part
		}
	}
	return object
}

// pickMeshesByUse picks the near version of every mesh that is ever drawn, and of the shadow
// and occluder meshes (hidden, but there to be switched on). It returns nil when the unit
// does not say what its meshes are for, or when nothing would show: the name rules are used
// then.
func pickMeshesByUse(info *unit.Info, meshInfos []unit.MeshInfo, lookupThinHash func(stingray.ThinHash) string) (picks map[string]int, shownDefault map[string]bool) {
	uses := unitMeshUses(info, meshInfos, lookupThinHash)
	picks, shownDefault = map[string]int{}, map[string]bool{}
	any := false
	for i, u := range uses {
		if u.Far || meshTriangles(meshInfos[i]) == 0 {
			continue
		}
		object := meshObjectName(meshInfos[i].Header.MeshName, lookupThinHash)
		if _, taken := picks[object]; taken {
			// Two meshes that only differ in the parts the object name leaves out.
			base := lookupThinHash(meshInfos[i].Header.MeshName)
			object = base
			for n := 2; ; n++ {
				if _, taken := picks[object]; !taken {
					break
				}
				object = fmt.Sprintf("%v (%v)", base, n)
			}
		}
		picks[object] = i
		shownDefault[object] = u.Role == unit.MeshVisual
		any = any || shownDefault[object]
	}
	if !any {
		return nil, nil
	}
	return picks, shownDefault
}
