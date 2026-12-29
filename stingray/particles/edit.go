// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package particles

import (
	"encoding/binary"
	"errors"
	"math"
	"slices"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/xypwn/filediver/stingray"
)

// Edit says how to change a Helldivers 2 effect (FORK.md 183). All changes are to numbers
// that are in the file already, so nothing in it moves. Factors of 0 mean 0, not "keep":
// start from NewEdit.
type Edit struct {
	// Color changes a colour of the effect, which may be far brighter than 1. nil keeps them.
	Color      func(mgl32.Vec3) mgl32.Vec3
	Brightness float32 // of colours and lights
	Opacity    float32
	Size       float32 // of particles, and of the distances and speeds that go with them
	Amount     float32 // of particles
	// KeepColor is asked for every visualizer (system, visualizer) but lights; true leaves its
	// colour and brightness alone, because its material takes other things from them.
	KeepColor func(system, visualizer int) bool
	// Materials to use instead of others.
	Materials map[stingray.Hash]stingray.Hash
	// Skip leaves out whole systems. nil skips none.
	Skip func(system int) bool
}

// NewEdit returns an edit that changes nothing.
func NewEdit() Edit { return Edit{Brightness: 1, Opacity: 1, Size: 1, Amount: 1} }

// ErrEditVersion is returned for effects of older versions, which can only be read.
var ErrEditVersion = errors.New("only effects of the current version of Helldivers 2 can be changed")

type editor struct {
	b    []byte
	done map[int]bool // a value that two things share must only change once
}

func (ed *editor) float(at int) float32 {
	return math.Float32frombits(binary.LittleEndian.Uint32(ed.b[at:]))
}

func (ed *editor) setFloat(at int, f float32) {
	binary.LittleEndian.PutUint32(ed.b[at:], math.Float32bits(f))
	ed.done[at] = true
}

// scale multiplies the n floats from an offset on.
func (ed *editor) scale(at, n int, by float32) {
	if by == 1 {
		return
	}
	for range n {
		if !ed.done[at] {
			ed.setFloat(at, ed.float(at)*by)
		}
		at += 4
	}
}

// scaleCurve multiplies the values of a curve and of the points that bend it, up to a limit.
func (ed *editor) scaleCurve(at int, by, limit float32) {
	if by == 1 {
		return
	}
	for _, part := range []int{1, 3} {
		for k := range curvePoints {
			if o := at + 4*(part*curvePoints+k); !ed.done[o] {
				ed.setFloat(o, min(ed.float(o)*by, limit))
			}
		}
	}
}

// count multiplies a whole number; some stay some.
func (ed *editor) count(at int, by float32) {
	n := binary.LittleEndian.Uint32(ed.b[at:])
	if by == 1 || n == 0 || n >= 1<<20 || ed.done[at] {
		return
	}
	more := uint32(math.Round(float64(n) * float64(by)))
	if by > 0 {
		more = max(more, 1)
	}
	binary.LittleEndian.PutUint32(ed.b[at:], more)
	ed.done[at] = true
}

// Apply returns a changed copy of the file that e was loaded from.
func (e *Effect) Apply(file []byte, edit Edit) ([]byte, error) {
	if !e.HD2 || e.Version != VersionHD2 {
		return nil, ErrEditVersion
	}
	if _, err := LoadHD2(file); err != nil {
		return nil, err
	}
	ed := &editor{b: slices.Clone(file), done: map[int]bool{}}
	for i := range e.Systems {
		if edit.Skip != nil && edit.Skip(i) {
			continue
		}
		s := &e.Systems[i]
		if edit.Amount > 1 {
			ed.count(s.FileOffset, edit.Amount)
		}
		if edit.Size != 1 {
			ed.scale(s.FileOffset+0x78+4*12, 3, edit.Size) // where the system is
			ed.scale(s.FileOffset+0xb8, 1, edit.Size)      // how far its particles go
			for _, op := range s.Init {
				ed.resizeInit(op, s.FileOffset+s.initOffset+op.Offset+4, edit.Size)
			}
		}
		for _, op := range s.Sim {
			at := s.FileOffset + s.simOffset + op.Offset + 4
			ed.resizeSim(op, at, edit.Size)
			ed.amount(op, at, edit.Amount)
		}
		for k := range s.Visualizers {
			v := &s.Visualizers[k]
			at := s.FileOffset + v.FileOffset
			if h, ok := edit.Materials[v.UnitMaterial]; ok && v.materialAt != 0 {
				binary.LittleEndian.PutUint64(ed.b[at+v.materialAt:], h.Value)
			}
			color, brightness := edit.Color, edit.Brightness
			if v.Type == Light {
				ed.scale(at+4+0xdc, 1, edit.Size)
				ed.scale(at+4+0xe0, 1, edit.Brightness)
				brightness = 1
			} else if edit.KeepColor != nil && edit.KeepColor(i, k) {
				color, brightness = nil, 1
			}
			for _, op := range v.Ops {
				ed.visualizer(s, v, op, at+op.Offset+4, color, brightness, edit)
			}
		}
	}
	if _, err := LoadHD2(ed.b); err != nil {
		return nil, err
	}
	return ed.b, nil
}

// at is where an operation's arguments start in the file, here and below.
func (ed *editor) resizeInit(op Op, at int, by float32) {
	first, n := 0, 0
	switch op.Type {
	case InitHD2ConeVelocity, InitHD2Sphere:
		first, n = 1, 2
	case InitHD2Box, InitHD2BoxOnGround, InitHD2BoxVelocity:
		first, n = 1, 6
	case InitHD2Cylinder, InitHD2CylinderOnGround:
		first, n = 1, 4
	case InitHD2Radial:
		first, n = 2, 6
	case InitHD2SphereOverTime:
		first, n = 2, 2
	}
	ed.scale(at+4*first, n, by)
}

func (ed *editor) resizeSim(op Op, at int, by float32) {
	if by <= 0 {
		return
	}
	switch op.Type {
	case SimHD2Accelerate:
		ed.scale(at+4*1, 3, by)
	case SimHD2EmitPerMetre:
		ed.scale(at+4*5, 1, 1/by)
	case SimHD2EmitMoved:
		ed.scale(at, 1, 1/by)
	}
}

func (ed *editor) amount(op Op, at int, by float32) {
	if by == 1 {
		return
	}
	// Whatever a change in size did to these has to be kept.
	scale := func(i int) { ed.setFloat(at+4*i, ed.float(at+4*i)*by) }
	switch op.Type {
	case SimHD2EmitPerSecond:
		scale(2)
	case SimHD2EmitPerMetre:
		scale(5)
	case SimHD2EmitMoved:
		scale(0)
	case SimHD2EmitRate:
		scale(0)
		scale(1)
	case SimHD2EmitBurst:
		for i := curvePoints; i < 3*curvePoints; i++ {
			ed.count(at+4*i, by)
		}
	case SimHD2EmitOnEvent:
		ed.count(at+4*2, by)
		ed.count(at+4*3, by)
	case SimHD2EmitTimeline:
		for i := range curvePoints {
			ed.count(at+4*(4+6*i+1), by)
			ed.count(at+4*(4+6*i+2), by)
		}
	}
}

func (ed *editor) visualizer(s *System, v *Visualizer, op Op, at int, color func(mgl32.Vec3) mgl32.Vec3, brightness float32, edit Edit) {
	track := func(i int) {
		if color == nil && brightness == 1 {
			return
		}
		for k := range curvePoints {
			o := at + 4*(i+curvePoints+3*k)
			c := mgl32.Vec3{ed.float(o), ed.float(o + 4), ed.float(o + 8)}
			if color != nil {
				c = color(c)
			}
			for j := range c {
				ed.setFloat(o+4*j, c[j]*brightness)
			}
		}
	}
	// The game takes the root of these, so that half the opacity needs a quarter.
	opacity := func(i int) { ed.scaleCurve(at+4*i, edit.Opacity*edit.Opacity, 1) }
	slot := func(i int) VertexSlot {
		if pl, ok := v.places[op.arg(i)]; ok {
			return pl.slot
		}
		return slotNone
	}
	switch op.Type {
	case VisHD2Color:
		opacity(2)
		track(2 + 2*curveWords)
	case VisHD2ColorLight:
		opacity(2)
		track(2 + curveWords)
	case VisHD2ColorCurves:
		opacity(2 + 3*curveWords)
		ed.colorCurves(at+4*2, color, brightness)
	case VisHD2Size:
		ed.scaleCurve(at+4*4, edit.Size, math.MaxFloat32)
	case VisHD2Constant:
		if slot(1) == SlotSize {
			ed.scale(at, 1, edit.Size)
		}
	case VisHD2ConstantAll:
		if slot(1) == SlotSize {
			ed.scale(at, 1, edit.Size)
		}
	case VisHD2Copy:
		if slot(1) == SlotSize {
			ed.resizeChannel(s, op.arg(0), edit.Size)
		}
	case VisHD2Stretch:
		ed.scale(at+4*2, 2, edit.Size) // the speeds it stretches between
	}
}

// resizeChannel changes the number that a new particle gets in a channel.
func (ed *editor) resizeChannel(s *System, channel uint32, by float32) {
	for _, op := range s.Init {
		if op.arg(0) != channel {
			continue
		}
		at := s.FileOffset + s.initOffset + op.Offset + 4
		switch op.Type {
		case InitHD2Random:
			ed.scale(at+4, 2, by)
		case InitHD2Number:
			ed.scale(at+4, 1, by)
		}
	}
}

// colorCurves changes a colour whose parts are three curves. That works point by point if
// all three have their points at the same times; if not, each gets the change of the
// brightest colour.
func (ed *editor) colorCurves(at int, color func(mgl32.Vec3) mgl32.Vec3, brightness float32) {
	if color == nil && brightness == 1 {
		return
	}
	at3 := func(part, k int) (o [3]int) {
		for c := range o {
			o[c] = at + 4*(c*curveWords+part*curvePoints+k)
		}
		return o
	}
	same := true
	for k := range curvePoints {
		o := at3(0, k)
		same = same && ed.float(o[0]) == ed.float(o[1]) && ed.float(o[1]) == ed.float(o[2])
	}
	var factors mgl32.Vec3
	if !same {
		var top mgl32.Vec3
		for k := range curvePoints {
			for c, o := range at3(1, k) {
				if ed.float(at+4*(c*curveWords+k)) <= 1000 {
					top[c] = max(top[c], ed.float(o))
				}
			}
		}
		to := top
		if color != nil {
			to = color(top)
		}
		for c := range factors {
			if top[c] > 1e-6 {
				factors[c] = to[c] / top[c]
			}
		}
	}
	for _, part := range []int{1, 3} {
		for k := range curvePoints {
			o := at3(part, k)
			c := mgl32.Vec3{ed.float(o[0]), ed.float(o[1]), ed.float(o[2])}
			if !same {
				c = mgl32.Vec3{c[0] * factors[0], c[1] * factors[1], c[2] * factors[2]}
			} else if color != nil {
				c = color(c)
			}
			for i := range c {
				ed.setFloat(o[i], c[i]*brightness)
			}
		}
	}
}

// ColorKey is a colour at a time of a particle's life (0 to 1).
type ColorKey struct {
	At    float32
	Color mgl32.Vec3 // 1 is white; glowing things are far above
}

// ColorKeys returns the colours a Helldivers 2 visualizer goes through, without the
// brightness that some particles add at random.
func (v *Visualizer) ColorKeys() (keys []ColorKey) {
	for _, op := range v.Ops {
		at := 0
		switch op.Type {
		case VisHD2Color:
			at = 2 + 2*curveWords
		case VisHD2ColorLight:
			at = 2 + curveWords
		default:
			continue
		}
		for k := range curvePoints {
			x := op.Float(at + k)
			if k > 0 && x > 1000 {
				break
			}
			keys = append(keys, ColorKey{x, op.Vec3(at + curvePoints + 3*k).Mul(1. / 255)})
		}
	}
	return keys
}
