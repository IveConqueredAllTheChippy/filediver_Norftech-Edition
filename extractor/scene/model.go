// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package scene

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/qmuntal/gltf"
	"github.com/xypwn/filediver/extractor"
	extr_material "github.com/xypwn/filediver/extractor/material"
	extr_speedtree "github.com/xypwn/filediver/extractor/speedtree"
	extr_unit "github.com/xypwn/filediver/extractor/unit"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/unit"
)

// model is a unit or plant in the document. Its meshes are there once; every placement is a
// node of its own that uses them.
type model struct {
	key       string
	meshes    []mesh
	skeleton  *skeleton
	root      uint32 // of the first placement
	placed    bool
	instances []map[string]any // the further placements, for the Blender importer
	ctx       *extractor.Context
	baked     bool // has the colours of its first placement
	columns   string
}

// mesh is a mesh of a model.
type mesh struct {
	name   string
	mesh   uint32
	matrix mgl32.Mat4 // to the model
	extras any
	plain  []*gltf.Primitive // before plainlook gave it other materials
}

// skeleton is the nodes and skin of a model with bones (only prefabs keep them).
type skeleton struct {
	root uint32
	used bool
}

// placed is a model in the scene, for laying decals on it.
type placed struct {
	model  *model
	matrix mgl32.Mat4
}

// model gets a unit or plant with its material swaps, converting it on first use.
func (b *builder) model(id stingray.FileID, info *unit.Info, swaps map[stingray.ThinHash]stingray.Hash) (*model, error) {
	if all, ok := swaps[stingray.ThinHash{}]; ok && info != nil { // one material for every slot
		swaps = map[stingray.ThinHash]stingray.Hash{}
		for slot := range info.Materials {
			swaps[slot] = all
		}
	}
	key := swapKey(id, swaps)
	if m, ok := b.models[key]; ok {
		return m, nil
	}
	plain := swapKey(id, nil)
	if base, ok := b.models[plain]; ok && len(swaps) != 0 && base.skeleton == nil {
		m, err := b.swapped(base, id, info, swaps)
		if err == nil {
			m.key = key
			b.models[key] = m
		}
		return m, err
	}

	doc := b.doc
	nodes, skins, meshes := len(doc.Nodes), len(doc.Skins), len(doc.Meshes)
	doc.Scenes[0].Nodes = nil
	file := b.ctx.OverrideAsset(id)
	ctx := b.ctx.WithFileID(file)
	var err error
	var extrasID string
	if id.Type == typeSpeedtree {
		extrasID = extr_speedtree.GetSpeedtreeExtrasID(file)
		err = extr_speedtree.ConvertOpts(ctx, b.opts, doc)
	} else {
		extrasID = extr_unit.GetUnitExtrasID(file)
		on := &b.ground
		if on.Look == nil {
			on = nil
		}
		err = extr_unit.ConvertIn(ctx.WithMaterialOverrides(swaps), b.opts, doc, on)
	}
	if err != nil {
		doc.Nodes, doc.Skins, doc.Meshes = doc.Nodes[:nodes], doc.Skins[:skins], doc.Meshes[:meshes]
		return nil, err
	}
	m := &model{key: key, ctx: ctx}
	all, _ := doc.Extras.(map[string]any)
	made, _ := all[extrasID].(map[string]any)
	delete(all, extrasID) // finish writes what the Blender importer needs
	root, ok := made["root"].(uint32)
	objects, _ := made["objects"].([]uint32)
	if !ok {
		return nil, fmt.Errorf("nothing came out")
	}
	world := worlds(doc, root)
	keepSkeleton := len(doc.Skins) > skins && !b.ctx.Config().Model.NoBones
	for _, n := range objects {
		node := doc.Nodes[n]
		if node.Mesh == nil {
			continue
		}
		at, ok := world[n]
		if !ok {
			at = mgl32.Ident4()
		}
		m.meshes = append(m.meshes, mesh{node.Name, *node.Mesh, at, node.Extras, nil})
	}
	if keepSkeleton {
		m.skeleton = &skeleton{root: root}
	} else {
		doc.Nodes, doc.Skins = doc.Nodes[:nodes], doc.Skins[:skins]
		b.poseSkinned(m, info)
	}
	for i := range m.meshes {
		m.meshes[i].keepPlain(doc)
	}
	b.models[key] = m
	return m, nil
}

// keepPlain notes the mesh as it is before it gets the colours any program shows.
func (m *mesh) keepPlain(doc *gltf.Document) {
	data := doc.Meshes[m.mesh]
	m.plain = make([]*gltf.Primitive, len(data.Primitives))
	for i, p := range data.Primitives {
		c := *p
		m.plain[i] = &c
	}
}

// plainMeshes copies a model's meshes as they were before they got their colours.
func (b *builder) plainMeshes(m *model) []mesh {
	meshes := slices.Clone(m.meshes)
	for i := range meshes {
		part := &meshes[i]
		data := *b.doc.Meshes[part.mesh]
		data.Primitives = make([]*gltf.Primitive, len(part.plain))
		for j, p := range part.plain {
			q := *p
			data.Primitives[j] = &q
		}
		b.doc.Meshes = append(b.doc.Meshes, &data)
		part.mesh = uint32(len(b.doc.Meshes) - 1)
	}
	return meshes
}

// painted gives a model the colours any program shows. Houses get theirs by where they stand,
// so a model that stands in several places may come out as several models (FORK.md 269).
func (b *builder) painted(m *model, world mgl32.Mat4) *model {
	if b.baker == nil {
		return m
	}
	if m.baked && m.skeleton != nil {
		return m // its nodes are there once
	}
	at := make([]mgl32.Vec4, len(m.meshes))
	columns := ""
	for i, part := range m.meshes {
		at[i] = stingray.ToGLTFMatrix.Inv().Mul4x1(world.Mul4(part.matrix).Col(3))
		for _, p := range part.plain {
			if p.Material != nil {
				columns += fmt.Sprintf(" %v", b.baker.Column(m.ctx, *p.Material, at[i][0], at[i][1]))
			}
		}
	}
	if m.baked && m.columns == columns {
		return m
	}
	c := m
	if m.baked {
		key := m.key + " colours" + columns
		if made, ok := b.models[key]; ok {
			return made
		}
		c = &model{key: key, ctx: m.ctx, meshes: b.plainMeshes(m)}
		b.models[key] = c
	}
	c.baked, c.columns = true, columns
	for i := range c.meshes {
		b.baker.MeshAt(c.ctx, c.meshes[i].mesh, at[i][0], at[i][1])
	}
	return c
}

// worlds is where the nodes below root are, relative to root.
func worlds(doc *gltf.Document, root uint32) map[uint32]mgl32.Mat4 {
	at := map[uint32]mgl32.Mat4{}
	var walk func(n uint32, m mgl32.Mat4)
	walk = func(n uint32, m mgl32.Mat4) {
		if _, seen := at[n]; seen {
			return
		}
		at[n] = m
		for _, c := range doc.Nodes[n].Children {
			walk(c, m.Mul4(nodeMatrix(doc.Nodes[c])))
		}
	}
	walk(root, mgl32.Ident4())
	return at
}

func nodeMatrix(n *gltf.Node) mgl32.Mat4 {
	p := pose{n.TranslationOrDefault(), mgl32.Vec4(n.RotationOrDefault()).Quat(), n.ScaleOrDefault()}
	return p.matrix()
}

// swapped is a model with other materials, using the same mesh data.
func (b *builder) swapped(base *model, id stingray.FileID, info *unit.Info, swaps map[stingray.ThinHash]stingray.Hash) (*model, error) {
	ctx := b.ctx.WithFileID(b.ctx.OverrideAsset(id)).WithMaterialOverrides(swaps)
	only := *info
	only.Materials = map[stingray.ThinHash]stingray.Hash{}
	for slot := range swaps {
		if mat, ok := info.Materials[slot]; ok {
			only.Materials[slot] = mat
		}
	}
	if len(only.Materials) == 0 {
		m := *base
		m.placed, m.instances = false, nil
		if b.baker != nil { // each gets its own colours
			m.baked, m.columns, m.meshes = false, "", b.plainMeshes(base)
		}
		return &m, nil
	}
	variants, err := extr_unit.AddMaterials(ctx, b.doc, b.opts, &only, nil)
	if err != nil {
		return nil, err
	}
	var materials map[stingray.ThinHash]uint32
	if len(variants) != 0 {
		materials = variants[0].MaterialHashToIndex
	}
	m := &model{ctx: ctx}
	number := 2
	for key := range b.models {
		if strings.HasPrefix(key, swapKey(id, nil)+" ") {
			number++
		}
	}
	for _, old := range base.meshes {
		data := *b.doc.Meshes[old.mesh]
		data.Primitives = make([]*gltf.Primitive, len(old.plain))
		for i, p := range old.plain {
			copied := *p
			if slots, ok := p.Extras.(map[string]stingray.ThinHash); ok {
				if idx, ok := materials[slots["slot"]]; ok {
					copied.Material = gltf.Index(idx)
				}
			}
			data.Primitives[i] = &copied
		}
		b.doc.Meshes = append(b.doc.Meshes, &data)
		extras := old.extras
		if e, ok := extras.(map[string]any); ok {
			extras = maps.Clone(e)
		}
		m.meshes = append(m.meshes, mesh{fmt.Sprintf("%v look %v", old.name, number), uint32(len(b.doc.Meshes) - 1), old.matrix, extras, nil})
		m.meshes[len(m.meshes)-1].keepPlain(b.doc)
	}
	return m, nil
}

// blenderCopies says whether the further placements are left to the Blender importer, which
// makes them itself. Other formats get them as nodes, so any program shows all of them.
func (b *builder) blenderCopies(m *model) bool {
	return b.ctx.Config().Model.Format == "blend" && m.skeleton == nil
}

func (b *builder) placeModel(m *model, in place, at pose, name string, extras map[string]any) {
	m = b.painted(m, in.world.Mul4(at.matrix()))
	m = b.screens(m, in.world.Mul4(at.matrix()))
	b.placed = append(b.placed, placed{m, in.world.Mul4(at.matrix())})
	if len(m.meshes) == 0 {
		b.node(name, &in, &at, extras)
		return
	}
	if m.placed && b.blenderCopies(m) {
		m.instances = append(m.instances, map[string]any{
			"parent": in.node, "translation": at.t, "rotation": at.r.V.Vec4(at.r.W), "scale": at.s,
			"materials": nil, "metadata": extras,
		})
		return
	}
	n := b.node(name, &in, &at, extras)
	if !m.placed {
		m.placed, m.root = true, n.node
	}
	if m.skeleton != nil {
		b.doc.Nodes[n.node].Children = append(b.doc.Nodes[n.node].Children, b.copyOf(m.skeleton))
		return
	}
	for _, part := range m.meshes {
		node := &gltf.Node{Name: part.name, Mesh: gltf.Index(part.mesh), Extras: part.extras}
		if part.matrix != mgl32.Ident4() {
			node.Matrix = part.matrix
		}
		b.doc.Nodes = append(b.doc.Nodes, node)
		b.doc.Nodes[n.node].Children = append(b.doc.Nodes[n.node].Children, uint32(len(b.doc.Nodes)-1))
	}
}

// screens gives a model with screens the pictures the game shows on them at that place: the
// adverts of a whole street are on one sheet (FORK.md 159). Each set of pictures is a model of
// its own that shares everything but the material.
func (b *builder) screens(m *model, world mgl32.Mat4) *model {
	if m.skeleton != nil {
		return m
	}
	at := stingray.ToGLTFMatrix.Inv().Mul4x1(world.Col(3))
	turned := map[uint32]uint32{} // material to material
	key := m.key
	for _, part := range m.meshes {
		for _, p := range b.doc.Meshes[part.mesh].Primitives {
			if p.Material == nil {
				continue
			}
			if _, done := turned[*p.Material]; done {
				continue
			}
			from := b.doc.Materials[*p.Material]
			cell, ok := extr_material.ScreenCell(from, at[0], at[1])
			if !ok {
				continue
			}
			show := extr_material.ScreenShowing(from, cell)
			idx := slices.IndexFunc(b.doc.Materials, func(m *gltf.Material) bool { return m.Name == show.Name })
			if idx < 0 {
				idx = len(b.doc.Materials)
				b.doc.Materials = append(b.doc.Materials, show)
			}
			turned[*p.Material] = uint32(idx)
			key += fmt.Sprintf(" %v>%v", *p.Material, idx)
		}
	}
	if len(turned) == 0 {
		return m
	}
	if made, ok := b.models[key]; ok {
		return made
	}
	c := &model{key: key, meshes: slices.Clone(m.meshes)}
	for i := range c.meshes {
		data := *b.doc.Meshes[c.meshes[i].mesh]
		data.Primitives = slices.Clone(data.Primitives)
		for j, p := range data.Primitives {
			if p.Material == nil {
				continue
			}
			if to, ok := turned[*p.Material]; ok {
				q := *p
				q.Material = gltf.Index(to)
				data.Primitives[j] = &q
			}
		}
		b.doc.Meshes = append(b.doc.Meshes, &data)
		c.meshes[i].mesh = uint32(len(b.doc.Meshes) - 1)
	}
	b.models[key] = c
	return c
}

// copyOf is a skeleton with its meshes, copied from the second use on: a skin moves its
// meshes to where its own bones are.
func (b *builder) copyOf(s *skeleton) uint32 {
	if !s.used {
		s.used = true
		return s.root
	}
	doc := b.doc
	to := map[uint32]uint32{}
	var walk func(n uint32) uint32
	walk = func(n uint32) uint32 {
		c := *doc.Nodes[n]
		idx := uint32(len(doc.Nodes))
		doc.Nodes = append(doc.Nodes, &c)
		to[n] = idx
		c.Children = nil
		for _, child := range doc.Nodes[n].Children {
			c.Children = append(c.Children, walk(child))
		}
		return idx
	}
	root := walk(s.root)
	skins := map[uint32]uint32{}
	for _, idx := range to {
		n := doc.Nodes[idx]
		if n.Skin == nil {
			continue
		}
		skin, ok := skins[*n.Skin]
		if !ok {
			c := *doc.Skins[*n.Skin]
			c.Joints = make([]uint32, len(c.Joints))
			for i, j := range doc.Skins[*n.Skin].Joints {
				c.Joints[i] = to[j]
			}
			if c.Skeleton != nil {
				c.Skeleton = gltf.Index(to[*c.Skeleton])
			}
			doc.Skins = append(doc.Skins, &c)
			skin = uint32(len(doc.Skins) - 1)
			skins[*n.Skin] = skin
		}
		n.Skin = gltf.Index(skin)
	}
	return root
}

// finish writes what the Blender importer reads and drops what only the exporter needs.
func (b *builder) finish() {
	all, ok := b.doc.Extras.(map[string]any)
	if !ok {
		all = map[string]any{}
	}
	number := 0
	for _, m := range b.models {
		if len(m.instances) == 0 {
			continue
		}
		number++
		id := fmt.Sprintf("copies %v", number)
		all[id] = map[string]any{"filediver_instances": m.instances}
		b.doc.Nodes[m.root].Extras.(map[string]any)["hash"] = id
	}
	b.doc.Extras = all
}
