// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package previews

// Drawing a loaded unit inside another window's scene, with that window's camera (the
// planet window puts the ship's holotable under its globe).

import (
	"errors"
	"math"

	"github.com/AllenDang/cimgui-go/imgui"
	"github.com/go-gl/gl/v4.3-core/gl"
	"github.com/go-gl/mathgl/mgl32"
	"github.com/xypwn/filediver/stingray"
)

// LoadUnitByName loads a unit from the preview's own game data.
func (pv *UnitPreviewState) LoadUnitByName(name stingray.Hash) error {
	id := stingray.NewFileID(name, UNIT)
	main, ok, err := pv.getResource(id, stingray.DataMain)
	if err != nil {
		return err
	}
	if !ok {
		return errors.New("the unit is not in the opened game files")
	}
	gpu, _, err := pv.getResource(id, stingray.DataGPU)
	if err != nil {
		return err
	}
	pv.Clear()
	if err := pv.LoadUnit(name, main, gpu, nil); err != nil {
		return err
	}
	pv.applyDefaultVisibilityMasks()
	return nil
}

// Bounds is the box around the shown meshes of the loaded unit in the viewport's axes
// (y up, metres). ok is false when nothing is shown.
func (pv *UnitPreviewState) Bounds() (lo, hi mgl32.Vec3, ok bool) {
	inf := float32(math.Inf(1))
	lo, hi = mgl32.Vec3{inf, inf, inf}, mgl32.Vec3{-inf, -inf, -inf}
	for _, node := range pv.nodes {
		for _, id := range node.children {
			for name := range pv.objects[id] {
				if shown, has := pv.objectsShown[id][name]; has && !shown {
					continue
				}
				m := pv.model.Mul4(node.matrix).Mul4(pv.aabbMat[id][name])
				for _, v := range pv.getAABBVertices(id, name) {
					p := m.Mul4x1(v.Vec4(1))
					for i := range 3 {
						lo[i], hi[i] = min(lo[i], p[i]), max(hi[i], p[i])
					}
					ok = true
				}
			}
		}
	}
	return
}

// RenderInto clears the bound framebuffer and draws the loaded unit into it, with its origin
// at the world's origin.
func (pv *UnitPreviewState) RenderInto(size imgui.Vec2, view, projection mgl32.Mat4, eye mgl32.Vec3) {
	drainGLErrors() // a stale error flag makes materials refuse to draw
	pv.applyViewportLook()
	pv.ml.SetStudioLightView(view)
	pv.syncSeeThrough()
	pv.getDrawNodeRecursiveFunc(pv.drawObject, pv.model)(pv.root, pv.rootHash)
	pv.drawLists(size, pv.model, view, projection, eye)
	pv.drawSeeThrough(pv.model, view, projection, eye)
	pv.objectDrawList = nil
	gl.BindVertexArray(0)
	gl.UseProgram(0)
}
