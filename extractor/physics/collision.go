// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package physics

// Collision shapes as a 3D model (FORK.md 211).

import (
	"bytes"
	"encoding/json"
	"fmt"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/qmuntal/gltf"
	"github.com/qmuntal/gltf/modeler"
	"github.com/xypwn/filediver/extractor"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/physics"
	"github.com/xypwn/filediver/stingray/unit"
)

// Joints gives the joint matrices of the unit a physics file belongs to (same name), so its
// bodies can be put where the unit has them. It is empty when there is no such unit.
func Joints(read func(stingray.FileID, stingray.DataType) ([]byte, error), name stingray.Hash) map[stingray.ThinHash]mgl32.Mat4 {
	b, err := read(stingray.NewFileID(name, stingray.Sum("unit")), stingray.DataMain)
	if err != nil {
		return nil
	}
	info, err := unit.LoadInfo(bytes.NewReader(b))
	if err != nil {
		return nil
	}
	joints := make(map[stingray.ThinHash]mgl32.Mat4, len(info.Bones))
	for _, bone := range info.Bones {
		joints[bone.NameHash] = bone.Matrix
	}
	return joints
}

// FilterColor gives each collision filter its own steady colour.
func FilterColor(filter stingray.ThinHash) mgl32.Vec3 {
	h := float32(filter.Value*2654435761>>8&0xffff) / 0x10000 * 6
	x := 1 - mgl32.Abs(mgl32.Abs(float32(int(h)%2)+h-float32(int(h)))-1)
	var c mgl32.Vec3
	switch int(h) {
	case 0:
		c = mgl32.Vec3{1, x, 0}
	case 1:
		c = mgl32.Vec3{x, 1, 0}
	case 2:
		c = mgl32.Vec3{0, 1, x}
	case 3:
		c = mgl32.Vec3{0, x, 1}
	case 4:
		c = mgl32.Vec3{x, 0, 1}
	default:
		c = mgl32.Vec3{1, 0, x}
	}
	return c.Mul(0.75).Add(mgl32.Vec3{0.2, 0.2, 0.2})
}

type jsonShape struct {
	Kind     string      `json:"kind"`
	Role     string      `json:"role,omitempty"`
	Piece    bool        `json:"piece_of_compound,omitempty"`
	Name     string      `json:"name"`
	Material string      `json:"material"`
	Filter   string      `json:"collision_filter"`
	Radius   *float32    `json:"radius,omitempty"`
	Height   *float32    `json:"height,omitempty"`
	HalfSize []float32   `json:"half_size,omitempty"`
	Matrix   *mgl32.Mat4 `json:"matrix,omitempty"`
}

type jsonGeometry struct {
	Shape    int        `json:"shape"`
	Kind     string     `json:"kind"`
	Points   int        `json:"points"`
	Faces    int        `json:"faces"`
	Min      mgl32.Vec3 `json:"min"`
	Max      mgl32.Vec3 `json:"max"`
	Rounding float32    `json:"rounding,omitempty"`
}

type jsonActor struct {
	Name     string         `json:"name"`
	Type     string         `json:"type"`
	Joint    string         `json:"joint"`
	Flags    uint32         `json:"flags"`
	Mass     float32        `json:"mass"`
	Shapes   []jsonShape    `json:"shapes"`
	Geometry []jsonGeometry `json:"geometry"`
}

func describe(ctx *extractor.Context, c *physics.Collision) any {
	out := struct {
		Name   string      `json:"name"`
		Units  string      `json:"units"`
		Actors []jsonActor `json:"actors"`
	}{Name: ctx.LookupHash(c.Name), Units: "metres, z up, relative to the actor's joint", Actors: []jsonActor{}}
	for i := range c.Actors {
		a := &c.Actors[i]
		ja := jsonActor{Name: ctx.LookupThinHash(a.Name), Type: ctx.LookupThinHash(a.Type), Joint: ctx.LookupThinHash(a.Joint),
			Flags: a.Flags, Mass: a.Mass, Shapes: []jsonShape{}, Geometry: []jsonGeometry{}}
		for j := range a.Shapes {
			s := &a.Shapes[j]
			js := jsonShape{Kind: s.Kind.String(), Piece: s.IsChild(), Name: ctx.LookupThinHash(s.Name),
				Material: ctx.LookupThinHash(s.Material), Filter: ctx.LookupThinHash(s.Filter)}
			if s.InSet() {
				js.Role = s.Role().String()
			}
			if s.Matrix != mgl32.Ident4() {
				js.Matrix = &s.Matrix
			}
			switch s.Kind {
			case physics.ShapeSphere:
				js.Radius = &s.Size[0]
			case physics.ShapeCapsule:
				js.Radius, js.Height = &s.Size[0], &s.Size[1]
			case physics.ShapeBox:
				js.HalfSize = s.Size[:3]
			}
			ja.Shapes = append(ja.Shapes, js)
		}
		for j := range a.Solids {
			s := &a.Solids[j]
			lo, hi := s.Bounds()
			ja.Geometry = append(ja.Geometry, jsonGeometry{Shape: s.Shape, Kind: s.Kind.String(), Points: len(s.Vertices),
				Faces: len(s.Faces), Min: lo, Max: hi, Rounding: s.Radius})
		}
		out.Actors = append(out.Actors, ja)
	}
	return out
}

// toGLTF turns Stingray's z-up matrices into glTF's y-up ones.
func toGLTF(m mgl32.Mat4) mgl32.Mat4 {
	return stingray.ToGLTFMatrix.Mul4(m).Mul4(stingray.ToGLTFMatrix.Transpose())
}

// addModel writes the bodies into doc: one node per actor on its joint, one mesh per piece.
func addModel(ctx *extractor.Context, doc *gltf.Document, c *physics.Collision, joints map[stingray.ThinHash]mgl32.Mat4) {
	materials := map[stingray.ThinHash]uint32{}
	material := func(filter stingray.ThinHash) *uint32 {
		if idx, ok := materials[filter]; ok {
			return gltf.Index(idx)
		}
		col := FilterColor(filter)
		doc.Materials = append(doc.Materials, &gltf.Material{
			Name:                 "collision " + ctx.LookupThinHash(filter),
			AlphaMode:            gltf.AlphaBlend,
			DoubleSided:          true,
			PBRMetallicRoughness: &gltf.PBRMetallicRoughness{BaseColorFactor: &[4]float32{col[0], col[1], col[2], 0.6}, MetallicFactor: gltf.Float(0), RoughnessFactor: gltf.Float(0.9)},
		})
		idx := uint32(len(doc.Materials) - 1)
		materials[filter] = idx
		return gltf.Index(idx)
	}
	addNode := func(n *gltf.Node) uint32 {
		doc.Nodes = append(doc.Nodes, n)
		return uint32(len(doc.Nodes) - 1)
	}
	root := &gltf.Node{Name: ctx.LookupHash(c.Name) + ".physics"}
	for i := range c.Actors {
		a := &c.Actors[i]
		an := &gltf.Node{Name: ctx.LookupThinHash(a.Name), Extras: map[string]any{
			"type": ctx.LookupThinHash(a.Type), "joint": ctx.LookupThinHash(a.Joint), "mass": a.Mass, "flags": a.Flags,
		}}
		if m, ok := joints[a.Joint]; ok {
			an.Matrix = toGLTF(m)
		} else if len(joints) > 0 {
			ctx.Warnf("actor %v: the unit has no joint %v", ctx.LookupThinHash(a.Name), ctx.LookupThinHash(a.Joint))
		}
		for j := range a.Solids {
			s := &a.Solids[j]
			rec := &a.Shapes[s.Shape]
			pos := make([][3]float32, len(s.Vertices))
			for k, v := range s.Vertices {
				pos[k] = [3]float32{v[0], v[2], -v[1]}
			}
			var idx []uint32
			for _, f := range s.Faces {
				for k := 1; k+1 < len(f); k++ {
					idx = append(idx, f[0], f[k], f[k+1])
				}
			}
			if len(idx) == 0 {
				continue
			}
			name := ctx.LookupThinHash(rec.Name)
			extras := map[string]any{
				"kind": s.Kind.String(), "material": ctx.LookupThinHash(rec.Material), "collision_filter": ctx.LookupThinHash(rec.Filter),
			}
			if s.InSet {
				extras["role"] = s.Role.String()
				name += " (" + s.Role.String() + ")"
			}
			doc.Meshes = append(doc.Meshes, &gltf.Mesh{Name: name, Primitives: []*gltf.Primitive{{
				Indices:    gltf.Index(modeler.WriteIndices(doc, idx)),
				Attributes: map[string]uint32{gltf.POSITION: modeler.WritePosition(doc, pos)},
				Material:   material(rec.Filter),
			}}})
			an.Children = append(an.Children, addNode(&gltf.Node{Name: name, Mesh: gltf.Index(uint32(len(doc.Meshes) - 1)), Extras: extras}))
		}
		root.Children = append(root.Children, addNode(an))
	}
	doc.Scenes[0].Nodes = append(doc.Scenes[0].Nodes, addNode(root))
}

// ExtractCollision writes the collision shapes of a physics file as a model (.physics.glb) and
// a list of its bodies and shapes with names, surface materials and filters (.physics.json).
// Without model it only writes the list.
func ExtractCollision(model bool) extractor.ExtractFunc {
	return func(ctx *extractor.Context) error { return extractCollision(ctx, model) }
}

func extractCollision(ctx *extractor.Context, model bool) error {
	main, err := ctx.Read(ctx.FileID(), stingray.DataMain)
	if err != nil {
		return err
	}
	c, err := physics.LoadCollision(main)
	if c == nil {
		return err
	}
	if err != nil {
		ctx.Warnf("some shapes were left out: %v", err)
	}
	js, err := json.MarshalIndent(describe(ctx, c), "", "  ")
	if err != nil {
		return err
	}
	out, err := ctx.CreateFile(".physics.json")
	if err != nil {
		return err
	}
	if _, err := out.Write(append(js, '\n')); err != nil {
		out.Close()
		return fmt.Errorf("writing JSON: %w", err)
	}
	if err := out.Close(); err != nil {
		return err
	}
	if !model || c.Triangles() == 0 {
		return nil // movers and trigger-only files have nothing to draw
	}
	doc := gltf.NewDocument()
	doc.Asset.Generator = "https://github.com/xypwn/filediver"
	addModel(ctx, doc, c, Joints(ctx.Read, c.Name))
	return extractor.SaveDocument(ctx, doc, "physics", "glb")
}
