// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package particles

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"slices"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/xypwn/filediver/stingray"
)

// Helldivers 2's particle files (FORK.md 180). They follow the same plan as Helldivers 1's,
// with other numbers for the operations and curves that bend between their keys.
// Layouts: docs/notes/stingray-particles.md.

// Versions of Helldivers 2's particle files that are known to the last byte.
const (
	VersionHD2August2023 = 0x68
	VersionHD2           = 0x73
)

// IsHD2 tells whether b looks like a particle effect of Helldivers 2.
func IsHD2(b []byte) bool {
	if len(b) < 4 {
		return false
	}
	v := binary.LittleEndian.Uint32(b)
	return v >= VersionHD2August2023 && v < Version
}

// Operations for new particles (Helldivers 2). Comments list the arguments; "channel" is the
// place of a value in the particle.
const (
	InitHD2Zero             = 0  // channel, bytes
	InitHD2Random           = 1  // channel, min, max
	InitHD2ConeVelocity     = 2  // channel, speed min max, angle min max, direction, curve over the effect, world axes, variable
	InitHD2Sphere           = 3  // channel, radius min max
	InitHD2Box              = 4  // channel, min, max
	InitHD2BoxOnGround      = 5  // like InitHD2Box, collision filter
	InitHD2Frame            = 6  // channel, first, last
	InitHD2ZeroVector       = 7  // channel
	InitHD2Copy             = 8  // from, to, bytes
	InitHD2BoxVelocity      = 9  // channel, min, max, curve over the effect, world axes, variable
	InitHD2Axes             = 10 // up channel, side channel, min, max
	InitHD2Direction        = 11 // channel, min, max, world axes
	InitHD2Cylinder         = 12 // channel, radius min max, height min max, angle min max, 3 variables
	InitHD2CylinderOnGround = 13 // like InitHD2Cylinder, collision filter
	InitHD2Radial           = 14 // position, velocity, outwards min max, up min max, sideways min max, curve, world axes, variable
	InitHD2BetweenVariables = 15 // channel, two variables
	InitHD2Number           = 18 // channel, value
	InitHD2FixedDirection   = 19 // channel, x, y, z
	InitHD2ConeDirection    = 22 // channel, angle min max, axis
	InitHD2Counter          = 23 // channel
	InitHD2Orientation      = 24 // 3 channels, 3 angle ranges, axis
	InitHD2OrientationSpin  = 25 // orientation, spin, 3 angle ranges, axis, speed min max
	InitHD2CountUp          = 26 // channel, step
	InitHD2SphereOverTime   = 28 // channel, ?, radius min max, curve over the effect
)

// Operations that run every frame (Helldivers 2). Arguments as in version 0x73.
const (
	SimHD2Age            = 0  // age, second age or -1, life, trail or -1, group size
	SimHD2Move           = 1  // position, velocity, multiplier or -1
	SimHD2MoveCurve      = 2  // position, velocity, age, life, speed curve, ...
	SimHD2Accelerate     = 3  // velocity, acceleration, multiplier or -1, local axes
	SimHD2Frame          = 4  // channel, first, last, loop, frames per second
	SimHD2Spin           = 5  // rotation, speed, age, life, curve
	SimHD2EmitPerSecond  = 7  // position, counter, per second, system, velocity, velocity kept
	SimHD2EmitPerMetre   = 8  // position, age, second age, life, counter, per metre, system, limit, velocity, velocity kept
	SimHD2EmitRate       = 11 // per second min max, curve over the effect, system, multiplier, velocity kept, spread, ?
	SimHD2EmitBurst      = 12 // 10 of (time, min, max), velocity kept, system, multiplier
	SimHD2EmitMoved      = 13 // per metre the effect moves, system, velocity kept
	SimHD2Follow         = 17 // position, ...
	SimHD2Beam           = 18 // position, side, length, two variables
	SimHD2FromVariable   = 19 // channel, component, variable
	SimHD2Multiply       = 20 // channel, channel
	SimHD2Orbit          = 21 // position, velocity, angular speed, ?, life, age, curve, local
	SimHD2SampleWind     = 25 // position, result, life, age, curve, ?
	SimHD2ApplyWind      = 26 // wind, velocity, strength, noise, drag
	SimHD2Drag           = 28 // velocity, age, life, amount, curve, multiplier or -1, flag
	SimHD2SpinAxes       = 29 // 3 axes, speed, angle, which axis, age, life, curve
	SimHD2FaceVelocity   = 30 // velocity, up, side, speed
	SimHD2CollisionReact = 32 // channel, system or -1, kill
	SimHD2EmitOnEvent    = 33 // name (EventAny = whichever), system, min, max, velocity kept
	SimHD2Tumble         = 34 // 3 axes, speed, age, life, ..., curve
	SimHD2ApplySpin      = 35 // orientation, spin
	SimHD2EmitTimeline   = 36 // position, velocity, age, counter, 10 of (seconds, min, max, velocity kept min, system, velocity kept max)
	SimHD2MessageToGame  = 37
)

// Operations that turn particles into something visible (Helldivers 2). "to" is a place in
// the vertex, see VertexSlot.
const (
	VisHD2CopyVector   = 0  // from, to
	VisHD2Constant     = 1  // value, to, component
	VisHD2ConstantAll  = 3  // value, to, number of components
	VisHD2Size         = 4  // random size, age, life, to, curve, use the effect's time, axis (0 width, 1 height, 2 depth, 3 all)
	VisHD2Color        = 5  // age, life, opacity curve, opacity curve over the effect, colours, colour time or -1, to, format, brightness, has brightness
	VisHD2Copy         = 6  // from, to, component
	VisHD2FadeDistance = 9  // guess: to, ?, distances
	VisHD2FaceCamera   = 10 // guess
	VisHD2Stretch      = 11 // velocity, size to, speed min max, scale min max
	VisHD2Direction    = 13 // from, to
	VisHD2ColorLight   = 15 // age, life, opacity curve, colours, colour time or -1, to, has brightness, brightness
	VisHD2TurnAxes     = 16 // rotation, up to, side to, axis, local
	VisHD2AgeLife      = 17 // age, life, to
	VisHD2ColorCurves  = 18 // age, life, 4 curves, to, flag, channel
	VisHD2Orientation  = 19 // orientation, 2 to
)

const (
	hd2HeaderSize       = 0x48 // of the August 2023 version; newer ones have 8 bytes more
	hd2SystemHeaderSize = 0x108
	curveWords          = 4 * curvePoints
)

// hd2Layout holds what differs between the versions.
type hd2Layout struct {
	extraHeader     int // bytes added to the effect's header; the first 4 of them at 0xc
	init, sim, vis  map[uint32]int
	visSizes        [5]int // of the drawing entries, without their type and operations
	halfFloatFormat uint32
}

var (
	hd2InitLengths = map[uint32]int{0: 3, 1: 4, 2: 53, 3: 4, 4: 8, 5: 9, 6: 4, 7: 2, 8: 4, 9: 52, 10: 9, 11: 9, 12: 11, 13: 12,
		14: 53, 15: 4, 18: 3, 19: 5, 22: 7, 23: 2, 24: 13, 25: 14, 26: 3, 28: 45}
	hd2Layout2023 = hd2Layout{
		init: hd2InitLengths,
		sim: map[uint32]int{0: 5, 1: 4, 2: 48, 3: 7, 4: 6, 5: 45, 6: 6, 7: 7, 8: 7, 9: 57, 10: 8, 11: 47, 12: 34, 13: 4, 14: 10,
			15: 8, 16: 3, 17: 5, 18: 6, 19: 4, 20: 3, 21: 48, 22: 6, 23: 10, 24: 3, 25: 46, 26: 6, 28: 47, 29: 49, 30: 5,
			31: 6, 32: 4, 33: 6, 34: 50, 35: 3, 36: 65, 37: 4},
		vis:             map[uint32]int{0: 3, 1: 4, 3: 4, 4: 47, 5: 127, 6: 4, 11: 7, 13: 3, 15: 86, 16: 8, 17: 4, 18: 166, 19: 4},
		visSizes:        [5]int{0xfc, 0xfc, 0xf4, 0xf4, 0xf0},
		halfFloatFormat: 31,
	}
	hd2LayoutLive = hd2Layout{
		extraHeader: 8,
		init:        hd2InitLengths,
		sim: map[uint32]int{0: 6, 1: 4, 2: 48, 3: 7, 4: 6, 5: 45, 7: 7, 8: 11, 9: 57, 10: 8, 11: 48, 12: 34, 13: 4, 14: 10,
			15: 8, 16: 3, 17: 5, 18: 6, 19: 4, 20: 3, 21: 48, 22: 6, 23: 10, 24: 3, 25: 46, 26: 6, 28: 47, 29: 49, 30: 5,
			31: 6, 32: 4, 33: 6, 34: 50, 35: 3, 36: 65, 37: 6},
		vis: map[uint32]int{0: 3, 1: 4, 3: 4, 4: 47, 5: 128, 6: 4, 9: 8, 10: 4, 11: 7, 13: 3, 15: 87, 16: 8, 17: 4, 18: 166, 19: 4},
		// 0x100 and so on, counted from the end of the type
		visSizes:        [5]int{0x100, 0x100, 0xf8, 0xf8, 0x110},
		halfFloatFormat: 35,
	}
)

// VertexSlot is what a value of a drawn particle means.
type VertexSlot uint8

const (
	SlotPosition VertexSlot = iota
	SlotUp                  // normal in the file: the sprite's up side
	SlotSide                // tangent in the file: the sprite's right side
	SlotColor
	SlotColor2
	SlotRotation
	SlotFrame
	SlotAgeLife
	SlotFrame2
	SlotSize
	numSlots
	slotNone = numSlots
)

// Place is a value of a drawn particle: which one, and its first component.
type vertexPlace struct {
	slot      VertexSlot
	component uint8
}

func hd2Slot(meaning, set uint32) VertexSlot {
	switch meaning {
	case 0:
		return SlotPosition
	case 2:
		return SlotUp
	case 3:
		return SlotSide
	case 5:
		if set == 0 {
			return SlotColor
		}
		return SlotColor2
	case 4:
		switch set {
		case 1:
			return SlotRotation
		case 4:
			return SlotFrame
		case 5:
			return SlotAgeLife
		case 6:
			return SlotFrame2
		case 7:
			return SlotSize
		}
	}
	return slotNone
}

// LoadHD2 reads a particle effect of Helldivers 2. Versions between the two known ones are
// tried with both layouts; a layout only passes if it accounts for every byte.
func LoadHD2(b []byte) (*Effect, error) {
	if !IsHD2(b) {
		return nil, ErrVersion
	}
	first, second := &hd2LayoutLive, &hd2Layout2023
	version := binary.LittleEndian.Uint32(b)
	if version == VersionHD2August2023 {
		first, second = second, first
	}
	e, err := loadHD2(b, first)
	if err != nil && version != VersionHD2August2023 && version != VersionHD2 {
		if e, err2 := loadHD2(b, second); err2 == nil {
			return e, nil
		}
		return nil, fmt.Errorf("version %#x isn't known yet: %w", version, err)
	}
	return e, err
}

func loadHD2(b []byte, lay *hd2Layout) (*Effect, error) {
	header := hd2HeaderSize + lay.extraHeader
	if len(b) < header || len(b)%4 != 0 {
		return nil, errors.New("particle file is too short")
	}
	w := make([]uint32, len(b)/4)
	for i := range w {
		w[i] = binary.LittleEndian.Uint32(b[4*i:])
	}
	f := func(i int) float32 { return math.Float32frombits(w[i]) }
	shift := lay.extraHeader / 8 // one word more at 0xc
	e := &Effect{
		Version:     w[0],
		HD2:         true,
		LifetimeMin: f(1),
		Lifetime:    f(2),
		// The hash stays aligned to 8 bytes, so these are at the same place in both.
		Replacement: stingray.Hash{Value: uint64(w[8]) | uint64(w[9])<<32},
		MaxPlaying:  w[10],
		MaxDistance: f(11),
	}
	numVariables, numSystems, numNames := w[4+shift], w[5+shift], w[6+shift]
	at := header / 4
	if uint64(numVariables)*4 > uint64(len(w)-at) || uint64(numSystems) > uint64(len(w)) {
		return nil, errors.New("particle file ends in its variables")
	}
	for i := range int(numVariables) {
		v := at + int(numVariables) + 3*i
		e.Variables = append(e.Variables, Variable{
			Name:  stingray.ThinHash{Value: w[at+i]},
			Value: mgl32.Vec3{f(v), f(v + 1), f(v + 2)},
		})
	}
	at += 4 * int(numVariables)
	for i := range int(numSystems) {
		if len(w)-at < hd2SystemHeaderSize/4 {
			return nil, fmt.Errorf("particle file ends in system %v", i)
		}
		size := w[at+0x100/4]
		if size%4 != 0 || size < hd2SystemHeaderSize || uint64(size)/4 > uint64(len(w)-at) {
			return nil, fmt.Errorf("system %v: bad size %v", i, size)
		}
		s, err := loadHD2System(w[at:at+int(size/4)], lay, int(numSystems))
		if err != nil {
			return nil, fmt.Errorf("system %v: %w", i, err)
		}
		s.FileOffset = 4 * at
		e.Systems = append(e.Systems, *s)
		at += int(size / 4)
	}
	if uint64(len(w)-at) != uint64(numNames) {
		return nil, errors.New("particle file has unknown data at its end")
	}
	for _, n := range w[at:] {
		e.Names = append(e.Names, stingray.ThinHash{Value: n})
	}
	return e, nil
}

func loadHD2System(w []uint32, lay *hd2Layout, numSystems int) (*System, error) {
	f := func(off int) float32 { return math.Float32frombits(w[off/4]) }
	s := &System{
		MaxParticles: w[0],
		Stride:       w[2],
		Radius:       f(0xb8),
		MaxDistance:  sqrt32(f(0xc8)),
		MinDistance:  sqrt32(f(0xd0)),
		Position:     int32(w[0x4c/4]),
		Velocity:     int32(w[0x50/4]),
		Collides:     w[0x74/4]&1 != 0,
	}
	for i := range s.Transform {
		s.Transform[i] = f(0x78 + 4*i)
	}
	if s.Stride > maxStride || s.Stride%4 != 0 {
		return nil, fmt.Errorf("bad particle size %v", s.Stride)
	}
	section := func(from, to uint32) ([]uint32, error) {
		if from%4 != 0 || to%4 != 0 || from < hd2SystemHeaderSize || from > to || uint64(to) > uint64(4*len(w)) {
			return nil, fmt.Errorf("bad section %#x to %#x", from, to)
		}
		return w[from/4 : to/4], nil
	}
	initOff, simOff, visOff := w[0xe8/4], w[0xf0/4], w[0xfc/4]
	sec, err := section(initOff, simOff)
	if err != nil {
		return nil, err
	}
	s.initOffset, s.simOffset = int(initOff), int(simOff)
	if s.Init, err = loadAllOps(sec, w[0xe4/4], lay.init); err != nil {
		return nil, fmt.Errorf("new particles: %w", err)
	}
	if sec, err = section(simOff, visOff); err != nil {
		return nil, err
	}
	if s.Sim, err = loadAllOps(sec, w[0xec/4], lay.sim); err != nil {
		return nil, fmt.Errorf("simulation: %w", err)
	}
	if lay == &hd2Layout2023 {
		for i := range s.Sim {
			s.Sim[i].upgradeHD2Sim()
		}
	}
	for _, op := range s.Sim {
		for _, target := range op.hd2Targets() {
			if target != -1 && (target < 0 || int(target) >= numSystems) {
				return nil, fmt.Errorf("operation %v emits into system %v of %v", op.Type, target, numSystems)
			}
		}
	}
	if sec, err = section(visOff, uint32(4*len(w))); err != nil {
		return nil, err
	}
	at := int(visOff)
	for i := range w[0xf8/4] {
		vis, rest, err := loadHD2Visualizer(sec, lay)
		if err != nil {
			return nil, fmt.Errorf("visualizer %v: %w", i, err)
		}
		vis.FileOffset = at
		at += 4 * (len(sec) - len(rest))
		s.Visualizers = append(s.Visualizers, *vis)
		sec = rest
	}
	if len(sec) != 0 {
		return nil, errors.New("unknown data after the visualizers")
	}
	return s, nil
}

// loadAllOps is loadOps for lists that must fill their section. Unlike loadOps it
// remembers where the operations are, so that tools can change them.
func loadAllOps(words []uint32, n uint32, lengths map[uint32]int) ([]Op, error) {
	var ops []Op
	at := 0
	for range n {
		if at >= len(words) {
			return nil, errors.New("operations end early")
		}
		length, ok := lengths[words[at]]
		if !ok {
			return nil, fmt.Errorf("unknown operation %v", words[at])
		}
		if length > len(words)-at {
			return nil, errors.New("operations end early")
		}
		ops = append(ops, Op{Type: words[at], Args: words[at+1 : at+length : at+length], Offset: 4 * at})
		at += length
	}
	if at != len(words) {
		return nil, errors.New("unknown data after the operations")
	}
	return ops, nil
}

const none = math.MaxUint32

// upgradeHD2Sim gives an operation of the August 2023 version the arguments of today's.
func (o *Op) upgradeHD2Sim() {
	switch o.Type {
	case SimHD2Age:
		o.Args = slices.Insert(slices.Clone(o.Args), 1, none)
	case SimHD2EmitPerMetre:
		a := o.Args
		o.Args = []uint32{a[0], none, none, none, a[1], a[2], a[3], 0, a[4], a[5]}
	case SimHD2EmitRate:
		o.Args = append(slices.Clone(o.Args), none)
	}
}

func (o *Op) upgradeHD2Vis() {
	switch o.Type {
	case VisHD2Color:
		o.Args = slices.Insert(slices.Clone(o.Args), 2+3*curveWords, none)
	case VisHD2ColorLight:
		o.Args = slices.Insert(slices.Clone(o.Args), 2+2*curveWords, none)
	}
}

// hd2Targets lists the systems an operation puts particles in, -1 for none.
func (o Op) hd2Targets() []int32 {
	switch o.Type {
	case SimHD2EmitPerSecond:
		return []int32{int32(o.arg(3))}
	case SimHD2EmitPerMetre:
		return []int32{int32(o.arg(6))}
	case SimHD2EmitRate:
		return []int32{int32(o.arg(2 + curveWords))}
	case SimHD2EmitBurst:
		return []int32{int32(o.arg(3*curvePoints + 1))}
	case SimHD2EmitMoved, SimHD2EmitOnEvent, SimHD2CollisionReact:
		return []int32{int32(o.arg(1))}
	case SimHD2EmitTimeline:
		var t []int32
		for i := range curvePoints {
			t = append(t, int32(o.arg(4+6*i+4)))
		}
		return t
	}
	return nil
}

func loadHD2Visualizer(w []uint32, lay *hd2Layout) (v *Visualizer, rest []uint32, err error) {
	if len(w) == 0 {
		return nil, nil, errors.New("missing")
	}
	v = &Visualizer{Type: VisualizerType(w[0])}
	if v.Type > Decal {
		return nil, nil, fmt.Errorf("unknown type %v", w[0])
	}
	w = w[1:]
	own := lay.visSizes[v.Type] / 4
	if len(w) < own {
		return nil, nil, errors.New("too short")
	}
	// Where the material, the vertex layout and the numbers after it are, in bytes.
	places := [...]struct{ material, layout, stride int }{
		Billboard: {0x08, 0x10, 0xdc}, Light: {-1, 0, 0xec}, Mesh: {0x10, 0x18, 0xe4}, Quad: {0x08, 0x10, 0xdc}, Decal: {0x00, 0x0c, 0xd8},
	}[v.Type]
	hash := func(off int) stingray.Hash {
		return stingray.Hash{Value: uint64(w[off/4]) | uint64(w[off/4+1])<<32}
	}
	f := func(off int) float32 { return math.Float32frombits(w[off/4]) }
	if places.material >= 0 {
		v.UnitMaterial = hash(places.material)
		v.materialAt = places.material + 4
	}
	v.Sorted = (v.Type == Billboard || v.Type == Quad) && w[0]&0xff != 0
	switch v.Type {
	case Mesh:
		v.Unit, v.UnitMesh = hash(0), stingray.ThinHash{Value: w[2]}
	case Light:
		v.Light = LightInfo{
			Kind: LightKind(w[0xcc/4]), Flags: w[0xd0/4], FalloffStart: f(0xd4), FalloffEnd: f(0xd8), ExtraSize: f(0xdc),
			Intensity: f(0xe0), InnerAngle: f(0xe4), OuterAngle: f(0xe8),
		}
	}

	layout := w[places.layout/4 : places.stride/4]
	count := int(min(layout[0], 100))
	if 1+5*count > len(layout) {
		return nil, nil, errors.New("bad vertex layout")
	}
	v.places = map[uint32]vertexPlace{}
	offset := uint32(0)
	for i := range count {
		e := layout[1+5*i:]
		n, bytes := uint32(0), uint32(4)
		switch format := e[1]; {
		case format < 4:
			n = format + 1
		case format == 4:
			n, bytes = 4, 1
		case format == lay.halfFloatFormat:
			n, bytes = 4, 2
		default:
			return nil, nil, fmt.Errorf("unknown vertex format %v", format)
		}
		slot := hd2Slot(e[0], e[2])
		for k := range n {
			v.places[offset+k*bytes] = vertexPlace{slot, uint8(k)}
		}
		if slot < numSlots {
			v.has[slot] = true
		}
		offset += n * bytes
	}
	numbers := w[places.stride/4:]
	if offset != numbers[0] {
		return nil, nil, fmt.Errorf("the vertex layout has %v bytes instead of %v", offset, numbers[0])
	}
	numOps, opsAt, end := numbers[1], numbers[2], numbers[3]
	opsEnd := end
	if v.Type != Light && v.Type != Mesh {
		opsEnd = numbers[5]
	}
	if opsAt%4 != 0 || opsEnd%4 != 0 || end%4 != 0 || int64(opsAt) < int64(4*own) || opsAt > opsEnd || opsEnd > end || uint64(end) > uint64(4*len(w)) {
		return nil, nil, errors.New("bad operations")
	}
	if v.Ops, err = loadAllOps(w[opsAt/4:opsEnd/4], numOps, lay.vis); err != nil {
		return nil, nil, err
	}
	for i := range v.Ops {
		v.Ops[i].Offset += int(opsAt) + 4 // from the entry's type
		if lay == &hd2Layout2023 {
			v.Ops[i].upgradeHD2Vis()
		}
	}
	rest = w[end/4:]
	if tail := w[opsEnd/4 : end/4]; v.Type != Light && v.Type != Mesh {
		names := slices.Index(tail, 0) // values the material must take
		if names < 0 {
			return nil, nil, errors.New("bad list of inputs")
		}
		for _, x := range tail[:names] {
			v.Inputs = append(v.Inputs, stingray.ThinHash{Value: x})
		}
		tail = tail[names+1:]
		if v.Type == Billboard && uint64(w[0xf8/4])*2 != uint64(len(tail)) || v.Type != Billboard && len(tail) != 0 {
			return nil, nil, errors.New("bad outline")
		}
		for i := range len(tail) / 2 {
			v.Outline = append(v.Outline, mgl32.Vec2{math.Float32frombits(tail[2*i]), math.Float32frombits(tail[2*i+1])})
		}
	}
	return v, rest, nil
}

func sqrt32(f float32) float32 { return float32(math.Sqrt(float64(max(f, 0)))) }
