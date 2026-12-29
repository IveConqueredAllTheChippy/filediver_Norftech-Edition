// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

// Package ragdoll reads .ragdoll_profile files: the bodies a creature falls apart into when
// it dies or goes limp, their weights and shapes, and how far each joint between them turns
// (FORK.md 174). A file belongs to the unit of the same name.
//
// Layout (docs/notes/stingray-animation.md, section 5): a header with the file's own name
// and section offsets, four Havok tagfiles (the ragdoll, the unit's animation skeleton, two
// maps between them), then tables of the engine. The first of those links body n to a unit
// bone by name hash and by unit node.
package ragdoll

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/havok"
	"github.com/xypwn/filediver/stingray/physics"
)

// Body is one rigid piece.
type Body struct {
	Name     string            // Havok's name, "ragdoll_" and the bone's
	Bone     stingray.ThinHash // unit bone it moves (0: unknown)
	Node     int               // that bone's node in the unit, -1 if unknown
	Pose     mgl32.Mat4        // in the unit, at rest
	Mass     float32           // kg
	Solids   []physics.Solid   // in the body's space
	Friction float32
	Bounce   float32
}

// JointKind is how two bodies are held together.
type JointKind int

const (
	JointRagdoll JointKind = iota // swings in a cone and twists
	JointHinge                    // turns about one axis
	JointOther
)

func (k JointKind) String() string {
	switch k {
	case JointRagdoll:
		return "ball joint"
	case JointHinge:
		return "hinge"
	}
	return "other"
}

func (k JointKind) MarshalText() ([]byte, error) { return []byte(k.String()), nil }

// Range is a joint limit in radians.
type Range struct{ Min, Max float32 }

// Joint connects body Child to body Parent. X of a frame is the twist axis (or the hinge),
// Y the axis the plane limit is measured from.
type Joint struct {
	Name          string
	Kind          JointKind
	Child, Parent int
	// the joint in the space of each body
	ChildFrame, ParentFrame mgl32.Mat4
	Twist                   Range   // turn about the bone, or the hinge's range
	Cone                    float32 // widest swing away from the parent's X
	Plane                   Range   // swing towards the parent's Y (min: away from it), which cuts the cone flatter
	Friction                float32 // torque that holds the joint, N m
	Breakable               bool
	BreakForce              float32 // what it takes to break
}

// Ragdoll is a whole file.
type Ragdoll struct {
	Name     stingray.Hash
	Bodies   []Body
	Joints   []Joint
	Profiles []stingray.ThinHash // named settings the state machine can switch to
}

// Mass is the weight of all bodies together, kg.
func (r *Ragdoll) Mass() float32 {
	var m float32
	for i := range r.Bodies {
		m += r.Bodies[i].Mass
	}
	return m
}

// Load reads a .ragdoll_profile file. A shape or joint that does not read is left out and
// named in the error, which can come with a usable result.
func Load(b []byte) (*Ragdoll, error) {
	if len(b) < 0x78 {
		return nil, errors.New("ragdoll file is too short")
	}
	at := havok.Find(b)
	if len(at) == 0 {
		return nil, errors.New("no Havok data in the ragdoll file")
	}
	f, err := havok.Open(b, at[0])
	if err != nil {
		return nil, fmt.Errorf("ragdoll data: %w", err)
	}
	root, ok := f.Root()
	if !ok || !f.Is(root.Type, "hknpPhysicsSystemData") && !f.Is(root.Type, "hknpRagdollData") {
		return nil, errors.New("the file's first Havok object is not a ragdoll")
	}
	r := &Ragdoll{Name: stingray.Hash{Value: binary.LittleEndian.Uint64(b[8:])}}
	var errs []error

	bodies, err := root.ArrayField("bodyCinfos")
	if err != nil {
		return nil, err
	}
	materials, err := root.ArrayField("materials")
	if err != nil {
		return nil, err
	}
	for i := range bodies.Count {
		body, err := loadBody(bodies.At(i), materials)
		if err != nil {
			errs = append(errs, fmt.Errorf("body %d (%s): %w", i, body.Name, err))
		}
		r.Bodies = append(r.Bodies, body)
	}
	if err := r.linkBones(b, at[len(at)-1], root); err != nil {
		errs = append(errs, err)
	}

	joints, err := root.ArrayField("constraintCinfos")
	if err != nil {
		return nil, err
	}
	for i := range joints.Count {
		j, err := loadJoint(joints.At(i))
		if err == nil && (j.Child >= len(r.Bodies) || j.Parent >= len(r.Bodies)) {
			err = errors.New("joins a body that is not there")
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("joint %d: %w", i, err))
			continue
		}
		r.Joints = append(r.Joints, j)
	}
	// profile names: the third of the offsets at +0x30
	if o := uint64(binary.LittleEndian.Uint32(b[0x38:])); o+4 <= uint64(len(b)) {
		n := uint64(binary.LittleEndian.Uint32(b[o:]))
		for i := uint64(0); i < n && n < 256 && o+8+4*i <= uint64(len(b)); i++ {
			r.Profiles = append(r.Profiles, stingray.ThinHash{Value: binary.LittleEndian.Uint32(b[o+4+4*i:])})
		}
	}
	return r, errors.Join(errs...)
}

// linkBones reads the table after the last Havok block: a header of 8 numbers (name, node
// and level of the first bone, offsets of four lists), then ragdoll bone names, unit bone
// names, and the unit node of each of both.
func (r *Ragdoll) linkBones(b []byte, last int, root havok.Ref) error {
	for i := range r.Bodies {
		r.Bodies[i].Node = -1
	}
	bodyOf, err := root.ArrayField("boneToBodyMap")
	if err != nil {
		return err
	}
	u32 := func(o int) (uint32, bool) {
		if o < 0 || o+4 > len(b) {
			return 0, false
		}
		return binary.LittleEndian.Uint32(b[o:]), true
	}
	bad := errors.New("the table that links bodies to bones does not read")
	size := havok.Size(b[last:])
	// the table starts on the next 16 bytes after the Havok data, after its own three words
	for base := last + size; base < last+size+0x40; base += 4 {
		names, ok1 := u32(base + 12)
		nodes, ok2 := u32(base + 24)
		if !ok1 || !ok2 || names != 0x1c {
			continue
		}
		n, ok1 := u32(base + int(names))
		m, ok2 := u32(base + int(nodes))
		if !ok1 || !ok2 || n != m || int64(n) > int64(bodyOf.Count) || int(n) < len(r.Bodies) {
			continue
		}
		for bone := range int(n) { // the map can be longer, with -1 at its end
			body, err := bodyOf.At(bone).U32()
			if err != nil {
				return err
			}
			if int64(body) >= int64(len(r.Bodies)) {
				continue // a bone without a body of its own
			}
			h, ok1 := u32(base + int(names) + 4 + 4*bone)
			node, ok2 := u32(base + int(nodes) + 4 + 4*bone)
			if !ok1 || !ok2 {
				return bad
			}
			r.Bodies[body].Bone = stingray.ThinHash{Value: h}
			r.Bodies[body].Node = int(node)
		}
		return nil
	}
	return bad
}

func floats(r havok.Ref, name string, n int) ([]float32, error) {
	f, err := r.Field(name)
	if err != nil {
		return nil, err
	}
	return f.Floats(n)
}

func float(r havok.Ref, name string) (float32, error) {
	v, err := floats(r, name, 1)
	if err != nil {
		return 0, err
	}
	return v[0], nil
}

func loadBody(e havok.Ref, materials havok.Array) (Body, error) {
	b := Body{Pose: mgl32.Ident4(), Node: -1}
	b.Name = text(e, "name")
	pos, err := floats(e, "position", 3)
	if err != nil {
		return b, err
	}
	rot, err := floats(e, "orientation", 4)
	if err != nil {
		return b, err
	}
	b.Pose = mgl32.Translate3D(pos[0], pos[1], pos[2]).Mul4(mgl32.Quat{V: mgl32.Vec3{rot[0], rot[1], rot[2]}, W: rot[3]}.Normalize().Mat4())
	if b.Mass, err = float(e, "mass"); err != nil {
		return b, err
	}
	if id, err := e.Field("materialId"); err == nil {
		if v, err := id.U32(); err == nil && int(v&0xffff) < materials.Count {
			m := materials.At(int(v & 0xffff))
			b.Friction = half(m, "dynamicFriction")
			b.Bounce = half(m, "restitution")
		}
	}
	shape, err := e.Field("shape")
	if err != nil {
		return b, err
	}
	s, _, ok, err := shape.Deref()
	if err != nil || !ok {
		return b, err
	}
	b.Solids, err = physics.ShapeSolids(s)
	return b, err
}

// half reads one of Havok's 16-bit floats: the upper half of a 32-bit one.
func half(r havok.Ref, name string) float32 {
	f, err := r.Field(name)
	if err != nil {
		return 0
	}
	if v, err := f.Field("value"); err == nil {
		f = v
	}
	v, err := f.U32()
	if err != nil {
		return 0
	}
	return math.Float32frombits(v << 16)
}

// frame reads one of Havok's transforms: three axes and a position, each with an unused
// fourth number.
func frame(r havok.Ref, name string) (m mgl32.Mat4, err error) {
	v, err := floats(r, name, 16)
	if err != nil {
		return m, err
	}
	copy(m[:], v)
	m[3], m[7], m[11], m[15] = 0, 0, 0, 1
	return m, nil
}

func loadJoint(e havok.Ref) (Joint, error) {
	j := Joint{Name: text(e, "name")}
	for _, x := range []struct {
		name string
		to   *int
	}{{"bodyA", &j.Child}, {"bodyB", &j.Parent}} {
		f, err := e.Field(x.name)
		if err != nil {
			return j, err
		}
		v, err := f.U32()
		if err != nil {
			return j, err
		}
		*x.to = int(v & 0xffffff)
	}
	p, err := e.Field("constraintData")
	if err != nil {
		return j, err
	}
	d, _, ok, err := p.Deref()
	if err != nil {
		return j, err
	}
	if !ok {
		return j, errors.New("no data")
	}
	f := d.F
	if f.Is(d.Type, "hknpBreakableConstraintData") {
		j.Breakable = true
		if v, err := float(d, "threshold"); err == nil {
			j.BreakForce = v
		}
		inner, err := d.Field("constraintData")
		if err != nil {
			return j, err
		}
		if d, _, ok, err = inner.Deref(); err != nil || !ok {
			return j, errors.Join(err, errors.New("breakable joint without a joint"))
		}
	}
	switch {
	case f.Is(d.Type, "hkpRagdollConstraintData"):
		j.Kind = JointRagdoll
	case f.Is(d.Type, "hkpLimitedHingeConstraintData"):
		j.Kind = JointHinge
	default:
		j.Kind = JointOther
	}
	atoms, err := d.Field("atoms")
	if err != nil {
		return j, err
	}
	tr, err := atoms.Field("transforms")
	if err != nil {
		return j, err
	}
	if j.ChildFrame, err = frame(tr, "transformA"); err != nil {
		return j, err
	}
	if j.ParentFrame, err = frame(tr, "transformB"); err != nil {
		return j, err
	}
	limit := func(name string) (r Range, err error) {
		l, err := atoms.Field(name)
		if err != nil {
			return r, err
		}
		if r.Min, err = float(l, "minAngle"); err != nil {
			return r, err
		}
		r.Max, err = float(l, "maxAngle")
		return r, err
	}
	switch j.Kind {
	case JointRagdoll:
		if j.Twist, err = limit("twistLimit"); err != nil {
			return j, err
		}
		cone, err := limit("coneLimit")
		if err != nil {
			return j, err
		}
		j.Cone = cone.Max
		if j.Plane, err = limit("planesLimit"); err != nil {
			return j, err
		}
		// stored as the angle to Y itself, 90 degrees being the middle
		j.Plane = Range{math.Pi/2 - j.Plane.Max, math.Pi/2 - j.Plane.Min}
	case JointHinge:
		if j.Twist, err = limit("angLimit"); err != nil {
			return j, err
		}
	}
	if fr, err := atoms.Field("angFriction"); err == nil {
		j.Friction, _ = float(fr, "maxFrictionTorque")
	}
	return j, nil
}

// text reads a Havok string: an array of bytes with an end mark.
func text(r havok.Ref, name string) string {
	f, err := r.Field(name)
	if err != nil {
		return ""
	}
	a, err := f.Array()
	if err != nil {
		return ""
	}
	s := a.Bytes()
	for i, c := range s {
		if c == 0 {
			s = s[:i]
			break
		}
	}
	return string(s)
}
