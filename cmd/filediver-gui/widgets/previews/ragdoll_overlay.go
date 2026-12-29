// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package previews

import (
	"errors"
	"fmt"

	"github.com/AllenDang/cimgui-go/imgui"
	"github.com/go-gl/mathgl/mgl32"

	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/ragdoll"
)

// ragdollOverlay draws the unit's ragdoll bodies over the preview, on the bones they move
// (FORK.md 174).
type ragdollOverlay struct {
	show   bool
	loaded stingray.FileID // the unit the rest belongs to
	bodies []ragdollBody
	err    error
}

type ragdollBody struct {
	bone  stingray.ThinHash
	local mgl32.Mat4 // body in the bone's space
	label string
	verts []mgl32.Vec3
	edges [][2]uint32
	color uint32
}

// load reads the ragdoll of the unit shown, once.
func (o *ragdollOverlay) load(pv *UnitPreviewState) {
	if o.loaded == pv.rootHash {
		return
	}
	*o = ragdollOverlay{show: o.show, loaded: pv.rootHash}
	if pv.getResource == nil || pv.animation == nil || len(pv.animation.skeleton) == 0 {
		o.err = errors.New("the unit has no skeleton")
		return
	}
	data, ok, err := pv.getResource(stingray.NewFileID(pv.rootHash.Name, stingray.Sum("ragdoll_profile")), stingray.DataMain)
	if err != nil || !ok {
		o.err = errors.New("this unit has no ragdoll")
		return
	}
	r, err := ragdoll.Load(data)
	if r == nil {
		o.err = err
		return
	}
	rest := map[stingray.ThinHash]mgl32.Mat4{}
	for _, b := range pv.animation.skeleton {
		rest[b.NameHash] = b.Matrix
	}
	colors := [...]imgui.Vec4{
		imgui.NewVec4(0.35, 0.75, 1, 0.9), imgui.NewVec4(1, 0.7, 0.25, 0.9),
		imgui.NewVec4(0.5, 1, 0.5, 0.9), imgui.NewVec4(1, 0.5, 0.8, 0.9),
	}
	for i, b := range r.Bodies {
		m, ok := rest[b.Bone]
		if !ok {
			continue
		}
		rb := ragdollBody{
			bone: b.Bone, local: m.Inv().Mul4(b.Pose), color: imgui.ColorU32Vec4(colors[i%len(colors)]),
			label: fmt.Sprintf("%v %.0f kg", pv.lookupThinHash(b.Bone), b.Mass),
		}
		for k := range b.Solids {
			s := &b.Solids[k]
			base := uint32(len(rb.verts))
			rb.verts = append(rb.verts, s.Vertices...)
			for _, e := range faceEdges(s.Faces) {
				rb.edges = append(rb.edges, [2]uint32{e[0] + base, e[1] + base})
			}
		}
		o.bodies = append(o.bodies, rb)
	}
}

// faceEdges lists every edge of the polygons once.
func faceEdges(faces [][]uint32) [][2]uint32 {
	seen := map[[2]uint32]bool{}
	var out [][2]uint32
	for _, f := range faces {
		for i, a := range f {
			b := f[(i+1)%len(f)]
			e := [2]uint32{min(a, b), max(a, b)}
			if a != b && !seen[e] {
				seen[e] = true
				out = append(out, e)
			}
		}
	}
	return out
}

// drawRagdoll draws the bodies into dl, over the viewport at pos.
func (pv *UnitPreviewState) drawRagdoll(dl *imgui.DrawList, pos, size imgui.Vec2, viewProjection mgl32.Mat4) {
	o := &pv.ragdoll
	if !o.show {
		return
	}
	o.load(pv)
	if o.err != nil {
		dl.AddTextVec2(pos.Add(imgui.NewVec2(8, 8)), imgui.ColorU32Vec4(imgui.NewVec4(1, 0.8, 0.3, 1)), "Ragdoll: "+o.err.Error())
		return
	}
	project := func(m mgl32.Mat4, v mgl32.Vec3) (imgui.Vec2, bool) {
		p := m.Mul4x1(v.Vec4(1))
		if p.W() <= 1e-4 {
			return imgui.Vec2{}, false
		}
		return pos.Add(imgui.NewVec2((p.X()/p.W()+1)*size.X/2, (1-p.Y()/p.W())*size.Y/2)), true
	}
	// the names overlap on anything with more than a few bodies: only the body nearest the mouse
	// shows its own
	mouse, nearest, label, labelAt, labelColor := imgui.MousePos(), float32(60*60), "", imgui.Vec2{}, uint32(0)
	for i := range o.bodies {
		b := &o.bodies[i]
		at, ok := pv.animation.nodeTransform(b.bone)
		if !ok {
			continue
		}
		m := viewProjection.Mul4(at).Mul4(b.local)
		for _, e := range b.edges {
			p, ok1 := project(m, b.verts[e[0]])
			q, ok2 := project(m, b.verts[e[1]])
			if ok1 && ok2 {
				dl.AddLineArgs(p, q, b.color, 1)
			}
		}
		var mid mgl32.Vec3
		for _, v := range b.verts {
			mid = mid.Add(v.Mul(1 / float32(len(b.verts))))
		}
		if p, ok := project(m, mid); ok {
			d := p.Sub(mouse)
			if dist := d.X*d.X + d.Y*d.Y; dist < nearest {
				nearest, label, labelAt, labelColor = dist, b.label, p, b.color
			}
		}
	}
	if label != "" {
		half := imgui.CalcTextSize(label).Mul(0.5)
		pad := imgui.NewVec2(4, 2)
		dl.AddRectFilled(labelAt.Sub(half).Sub(pad), labelAt.Add(half).Add(pad), imgui.ColorU32Vec4(imgui.NewVec4(0, 0, 0, 0.75)))
		dl.AddTextVec2(labelAt.Sub(half), labelColor, label)
	}
}
