// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package scene

import (
	"bytes"
	"fmt"
	"image"
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/qmuntal/gltf"
	"github.com/qmuntal/gltf/modeler"
	"github.com/xypwn/filediver/dds"
	extr_material "github.com/xypwn/filediver/extractor/material"
	extr_texture "github.com/xypwn/filediver/extractor/texture"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/unit"
	"github.com/xypwn/filediver/stingray/unit/material"
)

// Decals (FORK.md 159). A level places blood, scorch marks, dirt and signs as a box that
// throws a picture along its own y onto what is inside it. A model file has no such thing, so
// the exporter cuts the surfaces in the box out as a thin sheet just above them and puts the
// picture on that.

type decal struct {
	info  *unit.Info
	swaps map[stingray.ThinHash]stingray.Hash
	in    place // its node; where the box is
	name  string
}

const (
	decalPixels = 512
	decalLift   = 0.004 // metres above the surface
	// surfaces turned further away from the picture than this only get a smear
	decalLeastFacing = 0.1
	maxDecalCorners  = 600000
)

// layDecals makes the sheets of all decals. A box over nothing, as when a prefab is only
// signs, gets a flat sheet in its middle.
func (b *builder) layDecals(root place) {
	if len(b.decals) == 0 {
		return
	}
	b.ctx.Statusf("Laying %v decals", len(b.decals))
	surfaces := map[*model][]surface{}
	materials := map[stingray.Hash]*uint32{}
	for _, d := range b.decals {
		if b.ctx.Ctx().Err() != nil {
			return
		}
		mat, ok := b.decalMaterial(d, materials)
		if !ok {
			continue
		}
		toBox := d.in.world.Inv()
		if math.IsNaN(float64(toBox[0])) {
			continue
		}
		var sheet sheet
		mid := d.in.world.Mul4x1(mgl32.Vec4{0, 0, 0, 1}).Vec3()
		reach := float32(0)
		for i := range 8 {
			corner := mgl32.Vec3{float32(i&1) - 0.5, float32(i>>1&1) - 0.5, float32(i>>2&1) - 0.5}
			reach = max(reach, d.in.world.Mul4x1(corner.Vec4(1)).Vec3().Sub(mid).Len())
		}
		for _, p := range b.placed {
			parts, ok := surfaces[p.model]
			if !ok {
				parts = b.surfacesOf(p.model)
				surfaces[p.model] = parts
			}
			for i := range parts {
				s := &parts[i]
				center := p.matrix.Mul4x1(s.center.Vec4(1)).Vec3()
				if center.Sub(mid).Len() > reach+s.radius*largestScale(p.matrix) {
					continue
				}
				sheet.cut(s, p.matrix, toBox)
			}
		}
		if len(sheet.positions) == 0 {
			sheet.flat(d.in.world)
		}
		b.addSheet(&sheet, d, mat)
	}
}

func largestScale(m mgl32.Mat4) float32 {
	return max(m.Col(0).Vec3().Len(), m.Col(1).Vec3().Len(), m.Col(2).Vec3().Len())
}

// surface is the triangles of one primitive of a model.
type surface struct {
	positions [][3]float32
	indices   []uint32
	center    mgl32.Vec3
	radius    float32
}

func (b *builder) surfacesOf(m *model) []surface {
	var out []surface
	for _, part := range m.meshes {
		for _, p := range b.doc.Meshes[part.mesh].Primitives {
			if p.Indices == nil || p.Material != nil && b.doc.Materials[*p.Material].AlphaMode == gltf.AlphaBlend {
				continue
			}
			positions, err := modeler.ReadPosition(b.doc, b.doc.Accessors[p.Attributes[gltf.POSITION]], nil)
			if err != nil {
				continue
			}
			indices, err := modeler.ReadIndices(b.doc, b.doc.Accessors[*p.Indices], nil)
			if err != nil {
				continue
			}
			s := surface{positions: positions, indices: indices}
			lo, hi := mgl32.Vec3{math.MaxFloat32, math.MaxFloat32, math.MaxFloat32}, mgl32.Vec3{-math.MaxFloat32, -math.MaxFloat32, -math.MaxFloat32}
			moved := map[uint32]bool{}
			for _, i := range indices {
				if int(i) >= len(positions) || moved[i] {
					continue
				}
				moved[i] = true
				if part.matrix != mgl32.Ident4() {
					positions[i] = part.matrix.Mul4x1(mgl32.Vec3(positions[i]).Vec4(1)).Vec3()
				}
				for k, v := range positions[i] {
					lo[k], hi[k] = min(lo[k], v), max(hi[k], v)
				}
			}
			if len(moved) != 0 {
				s.center, s.radius = lo.Add(hi).Mul(0.5), hi.Sub(lo).Len()/2
				out = append(out, s)
			}
		}
	}
	return out
}

// sheet is a decal's mesh in the scene.
type sheet struct {
	positions, normals [][3]float32
	uvs                [][2]float32
}

// The box in glTF axes: its picture's axis, the game's y, is -z here, and its top, the
// game's z, is y.
func decalUV(p mgl32.Vec3) [2]float32 { return [2]float32{p[0] + 0.5, 0.5 - p[1]} }

// cut adds the parts of a surface that are in the box.
func (s *sheet) cut(from *surface, world, toBox mgl32.Mat4) {
	toLocal := toBox.Mul4(world)
	toWorld := toBox.Inv()
	throws := toWorld.Mul4x1(mgl32.Vec4{0, 0, -1, 0}).Vec3().Normalize() // the way the picture goes
	mirrored := world.Mat3().Det() < 0
	var polygon, next []mgl32.Vec3
	for i := 0; i+2 < len(from.indices); i += 3 {
		if len(s.positions) > maxDecalCorners {
			return
		}
		polygon = polygon[:0]
		var out [6]int // corners beyond each side of the box
		for _, v := range from.indices[i : i+3] {
			if int(v) >= len(from.positions) {
				break
			}
			p := toLocal.Mul4x1(mgl32.Vec3(from.positions[v]).Vec4(1)).Vec3()
			for k := range 3 {
				if p[k] < -0.5 {
					out[k]++
				}
				if p[k] > 0.5 {
					out[3+k]++
				}
			}
			polygon = append(polygon, p)
		}
		if len(polygon) < 3 || max(out[0], out[1], out[2], out[3], out[4], out[5]) == 3 {
			continue
		}
		w := [3]mgl32.Vec3{}
		for k := range w {
			w[k] = toWorld.Mul4x1(polygon[k].Vec4(1)).Vec3()
		}
		normal := w[1].Sub(w[0]).Cross(w[2].Sub(w[0]))
		if mirrored {
			normal = normal.Mul(-1)
		}
		if normal.Len() < 1e-12 {
			continue
		}
		normal = normal.Normalize()
		if normal.Dot(throws) > -decalLeastFacing {
			continue
		}
		for axis := range 3 {
			for _, side := range [2]float32{-1, 1} {
				next = next[:0]
				for k, a := range polygon {
					c := polygon[(k+1)%len(polygon)]
					da, dc := 0.5-side*a[axis], 0.5-side*c[axis]
					if da >= 0 {
						next = append(next, a)
					}
					if da >= 0 != (dc >= 0) {
						next = append(next, a.Add(c.Sub(a).Mul(da/(da-dc))))
					}
				}
				polygon, next = next, polygon
			}
		}
		if len(polygon) < 3 {
			continue
		}
		for k := 1; k+1 < len(polygon); k++ {
			corners := [3]mgl32.Vec3{polygon[0], polygon[k], polygon[k+1]}
			if mirrored {
				corners[1], corners[2] = corners[2], corners[1]
			}
			for _, p := range corners {
				s.add(toWorld.Mul4x1(p.Vec4(1)).Vec3().Add(normal.Mul(decalLift)), normal, decalUV(p))
			}
		}
	}
}

func (s *sheet) add(p, n mgl32.Vec3, uv [2]float32) {
	s.positions, s.normals, s.uvs = append(s.positions, p), append(s.normals, n), append(s.uvs, uv)
}

// flat is the picture on its own in the middle of the box.
func (s *sheet) flat(world mgl32.Mat4) {
	normal := world.Mul4x1(mgl32.Vec4{0, 0, 1, 0}).Vec3().Normalize()
	corners := [4]mgl32.Vec3{{-0.5, -0.5, 0}, {0.5, -0.5, 0}, {0.5, 0.5, 0}, {-0.5, 0.5, 0}}
	order := [6]int{0, 1, 2, 0, 2, 3}
	if world.Mat3().Det() < 0 {
		order = [6]int{0, 2, 1, 0, 3, 2}
	}
	for _, i := range order {
		s.add(world.Mul4x1(corners[i].Vec4(1)).Vec3(), normal, decalUV(corners[i]))
	}
}

// addSheet puts a sheet under the decal's node, in the node's own space.
func (b *builder) addSheet(s *sheet, d decal, mat uint32) {
	back := d.in.world.Inv()
	turn := d.in.world.Mat3().Transpose() // normals: the inverse transpose of back
	indices := make([]uint32, len(s.positions))
	for i := range s.positions {
		indices[i] = uint32(i)
		s.positions[i] = back.Mul4x1(mgl32.Vec3(s.positions[i]).Vec4(1)).Vec3()
		n := turn.Mul3x1(s.normals[i])
		if l := n.Len(); l > 0 {
			n = n.Mul(1 / l)
		}
		s.normals[i] = n
	}
	if back.Mat3().Det() < 0 {
		for i := 0; i+2 < len(indices); i += 3 {
			indices[i+1], indices[i+2] = indices[i+2], indices[i+1]
		}
	}
	doc := b.doc
	doc.Meshes = append(doc.Meshes, &gltf.Mesh{Primitives: []*gltf.Primitive{{
		Indices: gltf.Index(modeler.WriteIndices(doc, indices)),
		Attributes: gltf.Attribute{
			gltf.POSITION:   modeler.WritePosition(doc, s.positions),
			gltf.NORMAL:     modeler.WriteNormal(doc, s.normals),
			gltf.TEXCOORD_0: modeler.WriteTextureCoord(doc, s.uvs),
		},
		Material: gltf.Index(mat),
	}}})
	doc.Nodes = append(doc.Nodes, &gltf.Node{Name: d.name + " (decal)", Mesh: gltf.Index(uint32(len(doc.Meshes) - 1))})
	doc.Nodes[d.in.node].Children = append(doc.Nodes[d.in.node].Children, uint32(len(doc.Nodes)-1))
}

// decalMaterial makes the picture of a decal once per material.
func (b *builder) decalMaterial(d decal, made map[stingray.Hash]*uint32) (uint32, bool) {
	name := decalMaterialOf(d.info.Materials, d.swaps)
	if idx, ok := made[name]; ok {
		if idx == nil {
			return 0, false
		}
		return *idx, true
	}
	made[name] = nil
	id := stingray.NewFileID(name, stingray.Sum("material"))
	data, err := b.read(name, id.Type)
	if err != nil {
		b.lost(id, err)
		return 0, false
	}
	file, err := material.LoadMain(bytes.NewReader(data))
	if err != nil {
		b.lost(id, err)
		return 0, false
	}
	look, ok := material.DecalLookOf(file)
	if !ok {
		return 0, false
	}
	color, normal, roughness, err := b.decalPicture(look)
	if err != nil {
		b.lost(id, err)
		return 0, false
	}
	title := b.ctx.LookupHash(name)
	opts := *b.opts
	opts.Jpeg = false // it has holes
	c, err := extr_material.WritePicture(b.doc, title+" decal", color, &opts)
	if err != nil {
		b.lost(id, err)
		return 0, false
	}
	mat := &gltf.Material{
		Name:      title,
		AlphaMode: gltf.AlphaBlend,
		PBRMetallicRoughness: &gltf.PBRMetallicRoughness{
			BaseColorTexture: &gltf.TextureInfo{Index: c},
			MetallicFactor:   gltf.Float(0),
			RoughnessFactor:  gltf.Float(roughness),
		},
	}
	if normal != nil {
		if n, err := extr_material.WritePicture(b.doc, title+" decal normal", normal, b.opts); err == nil {
			mat.NormalTexture = &gltf.NormalTexture{Index: gltf.Index(n)}
		}
	}
	b.doc.Materials = append(b.doc.Materials, mat)
	made[name] = gltf.Index(uint32(len(b.doc.Materials) - 1))
	return *made[name], true
}

// picture is a texture to read with smoothing.
type picture struct {
	img  *image.NRGBA
	wrap bool
}

func (b *builder) picture(name stingray.Hash, wrap bool) (*picture, error) {
	if name.Value == 0 {
		return nil, nil
	}
	data, err := extr_texture.ExtractDDSData(b.ctx, b.ctx.OverrideAsset(stingray.NewFileID(name, stingray.Sum("texture"))))
	if err != nil {
		return nil, fmt.Errorf("texture %v: %w", b.ctx.LookupHash(name), err)
	}
	tex, err := dds.Decode(bytes.NewReader(data), false)
	if err != nil {
		return nil, fmt.Errorf("texture %v: %w", b.ctx.LookupHash(name), err)
	}
	img, ok := tex.Image.(*image.NRGBA)
	if !ok {
		r := tex.Bounds()
		img = image.NewNRGBA(image.Rect(0, 0, r.Dx(), r.Dy()))
		for y := range r.Dy() {
			for x := range r.Dx() {
				img.Set(x, y, tex.At(r.Min.X+x, r.Min.Y+y))
			}
		}
	}
	return &picture{img, wrap}, nil
}

func (p *picture) at(u, v float64) (c [4]float64) {
	w, h := p.img.Rect.Dx(), p.img.Rect.Dy()
	x, y := u*float64(w)-0.5, v*float64(h)-0.5
	x0, y0 := math.Floor(x), math.Floor(y)
	fx, fy := x-x0, y-y0
	fit := func(i float64, n int) int {
		if p.wrap {
			return ((int(i) % n) + n) % n
		}
		return min(max(int(i), 0), n-1)
	}
	for i, share := range [4]float64{(1 - fx) * (1 - fy), fx * (1 - fy), (1 - fx) * fy, fx * fy} {
		o := p.img.PixOffset(fit(x0+float64(i&1), w), fit(y0+float64(i>>1), h))
		for k := range c {
			c[k] += share * float64(p.img.Pix[o+k]) / 255
		}
	}
	return c
}

// decalPicture works out a decal's look as its shader does (docs in decal_look.go), without
// what depends on the surface: the fading by angle.
func (b *builder) decalPicture(l material.DecalLook) (color, normal *image.NRGBA, roughness float32, err error) {
	colors, err := b.picture(l.Color, !l.Blood)
	if err != nil {
		return nil, nil, 0, err
	}
	bumps, err := b.picture(l.Normal, true)
	if err != nil {
		return nil, nil, 0, err
	}
	shape, err := b.picture(l.Opacity, !l.Blood)
	if err != nil {
		return nil, nil, 0, err
	}
	if colors == nil {
		return nil, nil, 0, fmt.Errorf("it only changes the relief of the surface")
	}
	sat := func(x float64) float64 { return min(max(x, 0), 1) }
	b8 := func(x float64) uint8 { return uint8(sat(x)*255 + 0.5) }
	rect := image.Rect(0, 0, decalPixels, decalPixels)
	color = image.NewNRGBA(rect)
	if bumps != nil && !l.Blood {
		normal = image.NewNRGBA(rect)
	}
	roughness = l.Strength[3]
	if roughness < 0 {
		roughness = 0.8
	}
	if l.Blood {
		roughness = 0.35 + 0.5*l.BloodB[2]
	}
	for y := range decalPixels {
		for x := range decalPixels {
			u, v := (float64(x)+0.5)/decalPixels, (float64(y)+0.5)/decalPixels
			pu, pv := u*float64(l.UV[0])+float64(l.UV[2]), v*float64(l.UV[1])+float64(l.UV[3])
			var c [4]float64
			if l.Blood {
				if shape == nil {
					break
				}
				field := shape.at(u, v)
				var fine [4]float64
				if bumps != nil {
					fine = bumps.at(u*float64(l.BloodB[0]), v*float64(l.BloodB[0]))
				}
				a := sat((field[0] - float64(l.BloodA[0])) * 20)
				thin := 1 - sat((field[0]-float64(l.BloodA[1]))/max(1-float64(l.BloodA[1]), 1e-3))
				a *= 1 + thin*float64(l.BloodA[3])*(float64(l.BloodA[2])-1)
				c = colors.at((fine[1]-0.5)*2, field[1]*0.5+0.25)
				for k := range 3 {
					c[k] = math.Pow(c[k], 1+0.33*float64(l.BloodB[2]))
				}
				c[3] = a
			} else {
				c = colors.at(pu, pv)
				switch {
				case l.Alpha == 1:
					c = [4]float64{1, 1, 1, c[0]}
				case l.Alpha == 2 && shape != nil:
					c[3] = shape.at(pu, pv)[0]
				}
				if l.Grey {
					grey := math.Sqrt(0.212*c[0]*c[0] + 0.715*c[1]*c[1] + 0.072*c[2]*c[2])
					c[0], c[1], c[2] = grey, grey, grey
				}
			}
			c[3] *= float64(l.Strength[0])
			o := color.PixOffset(x, y)
			for k := range c {
				color.Pix[o+k] = b8(c[k])
			}
			if normal != nil {
				n := bumps.at(pu, pv)
				nx, ny := (n[0]*2-1)*float64(l.Strength[1]), (n[1]*2-1)*float64(l.Strength[1])
				nz := math.Sqrt(max(1-nx*nx-ny*ny, 0))
				copy(normal.Pix[o:], []uint8{b8(nx/2 + 0.5), b8(ny/2 + 0.5), b8(nz/2 + 0.5), 255})
			}
		}
	}
	return color, normal, roughness, nil
}

// decalMaterialOf picks the material of a decal box: the one the level gave it, whose slot the
// box need not list, or else its own.
func decalMaterialOf(own, swaps map[stingray.ThinHash]stingray.Hash) stingray.Hash {
	least := func(m map[stingray.ThinHash]stingray.Hash, use func(stingray.ThinHash) bool) (name stingray.Hash) {
		best := uint32(math.MaxUint32)
		for slot, mat := range m {
			if use(slot) && mat.Value != 0 && (name.Value == 0 || slot.Value < best) {
				name, best = mat, slot.Value
			}
		}
		return name
	}
	listed := func(slot stingray.ThinHash) bool { _, ok := own[slot]; return ok }
	all := func(stingray.ThinHash) bool { return true }
	for _, name := range []stingray.Hash{least(swaps, listed), least(swaps, all), least(own, all)} {
		if name.Value != 0 {
			return name
		}
	}
	return stingray.Hash{}
}
