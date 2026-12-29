// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package previews

import (
	"cmp"
	"slices"

	"github.com/go-gl/gl/v4.3-core/gl"
	"github.com/go-gl/mathgl/mgl32"

	"github.com/xypwn/filediver/stingray"
)

// Decals of the first Helldivers game (FORK.md 254): boxes that lay a picture on what is
// inside of them (materials/shaders/hd1_projector.frag). They need the depth of the solid
// scene, so they are drawn first of what is see-through.

// sceneDepthUnit is the texture unit of the scene's depth: higher than any material uses.
const sceneDepthUnit = 15

// copySceneDepth copies the depth of what is drawn so far into a texture.
func (pv *UnitPreviewState) copySceneDepth() {
	var viewport [4]int32
	gl.GetIntegerv(gl.VIEWPORT, &viewport[0])
	gl.ActiveTexture(gl.TEXTURE0 + sceneDepthUnit)
	if pv.sceneDepth == 0 {
		gl.GenTextures(1, &pv.sceneDepth)
		gl.BindTexture(gl.TEXTURE_2D, pv.sceneDepth)
		for _, p := range []uint32{gl.TEXTURE_MIN_FILTER, gl.TEXTURE_MAG_FILTER} {
			gl.TexParameteri(gl.TEXTURE_2D, p, gl.NEAREST)
		}
	}
	gl.BindTexture(gl.TEXTURE_2D, pv.sceneDepth)
	gl.CopyTexImage2D(gl.TEXTURE_2D, 0, gl.DEPTH_COMPONENT24, viewport[0], viewport[1], viewport[2], viewport[3], 0)
	gl.ActiveTexture(gl.TEXTURE0)
}

// drawHD1Projectors draws the decal boxes among the see-through meshes.
func (pv *UnitPreviewState) drawHD1Projectors(items []seeThroughItem, model, view, projection mgl32.Mat4, viewPosition mgl32.Vec3) {
	var boxes []seeThroughItem
	for _, it := range items {
		if slices.Contains(pv.objects[it.fileID][it.mesh].seeThrough, seeThroughHD1Projector) {
			boxes = append(boxes, it)
		}
	}
	if len(boxes) == 0 {
		return
	}
	// always in the same order, else overlapping ones flicker
	slices.SortFunc(boxes, func(a, b seeThroughItem) int {
		return cmp.Or(stingray.Hash.Cmp(a.fileID.Name, b.fileID.Name), cmp.Compare(a.mesh, b.mesh))
	})
	pv.copySceneDepth()
	gl.Disable(gl.DEPTH_TEST)
	gl.BlendFunc(gl.ONE, gl.ONE_MINUS_SRC_ALPHA)
	unit := int32(sceneDepthUnit)
	for _, it := range boxes {
		obj := pv.objects[it.fileID][it.mesh]
		pv.updateBones(it.fileID, obj.matrix, obj.skinMap)
		gl.BindVertexArray(obj.vao)
		udims := pv.udimsFor(it.fileID)
		for group, ibo := range obj.ibos {
			if group >= len(obj.materials) || group >= len(obj.seeThrough) || obj.seeThrough[group] != seeThroughHD1Projector {
				continue
			}
			m := obj.materials[group]
			if !m.Use() {
				continue
			}
			gl.ActiveTexture(gl.TEXTURE0 + sceneDepthUnit)
			gl.BindTexture(gl.TEXTURE_2D, pv.sceneDepth)
			gl.ActiveTexture(gl.TEXTURE0)
			gl.Uniform1i(m.GetUniform("sceneDepth"), unit)
			gl.Uniform3fv(m.GetUniform("boxMin"), 1, &obj.box[0][0])
			gl.Uniform3fv(m.GetUniform("boxMax"), 1, &obj.box[1][0])
			if err := setMaterialUniforms(m, model, view, projection, viewPosition, udims, &obj.hasVisibilityMasks); err != nil {
				panic(err) // as drawLists: a uniform of the wrong type is a bug
			}
			pv.seeThroughDraws++
			gl.BindBuffer(gl.ELEMENT_ARRAY_BUFFER, ibo)
			gl.DrawElementsInstanced(gl.TRIANGLES, obj.numIndices[group], obj.indexType[group], nil, obj.numInstances)
		}
	}
	gl.ActiveTexture(gl.TEXTURE0 + sceneDepthUnit)
	gl.BindTexture(gl.TEXTURE_2D, 0)
	gl.ActiveTexture(gl.TEXTURE0)
	gl.Enable(gl.DEPTH_TEST)
}
