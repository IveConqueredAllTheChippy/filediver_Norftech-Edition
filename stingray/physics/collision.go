// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package physics

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"slices"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/havok"
)

// ShapeKind is the engine's shape type.
type ShapeKind uint8

const (
	ShapeSphere   ShapeKind = 0
	ShapeBox      ShapeKind = 1
	ShapeCapsule  ShapeKind = 2
	ShapeMesh     ShapeKind = 3
	ShapeHull     ShapeKind = 4
	ShapeCompound ShapeKind = 6 // several shapes moving as one
	ShapeSet      ShapeKind = 7 // one shape per role: which one counts depends on what asks
)

func (k ShapeKind) String() string {
	switch k {
	case ShapeSphere:
		return "sphere"
	case ShapeBox:
		return "box"
	case ShapeCapsule:
		return "capsule"
	case ShapeMesh:
		return "triangle mesh"
	case ShapeHull:
		return "convex hull"
	case ShapeCompound:
		return "compound"
	case ShapeSet:
		return "set of shapes by role"
	}
	return fmt.Sprintf("type %d", uint8(k))
}

// Shape flags.
const (
	shapeRoleMask = 0x03
	shapeInSet    = 0x08 // member of the actor's ShapeSet
	shapeIsChild  = 0x10 // child of a compound
)

// Role is a shape's slot in a ShapeSet.
type Role uint8

const RoleNavigation Role = 2

func (r Role) String() string {
	switch r {
	case 0:
		return "main"
	case 1:
		return "second"
	case RoleNavigation:
		return "navigation"
	}
	return fmt.Sprintf("role %d", uint8(r))
}

// Shape is one shape record of the engine, before Havok's own data.
type Shape struct {
	Kind     ShapeKind
	Flags    uint8
	Material stingray.ThinHash
	Filter   stingray.ThinHash // what it collides with
	Name     stingray.ThinHash
	Matrix   mgl32.Mat4
	Size     [6]float32 // sphere: radius; box: half extents; capsule: radius, height, axis
	DataSize uint32     // Havok data, 0 when an enclosing shape carries it
	offset   int
}

func (s *Shape) Role() Role    { return Role(s.Flags & shapeRoleMask) }
func (s *Shape) IsChild() bool { return s.Flags&shapeIsChild != 0 }
func (s *Shape) InSet() bool   { return s.Flags&shapeInSet != 0 }

// Solid is one piece of collision geometry in the space of the actor's joint.
type Solid struct {
	Shape    int // index in Actor.Shapes of the record that names this piece's material and filter
	Kind     ShapeKind
	Role     Role
	InSet    bool // Role means something
	Vertices []mgl32.Vec3
	Faces    [][]uint32 // polygons, counter-clockwise seen from outside
	Radius   float32    // sphere and capsule: radius; hull, box: rounding around the faces
}

// Actor is one physics body.
type Actor struct {
	Name   stingray.ThinHash
	Type   stingray.ThinHash // static, dynamic, keyframed...
	Joint  stingray.ThinHash // the unit's joint it sits on
	Flags  uint32
	Mass   float32
	Shapes []Shape
	Solids []Solid
	offset int
}

// Offset gives where the record starts in the file.
func (a *Actor) Offset() int { return a.offset }

// Offset gives where the record starts in the file.
func (s *Shape) Offset() int { return s.offset }

// Bounds gives the solid's box.
func (s *Solid) Bounds() (lo, hi mgl32.Vec3) {
	for i, v := range s.Vertices {
		for k := range v {
			if i == 0 || v[k] < lo[k] {
				lo[k] = v[k]
			}
			if i == 0 || v[k] > hi[k] {
				hi[k] = v[k]
			}
		}
	}
	return lo, hi
}

// Collision is every body of a physics file with its geometry.
type Collision struct {
	Name   stingray.Hash
	Actors []Actor
}

// Triangles counts the triangles of all solids.
func (c *Collision) Triangles() int {
	n := 0
	for i := range c.Actors {
		for j := range c.Actors[i].Solids {
			for _, f := range c.Actors[i].Solids[j].Faces {
				n += len(f) - 2
			}
		}
	}
	return n
}

const (
	actorsTagOffset = 0x4c
	maxActors       = 4096
	maxShapes       = 4096
)

type buf []byte

func (b buf) u32(o int) (uint32, error) {
	if o < 0 || o+4 > len(b) {
		return 0, fmt.Errorf("offset 0x%x lies outside the file", o)
	}
	return binary.LittleEndian.Uint32(b[o:]), nil
}

func (b buf) f32(o int) (float32, error) {
	v, err := b.u32(o)
	return math.Float32frombits(v), err
}

// LoadCollision reads every actor and shape of a physics file with its geometry. A shape
// whose geometry does not read is left without solids and named in the error, which can
// come with a usable result.
func LoadCollision(main []byte) (*Collision, error) {
	b := buf(main)
	if len(b) < 0x58 {
		return nil, errors.New("too short for a physics file")
	}
	c := &Collision{Name: stingray.Hash{Value: binary.LittleEndian.Uint64(b[8:])}}
	tag, err := b.u32(actorsTagOffset)
	if err != nil || tag == 0 {
		return c, err
	}
	at := int(tag)
	if at+8 > len(b) || string(b[at:at+4]) != "AR  " {
		return nil, fmt.Errorf("no actor list at 0x%x", at)
	}
	count, err := b.u32(at + 4)
	if err != nil {
		return nil, err
	}
	if count > maxActors {
		return nil, fmt.Errorf("%v actors", count)
	}
	var errs []error
	for i := range int(count) {
		rel, err := b.u32(at + 8 + 4*i)
		if err != nil {
			return c, err
		}
		a, err := loadActor(b, at+int(rel))
		if a == nil {
			return c, fmt.Errorf("actor %v: %w", i, err)
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("actor %v: %w", i, err))
		}
		c.Actors = append(c.Actors, *a)
	}
	return c, errors.Join(errs...)
}

func thinAt(b buf, o int) stingray.ThinHash {
	v, _ := b.u32(o)
	return stingray.ThinHash{Value: v}
}

func loadActor(b buf, at int) (*Actor, error) {
	if at < 0 || at+0x3c > len(b) {
		return nil, fmt.Errorf("offset 0x%x lies outside the file", at)
	}
	a := &Actor{Name: thinAt(b, at), Type: thinAt(b, at+4), Joint: thinAt(b, at+8), offset: at}
	a.Flags, _ = b.u32(at + 0x0c)
	a.Mass, _ = b.f32(at + 0x10)
	n, _ := b.u32(at + 0x38)
	if n > maxShapes {
		return nil, fmt.Errorf("%v shapes", n)
	}
	for i := range int(n) {
		rel, err := b.u32(at + 0x3c + 4*i)
		if err != nil {
			return nil, err
		}
		s := at + int(rel)
		if s < 0 || s+0x90 > len(b) {
			return nil, fmt.Errorf("shape %v lies outside the file", i)
		}
		sh := Shape{Kind: ShapeKind(b[s]), Flags: b[s+1], Material: thinAt(b, s+4), Filter: thinAt(b, s+8), Name: thinAt(b, s+12), offset: s}
		for k := range sh.Matrix {
			sh.Matrix[k], _ = b.f32(s + 0x10 + 4*k)
		}
		for k := range sh.Size {
			sh.Size[k], _ = b.f32(s + 0x58 + 4*k)
		}
		sh.DataSize, _ = b.u32(s + 0x88)
		a.Shapes = append(a.Shapes, sh)
	}
	var errs []error
	for i := range a.Shapes {
		if a.Shapes[i].DataSize == 0 {
			continue
		}
		if err := a.loadSolids(b, i); err != nil {
			errs = append(errs, fmt.Errorf("shape %v: %w", i, err))
		}
	}
	return a, errors.Join(errs...)
}

// loadSolids reads the Havok data of shape i. The engine lists the pieces of a compound or a
// set in the same order as Havok does, which ties materials and filters to the geometry.
func (a *Actor) loadSolids(b buf, i int) error {
	s := &a.Shapes[i]
	rel, _ := b.u32(s.offset + 0x8c)
	at := s.offset + int(rel)
	if at < 0 || at+16 > len(b) || string(b[at:at+4]) != "SH  " {
		return fmt.Errorf("no shape data at 0x%x", at)
	}
	data, _ := b.u32(at + 8)
	f, err := havok.Open(b, at+int(data))
	if err != nil {
		return err
	}
	root, ok := f.Root()
	if !ok {
		return errors.New("empty shape data")
	}
	children := func(inSet bool, role Role) []int {
		var out []int
		for k := range a.Shapes {
			c := &a.Shapes[k]
			if c.IsChild() && c.InSet() == inSet && (!inSet || c.Role() == role) {
				out = append(out, k)
			}
		}
		return out
	}
	if s.Kind != ShapeSet {
		return a.addSolids(root, s.Matrix, i, children(false, 0), Solid{}, 0)
	}
	// hknpLodShape: slot N holds the shape for role N; unused slots repeat another one.
	variants, err := root.Field("variants")
	if err != nil {
		return err
	}
	var errs []error
	for k := range a.Shapes {
		m := &a.Shapes[k]
		if !m.InSet() || m.IsChild() {
			continue
		}
		slot := variants
		slot.Offset += 8 * int(m.Role())
		sub, _, ok, err := slot.Deref()
		if err != nil || !ok {
			errs = append(errs, fmt.Errorf("role %v has no shape (%v)", m.Role(), err))
			continue
		}
		if err := a.addSolids(sub, m.Matrix, k, children(true, m.Role()), Solid{Role: m.Role(), InSet: true}, 0); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// addSolids adds the geometry of a Havok shape. self describes the shape, kids its pieces when
// it is a compound.
func (a *Actor) addSolids(r havok.Ref, m mgl32.Mat4, self int, kids []int, base Solid, depth int) error {
	if depth > 4 {
		return errors.New("shapes nested too deep")
	}
	f := r.F
	switch {
	case f.Is(r.Type, "hknpCompoundShape"):
		inst, err := r.Field("instances")
		if err != nil {
			return err
		}
		list, err := inst.ArrayField("elements")
		if err != nil {
			return err
		}
		var errs []error
		for i := range list.Count {
			e := list.At(i)
			im, shape, ok, err := instance(e)
			if err != nil {
				errs = append(errs, fmt.Errorf("piece %v: %w", i, err))
				continue
			}
			if !ok {
				continue
			}
			who := self
			if len(kids) == list.Count {
				who = kids[i]
			}
			if err := a.addSolids(shape, m.Mul4(im), who, nil, base, depth+1); err != nil {
				errs = append(errs, fmt.Errorf("piece %v: %w", i, err))
			}
		}
		return errors.Join(errs...)
	case f.Is(r.Type, "hknpCompressedMeshShape"):
		s := base
		s.Shape, s.Kind = self, ShapeMesh
		if err := readMesh(r, &s); err != nil {
			return err
		}
		a.place(s, m)
		return nil
	case f.Is(r.Type, "hknpConvexShape"):
		s := base
		s.Shape, s.Kind = self, ShapeHull
		if err := readHull(r, &s); err != nil {
			return err
		}
		switch {
		case f.Is(r.Type, "hknpSphereShape"):
			s.Kind = ShapeSphere
		case f.Is(r.Type, "hknpCapsuleShape"):
			s.Kind = ShapeCapsule
		case f.Is(r.Type, "hknpBoxShape"):
			s.Kind = ShapeBox
		}
		if s.Kind == ShapeSphere || s.Kind == ShapeCapsule {
			if len(s.Vertices) == 0 {
				return errors.New("round shape without a centre")
			}
			s.Vertices, s.Faces = Capsule(s.Vertices[0], s.Vertices[len(s.Vertices)-1], s.Radius)
		}
		a.place(s, m)
		return nil
	}
	return fmt.Errorf("%v is not known", f.TypeName(r.Type))
}

func (a *Actor) place(s Solid, m mgl32.Mat4) {
	if m != mgl32.Ident4() {
		for i, v := range s.Vertices {
			s.Vertices[i] = m.Mul4x1(v.Vec4(1)).Vec3()
		}
		if m.Mat3().Det() < 0 { // mirrored: keep the faces pointing outwards
			flipFaces(&s)
		}
	}
	a.Solids = append(a.Solids, s)
}

// instance reads one placed shape: transform (rotation columns, then translation), scale, shape.
func instance(e havok.Ref) (m mgl32.Mat4, shape havok.Ref, ok bool, err error) {
	if emptyRef, err := e.Field("isEmpty"); err == nil {
		if v, err := emptyRef.U32(); err == nil && v&0xff != 0 {
			return m, shape, false, nil
		}
	}
	sr, err := e.Field("shape")
	if err != nil {
		return m, shape, false, err
	}
	shape, _, ok, err = sr.Deref()
	if err != nil || !ok {
		return m, shape, false, err
	}
	tr, err := e.Field("transform")
	if err != nil {
		return m, shape, false, err
	}
	t, err := tr.Floats(16)
	if err != nil {
		return m, shape, false, err
	}
	sc, err := e.Field("scale")
	if err != nil {
		return m, shape, false, err
	}
	scale, err := sc.Floats(3)
	if err != nil {
		return m, shape, false, err
	}
	copy(m[:], t)
	m[3], m[7], m[11], m[15] = 0, 0, 0, 1 // the fourth components hold no data
	return m.Mul4(mgl32.Scale3D(scale[0], scale[1], scale[2])), shape, true, nil
}

func readHull(r havok.Ref, s *Solid) error {
	if rad, err := r.Field("convexRadius"); err == nil {
		if v, err := rad.Floats(1); err == nil {
			s.Radius = v[0]
		}
	}
	hull, err := r.Field("hull")
	if err != nil {
		return err
	}
	verts, err := hull.ArrayField("vertices")
	if err != nil {
		return err
	}
	if verts.Stride < 12 && verts.Count > 0 {
		return fmt.Errorf("hull points of %v bytes", verts.Stride)
	}
	for i := range verts.Count {
		v, err := verts.At(i).Floats(3)
		if err != nil {
			return err
		}
		s.Vertices = append(s.Vertices, mgl32.Vec3{v[0], v[1], v[2]})
	}
	faces, err := hull.ArrayField("faces")
	if err != nil {
		return err
	}
	indices, err := hull.ArrayField("indices")
	if err != nil {
		return err
	}
	if faces.Count > 0 && faces.Stride != 4 || indices.Count > 0 && indices.Stride != 1 {
		return errors.New("hull faces have another layout")
	}
	fb, ib := faces.Bytes(), indices.Bytes()
	for i := range faces.Count {
		first, n := int(binary.LittleEndian.Uint16(fb[4*i:])), int(fb[4*i+2])
		if first+n > len(ib) {
			return errors.New("hull face runs past the index list")
		}
		if n < 3 {
			continue
		}
		face := make([]uint32, n)
		for k := range face {
			face[k] = uint32(ib[first+k])
			if int(face[k]) >= len(s.Vertices) {
				return errors.New("hull face uses a missing point")
			}
		}
		s.Faces = append(s.Faces, face)
	}
	if hullVolume(s) < 0 { // a few four-point hulls list their faces the other way round
		flipFaces(s)
	}
	return nil
}

func hullVolume(s *Solid) (v float64) {
	if len(s.Vertices) == 0 {
		return 0
	}
	o := s.Vertices[0]
	for _, f := range s.Faces {
		for i := 1; i+1 < len(f); i++ {
			// measured from a point of the hull: far from the origin, rounding would drown it
			a, b, c := s.Vertices[f[0]].Sub(o), s.Vertices[f[i]].Sub(o), s.Vertices[f[i+1]].Sub(o)
			v += float64(a.Dot(b.Cross(c)))
		}
	}
	return v / 6
}

func flipFaces(s *Solid) {
	for _, f := range s.Faces {
		slices.Reverse(f)
	}
}

// readMesh unpacks a compressed triangle mesh: sections with their own scale, points packed in
// 11/11/10 bits, points shared between sections in 21/21/22 bits over the whole box.
func readMesh(r havok.Ref, s *Solid) error {
	dr, err := r.Field("data")
	if err != nil {
		return err
	}
	data, _, ok, err := dr.Deref()
	if err != nil || !ok {
		return fmt.Errorf("mesh without data (%v)", err)
	}
	tree, err := data.Field("meshTree")
	if err != nil {
		return err
	}
	dom, err := tree.Field("domain")
	if err != nil {
		return err
	}
	box, err := dom.Floats(8)
	if err != nil {
		return err
	}
	var arr [5]havok.Array
	for i, name := range []string{"sections", "primitives", "sharedVerticesIndex", "packedVertices", "sharedVertices"} {
		if arr[i], err = tree.ArrayField(name); err != nil {
			return err
		}
		if want := []int{0, 4, 2, 4, 8}[i]; want != 0 && arr[i].Count > 0 && arr[i].Stride != want {
			return fmt.Errorf("mesh %v of %v bytes", name, arr[i].Stride)
		}
	}
	sections, prims, sharedIdx, packed, shared := arr[0], arr[1].Bytes(), arr[2].Bytes(), arr[3].Bytes(), arr[4].Bytes()
	le := binary.LittleEndian

	index := map[[2]uint32]uint32{} // section (or all ones for shared) and point -> vertex
	for si := range sections.Count {
		sec := sections.At(si)
		cp, err := sec.Field("codecParms")
		if err != nil {
			return err
		}
		codec, err := cp.Floats(6)
		if err != nil {
			return err
		}
		var first [3]int
		for i, name := range []string{"firstPackedVertexIndex", "firstSharedVertexIndex", "firstPrimitiveIndex"} {
			fr, err := sec.Field(name)
			if err != nil {
				return err
			}
			v, err := fr.U32()
			if err != nil {
				return err
			}
			first[i] = int(v)
		}
		var num [2]int
		for i, name := range []string{"numPackedVertices", "numPrimitives"} {
			fr, err := sec.Field(name)
			if err != nil {
				return err
			}
			v, err := fr.U32()
			if err != nil {
				return err
			}
			num[i] = int(v & 0xff)
		}
		vertex := func(x int) (uint32, error) {
			var key [2]uint32
			var pos mgl32.Vec3
			if x < num[0] {
				o := 4 * (first[0] + x)
				if o+4 > len(packed) {
					return 0, errors.New("mesh point outside the list")
				}
				w := le.Uint32(packed[o:])
				q := [3]uint32{w & 0x7ff, w >> 11 & 0x7ff, w >> 22}
				for k := range 3 {
					pos[k] = codec[k] + float32(q[k])*codec[3+k]
				}
				key = [2]uint32{uint32(si), uint32(x)}
			} else {
				o := 2 * (x - num[0] + first[1])
				if o+2 > len(sharedIdx) {
					return 0, errors.New("mesh point outside the shared list")
				}
				j := int(le.Uint16(sharedIdx[o:]))
				if 8*j+8 > len(shared) {
					return 0, errors.New("shared mesh point outside the list")
				}
				w := le.Uint64(shared[8*j:])
				q := [3]float64{float64(w&0x1fffff) / (1<<21 - 1), float64(w>>21&0x1fffff) / (1<<21 - 1), float64(w>>42) / (1<<22 - 1)}
				for k := range 3 {
					pos[k] = float32(float64(box[k]) + q[k]*(float64(box[4+k])-float64(box[k])))
				}
				key = [2]uint32{math.MaxUint32, uint32(j)}
			}
			if v, ok := index[key]; ok {
				return v, nil
			}
			v := uint32(len(s.Vertices))
			index[key] = v
			s.Vertices = append(s.Vertices, pos)
			return v, nil
		}
		for p := range num[1] {
			o := 4 * (first[2] + p)
			if o+4 > len(prims) {
				return errors.New("mesh triangle outside the list")
			}
			q := prims[o : o+4]
			if q[0] == 0xde && q[1] == 0xad { // filler
				continue
			}
			n := 4
			if q[2] == q[3] {
				n = 3
			}
			face := make([]uint32, n)
			for k := range face {
				if face[k], err = vertex(int(q[k])); err != nil {
					return err
				}
			}
			s.Faces = append(s.Faces, face)
		}
	}
	return nil
}

// Capsule makes a round-ended cylinder between a and b (a sphere when they are the same point).
func Capsule(a, b mgl32.Vec3, radius float32) (verts []mgl32.Vec3, faces [][]uint32) {
	const around, half = 16, 4 // segments round the axis, rings per half ball
	axis := b.Sub(a)
	z := mgl32.Vec3{0, 0, 1}
	if l := axis.Len(); l > 1e-6 {
		z = axis.Mul(1 / l)
	}
	x := mgl32.Vec3{1, 0, 0}
	if mgl32.Abs(z[0]) > 0.9 {
		x = mgl32.Vec3{0, 1, 0}
	}
	y := z.Cross(x).Normalize()
	x = y.Cross(z)

	verts = append(verts, a.Sub(z.Mul(radius)))
	rings := 0
	ring := func(centre mgl32.Vec3, angle float64) {
		sin, cos := math.Sincos(angle)
		for i := range around {
			s, c := math.Sincos(2 * math.Pi * float64(i) / around)
			dir := x.Mul(float32(c * cos)).Add(y.Mul(float32(s * cos))).Add(z.Mul(float32(sin)))
			verts = append(verts, centre.Add(dir.Mul(radius)))
		}
		rings++
	}
	for i := 1; i <= half; i++ {
		ring(a, -math.Pi/2+math.Pi/2*float64(i)/half)
	}
	if axis.Len() > 1e-6 {
		ring(b, 0)
	}
	for i := 1; i < half; i++ {
		ring(b, math.Pi/2*float64(i)/half)
	}
	top := uint32(len(verts))
	verts = append(verts, b.Add(z.Mul(radius)))
	at := func(r, i int) uint32 { return uint32(1 + r*around + i%around) }
	for i := range around {
		faces = append(faces, []uint32{0, at(0, i+1), at(0, i)})
		for r := range rings - 1 {
			faces = append(faces, []uint32{at(r, i), at(r, i+1), at(r+1, i+1), at(r+1, i)})
		}
		faces = append(faces, []uint32{at(rings-1, i), at(rings-1, i+1), top})
	}
	return verts, faces
}
