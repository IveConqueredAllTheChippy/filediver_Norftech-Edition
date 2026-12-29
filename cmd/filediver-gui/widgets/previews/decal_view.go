// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package previews

import (
	"cmp"
	"slices"

	"github.com/go-gl/gl/v4.3-core/gl"
	"github.com/go-gl/mathgl/mgl32"
	preview_mats "github.com/xypwn/filediver/cmd/filediver-gui/widgets/previews/materials"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/unit/material"
)

// Projected decals in levels and prefabs (FORK.md 155): their boxes are drawn after the solid
// things, onto a copy of the depth picture.

// decalTarget is that copy.
type decalTarget struct {
	texture, framebuffer uint32
	width, height        int32
}

func (t *decalTarget) delete() {
	if t.texture != 0 {
		gl.DeleteTextures(1, &t.texture)
		gl.DeleteFramebuffers(1, &t.framebuffer)
	}
	*t = decalTarget{}
}

// copyDepth copies the depth of the framebuffer being drawn to; false if it cannot.
func (t *decalTarget) copyDepth(right, top int32) bool {
	var into int32
	gl.GetIntegerv(gl.DRAW_FRAMEBUFFER_BINDING, &into)
	if t.texture == 0 || t.width < right || t.height < top {
		t.delete()
		t.width, t.height = right, top
		gl.GenTextures(1, &t.texture)
		gl.BindTexture(gl.TEXTURE_2D, t.texture)
		gl.TexImage2D(gl.TEXTURE_2D, 0, gl.DEPTH24_STENCIL8, right, top, 0, gl.DEPTH_STENCIL, gl.UNSIGNED_INT_24_8, nil)
		gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_MIN_FILTER, gl.NEAREST)
		gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_MAG_FILTER, gl.NEAREST)
		gl.BindTexture(gl.TEXTURE_2D, 0)
		gl.GenFramebuffers(1, &t.framebuffer)
		gl.BindFramebuffer(gl.DRAW_FRAMEBUFFER, t.framebuffer)
		gl.FramebufferTexture2D(gl.DRAW_FRAMEBUFFER, gl.DEPTH_STENCIL_ATTACHMENT, gl.TEXTURE_2D, t.texture, 0)
		gl.DrawBuffer(gl.NONE)
	}
	var from int32
	gl.GetIntegerv(gl.READ_FRAMEBUFFER_BINDING, &from)
	for gl.GetError() != gl.NO_ERROR {
	}
	gl.BindFramebuffer(gl.READ_FRAMEBUFFER, uint32(into))
	gl.BindFramebuffer(gl.DRAW_FRAMEBUFFER, t.framebuffer)
	gl.BlitFramebuffer(0, 0, right, top, 0, 0, right, top, gl.DEPTH_BUFFER_BIT, gl.NEAREST)
	ok := gl.GetError() == gl.NO_ERROR
	gl.BindFramebuffer(gl.READ_FRAMEBUFFER, uint32(from))
	gl.BindFramebuffer(gl.DRAW_FRAMEBUFFER, uint32(into))
	return ok
}

// decalMaterial is the picture a decal box of a level or prefab throws, nil for other units.
func (pv *UnitPreviewState) decalMaterial(unitID, materialID stingray.FileID, name string, mat *material.Material) preview_mats.Material {
	if pv.scene == nil || !preview_mats.IsDecalBox(pv.lookupHash(pv.sourceUnit(unitID).Name)) {
		return nil
	}
	decal, err := pv.ml.LoadDecal(materialID, name, mat)
	if err != nil || decal == nil {
		if err != nil {
			pv.sceneMissing(materialID, err)
		}
		return nil
	}
	return decal
}

type decalDraw struct {
	fileID stingray.FileID
	mesh   string
}

// decalBoxes lists the decals on screen, in an order that does not change, and whether there
// is anything else to throw them on.
func (pv *UnitPreviewState) decalBoxes() (decals []decalDraw, onto bool) {
	for id, meshes := range pv.objects {
		for mesh := range meshes {
			obj := meshes[mesh]
			if obj.numInstances <= 0 {
				continue
			}
			if slices.Contains(obj.seeThrough, seeThroughDecal) {
				decals = append(decals, decalDraw{id, mesh})
			} else if !pv.skyUnitInSkyPass(id) {
				onto = true
			}
		}
	}
	slices.SortFunc(decals, func(a, b decalDraw) int {
		return cmp.Or(a.fileID.Cmp(b.fileID), cmp.Compare(a.mesh, b.mesh))
	})
	return decals, onto
}

// drawDecals draws the decals over what drawLists drew.
func (pv *UnitPreviewState) drawDecals(model, view, projection mgl32.Mat4, viewPosition mgl32.Vec3) {
	decals, onto := pv.decalBoxes()
	if len(decals) == 0 {
		return
	}
	var viewport [4]int32
	gl.GetIntegerv(gl.VIEWPORT, &viewport[0])
	if onto && !pv.decals.copyDepth(viewport[0]+viewport[2], viewport[1]+viewport[3]) {
		return
	}
	area := mgl32.Vec4{float32(viewport[0]), float32(viewport[1]), float32(viewport[2]), float32(viewport[3])}
	flat := int32(1)
	if onto {
		flat = 0
	}
	blended := gl.IsEnabled(gl.BLEND)
	gl.Enable(gl.BLEND)
	gl.BlendFuncSeparate(gl.SRC_ALPHA, gl.ONE_MINUS_SRC_ALPHA, gl.ZERO, gl.ONE)
	gl.Disable(gl.DEPTH_TEST)
	gl.Enable(gl.DEPTH_CLAMP)
	gl.DepthMask(false)
	for _, d := range decals {
		obj := pv.objects[d.fileID][d.mesh]
		gl.BindVertexArray(obj.vao)
		for group, ibo := range obj.ibos {
			if group >= len(obj.materials) || obj.seeThrough[group] != seeThroughDecal || !obj.materials[group].Use() {
				continue
			}
			m := obj.materials[group]
			gl.ActiveTexture(gl.TEXTURE0 + preview_mats.DecalDepthUnit)
			gl.BindTexture(gl.TEXTURE_2D, pv.decals.texture)
			gl.ActiveTexture(gl.TEXTURE0)
			if err := setMaterialUniforms(m, model, view, projection, viewPosition, pv.udimsFor(d.fileID), &obj.hasVisibilityMasks); err != nil {
				panic(err) // as drawLists: a uniform of the wrong type is a bug
			}
			_ = m.SetUniform("decalViewport", 1, area)
			_ = m.SetUniform("decalFlat", 1, &flat)
			gl.BindBuffer(gl.ELEMENT_ARRAY_BUFFER, ibo)
			gl.DrawElementsInstanced(gl.TRIANGLES, obj.numIndices[group], obj.indexType[group], nil, obj.numInstances)
		}
	}
	gl.ActiveTexture(gl.TEXTURE0 + preview_mats.DecalDepthUnit)
	gl.BindTexture(gl.TEXTURE_2D, 0)
	gl.ActiveTexture(gl.TEXTURE0)
	gl.Disable(gl.DEPTH_CLAMP)
	gl.Enable(gl.DEPTH_TEST)
	gl.DepthMask(true)
	gl.BlendFunc(gl.SRC_ALPHA, gl.ONE_MINUS_SRC_ALPHA)
	if !blended {
		gl.Disable(gl.BLEND)
	}
	gl.BindVertexArray(0)
	gl.UseProgram(0)
}
