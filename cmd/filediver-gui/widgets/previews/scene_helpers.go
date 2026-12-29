// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package previews

import (
	"cmp"
	"slices"
	"strings"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/xypwn/filediver/stingray"
)

// Helper units in levels and prefabs (FORK.md 156): about 40,000 of the units placed in the
// game's levels are not things to look at. They mark where enemies, samples and weapons
// appear, or are areas for sound, damage, water and fog. The editor drew them as boxes.

// isHelperUnit says from a unit's name whether it is such a helper. swapped is set when the
// level gives it a material of its own, which makes the plain shapes real scenery.
func isHelperUnit(name string, swapped bool) bool {
	base := name[strings.LastIndexByte(name, '/')+1:]
	switch {
	case strings.HasPrefix(name, "core/units/primitives/"):
		return !swapped
	case strings.HasPrefix(name, "core/units/"), strings.Contains(name, "/markers/"),
		strings.HasPrefix(base, "wwise_"), strings.HasPrefix(base, "water_remove_"),
		strings.Contains(base, "marker"), strings.Contains(base, "_volume"):
		return true
	}
	switch base {
	case "cube_navmesh_cutter", "trigger_box", "tutorial_trigger_area", "fog_plane", "fog_circle":
		return true
	}
	return false
}

// showSceneHelpers draws the helpers of levels and prefabs too.
var showSceneHelpers bool

// SetSceneHelpers says whether levels and prefabs show their helper units (gridharness).
func SetSceneHelpers(show bool) { showSceneHelpers = show }

// findSceneHelpers notes which units of the scene are helpers, unless there is nothing else.
func (pv *UnitPreviewState) findSceneHelpers() {
	pv.scene.helpers = nil
	helpers, others := map[stingray.FileID]bool{}, 0
	for id := range pv.objects {
		if id.Type == UNIT && isHelperUnit(pv.lookupHash(pv.sourceUnit(id).Name), len(pv.materialSwaps[id]) != 0) {
			helpers[id] = true
		} else {
			others++
		}
	}
	if others > 0 {
		pv.scene.helpers = helpers
	}
}

func (pv *UnitPreviewState) sceneHelperHidden(id stingray.FileID) bool {
	return pv.scene != nil && !showSceneHelpers && pv.scene.helpers[id]
}

// nodeShown says whether a node and everything it hangs on is shown.
func (pv *UnitPreviewState) nodeShown(name stingray.Hash) bool {
	for range 32 {
		n, ok := pv.nodes[name]
		if !ok || !n.shown {
			return !ok
		}
		if n.parent.Value == 0 || n.parent == name {
			return true
		}
		name = n.parent
	}
	return true
}

// refitZoom sets how far the camera can go for what the scene shows now.
func (pv *UnitPreviewState) refitZoom() {
	pv.maxViewDistance = pv.getMaxZoom(pv.root, pv.rootHash, false)
	pv.viewDistance = min(pv.viewDistance, pv.maxViewDistance)
}

// SetHarnessFocus makes every picture of a level or prefab look at its nth unit whose name,
// or whose material's name, holds the text, from that many metres (gridharness).
func SetHarnessFocus(text string, nth int, distance, yaw, pitch float32) {
	harnessAfterFrame = func(pv *UnitPreviewState) {
		if pv.scene == nil {
			return
		}
		var found []mgl32.Vec3
		for name := range pv.nodes {
			node := pv.nodes[name]
			if !pv.nodeShown(name) {
				continue
			}
			for _, id := range node.children {
				names := pv.lookupHash(pv.sourceUnit(id).Name)
				for _, obj := range pv.objects[id] {
					for _, m := range obj.materials {
						names += " " + pv.lookupHash(m.ID().Name)
					}
				}
				if len(pv.objects[id]) != 0 && strings.Contains(names, text) {
					at := node.matrix
					up, ok := pv.nodes[node.parent]
					for ; ok; up, ok = pv.nodes[up.parent] {
						at = up.matrix.Mul4(at)
					}
					found = append(found, at.Col(3).Vec3())
				}
			}
		}
		slices.SortFunc(found, func(a, b mgl32.Vec3) int { return cmp.Or(cmp.Compare(a[0], b[0]), cmp.Compare(a[2], b[2])) })
		if nth < len(found) {
			pv.modelPos, pv.viewDistance = found[nth].Mul(-1).Vec4(1), distance
			pv.viewRotation = mgl32.Vec2{yaw, pitch}
		}
	}
}
