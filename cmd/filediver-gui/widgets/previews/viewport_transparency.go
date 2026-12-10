// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package previews

import (
	"slices"
	"strings"

	"github.com/AllenDang/cimgui-go/imgui"
	"github.com/go-gl/gl/v4.3-core/gl"
	"github.com/go-gl/mathgl/mgl32"
	"github.com/xypwn/filediver/cmd/filediver-gui/widgets/previews/materials"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/unit/material"
)

// See-through glass (FORK.md item 33): an optional pass that draws glass and the hidden
// "transparent" material slots after everything else, blended at a fixed opacity and sorted
// back to front by mesh. Off by default; with it off nothing changes. The materials' shaders
// stay as they are (the blend uses a constant alpha), so the pass costs one extra sort of the
// few see-through meshes per frame.

var (
	viewportSeeThrough        bool
	viewportSeeThroughVersion = 1
	// OnViewportSeeThroughChanged, when set, is called after the user flips the toggle.
	OnViewportSeeThroughChanged func(bool)
)

// seeThroughOpacity is how much of a see-through surface covers what lies behind it.
const seeThroughOpacity = 0.35

// SetViewportSeeThrough turns the see-through glass pass on or off.
func SetViewportSeeThrough(on bool) {
	if on != viewportSeeThrough {
		viewportSeeThrough = on
		viewportSeeThroughVersion++
	}
}

// ViewportSeeThrough reports whether the see-through glass pass is on.
func ViewportSeeThrough() bool { return viewportSeeThrough }

// isSeeThroughMaterial says whether a material slot draws glass: the "transparent" slot that
// units use for windows and visors, or a slot or base shader named like glass.
func isSeeThroughMaterial(slot string, mat *material.Material, lookupHash func(stingray.Hash) string) bool {
	s := strings.ToLower(slot)
	if s == "transparent" || strings.Contains(s, "glass") {
		return true
	}
	if mat != nil && mat.BaseMaterial.Value != 0 && lookupHash != nil {
		base := strings.ToLower(lookupHash(mat.BaseMaterial))
		return strings.Contains(base, "glass") || strings.Contains(base, "transparent")
	}
	return false
}

// syncSeeThrough shows the "transparent" slots while the pass is on (they start hidden because
// drawn opaque they cover what is behind them) and hides them again when it is turned off.
func (pv *UnitPreviewState) syncSeeThrough() {
	if pv.seeThroughVersion == viewportSeeThroughVersion {
		return
	}
	pv.seeThroughVersion = viewportSeeThroughVersion
	for _, objs := range pv.objects {
		for _, obj := range objs {
			for i, m := range obj.materials {
				if m == nil || i >= len(obj.seeThrough) || !obj.seeThrough[i] || materialShown(m.Name()) {
					continue
				}
				m.SetShown(viewportSeeThrough)
			}
		}
	}
}

// isSeeThroughGroup says whether drawLists leaves this group to drawSeeThrough.
func (obj *unitPreviewObject) isSeeThroughGroup(group int) bool {
	return viewportSeeThrough && group < len(obj.seeThrough) && obj.seeThrough[group]
}

// drawSeeThrough draws the see-through groups, farthest mesh first, blended over the scene.
func (pv *UnitPreviewState) drawSeeThrough(model, view, projection mgl32.Mat4, viewPosition mgl32.Vec3) {
	if !viewportSeeThrough {
		return
	}
	type item struct {
		fileID stingray.FileID
		mesh   string
		depth  float32
	}
	var items []item
	for fileID, objs := range pv.objects {
		for mesh, obj := range objs {
			if obj.numInstances <= 0 || !slices.Contains(obj.seeThrough, true) {
				continue
			}
			box := pv.aabb[fileID][mesh]
			centre := box[0].Add(box[1]).Mul(0.5)
			p := view.Mul4(model).Mul4(pv.aabbMat[fileID][mesh]).Mul4x1(centre.Vec4(1))
			items = append(items, item{fileID, mesh, p.Z()})
		}
	}
	if len(items) == 0 {
		return
	}
	// View space looks down -Z: the most negative depth is the farthest.
	slices.SortFunc(items, func(a, b item) int {
		switch {
		case a.depth < b.depth:
			return -1
		case a.depth > b.depth:
			return 1
		}
		return strings.Compare(a.mesh, b.mesh)
	})

	blendWasOn := gl.IsEnabled(gl.BLEND)
	gl.Enable(gl.DEPTH_TEST)
	gl.Enable(gl.BLEND)
	gl.BlendColor(0, 0, 0, seeThroughOpacity)
	gl.BlendFunc(gl.CONSTANT_ALPHA, gl.ONE_MINUS_CONSTANT_ALPHA)
	gl.DepthMask(false)
	for _, it := range items {
		obj := pv.objects[it.fileID][it.mesh]
		pv.updateBones(it.fileID, obj.matrix)
		gl.BindVertexArray(obj.vao)
		for group, ibo := range obj.ibos {
			if group >= len(obj.materials) || group >= len(obj.seeThrough) || !obj.seeThrough[group] {
				continue
			}
			m := obj.materials[group]
			if !m.Use() {
				continue
			}
			setMaterialUniforms(m, model, view, projection, viewPosition, pv.udimsFor(it.fileID))
			gl.BindBuffer(gl.ELEMENT_ARRAY_BUFFER, ibo)
			gl.DrawElementsInstanced(gl.TRIANGLES, obj.numIndices[group], obj.indexType[group], nil, obj.numInstances)
		}
	}
	gl.DepthMask(true)
	gl.BlendFunc(gl.SRC_ALPHA, gl.ONE_MINUS_SRC_ALPHA)
	if !blendWasOn {
		gl.Disable(gl.BLEND)
	}
	gl.BindVertexArray(0)
	gl.UseProgram(0)
}

// setMaterialUniforms sets the per-draw uniforms drawLists sets; a material without one of
// them simply does not use it.
func setMaterialUniforms(m materials.Material, model, view, projection mgl32.Mat4, viewPosition mgl32.Vec3, udims any) {
	_ = m.SetUniform("model", 1, model)
	_ = m.SetUniform("view", 1, view)
	_ = m.SetUniform("projection", 1, projection)
	_ = m.SetUniform("viewPosition", 1, viewPosition)
	_ = m.SetUniform("udimShown[0]", 64, udims)
}

// DrawViewportSeeThroughCheckbox draws the see-through glass toggle (lighting popup and
// Preferences).
func DrawViewportSeeThroughCheckbox() {
	on := viewportSeeThrough
	if imgui.Checkbox("See-through glass", &on) {
		SetViewportSeeThrough(on)
		if OnViewportSeeThroughChanged != nil {
			OnViewportSeeThroughChanged(on)
		}
	}
	imgui.SetItemTooltip("Draw glass and the hidden \"transparent\" parts (windows, visors) half see-through,\nafter everything else. Off: glass draws opaque and \"transparent\" parts stay hidden.")
}
