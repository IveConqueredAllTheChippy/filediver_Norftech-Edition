// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package scene

import (
	"fmt"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/xypwn/filediver/stingray/level"
)

// outline is a line drawing in the level's own axes (up is z), as in Blender. The Blender
// importer makes hidden collections of them; the first game's levels have them too.
type outline struct {
	Name  string         `json:"name"`
	Lines [][]mgl32.Vec3 `json:"lines"`
}

// outlines notes the level's splines and trigger boxes (FORK.md 268) at its node.
func (b *builder) outlines(lv *level.Level, in place) {
	res := map[string][]outline{}
	for _, s := range lv.Splines {
		if line := s.Line(16); len(line) > 1 {
			res["Splines"] = append(res["Splines"], outline{b.ctx.LookupThinHash(s.Name), [][]mgl32.Vec3{line}})
		}
	}
	for _, t := range lv.TriggerBoxes {
		res["Triggers"] = append(res["Triggers"], outline{fmt.Sprintf("trigger %d", t.FlowNode), t.Outline()})
	}
	if extras, ok := b.doc.Nodes[in.node].Extras.(map[string]any); ok && len(res) > 0 {
		extras["level_outlines"] = res
	}
}
