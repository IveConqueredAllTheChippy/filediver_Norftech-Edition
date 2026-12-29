// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

// Package ragdoll writes .ragdoll_profile files as a model and a list (FORK.md 174).
package ragdoll

import (
	"encoding/json"
	"fmt"
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/qmuntal/gltf"
	"github.com/qmuntal/gltf/modeler"

	"github.com/xypwn/filediver/extractor"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/ragdoll"
)

type degrees [2]float32

func inDegrees(r ragdoll.Range) *degrees {
	return &degrees{r.Min * 180 / math.Pi, r.Max * 180 / math.Pi}
}

type jsonBody struct {
	Bone     string     `json:"bone"`
	Name     string     `json:"havok_name"`
	Node     int        `json:"unit_node"`
	Mass     float32    `json:"mass_kg"`
	Friction float32    `json:"friction"`
	Bounce   float32    `json:"bounce"`
	Shapes   []string   `json:"shapes"`
	Position mgl32.Vec3 `json:"rest_position"`
	Rotation mgl32.Vec4 `json:"rest_rotation_xyzw"`
}

type jsonJoint struct {
	Child      string            `json:"child"`
	Parent     string            `json:"parent"`
	Kind       ragdoll.JointKind `json:"kind"`
	Twist      *degrees          `json:"twist_degrees,omitempty"`
	Cone       *float32          `json:"swing_cone_degrees,omitempty"`
	Plane      *degrees          `json:"swing_flat_degrees,omitempty"`
	Hinge      *degrees          `json:"hinge_degrees,omitempty"`
	Friction   float32           `json:"friction_newton_metres"`
	BreakForce *float32          `json:"breaks_at,omitempty"`
	Position   mgl32.Vec3        `json:"rest_position"`
}

func describe(ctx *extractor.Context, r *ragdoll.Ragdoll) any {
	out := struct {
		Name     string      `json:"name"`
		Units    string      `json:"units"`
		Mass     float32     `json:"mass_kg"`
		Profiles []string    `json:"profiles"`
		Bodies   []jsonBody  `json:"bodies"`
		Joints   []jsonJoint `json:"joints"`
	}{Name: ctx.LookupHash(r.Name), Units: "metres, z up, in the unit's rest pose", Mass: r.Mass(), Profiles: []string{}, Bodies: []jsonBody{}, Joints: []jsonJoint{}}
	for _, p := range r.Profiles {
		out.Profiles = append(out.Profiles, ctx.LookupThinHash(p))
	}
	for _, b := range r.Bodies {
		q := mgl32.Mat4ToQuat(b.Pose)
		jb := jsonBody{Bone: ctx.LookupThinHash(b.Bone), Name: b.Name, Node: b.Node, Mass: b.Mass, Friction: b.Friction, Bounce: b.Bounce,
			Shapes: []string{}, Position: b.Pose.Col(3).Vec3(), Rotation: q.V.Vec4(q.W)}
		for i := range b.Solids {
			jb.Shapes = append(jb.Shapes, b.Solids[i].Kind.String())
		}
		out.Bodies = append(out.Bodies, jb)
	}
	for _, j := range r.Joints {
		jj := jsonJoint{Child: out.Bodies[j.Child].Bone, Parent: out.Bodies[j.Parent].Bone, Kind: j.Kind, Friction: j.Friction,
			Position: r.Bodies[j.Child].Pose.Mul4(j.ChildFrame).Col(3).Vec3()}
		switch j.Kind {
		case ragdoll.JointRagdoll:
			cone := j.Cone * 180 / math.Pi
			jj.Twist, jj.Cone, jj.Plane = inDegrees(j.Twist), &cone, inDegrees(j.Plane)
		case ragdoll.JointHinge:
			jj.Hinge = inDegrees(j.Twist)
		}
		if j.Breakable {
			jj.BreakForce = &j.BreakForce
		}
		out.Joints = append(out.Joints, jj)
	}
	return out
}

// toGLTF turns Stingray's z-up matrices into glTF's y-up ones.
func toGLTF(m mgl32.Mat4) mgl32.Mat4 {
	return stingray.ToGLTFMatrix.Mul4(m).Mul4(stingray.ToGLTFMatrix.Transpose())
}

// addModel writes one node per body with its shape, as a child of the body it hangs on, and
// at each joint an open cone that shows how far the child may swing.
func addModel(ctx *extractor.Context, doc *gltf.Document, r *ragdoll.Ragdoll) {
	material := func(name string, c [4]float32) *uint32 {
		doc.Materials = append(doc.Materials, &gltf.Material{Name: name, AlphaMode: gltf.AlphaBlend, DoubleSided: true,
			PBRMetallicRoughness: &gltf.PBRMetallicRoughness{BaseColorFactor: &c, MetallicFactor: gltf.Float(0), RoughnessFactor: gltf.Float(0.9)}})
		return gltf.Index(uint32(len(doc.Materials) - 1))
	}
	bodyMat := material("ragdoll body", [4]float32{0.3, 0.6, 1, 0.5})
	jointMat := material("ragdoll joint", [4]float32{1, 0.6, 0.1, 0.4})
	addNode := func(n *gltf.Node) uint32 {
		doc.Nodes = append(doc.Nodes, n)
		return uint32(len(doc.Nodes) - 1)
	}
	mesh := func(name string, verts []mgl32.Vec3, faces [][]uint32, mat *uint32) *uint32 {
		pos := make([][3]float32, len(verts))
		for i, v := range verts {
			pos[i] = [3]float32{v[0], v[2], -v[1]}
		}
		var idx []uint32
		for _, f := range faces {
			for k := 1; k+1 < len(f); k++ {
				idx = append(idx, f[0], f[k], f[k+1])
			}
		}
		if len(idx) == 0 {
			return nil
		}
		doc.Meshes = append(doc.Meshes, &gltf.Mesh{Name: name, Primitives: []*gltf.Primitive{{
			Indices:    gltf.Index(modeler.WriteIndices(doc, idx)),
			Attributes: map[string]uint32{gltf.POSITION: modeler.WritePosition(doc, pos)},
			Material:   mat,
		}}})
		return gltf.Index(uint32(len(doc.Meshes) - 1))
	}

	jointOf := make([]*ragdoll.Joint, len(r.Bodies)) // the joint that holds the body
	for i := range r.Joints {
		j := &r.Joints[i]
		if jointOf[j.Child] == nil && j.Child != j.Parent {
			jointOf[j.Child] = j
		}
	}
	hangs := func(b, on int) bool { // guards against a ring of joints
		for n := 0; on >= 0 && n <= len(r.Bodies); n++ {
			if on == b {
				return true
			}
			if jointOf[on] == nil {
				return false
			}
			on = jointOf[on].Parent
		}
		return false
	}
	node := make([]uint32, len(r.Bodies))
	size := make([]float32, len(r.Bodies))
	for i, b := range r.Bodies {
		n := &gltf.Node{Name: ctx.LookupThinHash(b.Bone), Extras: map[string]any{"mass_kg": b.Mass, "friction": b.Friction, "bounce": b.Bounce}}
		if b.Bone.Value == 0 {
			n.Name = b.Name
		}
		for k := range b.Solids {
			s := &b.Solids[k]
			lo, hi := s.Bounds()
			size[i] = max(size[i], hi.Sub(lo).Len())
			if m := mesh(n.Name+" body", s.Vertices, s.Faces, bodyMat); m != nil {
				n.Children = append(n.Children, addNode(&gltf.Node{Name: n.Name + " " + s.Kind.String(), Mesh: m}))
			}
		}
		node[i] = addNode(n)
	}
	root := &gltf.Node{Name: ctx.LookupHash(r.Name) + ".ragdoll"}
	for i := range r.Bodies {
		n := doc.Nodes[node[i]]
		j := jointOf[i]
		if j == nil || hangs(i, j.Parent) {
			jointOf[i] = nil
			n.Matrix = toGLTF(r.Bodies[i].Pose)
			root.Children = append(root.Children, node[i])
			continue
		}
		n.Matrix = toGLTF(r.Bodies[j.Parent].Pose.Inv().Mul4(r.Bodies[i].Pose))
		parent := doc.Nodes[node[j.Parent]]
		parent.Children = append(parent.Children, node[i])
	}
	for i := range r.Joints {
		j := &r.Joints[i]
		extras := map[string]any{"kind": j.Kind.String(), "friction_newton_metres": j.Friction}
		jn := &gltf.Node{Name: doc.Nodes[node[j.Child]].Name + " joint", Matrix: toGLTF(j.ParentFrame), Extras: extras}
		switch j.Kind {
		case ragdoll.JointRagdoll:
			extras["twist_degrees"], extras["swing_flat_degrees"] = inDegrees(j.Twist), inDegrees(j.Plane)
			extras["swing_cone_degrees"] = j.Cone * 180 / math.Pi
			verts, faces := SwingCone(j, 0.3*size[j.Child])
			jn.Mesh = mesh(jn.Name, verts, faces, jointMat)
		case ragdoll.JointHinge:
			extras["hinge_degrees"] = inDegrees(j.Twist)
		}
		if j.Breakable {
			extras["breaks_at"] = j.BreakForce
		}
		parent := doc.Nodes[node[j.Parent]]
		parent.Children = append(parent.Children, addNode(jn))
	}
	doc.Scenes[0].Nodes = append(doc.Scenes[0].Nodes, addNode(root))
}

// SwingCone is the space the child's X axis may swing in, in the parent's joint frame: a
// cone around X, cut flatter where the plane limit is tighter.
func SwingCone(j *ragdoll.Joint, length float32) (verts []mgl32.Vec3, faces [][]uint32) {
	const n = 24
	verts = append(verts, mgl32.Vec3{})
	for i := range n {
		sin, cos := math.Sincos(2 * math.Pi * float64(i) / n)
		// straight out along Y the plane limit holds, sideways only the cone
		swing := float64(min(j.Cone, math.Pi))
		if flat := float64(j.Plane.Max); cos > 0 && flat < math.Pi/2 {
			swing = min(swing, math.Asin(min(1, max(0, math.Sin(flat)/cos))))
		} else if flat := float64(-j.Plane.Min); cos < 0 && flat < math.Pi/2 {
			swing = min(swing, math.Asin(min(1, max(0, math.Sin(flat)/-cos))))
		}
		s, c := math.Sincos(swing)
		verts = append(verts, mgl32.Vec3{float32(c), float32(s * cos), float32(s * sin)}.Mul(length))
	}
	for i := range uint32(n) {
		faces = append(faces, []uint32{0, 1 + i, 1 + (i+1)%n})
	}
	return verts, faces
}

// Extract writes a ragdoll as a model (.ragdoll.glb) and as a list of its bodies and joints
// (.ragdoll.json).
func Extract(ctx *extractor.Context) error {
	main, err := ctx.Read(ctx.FileID(), stingray.DataMain)
	if err != nil {
		return err
	}
	r, err := ragdoll.Load(main)
	if r == nil {
		return err
	}
	if err != nil {
		ctx.Warnf("parts of the ragdoll were left out: %v", err)
	}
	js, err := json.MarshalIndent(describe(ctx, r), "", "  ")
	if err != nil {
		return err
	}
	out, err := ctx.CreateFile(".ragdoll.json")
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
	doc := gltf.NewDocument()
	doc.Asset.Generator = "https://github.com/xypwn/filediver"
	addModel(ctx, doc, r)
	return extractor.SaveDocument(ctx, doc, "ragdoll", "glb")
}
