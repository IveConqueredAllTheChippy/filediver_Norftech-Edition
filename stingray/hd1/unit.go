// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package hd1

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"regexp"
	"strings"

	"github.com/x448/float16"

	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/unit"
)

const unitVersion = 0x90

const (
	vertexFormatFloat1 = iota
	vertexFormatFloat2
	vertexFormatFloat3
	vertexFormatFloat4
)

const (
	meshVisible = 1 << 0 // in the viewport
	meshShadow  = 1 << 1 // casts shadows
)

type vertexChannel struct {
	Type, Format, Layer, Stream uint32
	Instanced                   uint8
}

type batch struct {
	Material, FirstTriangle, NumTriangles, BoneSet uint32
}

type geometry struct {
	vertices    []byte
	numVertices uint32
	stride      uint32
	channels    []vertexChannel
	indices     []byte
	indexSize   uint32
	numIndices  uint32
	batches     []batch
	aabb        unit.AABB
	radius      float32
	materials   []string // slot names
}

type skin struct {
	invBind []byte // 4x4 matrix per joint
	nodes   []uint32
	sets    [][]uint32
}

type meshObject struct {
	Name, Node, Geometry, Skin, Flags uint32
}

type unitData struct {
	geometries []geometry
	skins      []skin
	numNodes   int
	locals     []byte // 15 floats per node: rotation, position, scale
	worlds     []byte // 4x4 matrix per node
	parents    []byte // (type, parent) per node, 16 bits each
	names      []byte // thin hash per node
	meshes     []meshObject
	material   stingray.Hash
}

func parseUnit(b []byte) (*unitData, error) {
	r := &reader{b: b}
	if v := r.u32(); v != unitVersion {
		return nil, fmt.Errorf("unknown unit version %v", v)
	}
	u := &unitData{}
	for range r.count(4) {
		var g geometry
		g.vertices = r.bytes(r.count(1))
		r.u32() // validity
		r.u32() // stream type
		g.numVertices, g.stride = r.u32(), r.u32()
		for range r.count(17) {
			g.channels = append(g.channels, vertexChannel{r.u32(), r.u32(), r.u32(), r.u32(), r.u8()})
		}
		r.u32() // validity
		r.u32() // stream type
		g.indexSize = 2
		if r.u32() != 0 {
			g.indexSize = 4
		}
		g.numIndices = r.u32()
		g.indices = r.bytes(r.count(1))
		for range r.count(16) {
			g.batches = append(g.batches, batch{r.u32(), r.u32(), r.u32(), r.u32()})
		}
		for i := range g.aabb.Min {
			g.aabb.Min[i] = r.f32()
		}
		for i := range g.aabb.Max {
			g.aabb.Max[i] = r.f32()
		}
		g.radius = r.f32()
		for range r.count(4) {
			g.materials = append(g.materials, string(r.bytes(r.count(1))))
		}
		if r.err != nil {
			return nil, fmt.Errorf("geometry %v: %w", len(u.geometries), r.err)
		}
		if uint64(g.numVertices)*uint64(g.stride) != uint64(len(g.vertices)) || uint64(g.numIndices)*uint64(g.indexSize) != uint64(len(g.indices)) {
			return nil, fmt.Errorf("geometry %v: buffer sizes don't match", len(u.geometries))
		}
		u.geometries = append(u.geometries, g)
	}
	for range r.count(12) {
		var s skin
		n := r.count(64)
		s.invBind = r.bytes(64 * n)
		s.nodes = r.u32s()
		for range r.count(4) {
			s.sets = append(s.sets, r.u32s())
		}
		if r.err == nil && len(s.nodes) != n {
			return nil, fmt.Errorf("skin %v: %v matrices for %v nodes", len(u.skins), n, len(s.nodes))
		}
		u.skins = append(u.skins, s)
	}
	r.bytes(r.count(1)) // simple animation
	for range r.count(8) {
		r.u32() // group name
		r.u32s()
	}
	u.numNodes = r.count(15*4 + 16*4 + 4 + 4)
	u.locals = r.bytes(15 * 4 * u.numNodes)
	u.worlds = r.bytes(16 * 4 * u.numNodes)
	u.parents = r.bytes(4 * u.numNodes)
	u.names = r.bytes(4 * u.numNodes)
	for range r.count(20) {
		u.meshes = append(u.meshes, meshObject{r.u32(), r.u32(), r.u32(), r.u32(), r.u32()})
	}
	if r.err != nil {
		return nil, r.err
	}
	// Then: actors, movers, cameras, lights, level of detail steps and script
	// data, and at the very end the name of the unit's material file.
	if len(b)-r.pos < 16 {
		return nil, errTruncated
	}
	u.material.Value = binary.LittleEndian.Uint64(b[len(b)-16:])
	return u, nil
}

// skin returns the index of a mesh's skin, or -1.
func (u *unitData) skin(m meshObject) int {
	i := int(m.Skin) - len(u.geometries) - 1
	if m.Skin == 0 || i < 0 || i >= len(u.skins) {
		return -1
	}
	return i
}

// drawnMeshes returns the meshes that show the unit. Collision, shadow and other
// helper meshes are left out, unless there is nothing else (ok is false then).
func (u *unitData) drawnMeshes() (meshes []meshObject, ok bool) {
	var visible, all []meshObject
	for _, m := range u.meshes {
		if m.Geometry == 0 || int(m.Geometry) > len(u.geometries) || int(m.Node) >= u.numNodes {
			continue
		}
		if u.geometries[m.Geometry-1].numIndices == 0 {
			continue
		}
		all = append(all, m)
		if m.Flags&meshVisible != 0 {
			visible = append(visible, m)
		}
	}
	if len(visible) > 0 {
		return visible, true
	}
	return all, false
}

var damagedSlot = regexp.MustCompile(`_(dmg|damaged|gibs?)$|destroyed`)

// special tells meshes that aren't part of the unit's usual look by the names of their
// materials: boxes that project a decal, and a damaged or destroyed version of the unit.
func (g *geometry) special() bool {
	for _, slot := range g.materials {
		box := g.numIndices == 3*12 && strings.Contains(slot, "decal")
		if !box && !damagedSlot.MatchString(slot) {
			return false
		}
	}
	return len(g.materials) > 0
}

func convertUnit(d *stingray.DataDir, name stingray.Hash, raw []byte) (main, gpu []byte, err error) {
	u, err := parseUnit(raw)
	if err != nil {
		return nil, nil, err
	}

	var w writer
	var hdr unit.Header
	w.put(hdr) // filled in at the end
	begin := func() uint32 {
		w.align(16)
		return w.len()
	}
	exists := func(typ stingray.Hash) bool {
		return d != nil && len(d.Files[stingray.FileID{Type: typ, Name: name}]) > 0
	}
	if exists(typeBones) {
		hdr.Bones = name
	}
	if exists(typeStateMachine) {
		hdr.StateMachine = name
	}
	var outfit map[stingray.ThinHash]stingray.Hash // material files of the avatar's outfit
	if d != nil {
		if name == Avatar {
			if m, err := u.dress(d); err == nil {
				outfit = m
			}
		} else if hdr.StateMachine.Value == 0 && hdr.Bones.Value != 0 {
			if from, ok := u.animatedBy(d, name); ok {
				hdr.Bones, hdr.StateMachine = from, from
			}
		}
	}
	meshes, visible := u.drawnMeshes()

	// Every mesh gets a layout of its own, also where meshes share a geometry (and its
	// data): the exporter moves the vertices of a layout to where its mesh is.
	var gw writer
	geometries := make([]unit.MeshLayout, len(u.geometries))
	for i := range u.geometries {
		if err := u.geometries[i].convert(&geometries[i], &gw); err != nil {
			return nil, nil, fmt.Errorf("geometry %v: %w", i, err)
		}
	}
	layouts := make([]unit.MeshLayout, len(meshes))
	for i, m := range meshes {
		layouts[i] = geometries[m.Geometry-1]
	}

	// Skeleton maps: one per skinned mesh, since the list of bones each
	// batch uses belongs to the mesh's geometry.
	skeletonMaps := make([]int32, len(meshes))
	var skinned []int
	for i, m := range meshes {
		skeletonMaps[i] = -1
		if u.skin(m) >= 0 {
			skeletonMaps[i] = int32(len(skinned))
			skinned = append(skinned, i)
		}
	}
	if len(skinned) > 0 {
		base := begin()
		hdr.SkeletonMapListOffset = base
		w.u32(uint32(len(skinned)))
		offsets := w.reserve(len(skinned))
		for i, meshIdx := range skinned {
			m := meshes[meshIdx]
			s := &u.skins[u.skin(m)]
			batches := u.geometries[m.Geometry-1].batches
			w.align(16)
			start := w.len()
			w.set(offsets+4*uint32(i), start-base)
			w.u32(uint32(len(s.nodes)))
			fields := w.reserve(3) // matrices, node indices, bone sets
			w.align(16)
			w.set(fields, w.len()-start)
			w.b = append(w.b, s.invBind...)
			w.set(fields+4, w.len()-start)
			for _, n := range s.nodes {
				if int(n) >= u.numNodes {
					return nil, nil, fmt.Errorf("skin uses node %v of %v", n, u.numNodes)
				}
				w.u32(n)
			}
			remap := w.len()
			w.set(fields+8, remap-start)
			w.u32(uint32(len(batches)))
			items := w.reserve(2 * len(batches))
			for j, b := range batches {
				var set []uint32
				if int(b.BoneSet) < len(s.sets) {
					set = s.sets[b.BoneSet]
				}
				w.set(items+8*uint32(j), w.len()-remap)
				w.set(items+8*uint32(j)+4, uint32(len(set)))
				for _, joint := range set {
					if int(joint) >= len(s.nodes) {
						return nil, nil, fmt.Errorf("bone set uses joint %v of %v", joint, len(s.nodes))
					}
					w.u32(joint)
				}
			}
		}
	}

	if u.numNodes > 0 {
		hdr.JointListOffset = begin()
		w.put(unit.JointListHeader{NumJoints: uint32(u.numNodes)})
		for i := range u.numNodes {
			w.b = append(w.b, u.locals[60*i:60*(i+1)]...)
			w.f32(0) // skew
		}
		w.b = append(w.b, u.worlds...)
		w.b = append(w.b, u.parents...)
		w.b = append(w.b, u.names...)
	}

	if len(layouts) > 0 {
		base := begin()
		hdr.MeshLayoutListOffset = base
		w.u32(uint32(len(layouts)))
		offsets := w.reserve(len(layouts))
		for i := range layouts {
			w.align(16)
			w.set(offsets+4*uint32(i), w.len()-base)
			w.put(&layouts[i])
		}
	}

	if len(meshes) > 0 {
		base := begin()
		hdr.MeshInfoListOffset = base
		w.u32(uint32(len(meshes)))
		offsets := w.reserve(len(meshes))
		for _, m := range meshes {
			w.u32(m.Name)
		}
		for i, m := range meshes {
			g := &u.geometries[m.Geometry-1]
			meshType := unit.MeshTypeHD1Hidden
			if visible && g.special() {
				meshType = unit.MeshTypeHD1Special
			} else if visible {
				meshType = unit.MeshTypeHD1Drawn
			}
			mh := unit.MeshHeader{
				AABB:               g.aabb,
				UnkFloat00:         g.radius,
				MeshType:           meshType,
				MeshName:           stingray.ThinHash{Value: m.Name},
				AABBTransformIndex: m.Node,
				TransformIdx:       m.Node,
				SkeletonMapIdx:     skeletonMaps[i],
				LayoutIdx:          int32(i),
				NumMaterials:       uint32(len(g.materials)),
				NumGroups:          uint32(len(g.batches)),
			}
			mh.MaterialOffset = uint32(binary.Size(mh))
			mh.GroupOffset = mh.MaterialOffset + 4*mh.NumMaterials
			w.align(16)
			w.set(offsets+4*uint32(i), w.len()-base)
			w.put(mh)
			for _, slot := range g.materials {
				w.u32(stingray.Sum(slot).Thin().Value)
			}
			for j, b := range g.batches {
				first, count := 3*uint64(b.FirstTriangle), 3*uint64(b.NumTriangles)
				if first+count > uint64(g.numIndices) || int(b.Material) >= len(g.materials) {
					return nil, nil, fmt.Errorf("mesh %v: invalid batch %v", i, b)
				}
				w.put(unit.MeshGroup{
					MaterialIdx: b.Material,
					NumVertices: g.numVertices,
					IndexOffset: uint32(first),
					NumIndices:  uint32(count),
					GroupIdx:    uint32(j),
				})
			}
		}
	}

	var slots []stingray.ThinHash
	seen := make(map[stingray.ThinHash]bool)
	for _, m := range meshes {
		for _, name := range u.geometries[m.Geometry-1].materials {
			if slot := stingray.Sum(name).Thin(); !seen[slot] {
				seen[slot] = true
				slots = append(slots, slot)
			}
		}
	}
	if len(slots) > 0 {
		hdr.MaterialListOffset = begin()
		w.u32(uint32(len(slots)))
		for _, slot := range slots {
			w.u32(slot.Value)
		}
		for _, slot := range slots {
			file := u.material
			if f, ok := outfit[slot]; ok {
				file = f
			}
			w.u64(d.HD1SubMaterial(file, slot).Value)
		}
	}

	hb, err := binary.Append(nil, binary.LittleEndian, hdr)
	if err != nil {
		return nil, nil, err
	}
	copy(w.b, hb)
	return w.b, gw.b, nil
}

// convert writes g's vertices and indices to w and describes them in l.
// Helldivers 1 only has 32-bit floats, which are packed into the formats
// Helldivers 2 uses for normals, colours and bones.
func (g *geometry) convert(l *unit.MeshLayout, w *writer) error {
	type item struct {
		vertexChannel
		srcOffset int
	}
	var items []item
	offset := 0
	for _, c := range g.channels {
		if c.Format > vertexFormatFloat4 || c.Stream != 0 {
			return fmt.Errorf("unsupported vertex channel %v", c)
		}
		items = append(items, item{c, offset})
		offset += 4 * int(c.Format+1)
	}
	if offset != int(g.stride) {
		return fmt.Errorf("vertex channels take %v of %v bytes", offset, g.stride)
	}
	if len(items) > len(l.Items) {
		return errors.New("too many vertex channels")
	}

	for i, it := range items {
		li := unit.MeshLayoutItem{Type: unit.MeshLayoutItemType(it.Type), Layer: it.Layer}
		switch it.Type {
		case 0:
			li.Format = unit.FormatVec3F
		case 1, 2, 3, 7:
			li.Format = unit.FormatVec4F16
		case 4:
			li.Format = unit.FormatVec2F
		case 5:
			li.Format = unit.FormatRGBA8
		case 6:
			li.Format = unit.FormatVec4S8
		default:
			return fmt.Errorf("unknown vertex channel type %v", it.Type)
		}
		l.Items[i] = li
		l.VertexStride += uint32(li.Format.Size())
	}
	l.NumItems = uint32(len(items))
	l.NumVertices = g.numVertices
	l.NumIndices = g.numIndices

	w.align(16)
	l.VertexOffset = w.len()
	for v := range int(g.numVertices) {
		src := g.vertices[v*int(g.stride):]
		for i, it := range items {
			var f [4]float32
			for j := range int(it.Format) + 1 {
				f[j] = math.Float32frombits(binary.LittleEndian.Uint32(src[it.srcOffset+4*j:]))
			}
			switch l.Items[i].Format {
			case unit.FormatVec3F:
				w.f32(f[0])
				w.f32(f[1])
				w.f32(f[2])
			case unit.FormatVec2F:
				w.f32(f[0])
				w.f32(f[1])
			case unit.FormatVec4F16:
				if it.Type == 2 {
					f[3] = 1
				}
				for _, x := range f {
					w.u16(float16.Fromfloat32(x).Bits())
				}
			case unit.FormatRGBA8:
				if it.Format < vertexFormatFloat4 {
					f[3] = 1
				}
				for _, x := range f {
					w.b = append(w.b, uint8(min(max(x, 0), 1)*255+0.5))
				}
			case unit.FormatVec4S8:
				for _, x := range f {
					if x < 0 || x > 255 {
						return fmt.Errorf("invalid bone index %v", x)
					}
					w.b = append(w.b, uint8(x+0.5))
				}
			}
		}
	}
	l.PositionsSize = w.len() - l.VertexOffset

	w.align(16)
	l.IndexOffset = w.len()
	w.b = append(w.b, g.indices...)
	l.IndicesSize = w.len() - l.IndexOffset
	return nil
}
