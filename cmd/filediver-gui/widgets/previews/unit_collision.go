// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package previews

// Collision shapes drawn over a unit (FORK.md 216).

import (
	"maps"
	"slices"

	"github.com/AllenDang/cimgui-go/imgui"
	"github.com/go-gl/gl/v4.3-core/gl"
	"github.com/go-gl/mathgl/mgl32"
	"github.com/xypwn/filediver/cmd/filediver-gui/imutils"
	preview_mats "github.com/xypwn/filediver/cmd/filediver-gui/widgets/previews/materials"
	extr_physics "github.com/xypwn/filediver/extractor/physics"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/physics"
	"github.com/xypwn/filediver/stingray/unit"
)

var physicsType = stingray.Sum("physics")

// collisionJoint is where a joint is at rest and which skinning matrix moves it.
type collisionJoint struct {
	matrix mgl32.Mat4
	slot   uint8
}

// unitCollision is the collision of one unit. Per filter it has two index buffers: the faces
// (2i) and the edges (2i+1).
type unitCollision struct {
	obj     unitPreviewObject
	filters []stingray.ThinHash
	bodies  int
	radius  float32 // furthest point from the unit's origin
}

// collisionState is the collision part of a unit preview.
type collisionState struct {
	show      bool // the check box
	only      bool // a .physics file is open: always shown, also without a unit
	hideModel bool
	hidden    map[stingray.ThinHash]bool // filters switched off
	joints    map[stingray.FileID]map[stingray.ThinHash]collisionJoint
	units     map[stingray.FileID]*unitCollision // nil entry: the unit has none
}

func (c *collisionState) shown() bool       { return c.show || c.only }
func (c *collisionState) modelHidden() bool { return c.shown() && c.hideModel }

// noteCollisionJoints keeps what loadCollision needs from a unit that was just loaded.
func (pv *UnitPreviewState) noteCollisionJoints(info *unit.Info, id stingray.FileID) {
	slots := unit.SkinSlots(info, pv.boneMap)
	joints := make(map[stingray.ThinHash]collisionJoint, len(info.Bones))
	for i, b := range info.Bones {
		joints[b.NameHash] = collisionJoint{b.Matrix, uint8(slots[i])}
	}
	if pv.collision.joints == nil {
		pv.collision.joints = map[stingray.FileID]map[stingray.ThinHash]collisionJoint{}
	}
	pv.collision.joints[id] = joints
	pv.dropCollision(id)
}

func (pv *UnitPreviewState) dropCollision(id stingray.FileID) {
	if c := pv.collision.units[id]; c != nil {
		c.obj.deleteObjects(pv.ml)
	}
	delete(pv.collision.units, id)
}

func (pv *UnitPreviewState) clearCollision() {
	for id := range pv.collision.units {
		pv.dropCollision(id)
	}
	pv.collision = collisionState{show: pv.collision.show, hidden: pv.collision.hidden}
}

// loadCollision reads the physics file of a unit, once.
func (pv *UnitPreviewState) loadCollision(id stingray.FileID) *unitCollision {
	if c, ok := pv.collision.units[id]; ok {
		return c
	}
	if pv.collision.units == nil {
		pv.collision.units = map[stingray.FileID]*unitCollision{}
	}
	pv.collision.units[id] = nil
	main, ok, err := pv.getResource(stingray.NewFileID(id.Name, physicsType), stingray.DataMain)
	if err != nil || !ok {
		return nil
	}
	data, _ := physics.LoadCollision(main) // shapes that did not read are left out
	if data == nil {
		return nil
	}
	if pv.collision.joints[id] == nil { // the unit itself did not load
		joints := map[stingray.ThinHash]collisionJoint{}
		for name, m := range extr_physics.Joints(func(id stingray.FileID, typ stingray.DataType) ([]byte, error) {
			b, _, err := pv.getResource(id, typ)
			return b, err
		}, id.Name) {
			joints[name] = collisionJoint{matrix: m}
		}
		if pv.collision.joints == nil {
			pv.collision.joints = map[stingray.FileID]map[stingray.ThinHash]collisionJoint{}
		}
		pv.collision.joints[id] = joints
	}
	c := &unitCollision{bodies: len(data.Actors)}
	var pos []mgl32.Vec3
	var slots [][4]uint8
	faces, edges := map[stingray.ThinHash][]uint32{}, map[stingray.ThinHash][]uint32{}
	for i := range data.Actors {
		a := &data.Actors[i]
		joint, ok := pv.collision.joints[id][a.Joint]
		if !ok {
			joint.matrix = mgl32.Ident4()
		}
		for j := range a.Solids {
			s := &a.Solids[j]
			f := a.Shapes[s.Shape].Filter
			first := uint32(len(pos))
			for _, v := range s.Vertices {
				p := joint.matrix.Mul4x1(v.Vec4(1)).Vec3()
				c.radius = max(c.radius, p.Len())
				pos = append(pos, p)
				slots = append(slots, [4]uint8{joint.slot})
			}
			seen := map[[2]uint32]bool{}
			for _, face := range s.Faces {
				for k := range face {
					p, q := first+face[k], first+face[(k+1)%len(face)]
					if k >= 2 {
						faces[f] = append(faces[f], first+face[0], first+face[k-1], p)
					}
					if e := [2]uint32{min(p, q), max(p, q)}; !seen[e] {
						seen[e] = true
						edges[f] = append(edges[f], p, q)
					}
				}
			}
		}
	}
	if len(pos) == 0 {
		return nil
	}
	c.filters = slices.SortedFunc(maps.Keys(faces), stingray.ThinHash.Cmp)
	c.obj.genObjects(int32(2 * len(c.filters)))
	gl.BindVertexArray(c.obj.vao)
	gl.BindBuffer(gl.ARRAY_BUFFER, c.obj.vbo)
	posSize := len(pos) * 3 * 4
	gl.BufferData(gl.ARRAY_BUFFER, posSize+len(slots)*4, nil, gl.STATIC_DRAW)
	gl.BufferSubData(gl.ARRAY_BUFFER, 0, posSize, gl.Ptr(pos))
	gl.BufferSubData(gl.ARRAY_BUFFER, posSize, len(slots)*4, gl.Ptr(slots))
	gl.VertexAttribPointerWithOffset(0, 3, gl.FLOAT, false, 3*4, 0)
	gl.EnableVertexAttribArray(0)
	gl.VertexAttribIPointerWithOffset(14, 4, gl.UNSIGNED_BYTE, 4, uintptr(posSize))
	gl.EnableVertexAttribArray(14)
	gl.BindBuffer(gl.ARRAY_BUFFER, c.obj.imbo)
	for i := range uint32(4) {
		gl.EnableVertexAttribArray(7 + i)
		gl.VertexAttribPointerWithOffset(7+i, 4, gl.FLOAT, false, 7*16, uintptr(i*16))
		gl.VertexAttribDivisor(7+i, 1)
	}
	for i, f := range c.filters {
		for k, idx := range [][]uint32{faces[f], edges[f]} {
			gl.BindBuffer(gl.ELEMENT_ARRAY_BUFFER, c.obj.ibos[2*i+k])
			gl.BufferData(gl.ELEMENT_ARRAY_BUFFER, len(idx)*4, gl.Ptr(idx), gl.STATIC_DRAW)
			c.obj.numIndices[2*i+k] = int32(len(idx))
		}
	}
	gl.BindVertexArray(0)
	gl.BindBuffer(gl.ARRAY_BUFFER, 0)
	gl.BindBuffer(gl.ELEMENT_ARRAY_BUFFER, 0)
	pv.collision.units[id] = c
	return c
}

const collisionDrawName = "filediver_collision"

// renderCollision draws the shapes: see-through faces that the model can cover, and edges
// that stay faintly visible behind it.
func (pv *UnitPreviewState) renderCollision(model, view, projection mgl32.Mat4) {
	if !pv.collision.shown() {
		return
	}
	pv.objectDrawList = nil
	pv.getDrawNodeRecursiveFunc(func(id stingray.FileID, matrix, _ mgl32.Mat4) {
		if pv.skyUnitSkipped(id) || pv.loadCollision(id) == nil {
			return
		}
		pv.initDrawList(id, collisionDrawName)
		list := append(pv.objectDrawList[id][collisionDrawName], matrix[:]...)
		pv.objectDrawList[id][collisionDrawName] = append(list, make([]float32, 12)...)
	}, mgl32.Mat4{})(pv.root, pv.rootHash)

	mat := pv.boundingBoxMaterial
	if !mat.Use() {
		return
	}
	set := func(name string, v any) {
		if err := mat.SetUniform(name, 1, v); err != nil && err != preview_mats.UNIFORM_NOT_FOUND {
			panic(err) // programmer error
		}
	}
	set("model", model)
	set("view", view)
	set("projection", projection)
	gl.Enable(gl.POLYGON_OFFSET_FILL)
	gl.PolygonOffset(-1, -1)
	gl.DepthMask(false)
	gl.VertexAttrib4f(15, 1, 0, 0, 0) // every point follows one joint
	for _, id := range slices.SortedFunc(maps.Keys(pv.objectDrawList), stingray.FileID.Cmp) {
		c, list := pv.collision.units[id], pv.objectDrawList[id][collisionDrawName]
		pv.updateBones(id, mgl32.Ident4(), -1)
		mat.Use()
		gl.BindVertexArray(c.obj.vao)
		c.obj.uploadInstances(list, int32(len(list)/(7*4)))
		for i, f := range c.filters {
			if pv.collision.hidden[f] {
				continue
			}
			col := extr_physics.FilterColor(f)
			gl.Enable(gl.DEPTH_TEST)
			set("color", col.Vec4(0.35))
			gl.BindBuffer(gl.ELEMENT_ARRAY_BUFFER, c.obj.ibos[2*i])
			gl.DrawElementsInstanced(gl.TRIANGLES, c.obj.numIndices[2*i], gl.UNSIGNED_INT, nil, c.obj.numInstances)
			gl.BindBuffer(gl.ELEMENT_ARRAY_BUFFER, c.obj.ibos[2*i+1])
			set("color", col.Vec4(0.7))
			gl.DrawElementsInstanced(gl.LINES, c.obj.numIndices[2*i+1], gl.UNSIGNED_INT, nil, c.obj.numInstances)
			gl.Disable(gl.DEPTH_TEST)
			set("color", col.Vec4(0.12))
			gl.DrawElementsInstanced(gl.LINES, c.obj.numIndices[2*i+1], gl.UNSIGNED_INT, nil, c.obj.numInstances)
		}
	}
	gl.DepthMask(true)
	gl.Disable(gl.POLYGON_OFFSET_FILL)
	gl.BindVertexArray(0)
	gl.UseProgram(0)
	pv.objectDrawList = nil
}

// drawCollisionOptions draws the switches: in the display menu, and above an open .physics file.
func (pv *UnitPreviewState) drawCollisionOptions() {
	if !pv.collision.only {
		imgui.Checkbox("Collision shapes", &pv.collision.show)
		imgui.SetItemTooltip("The shapes the game uses to test for hits and contact, from the unit's .physics file")
	}
	if !pv.collision.shown() {
		return
	}
	bodies := 0
	filters := map[stingray.ThinHash]bool{}
	for _, c := range pv.collision.units {
		if c != nil {
			bodies += c.bodies
			for _, f := range c.filters {
				filters[f] = true
			}
		}
	}
	if len(filters) == 0 {
		imgui.TextUnformatted("No collision shapes here.")
		return
	}
	model := !pv.collision.hideModel
	if imgui.Checkbox("Model##collision", &model) {
		pv.collision.hideModel = !model
	}
	imgui.SetItemTooltip("Show the unit's own model with the shapes")
	for _, f := range slices.SortedFunc(maps.Keys(filters), stingray.ThinHash.Cmp) {
		if pv.collision.only {
			imgui.SameLine()
			if imgui.ContentRegionAvail().X < imutils.S(150) {
				imgui.NewLine()
			}
		}
		on := !pv.collision.hidden[f]
		imgui.PushStyleColorVec4(imgui.ColText, imgui.NewVec4(extr_physics.FilterColor(f).Vec4(1).Elem()))
		if imgui.Checkbox(pv.lookupThinHash(f)+"##filter", &on) {
			if pv.collision.hidden == nil {
				pv.collision.hidden = map[stingray.ThinHash]bool{}
			}
			pv.collision.hidden[f] = !on
		}
		imgui.PopStyleColor()
		imgui.SetItemTooltip("Shapes with this collision filter: it decides what they collide with")
	}
	if pv.collision.only {
		imgui.SameLine()
		imutils.Textf("%v bodies", bodies)
	}
}

// LoadPhysics shows a physics file: its shapes, on the unit of the same name if there is one.
// It tells whether there is anything to draw.
func (pv *UnitPreviewState) LoadPhysics(name stingray.Hash) bool {
	pv.Clear()
	id := stingray.NewFileID(name, UNIT)
	main, ok, err := pv.getResource(id, stingray.DataMain)
	if err == nil && ok {
		gpu, _, _ := pv.getResource(id, stingray.DataGPU)
		if err := pv.LoadUnit(name, main, gpu, nil); err != nil {
			ok = false
		}
	}
	if err != nil || !ok || len(pv.objects) == 0 {
		root := unitPreviewNode{name: pv.lookupHash(name), shown: true, matrix: mgl32.Ident4(), children: []stingray.FileID{id}}
		if pv.nodes == nil {
			pv.nodes = map[stingray.Hash]unitPreviewNode{}
		}
		pv.root, pv.rootHash = root, id
		pv.nodes[name] = root
	}
	pv.collision.only = true
	c := pv.loadCollision(id)
	if c == nil {
		return false
	}
	if len(pv.objects) == 0 {
		pv.maxViewDistance = 0
		pv.modelPos = mgl32.Vec4{0, 0, 0, 1}
	}
	// show all of the shapes; triggers can be much larger than the model
	pv.maxViewDistance = max(0.1, pv.maxViewDistance, c.radius*4)
	pv.viewDistance = max(0.1, c.radius*2.4)
	pv.doAutoZoomNextFrame = false
	return true
}
