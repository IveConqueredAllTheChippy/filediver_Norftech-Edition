// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math"
	"sort"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/animation"
	"github.com/xypwn/filediver/stingray/bones"
	"github.com/xypwn/filediver/stingray/unit"
	geometrygroup "github.com/xypwn/filediver/stingray/unit/geometry_group"
)

var typeGeo = stingray.Sum("geometry_group")

// geoProbe prints, for a unit whose meshes live in a geometry group, the group's raw
// per-mesh item bytes and what the raw vertex bone indices point at: for each index
// the nearest node to the vertices using it, to tell node indices from map indices.
func (e *env) geoProbe(u stingray.Hash, info *unit.Info) {
	if info.GeometryGroup.Value == 0 {
		return
	}
	main, err := e.read(info.GeometryGroup, typeGeo)
	if err != nil {
		fmt.Println("  geo:", err)
		return
	}
	gg, err := geometrygroup.LoadGeometryGroup(bytes.NewReader(main))
	if err != nil {
		fmt.Println("  geo:", err)
		return
	}
	gi, ok := gg.MeshInfos[u]
	if !ok {
		fmt.Println("  geo: unit not in group")
		return
	}
	// raw item bytes
	r := bytes.NewReader(main)
	var hdr geometrygroup.GeometryGroupHeader
	binary.Read(r, binary.LittleEndian, &hdr)
	ents := make([]geometrygroup.UnitEntry, hdr.ModelCount)
	binary.Read(r, binary.LittleEndian, &ents)
	offs := make([]uint32, hdr.ModelCount)
	binary.Read(r, binary.LittleEndian, &offs)
	for i, ent := range ents {
		if ent.Unit != u {
			continue
		}
		off := offs[i]
		r.Seek(int64(off), 0)
		var n uint32
		binary.Read(r, binary.LittleEndian, &n)
		r.Seek(int64(off)+4+int64(n)*4, 0)
		ios := make([]uint32, n)
		binary.Read(r, binary.LittleEndian, &ios)
		fmt.Printf("  geo entry unk %v, %d meshes\n", ent.Unk, n)
		for k, io := range ios {
			b := main[off+io : min(int(off+io)+64, len(main))]
			fmt.Printf("    item %d %v: % x\n", k, e.thinName(gi.MeshNames[k]), b)
		}
	}
	gpu, err := e.dd.Read(stingray.NewFileID(info.GeometryGroup, typeGeo), stingray.DataGPU)
	if err != nil {
		fmt.Println("  geo gpu:", err)
		return
	}
	world := make([]mgl32.Vec3, len(info.Bones))
	for i, b := range info.Bones {
		world[i] = b.Matrix.Col(3).Vec3()
	}
	for k, h := range gi.MeshHeaders {
		mi := unit.MeshInfo{Groups: h.Groups, Header: unit.MeshHeader{MeshName: gi.MeshNames[k], SkeletonMapIdx: -1, LayoutIdx: int32(h.MeshLayoutIndex)}, Materials: h.Materials}
		ms, err := unit.LoadMeshes(bytes.NewReader(gpu), info, []unit.MeshInfo{mi}, gg.MeshLayouts, nil, []uint32{0})
		if err != nil {
			fmt.Println("    mesh:", err)
			continue
		}
		m := ms[0]
		if len(m.BoneIndices) == 0 {
			fmt.Printf("    mesh %v: %d verts, no bone indices\n", e.thinName(gi.MeshNames[k]), len(m.Positions))
			continue
		}
		type acc struct {
			n   int
			sum mgl32.Vec3
		}
		use := map[int]*acc{}
		for v, bi := range m.BoneIndices[0] {
			j := 0
			if v < len(m.BoneWeights) {
				w := m.BoneWeights[v]
				for c := 1; c < 4; c++ {
					if w[c] > w[j] {
						j = c
					}
				}
			}
			a := use[int(bi[j])]
			if a == nil {
				a = &acc{}
				use[int(bi[j])] = a
			}
			a.n++
			a.sum = a.sum.Add(m.Positions[v])
		}
		fmt.Printf("    mesh %v: %d verts, %d groups, %d distinct main bone indices\n", e.thinName(gi.MeshNames[k]), len(m.Positions), len(h.Groups), len(use))
		for idx := 0; idx < 256; idx++ {
			a := use[idx]
			if a == nil {
				continue
			}
			c := a.sum.Mul(1 / float32(a.n))
			best, bd := -1, float32(math.MaxFloat32)
			for i, p := range world {
				if d := p.Sub(c).Len(); d < bd {
					best, bd = i, d
				}
			}
			same := "-"
			if idx < len(world) {
				same = fmt.Sprintf("%.3f", world[idx].Sub(c).Len())
			}
			fmt.Printf("      idx %3d: %5d verts, centre %.3v, nearest node %3d %-24s (%.3f), node idx dist %s\n", idx, a.n, c, best, e.thinName(info.Bones[best].NameHash), bd, same)
		}
	}
}

// guessNodes guesses, for each raw vertex bone index, the node it skins to: the node
// with a .bones entry whose bone segment (node to its nearest child) lies closest, on
// average, to the vertices that index mainly weights. positions must be in unit space.
func guessNodes(info *unit.Info, boneMap map[stingray.ThinHash]uint8, pos []mgl32.Vec3, idx [][4]uint8, wts [][4]float32) map[int]int {
	world := make([]mgl32.Vec3, len(info.Bones))
	for i, b := range info.Bones {
		world[i] = b.Matrix.Col(3).Vec3()
	}
	children := make([][]int, len(info.Bones))
	for i, b := range info.Bones {
		if p := int(b.ParentIndex); i > 0 && p >= 0 && p < len(info.Bones) && p != i {
			children[p] = append(children[p], i)
		}
	}
	var cands []int
	for i, b := range info.Bones {
		if _, ok := boneMap[b.NameHash]; ok {
			cands = append(cands, i)
		}
	}
	segDist := func(p, a, b mgl32.Vec3) float32 {
		ab := b.Sub(a)
		l := ab.Dot(ab)
		if l < 1e-10 {
			return p.Sub(a).Len()
		}
		t := max(0, min(1, p.Sub(a).Dot(ab)/l))
		return p.Sub(a.Add(ab.Mul(t))).Len()
	}
	nodeDist := func(n int, p mgl32.Vec3) float32 {
		d := p.Sub(world[n]).Len()
		for _, c := range children[n] {
			d = min(d, segDist(p, world[n], world[c]))
		}
		return d
	}
	verts := map[int][]int{}
	for v, bi := range idx {
		j := 0
		if v < len(wts) {
			for c := 1; c < 4; c++ {
				if wts[v][c] > wts[v][j] {
					j = c
				}
			}
		}
		verts[int(bi[j])] = append(verts[int(bi[j])], v)
	}
	out := map[int]int{}
	for raw, vs := range verts {
		best, bd := -1, float32(math.MaxFloat32)
		for _, n := range cands {
			var s float32
			for _, v := range vs {
				s += nodeDist(n, pos[v])
			}
			if s < bd {
				best, bd = n, s
			}
		}
		out[raw] = best
	}
	return out
}

// guessCheck tries guessNodes on a unit that has its own skeleton maps and counts how
// often the guess matches the real map, per mesh.
func (e *env) guessCheck(u stingray.Hash, l *loaded) {
	info := l.info
	if len(info.SkeletonMaps) == 0 || len(info.MeshInfos) == 0 {
		return
	}
	gpu, err := e.dd.Read(stingray.NewFileID(u, typeUnit), stingray.DataGPU)
	layouts := info.MeshLayouts
	var gi geometrygroup.MeshInfo
	geo := false
	if err != nil && info.GeometryGroup.Value != 0 {
		main, err2 := e.read(info.GeometryGroup, typeGeo)
		if err2 != nil {
			fmt.Println("  guess: geo", err2)
			return
		}
		gg, err2 := geometrygroup.LoadGeometryGroup(bytes.NewReader(main))
		if err2 != nil {
			fmt.Println("  guess: geo", err2)
			return
		}
		gi, geo = gg.MeshInfos[u]
		layouts = gg.MeshLayouts
		gpu, err = e.dd.Read(stingray.NewFileID(info.GeometryGroup, typeGeo), stingray.DataGPU)
	}
	if err != nil {
		fmt.Println("  guess: gpu", err)
		return
	}
	for k, mi := range info.MeshInfos {
		sm := int(mi.Header.SkeletonMapIdx)
		if sm < 0 || sm >= len(info.SkeletonMaps) {
			continue
		}
		raw := mi
		raw.Header.SkeletonMapIdx = -1
		if geo {
			found := false
			for j, n := range gi.MeshNames {
				if n == mi.Header.MeshName {
					h := gi.MeshHeaders[j]
					raw.Groups, raw.Materials, raw.Header.LayoutIdx = h.Groups, h.Materials, int32(h.MeshLayoutIndex)
					found = true
				}
			}
			if !found {
				continue
			}
		}
		if raw.Header.LayoutIdx < 0 {
			continue
		}
		ms, err := unit.LoadMeshes(bytes.NewReader(gpu), info, []unit.MeshInfo{raw}, layouts, nil, []uint32{0})
		if err != nil || len(ms[0].BoneIndices) == 0 {
			continue
		}
		m := ms[0]
		node := info.Bones[mi.Header.TransformIdx].Matrix
		pos := make([]mgl32.Vec3, len(m.Positions))
		for i, p := range m.Positions {
			pos[i] = node.Mul4x1(mgl32.Vec3(p).Vec4(1)).Vec3()
		}
		p3 := make([][3]float32, len(pos))
		for i := range pos {
			p3[i] = pos[i]
		}
		g8 := unit.GuessSkinNodes(info, l.boneMap, p3, m.BoneIndices[0], m.BoneWeights)
		g := map[int]int{}
		for r, n := range g8 {
			g[int(r)] = n
		}
		smap := info.SkeletonMaps[sm]
		ok, bad := 0, 0
		for r, n := range g {
			if len(smap.RemapList) == 0 || r >= len(smap.RemapList[0]) {
				continue
			}
			truth := int(smap.BoneIndices[smap.RemapList[0][r]])
			if truth == n {
				ok++
			} else {
				bad++
				if bad <= 4 {
					fmt.Printf("      raw %d: guess %s, real %s\n", r, e.thinName(info.Bones[n].NameHash), e.thinName(info.Bones[truth].NameHash))
				}
			}
		}
		fmt.Printf("    guess mesh %d %v: %d of %d indices right (%d groups)\n", k, e.thinName(mi.Header.MeshName), ok, ok+bad, len(mi.Groups))
	}
}

// borrowCheck scores, for a unit without skeleton maps, every skeleton map of the other
// units in its geometry group: how close the vertices of each raw index lie to the node
// that map names. A shared body rig could give an exact remap.
func (e *env) borrowCheck(u stingray.Hash, l *loaded) {
	info := l.info
	if len(info.SkeletonMaps) != 0 || info.GeometryGroup.Value == 0 {
		return
	}
	main, err := e.read(info.GeometryGroup, typeGeo)
	if err != nil {
		return
	}
	gg, err := geometrygroup.LoadGeometryGroup(bytes.NewReader(main))
	if err != nil {
		return
	}
	gpu, err := e.dd.Read(stingray.NewFileID(info.GeometryGroup, typeGeo), stingray.DataGPU)
	if err != nil {
		return
	}
	gi := gg.MeshInfos[u]
	byName := map[stingray.ThinHash]int{}
	for i, b := range info.Bones {
		byName[b.NameHash] = i
	}
	for k, h := range gi.MeshHeaders {
		mi := unit.MeshInfo{Groups: h.Groups, Header: unit.MeshHeader{MeshName: gi.MeshNames[k], SkeletonMapIdx: -1, LayoutIdx: int32(h.MeshLayoutIndex)}, Materials: h.Materials}
		ms, err := unit.LoadMeshes(bytes.NewReader(gpu), info, []unit.MeshInfo{mi}, gg.MeshLayouts, nil, []uint32{0})
		if err != nil || len(ms[0].BoneIndices) == 0 {
			continue
		}
		m := ms[0]
		pos := make([]mgl32.Vec3, len(m.Positions))
		for i, p := range m.Positions {
			pos[i] = mgl32.Vec3(p)
		}
		maxRaw := 0
		for _, bi := range m.BoneIndices[0] {
			for _, b := range bi {
				maxRaw = max(maxRaw, int(b))
			}
		}
		score := func(assign func(raw int) int) (float64, int) {
			var s float64
			n, miss := 0, 0
			for v, bi := range m.BoneIndices[0] {
				j := 0
				for c := 1; c < 4; c++ {
					if v < len(m.BoneWeights) && m.BoneWeights[v][c] > m.BoneWeights[v][j] {
						j = c
					}
				}
				node := assign(int(bi[j]))
				if node < 0 {
					miss++
					continue
				}
				s += float64(pos[v].Sub(info.Bones[node].Matrix.Col(3).Vec3()).Len())
				n++
			}
			if n == 0 {
				return math.Inf(1), miss
			}
			return s / float64(n), miss
		}
		g := guessNodes(info, l.boneMap, pos, m.BoneIndices[0], m.BoneWeights)
		gs, _ := score(func(r int) int {
			if n, ok := g[r]; ok {
				return n
			}
			return -1
		})
		fmt.Printf("  borrow mesh %v (max raw %d): guess mean %.4f\n", e.thinName(gi.MeshNames[k]), maxRaw, gs)
		type res struct {
			who  string
			mesh string
			s    float64
			miss int
		}
		var all []res
		for other := range gg.MeshInfos {
			if other == u {
				continue
			}
			ob, err := e.read(other, typeUnit)
			if err != nil {
				continue
			}
			oi, err := unit.LoadInfo(bytes.NewReader(ob))
			if err != nil || len(oi.SkeletonMaps) == 0 {
				continue
			}
			for _, omi := range oi.MeshInfos {
				si := int(omi.Header.SkeletonMapIdx)
				if si < 0 || si >= len(oi.SkeletonMaps) {
					continue
				}
				sm := oi.SkeletonMaps[si]
				if len(sm.RemapList) == 0 || len(sm.RemapList[0]) <= maxRaw {
					continue
				}
				s, miss := score(func(r int) int {
					ri := sm.RemapList[0][r]
					if int(ri) >= len(sm.BoneIndices) {
						return -1
					}
					on := int(sm.BoneIndices[ri])
					if on >= len(oi.Bones) {
						return -1
					}
					if n, ok := byName[oi.Bones[on].NameHash]; ok {
						return n
					}
					return -1
				})
				all = append(all, res{e.name(other), e.thinName(omi.Header.MeshName), s, miss})
			}
		}
		sort.Slice(all, func(a, b int) bool { return all[a].s < all[b].s })
		for i := range min(6, len(all)) {
			fmt.Printf("    %.4f miss %d  %s %s\n", all[i].s, all[i].miss, all[i].who, all[i].mesh)
		}
	}
}

// rawCheck prints, for each mesh with a skeleton map, every raw bone index of every group:
// how many vertices lean on it (weight over 0.5), where they sit, the node the map gives it
// and how far that node's rest position is from them.
func (e *env) rawCheck(u stingray.Hash, l *loaded) {
	info := l.info
	gpu, err := e.dd.Read(stingray.NewFileID(u, typeUnit), stingray.DataGPU)
	if err != nil {
		return
	}
	for k, mi := range info.MeshInfos {
		sm := int(mi.Header.SkeletonMapIdx)
		if sm < 0 || sm >= len(info.SkeletonMaps) || mi.Header.LayoutIdx < 0 {
			continue
		}
		raw := mi
		raw.Header.SkeletonMapIdx = -1
		ms, err := unit.LoadMeshes(bytes.NewReader(gpu), info, []unit.MeshInfo{raw}, info.MeshLayouts, nil, []uint32{0})
		if err != nil || len(ms[0].BoneIndices) == 0 {
			continue
		}
		m := ms[0]
		node := info.Bones[mi.Header.TransformIdx].Matrix
		smap := info.SkeletonMaps[sm]
		fmt.Printf("    raw mesh %d %v map %d: %d vertices, %d groups\n", k, e.thinName(mi.Header.MeshName), sm, len(m.Positions), len(mi.Groups))
		for gi, g := range mi.Groups {
			type acc struct {
				n   int
				sum mgl32.Vec3
			}
			by := map[int]*acc{}
			for v := g.VertexOffset; v < g.VertexOffset+g.NumVertices && int(v) < len(m.Positions); v++ {
				for c := range 4 {
					if m.BoneWeights[v][c] < 0.5 {
						continue
					}
					r := int(m.BoneIndices[0][v][c])
					if by[r] == nil {
						by[r] = &acc{}
					}
					by[r].n++
					by[r].sum = by[r].sum.Add(node.Mul4x1(mgl32.Vec3(m.Positions[v]).Vec4(1)).Vec3())
				}
			}
			keys := make([]int, 0, len(by))
			for r := range by {
				keys = append(keys, r)
			}
			sort.Ints(keys)
			for _, r := range keys {
				a := by[r]
				c := a.sum.Mul(1 / float32(a.n))
				name, dist := "out of remap", float32(-1)
				if gi < len(smap.RemapList) && r < len(smap.RemapList[gi]) {
					ni := int(smap.BoneIndices[smap.RemapList[gi][r]])
					name = e.thinName(info.Bones[ni].NameHash)
					dist = info.Bones[ni].Matrix.Col(3).Vec3().Sub(c).Len()
				}
				asNode := ""
				if r < len(info.Bones) {
					asNode = fmt.Sprintf("; as node %s %.2f away", e.thinName(info.Bones[r].NameHash), info.Bones[r].Matrix.Col(3).Vec3().Sub(c).Len())
				}
				fmt.Printf("      group %d raw %d: %d verts at %.2v -> %s (%.2f away)%s\n", gi, r, a.n, c, name, dist, asNode)
			}
		}
	}
}

// bonesSearch tries every .bones file with as many entries as the clip has tracks and
// counts, by bone name, how many first keys fit the unit's rest pose: a clip made for an
// older or sibling skeleton fits that one best.
func (e *env) bonesSearch(l *loaded, a *animation.Animation) {
	byName := map[stingray.ThinHash]int{}
	for i, b := range l.info.Bones {
		byName[b.NameHash] = i
	}
	type cand struct {
		h          stingray.Hash
		fit, named int
	}
	var cs []cand
	for id := range e.dd.Files {
		if id.Type != typeBones {
			continue
		}
		bb, err := e.read(id.Name, typeBones)
		if err != nil {
			continue
		}
		b, err := bones.LoadBones(bytes.NewReader(bb))
		if err != nil || len(b.Hashes) != len(a.Header.InitialTransforms) {
			continue
		}
		c := cand{h: id.Name}
		for i, t := range a.Header.InitialTransforms {
			ni, ok := byName[b.Hashes[i]]
			if !ok {
				continue
			}
			c.named++
			rest := l.info.Bones[ni].Transform
			if t.Position().Sub(rest.Translation).Len() < 0.02 && angle(t.Rotation(), mgl32.Mat4ToQuat(rest.Rotation.Mat4())) < 2 {
				c.fit++
			}
		}
		cs = append(cs, c)
	}
	// Track order alone: each track's first key position against every .bones entry's rest
	// position under its parent. Shows whether the clip was made for this skeleton in
	// another order.
	{
		uniq, amb, none := 0, 0, 0
		var lines []string
		for i, t := range a.Header.InitialTransforms {
			var hits []int
			for bi, h := range l.bones.Hashes {
				ni, ok := byName[h]
				if !ok {
					continue
				}
				if t.Position().Sub(l.info.Bones[ni].Transform.Translation).Len() < 0.005 {
					hits = append(hits, bi)
				}
			}
			switch {
			case len(hits) == 1:
				uniq++
				if hits[0] != i && len(lines) < 25 {
					lines = append(lines, fmt.Sprintf("    track %d (%s) fits %d %s", i, l.bones.NameMap[l.bones.Hashes[i]], hits[0], l.bones.NameMap[l.bones.Hashes[hits[0]]]))
				}
			case len(hits) > 1:
				amb++
			default:
				none++
			}
		}
		fmt.Printf("  by position: %d tracks fit one .bones entry, %d several, %d none\n", uniq, amb, none)
		for _, s := range lines {
			fmt.Println(s)
		}
	}
	sort.Slice(cs, func(i, j int) bool { return cs[i].fit > cs[j].fit })
	for i, c := range cs {
		if i >= 6 {
			break
		}
		fmt.Printf("  bones candidate %v: %d of %d tracks fit (%d named as unit nodes)\n", e.name(c.h), c.fit, len(a.Header.InitialTransforms), c.named)
	}
}
