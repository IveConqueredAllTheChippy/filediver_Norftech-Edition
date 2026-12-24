// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package previews

import (
	"fmt"
	"strings"

	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/unit"
)

// pickHD1Meshes is pickNamedMeshes for units of Helldivers 1 (FORK.md 128); picks is nil for
// others. Their files say which meshes are drawn, so all of those are, also the many whose
// names aren't known. Helper meshes and the look of a damaged unit start hidden.
func pickHD1Meshes(meshInfos []unit.MeshInfo, lookupThinHash func(stingray.ThinHash) string) (picks map[string]int, shownDefault map[string]bool) {
	anyShown := false
	for i, info := range meshInfos {
		special := info.Header.MeshType == unit.MeshTypeHD1Special
		if !special && info.Header.MeshType != unit.MeshTypeHD1Drawn {
			return nil, nil
		}
		if picks == nil {
			picks, shownDefault = map[string]int{}, map[string]bool{}
		}
		name := strings.TrimPrefix(lookupThinHash(info.Header.MeshName), "g_")
		if _, taken := picks[name]; taken {
			name = fmt.Sprintf("%v (%v)", name, i)
		}
		picks[name] = i
		shownDefault[name] = !special && !helperObjectName(name) && name != "dead"
		anyShown = anyShown || shownDefault[name]
	}
	if !anyShown {
		for name := range shownDefault {
			shownDefault[name] = true
		}
	}
	return picks, shownDefault
}
