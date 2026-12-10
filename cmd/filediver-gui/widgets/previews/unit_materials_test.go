// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package previews

import (
	"testing"

	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/unit"
)

func TestUnitMapsNoMaterial(t *testing.T) {
	lambert := stingray.Sum("lambert1").Thin()
	body := stingray.Sum("m_body").Thin()
	mesh := func(slots ...stingray.ThinHash) unit.MeshInfo {
		m := unit.MeshInfo{Materials: slots}
		for i := range slots {
			m.Groups = append(m.Groups, unit.MeshGroup{MaterialIdx: uint32(i)})
		}
		return m
	}
	// drilling_charge: no slot mapped
	cut := &unit.Info{Materials: map[stingray.ThinHash]stingray.Hash{}, MeshInfos: []unit.MeshInfo{mesh(lambert), mesh(lambert)}}
	if !unitMapsNoMaterial(cut) {
		t.Error("unit with no mapped slot: want true")
	}
	// armour piece: body mapped, culling mesh slot not
	armour := &unit.Info{
		Materials: map[stingray.ThinHash]stingray.Hash{body: stingray.Sum("content/x/m_body")},
		MeshInfos: []unit.MeshInfo{mesh(body), mesh(lambert)},
	}
	if unitMapsNoMaterial(armour) {
		t.Error("unit with a mapped slot: want false")
	}
	if !unitMapsNoMaterial(&unit.Info{}) {
		t.Error("unit without meshes: want true")
	}
}
