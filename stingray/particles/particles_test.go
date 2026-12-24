// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package particles

import (
	"bytes"
	"encoding/binary"
	"errors"
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
)

func words(vals ...any) []uint32 {
	var res []uint32
	for _, v := range vals {
		switch v := v.(type) {
		case int:
			res = append(res, uint32(int32(v)))
		case float64:
			res = append(res, math.Float32bits(float32(v)))
		case []uint32:
			res = append(res, v...)
		}
	}
	return res
}

func curve(stride int, y ...float64) []uint32 {
	res := words(0., 1.)
	for range curvePoints - 2 {
		res = append(res, words(10000.)...)
	}
	for range curvePoints {
		for i := range stride {
			res = append(res, words(y[i])...)
		}
	}
	return res
}

// testEffect has 3 particles at 1 s. They live 1 s and rise by 2 m/s from (1, 0, 0),
// in a system that is 5 m up.
func testEffect() []byte {
	const pos, velocity, age, life, stride = 0, 16, 32, 36, 40
	init := words(
		InitPoint, 1., 0., 0.,
		InitBoxVelocity, velocity, 0., 0., 2., 0., 0., 2.,
		InitRandom, life, 1., 1.,
	)
	burst := words(1., 3)
	for range curvePoints - 1 {
		burst = append(burst, words(100., 0)...)
	}
	sim := words(SimAge, age, life, SimEmitBurst, burst, 0, SimMove, pos, velocity)
	visOps := words(
		VisSize, life, age, life, 16, curve(1, 0.5), 0, 2,
		VisColor, age, life, curve(1, 0.25), curve(3, 255, 0, 51), 12, 0, 0,
		VisCopyVector, pos, 0,
	)
	vis := words(int(Billboard), 0x1234)
	vis = append(vis, make([]uint32, 54-len(vis))...)
	vis = append(vis, words(28, 3, 4*57, 4*(57+len(visOps)))...)
	vis = append(vis, visOps...)

	sys := make([]uint32, systemHeaderSize/4)
	sys[0], sys[2] = 10, stride
	m := mgl32.Translate3D(0, 0, 5)
	for i, f := range m {
		sys[0x58/4+i] = math.Float32bits(f)
	}
	sys[0xa4/4], sys[0xa8/4] = 3, systemHeaderSize
	sys[0xac/4], sys[0xb0/4] = 3, uint32(systemHeaderSize+4*len(init))
	sys[0xb8/4], sys[0xbc/4] = 1, uint32(systemHeaderSize+4*len(init)+4*len(sim))
	sys = append(append(append(sys, init...), sim...), vis...)
	sys[0xc0/4] = uint32(4 * len(sys))
	file := append(words(Version, 2., 1, 0, 0, 0, 1), sys...)
	var b bytes.Buffer
	binary.Write(&b, binary.LittleEndian, file)
	return b.Bytes()
}

func TestPlayer(t *testing.T) {
	e, err := Load(testEffect())
	if err != nil {
		t.Fatal(err)
	}
	p := NewPlayer(e)
	if p.Count() != 0 || p.Done() {
		t.Error("the burst is still to come:", p.Count(), p.Done())
	}
	for range 11 {
		p.Step(0.1)
	}
	for range 4 {
		p.Step(0.1)
	}
	if p.Count() != 3 {
		t.Fatal("particles:", p.Count())
	}
	p.Sprites(0, 0, func(s Sprite) {
		// The burst was at 1 s, give or take a step.
		if s.Position[0] != 1 || math.Abs(float64(s.Position[2])-6) > 0.1 {
			t.Error("position", s.Position)
		}
		if s.Width != 0.5 || s.Height != 0.5 || !s.Color.ApproxEqualThreshold(mgl32.Vec4{1, 0, 0.2, 0.25}, 1e-3) {
			t.Errorf("%+v", s)
		}
	})
	for range 10 {
		p.Step(0.1)
	}
	if !p.Done() {
		t.Error("not done after", p.Time)
	}
}

func TestLoadBroken(t *testing.T) {
	good := testEffect()
	for n := range len(good) {
		if _, err := Load(good[:n]); err == nil {
			t.Fatalf("no error for a file of %v bytes", n)
		}
	}
	// Any value anywhere must not crash loading or playing.
	for i := 4; i < len(good); i += 4 {
		for _, v := range []uint32{0, 7, 0xffffffff, 0x7fffffff, 0x7f800000} {
			b := bytes.Clone(good)
			binary.LittleEndian.PutUint32(b[i:], v)
			e, err := Load(b)
			if err != nil {
				continue
			}
			p := NewPlayer(e)
			for range 12 {
				p.Step(0.1)
			}
			for s := range e.Systems {
				for v := range e.Systems[s].Visualizers {
					p.Sprites(s, v, func(Sprite) {})
				}
			}
		}
	}
	bad := bytes.Clone(good)
	bad[0]++
	if _, err := Load(bad); !errors.Is(err, ErrVersion) {
		t.Error("wrong version:", err)
	}
}

func TestCurve(t *testing.T) {
	op := Op{Args: words(0., 0.5, 1., 10000., 10000., 10000., 10000., 10000., 10000., 10000., 0., 1., 3., 9., 9., 9., 9., 9., 9., 9.)}
	c := op.curve(0, curvePoints, 1)
	for x, want := range map[float32]float32{-1: 0, 0.25: 0.5, 0.75: 2, 1: 3, 2: 3} {
		if got := c.At(x); got != want {
			t.Errorf("at %v: %v, want %v", x, got, want)
		}
	}
}
