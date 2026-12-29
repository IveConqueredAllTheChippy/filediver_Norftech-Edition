// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

// Package particles reads the particle effects of both Helldivers games and plays them
// (FORK.md 131, 180). The playback is an approximation: collisions, attraction to moving
// points and the vector fields' exact shape are left out.
//
// An effect is a list of systems. Each system keeps an array of particles, whose
// properties ("channels": position, velocity, age, size, ...) are at byte offsets
// that differ between systems, and has three lists of small operations: the ones
// that set up a new particle, the ones that run every frame, and the ones that turn
// particles into something visible.
package particles

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/xypwn/filediver/stingray"
)

// Version is the first word of Helldivers 1's particle files.
const Version = 0xf5

var ErrVersion = errors.New("not a known kind of particle effect")

// Op is one operation. Args are its raw arguments; many are offsets of channels.
type Op struct {
	Type uint32
	Args []uint32
	// Offset is the operation's place in the file, from the start of its list
	// (visualizers: of the visualizer). Helldivers 2 only.
	Offset int
}

func (o Op) Float(i int) float32 {
	if i < 0 || i >= len(o.Args) {
		return 0
	}
	f := math.Float32frombits(o.Args[i])
	if f != f || math.IsInf(float64(f), 0) {
		return 0
	}
	return f
}

func (o Op) Vec3(i int) mgl32.Vec3 { return mgl32.Vec3{o.Float(i), o.Float(i + 1), o.Float(i + 2)} }

func (o Op) arg(i int) uint32 {
	if i < 0 || i >= len(o.Args) {
		return 0
	}
	return o.Args[i]
}

// curvePoints is the number of points of every curve. Unused ones are at time 10000.
const curvePoints = 10

// Curve is a piecewise linear function over a particle's (or an effect's) life, 0 to 1.
type Curve struct{ X, Y []float32 }

// Curve reads the curve whose times begin at argument i, and its values at j.
// stride is the distance between two values.
func (o Op) curve(i, j, stride int) Curve {
	var c Curve
	for k := range curvePoints {
		x := o.Float(i + k)
		if x > 1000 {
			break
		}
		c.X, c.Y = append(c.X, x), append(c.Y, o.Float(j+k*stride))
	}
	return c
}

func (c Curve) At(x float32) float32 {
	if len(c.X) == 0 {
		return 1
	}
	for i := range c.X {
		if x > c.X[i] {
			continue
		}
		if i == 0 || c.X[i] <= c.X[i-1] {
			return c.Y[i]
		}
		return c.Y[i-1] + (c.Y[i]-c.Y[i-1])*(x-c.X[i-1])/(c.X[i]-c.X[i-1])
	}
	return c.Y[len(c.Y)-1]
}

// Operations for new particles.
const (
	InitZero         = 0  // offset, bytes
	InitRandom       = 1  // offset, min, max
	InitConeVelocity = 2  // velocity, speed min max, angle min max, direction
	InitPoint        = 3  // x, y, z of the position (channel 0)
	InitBox          = 4  // position, min, max
	InitFrame        = 5  // frame, first, last, ?
	InitZeroVector   = 6  // velocity
	InitBoxVelocity  = 8  // velocity, min, max
	InitAxes         = 9  // two directions, min, max
	InitDirection    = 10 // direction, min, max
	InitCylinder     = 11 // position, radius min max, height min max, angle min max, links to variables
	InitRadial       = 12 // position, velocity, outwards min max, up min max, sideways min max
	InitPoints       = 13 // position, 4 unknown, number, a position and a normal each
	InitNumber       = 15 // offset, value
	InitUp           = 16 // direction, x, y, z
)

// Operations that run every frame.
const (
	SimAge            = 0  // age, life
	SimMove           = 1  // position, velocity
	SimMoveCurve      = 2  // position, velocity, age, life, speed curve
	SimAccelerate     = 3  // velocity, acceleration
	SimFrame          = 4  // frame, age, life, first, last, mode, frames per second
	SimSpin           = 5  // rotation, speed, age, life, curve
	SimAttract        = 7  //
	SimEmitRate       = 11 // per second min max, curve over the effect's life
	SimEmitBurst      = 12 // 10 pairs of time, count
	SimFollow         = 16
	SimMoveCurveAxes  = 20 // position, velocity, 4 offsets, speed curve
	SimCollide        = 21
	SimCollisionReact = 22
	SimFieldSample    = 24 // position, result, name of the vector field
	SimFieldApply     = 25 // field, velocity, strength
)

// Operations that turn particles into something visible.
const (
	VisCopyVector = 0  // from, to
	VisConstant   = 1  // value, to, component
	VisSize       = 3  // from, age, life, to, curve, ?, axis (0 = width, 1 = height, 2 = both)
	VisFrame      = 4  // frame, to, ?, first, last
	VisColor      = 5  // age, life, opacity curve, colour curve, to, has brightness, brightness
	VisCopy       = 6  // from, to, ?
	VisAlign      = 13 // velocity, to
	VisStretch    = 11 // velocity, size, speed min max, scale min max
	VisColorLight = 15 // like VisColor
)

var (
	// Words of each operation, with its type. InitPoints has more, see loadOps.
	initLengths = map[uint32]int{0: 3, 1: 4, 2: 9, 3: 4, 4: 8, 5: 5, 6: 2, 7: 4, 8: 8, 9: 9, 10: 8, 11: 11, 12: 9, 13: 7, 15: 3, 16: 5}
	simLengths  = map[uint32]int{0: 3, 1: 3, 2: 27, 3: 5, 4: 8, 5: 25, 7: 7, 8: 7, 11: 24, 12: 22, 16: 5, 17: 6, 18: 4, 19: 3, 20: 28, 21: 8, 22: 14, 24: 4, 25: 6}
	visLengths  = map[uint32]int{0: 3, 1: 4, 3: 27, 4: 6, 5: 66, 6: 4, 7: 3, 9: 8, 10: 3, 11: 7, 12: 7, 13: 3, 15: 66, 16: 7}
)

type VisualizerType uint32

const (
	Billboard VisualizerType = iota
	Light
	Mesh
	Quad  // Helldivers 2: a sprite that lies in its own plane
	Decal // Helldivers 2: paints the ground
)

func (t VisualizerType) String() string {
	switch t {
	case Billboard:
		return "billboard"
	case Light:
		return "light"
	case Mesh:
		return "mesh"
	case Quad:
		return "flat sprite"
	case Decal:
		return "decal"
	}
	return fmt.Sprintf("visualizer %d", uint32(t))
}

type Visualizer struct {
	Type VisualizerType
	// Material is the slot in the material file with the effect's name (billboards).
	Material stingray.ThinHash
	// Unit and UnitMaterial are what a mesh visualizer draws.
	// In Helldivers 2, UnitMaterial is the material file of every visualizer but lights.
	Unit, UnitMaterial stingray.Hash
	Ops                []Op

	// The rest is for Helldivers 2 only.
	UnitMesh   stingray.ThinHash   // of Unit
	Sorted     bool                // drawn back to front
	Outline    []mgl32.Vec2        // the part of the sprite that isn't empty
	Inputs     []stingray.ThinHash // values the material takes
	Light      LightInfo
	FileOffset int // from the start of the system
	materialAt int // from FileOffset; 0 for lights
	places     map[uint32]vertexPlace
	has        [numSlots]bool
}

type LightKind uint32

const (
	LightPoint LightKind = 0
	LightSpot  LightKind = 1
)

type LightInfo struct {
	Kind                     LightKind
	Flags                    uint32
	FalloffStart, FalloffEnd float32 // times the particle's size
	ExtraSize                float32
	Intensity                float32
	InnerAngle, OuterAngle   float32 // radians
}

type System struct {
	MaxParticles uint32
	Stride       uint32 // bytes of one particle
	Transform    mgl32.Mat4
	Radius       float32
	Init, Sim    []Op
	Visualizers  []Visualizer

	// The rest is for Helldivers 2 only.
	Position, Velocity       int32 // channels, -1 if there is none
	MinDistance, MaxDistance float32
	Collides                 bool
	FileOffset               int
	initOffset, simOffset    int // from FileOffset
}

type Variable struct {
	Name  stingray.ThinHash
	Value mgl32.Vec3
}

type Effect struct {
	Version   uint32
	Lifetime  float32 // seconds
	Variables []Variable
	Systems   []System

	// The rest is for Helldivers 2 only.
	HD2         bool
	LifetimeMin float32 // the lifetime is random between this and Lifetime
	MaxPlaying  uint32  // at once; 0 = any number
	MaxDistance float32
	Replacement stingray.Hash       // plays instead when there are too many
	Names       []stingray.ThinHash // that the game may ask for
}

// Endless tells whether the effect plays until the game stops it.
func (e *Effect) Endless() bool { return e.Lifetime > 1e6 }

const (
	effectHeaderSize = 0x1c
	systemHeaderSize = 0xc4
	maxStride        = 1024
)

// Load reads a particle effect of either game.
func Load(b []byte) (*Effect, error) {
	if IsHD2(b) {
		return LoadHD2(b)
	}
	u32 := func(off int) uint32 { return binary.LittleEndian.Uint32(b[off:]) }
	f32 := func(off int) float32 { return math.Float32frombits(u32(off)) }
	if len(b) < effectHeaderSize {
		return nil, errors.New("particle file is too short")
	}
	if u32(0) != Version {
		return nil, ErrVersion
	}
	e := &Effect{Version: Version, Lifetime: f32(4), LifetimeMin: f32(4)}
	numVariables, numSystems := int(u32(0x14)), int(u32(0x18))
	off := effectHeaderSize
	if numVariables < 0 || numVariables > (len(b)-off)/16 {
		return nil, errors.New("particle file ends in its variables")
	}
	for i := range numVariables {
		v := off + 4*numVariables + 12*i
		e.Variables = append(e.Variables, Variable{
			Name:  stingray.ThinHash{Value: u32(off + 4*i)},
			Value: mgl32.Vec3{f32(v), f32(v + 4), f32(v + 8)},
		})
	}
	off += 16 * numVariables
	for i := range numSystems {
		if len(b)-off < systemHeaderSize {
			return nil, fmt.Errorf("particle file ends in system %v", i)
		}
		size := int(u32(off + 0xc0))
		if size < systemHeaderSize || size > len(b)-off {
			return nil, fmt.Errorf("system %v: bad size %v", i, size)
		}
		s, err := loadSystem(b[off : off+size])
		if err != nil {
			return nil, fmt.Errorf("system %v: %w", i, err)
		}
		e.Systems = append(e.Systems, *s)
		off += size
	}
	return e, nil
}

func loadSystem(b []byte) (*System, error) {
	words := make([]uint32, len(b)/4)
	for i := range words {
		words[i] = binary.LittleEndian.Uint32(b[4*i:])
	}
	f32 := func(off int) float32 { return math.Float32frombits(words[off/4]) }
	s := &System{MaxParticles: words[0], Stride: words[2], Radius: f32(0x98)}
	for i := range s.Transform {
		s.Transform[i] = f32(0x58 + 4*i)
	}
	if s.MaxParticles == 0 {
		return s, nil
	}
	if s.Stride == 0 || s.Stride%4 != 0 || s.Stride > maxStride {
		return nil, fmt.Errorf("bad particle size %v", s.Stride)
	}
	section := func(from, to uint32) ([]uint32, error) {
		if from%4 != 0 || to%4 != 0 || from < systemHeaderSize || from > to || int(to) > len(b) {
			return nil, fmt.Errorf("bad section %#x to %#x", from, to)
		}
		return words[from/4 : to/4], nil
	}
	initOff, simOff, visOff := words[0xa8/4], words[0xb0/4], words[0xbc/4]
	sec, err := section(initOff, simOff)
	if err != nil {
		return nil, err
	}
	if s.Init, err = loadOps(sec, words[0xa4/4], initLengths); err != nil {
		return nil, fmt.Errorf("new particles: %w", err)
	}
	if sec, err = section(simOff, visOff); err != nil {
		return nil, err
	}
	if s.Sim, err = loadOps(sec, words[0xac/4], simLengths); err != nil {
		return nil, fmt.Errorf("simulation: %w", err)
	}
	if sec, err = section(visOff, uint32(len(b))&^3); err != nil {
		return nil, err
	}
	for i := range words[0xb8/4] {
		vis, rest, err := loadVisualizer(sec)
		if err != nil {
			return nil, fmt.Errorf("visualizer %v: %w", i, err)
		}
		s.Visualizers = append(s.Visualizers, *vis)
		sec = rest
	}
	return s, nil
}

func loadOps(words []uint32, n uint32, lengths map[uint32]int) ([]Op, error) {
	var ops []Op
	for range n {
		if len(words) == 0 {
			return nil, errors.New("operations end early")
		}
		length, ok := lengths[words[0]]
		if !ok {
			return nil, fmt.Errorf("unknown operation %v", words[0])
		}
		if words[0] == InitPoints && length == 7 && len(words) >= length {
			length += 6 * min(int(words[length-1]), len(words)) // positions and normals
		}
		if length > len(words) {
			return nil, errors.New("operations end early")
		}
		ops = append(ops, Op{Type: words[0], Args: words[1:length]})
		words = words[length:]
	}
	return ops, nil
}

func loadVisualizer(w []uint32) (v *Visualizer, rest []uint32, err error) {
	if len(w) == 0 {
		return nil, nil, errors.New("missing")
	}
	v = &Visualizer{Type: VisualizerType(w[0])}
	var header int // of the vertex layout: stride, number of operations, their offset, their end
	switch v.Type {
	case Billboard:
		header = 54
	case Light:
		header = 59
	case Mesh:
		header = 58
	default:
		return nil, nil, fmt.Errorf("unknown type %v", w[0])
	}
	if len(w) < header+4 {
		return nil, nil, errors.New("too short")
	}
	hash := func(i int) stingray.Hash { return stingray.Hash{Value: uint64(w[i]) | uint64(w[i+1])<<32} }
	switch v.Type {
	case Billboard:
		v.Material.Value = w[1]
	case Mesh:
		v.Unit, v.UnitMaterial = hash(1), hash(5)
	}
	from, to := uint64(w[header+2])/4+1, uint64(w[header+3])/4+1
	if from > to || to > uint64(len(w)) {
		return nil, nil, errors.New("bad operations")
	}
	if v.Ops, err = loadOps(w[from:to], w[header+1], visLengths); err != nil {
		return nil, nil, err
	}
	return v, w[to:], nil
}
