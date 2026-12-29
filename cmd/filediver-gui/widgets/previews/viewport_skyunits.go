// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package previews

import (
	"strings"

	"github.com/AllenDang/cimgui-go/imgui"
	"github.com/go-gl/gl/v4.3-core/gl"
	"github.com/go-gl/mathgl/mgl32"
	"github.com/xypwn/filediver/stingray"
)

// Sky spheres in level and prefab views (FORK.md 93). Levels place the sky as units from
// content/art_shared/skydome/: the dome itself (skydome_custom, mesh g_skydome) and sky
// objects (planets, moons, rings, suns, asteroid belts, black hole). The game draws them in
// its sky layer: around the camera, behind everything else. Drawn as placed they are big
// spheres in the middle of the map that hide it and push the camera's zoom far out.

// Sky units modes.
const (
	SkyUnitsAsSky  = iota // dome hidden (the Sky background shows instead), sky objects follow the camera behind everything
	SkyUnitsPlaced        // drawn where the level puts them, like any unit (as before)
	SkyUnitsHidden        // not drawn at all
)

var skyUnitsModeNames = []string{"Sky mode (behind everything)", "As placed", "Hidden"}

var (
	viewportSkyUnitsMode    = SkyUnitsAsSky
	viewportSkyUnitsVersion = 1
	// OnViewportSkyUnitsChanged, when set, is called with the mode after the user picks one.
	OnViewportSkyUnitsChanged func(mode int)
)

// SetViewportSkyUnits sets the mode (out-of-range values: sky mode).
func SetViewportSkyUnits(mode int) {
	if mode < 0 || mode >= len(skyUnitsModeNames) {
		mode = SkyUnitsAsSky
	}
	if mode != viewportSkyUnitsMode {
		viewportSkyUnitsMode = mode
		viewportSkyUnitsVersion++
	}
}

// ViewportSkyUnits is the current mode.
func ViewportSkyUnits() int { return viewportSkyUnitsMode }

// DrawViewportSkyUnitsCombo draws the mode picker. Returns true if the mode changed.
func DrawViewportSkyUnitsCombo(label string) bool {
	changed := false
	imgui.SetNextItemWidth(220)
	if imgui.BeginCombo(label, skyUnitsModeNames[viewportSkyUnitsMode]) {
		for i, name := range skyUnitsModeNames {
			if imgui.SelectableBoolV(name, i == viewportSkyUnitsMode, 0, imgui.NewVec2(0, 0)) && i != viewportSkyUnitsMode {
				SetViewportSkyUnits(i)
				changed = true
			}
		}
		imgui.EndCombo()
	}
	imgui.SetItemTooltip("Sky units in level and prefab views (content/art_shared/skydome):\n" +
		"Sky mode hides the dome (pick a Sky above to see one) and draws planets,\n" +
		"moons, rings and suns around the camera, behind the level, like the game.\n" +
		"As placed draws them as ordinary units in the middle of the map.\n" +
		"Single units are always drawn as placed.")
	if changed && OnViewportSkyUnitsChanged != nil {
		OnViewportSkyUnitsChanged(viewportSkyUnitsMode)
	}
	return changed
}

type skyUnitKind uint8

const (
	skyUnitNone   skyUnitKind = iota
	skyUnitDome               // the enclosing sky sphere
	skyUnitObject             // a planet, moon, ring, sun... seen in the sky
)

const skydomeFolder = "art_shared/skydome/"

// editorSkydomeFolder holds the editor's stand-in sky dome unit (fork, FORK.md 96).
const editorSkydomeFolder = "core/editor_slave/units/skydome/"

// Helldivers 1 levels (FORK.md 125) place boxes that show what is drawn inside them: a
// decal on the ground (2,998 of them) and an effect. As solid boxes they hide the level.
const (
	hd1DecalBox  = "0xc73a286bb9bbe78f"
	hd1EffectBox = "0x60c3b1a2aa00d8bf"
)

// classifySkyUnit says whether a unit belongs to the sky, from its name, its mesh names
// and its material names (any of them may be unknown hashes like "0x...").
func classifySkyUnit(unitName string, meshNames, materialNames []string) skyUnitKind {
	for _, m := range meshNames {
		if m == "g_skydome" {
			return skyUnitDome
		}
	}
	unitName = strings.ToLower(unitName)
	if unitName == hd1DecalBox || unitName == hd1EffectBox {
		return skyUnitDome
	}
	if strings.Contains(unitName, editorSkydomeFolder) {
		// fork (FORK.md 96): the editor's stand-in sky (core/editor_slave/units/skydome/skydome).
		return skyUnitDome
	}
	if strings.Contains(unitName, skydomeFolder) {
		base := unitName[strings.LastIndexByte(unitName, '/')+1:]
		if strings.HasPrefix(base, "skydome") && base != "skydome_sun" {
			return skyUnitDome
		}
		return skyUnitObject
	}
	for _, m := range materialNames {
		if strings.Contains(strings.ToLower(m), skydomeFolder) {
			return skyUnitObject
		}
	}
	return skyUnitNone
}

// classifySkyUnits fills pv.skyUnits for the units of the scene loaded. Only level and
// prefab scenes get sky handling; a single sky unit opened on its own draws as placed.
func (pv *UnitPreviewState) classifySkyUnits() {
	pv.skyUnits = nil
	if pv.rootHash.Type != LEVEL && pv.rootHash.Type != PREFAB {
		return
	}
	for fileID, objs := range pv.objects {
		if fileID.Type != UNIT {
			continue
		}
		meshes := make([]string, 0, len(objs))
		var mats []string
		for mesh, obj := range objs {
			meshes = append(meshes, mesh)
			for _, m := range obj.materials {
				if m != nil {
					mats = append(mats, pv.lookupHash(m.ID().Name))
				}
			}
		}
		name := fileID.Name
		if src, ok := pv.riderAlias[fileID]; ok { // a level's own copy (FORK.md 251)
			name = src.Name
		}
		if kind := classifySkyUnit(pv.lookupHash(name), meshes, mats); kind != skyUnitNone {
			if pv.skyUnits == nil {
				pv.skyUnits = make(map[stingray.FileID]skyUnitKind)
			}
			pv.skyUnits[fileID] = kind
		}
	}
	pv.skyUnitsVersion = 0 // recompute the zoom limit on the next frame
}

// skyUnitSkipped says whether the unit is left out of normal drawing, framing and zoom.
func (pv *UnitPreviewState) skyUnitSkipped(fileID stingray.FileID) bool {
	if len(pv.skyUnits) == 0 || viewportSkyUnitsMode == SkyUnitsPlaced {
		return false
	}
	return pv.skyUnits[fileID] != skyUnitNone
}

// skyUnitInSkyPass says whether the unit is drawn in the sky pass (around the camera).
func (pv *UnitPreviewState) skyUnitInSkyPass(fileID stingray.FileID) bool {
	return len(pv.skyUnits) != 0 && viewportSkyUnitsMode == SkyUnitsAsSky && pv.skyUnits[fileID] == skyUnitObject
}

// syncSkyUnits refits the zoom limit when the mode changed or a scene was loaded, so a
// level is no longer framed by its sky dome.
func (pv *UnitPreviewState) syncSkyUnits() {
	if len(pv.skyUnits) == 0 || pv.skyUnitsVersion == viewportSkyUnitsVersion {
		return
	}
	pv.skyUnitsVersion = viewportSkyUnitsVersion
	pv.maxViewDistance = pv.getMaxZoom(pv.root, pv.rootHash, false)
	if pv.viewDistance > pv.maxViewDistance {
		pv.viewDistance = pv.maxViewDistance
	}
}

// skyMatrix moves a sky object with the camera: the camera (in scene space) is added to
// its translation, so it keeps its direction and distance from the eye at any camera spot.
func skyMatrix(model mgl32.Mat4, camScene mgl32.Vec3) mgl32.Mat4 {
	return mgl32.Translate3D(camScene[0], camScene[1], camScene[2]).Mul4(model)
}

// beginSkyPass sets the GL state for the sky objects: depth clamping, so objects past the
// far plane still draw. endSkyPass clears the depth they wrote, so the scene always draws
// in front of the sky.
func beginSkyPass() {
	gl.Enable(gl.DEPTH_CLAMP)
	gl.DepthFunc(gl.LEQUAL)
}

func endSkyPass(drew bool) {
	gl.Disable(gl.DEPTH_CLAMP)
	gl.DepthFunc(gl.LESS)
	if drew {
		gl.Clear(gl.DEPTH_BUFFER_BIT)
	}
}
