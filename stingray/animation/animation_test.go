// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package animation

import (
	"bytes"
	"encoding/binary"
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
)

type clipWriter struct{ bytes.Buffer }

func (w *clipWriter) put(vs ...any) {
	for _, v := range vs {
		if err := binary.Write(w, binary.LittleEndian, v); err != nil {
			panic(err)
		}
	}
}

func pack(v ...float64) []uint16 {
	out := make([]uint16, len(v))
	for i, f := range v {
		out[i] = uint16(math.Round((f + 10) / 20 * 65534))
	}
	return out
}

// identity rotation, packed: largest part w
const packedIdent = uint32(3 | 512<<2 | 512<<12 | 512<<22)

// header writes a clip header for bones with packed first poses at the given scale.
func (w *clipWriter) header(bones int, length float32, scale float64) {
	w.put(uint32(0), uint32(bones), length, uint32(0), uint32(1), uint32(2))
	w.put(float32(0.25), uint32(0xAAAA), float32(0.5), uint32(0xBBBB)) // two beats
	w.put(uint64(0x1122334455667788))                                  // one float track
	w.put(uint16(1))
	bits := make([]byte, (3*bones+15)/16*2)
	for i := range 3 * bones {
		bits[i/8] |= 1 << (i % 8)
	}
	w.put(bits)
	for range bones {
		w.put(pack(1, 2, 3), packedIdent, pack(scale, scale, scale))
	}
	w.put(float32(7)) // the float track's first value
}

func (w *clipWriter) end() { w.put(uint16(3), uint32(w.Len()+6)) }

func key(typ EntryType, bone, ms int) []uint16 {
	return []uint16{uint16(typ)<<14 | uint16(bone)<<4 | uint16(ms>>16), uint16(ms)}
}

func near(a, b, eps float32) bool { return float32(math.Abs(float64(a-b))) <= eps }

func TestDecode(t *testing.T) {
	var w clipWriter
	w.header(2, 2, 1)
	w.put(key(EntryTypeScale, 1, 1000), pack(0, 2.5, -3))
	w.put(uint16(EntrySubtypeScale), uint32(1), float32(1.5), [3]float32{65, 1, 1})
	w.put(uint16(EntrySubtypeHashFloat), uint32(0), float32(1), float32(9))
	w.put(uint16(EntrySubtypeTimestamp), uint32(0xCCCC), float32(1.2))
	w.end()
	a, err := LoadAnimation(bytes.NewReader(w.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	if h := a.Header; h.Beats[0].Name.Value != 0xAAAA || h.Beats[1].TimeStamp != 0.5 || h.Hashes[0].Value != 0x1122334455667788 || h.HashFloats[0] != 7 {
		t.Errorf("beats and float tracks: %+v %v %v", h.Beats, h.Hashes, h.HashFloats)
	}
	if a.IsAdditive() {
		t.Error("an ordinary clip counts as additive")
	}
	tr, err := a.Tracks()
	if err != nil {
		t.Fatal(err)
	}
	s := tr[1].Scale.Keys
	if len(s) != 3 || !near(s[0].Value[0], 1, 2e-4) || !near(s[1].Value[0], 0, 2e-4) || !near(s[1].Value[1], 2.5, 2e-4) || !near(s[1].Value[2], -3, 2e-4) || s[2].Value[0] != 65 {
		t.Errorf("scale keys %v", s)
	}
	if s[1].Time != 1 || s[2].Time != 1.5 {
		t.Errorf("times %v %v", s[1].Time, s[2].Time)
	}
}

func TestAdditive(t *testing.T) {
	var w clipWriter
	w.header(3, 1, 0)
	w.end()
	a, err := LoadAnimation(bytes.NewReader(w.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	if !a.IsAdditive() {
		t.Error("a clip that starts at scale 0 everywhere is additive")
	}
}

func TestBigBoneNumber(t *testing.T) {
	var w clipWriter
	w.header(1030, 1, 1)
	w.put(key(EntryTypePosition, 0x3ff, 500), uint32(5), pack(4, 5, 6))
	w.put(key(EntryTypePosition, 1022, 500), pack(7, 8, 9))
	w.end()
	a, err := LoadAnimation(bytes.NewReader(w.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	tr, err := a.Tracks()
	if err != nil {
		t.Fatal(err)
	}
	if k := tr[1028].Position.Keys; len(k) != 2 || !near(k[1].Value[0], 4, 2e-4) {
		t.Errorf("bone 1028: %v", k)
	}
	if k := tr[1022].Position.Keys; len(k) != 2 || !near(k[1].Value[2], 9, 2e-4) {
		t.Errorf("bone 1022: %v", k)
	}
}

func TestCurve(t *testing.T) {
	// A straight line with uneven keys must stay straight: that is what the time-corrected
	// slopes are for.
	line := Track{Keys: []Key{{0, mgl32.Vec4{0}}, {0.1, mgl32.Vec4{1}}, {1, mgl32.Vec4{10}}, {1.2, mgl32.Vec4{12}}}}
	for _, x := range []float32{0, 0.05, 0.1, 0.4, 0.99, 1.1, 1.2} {
		if got := line.At(x)[0]; !near(got, 10*x, 1e-4) {
			t.Errorf("line at %v = %v", x, got)
		}
	}
	if got := line.At(5)[0]; got != 12 {
		t.Errorf("after the last key: %v", got)
	}
	// Hermite by hand: keys 0, 1, 0, 0 at 0..3; halfway 1..2 the slopes are 0 and -0.5
	hump := Track{Keys: []Key{{0, mgl32.Vec4{0}}, {1, mgl32.Vec4{1}}, {2, mgl32.Vec4{0}}, {3, mgl32.Vec4{0}}}}
	if got := hump.At(1.5)[0]; !near(got, 0.5+0.5/8, 1e-5) {
		t.Errorf("hump = %v", got)
	}
	// keys that share a time: the last one wins, nothing blows up
	dup := Track{Keys: []Key{{0, mgl32.Vec4{0}}, {0, mgl32.Vec4{3}}, {1, mgl32.Vec4{3}}}}
	if got := dup.At(0)[0]; got != 3 {
		t.Errorf("dup = %v", got)
	}
	if k, _ := dup.CurveKeys(); len(k) != 2 || k[0].Value[0] != 3 {
		t.Errorf("dup curve keys %v", k)
	}
	if k := line.Resample(30, 1.2); k[len(k)-1].Time != 1.2 || len(k) != 37 {
		t.Errorf("resampled to %d keys, last %v", len(k), k[len(k)-1])
	}
}

func TestRotationSign(t *testing.T) {
	r := Track{Rotation: true}
	r.add(0, mgl32.Vec4{0, 0, 0, 1})
	r.add(1, mgl32.Vec4{0, 0, -0.1, -0.995}) // the same as +0.1, +0.995
	if v := r.At(0.5); v[3] < 0.99 || !near(v.Len(), 1, 1e-5) {
		t.Errorf("halfway %v", v)
	}
}

func TestLineKeys(t *testing.T) {
	straight := Track{Keys: []Key{{0, mgl32.Vec4{}}, {1, mgl32.Vec4{0, 3, 0, 0}}}}
	if got := straight.LineKeys(); len(got) != 2 {
		t.Errorf("a straight move got %d keys, want 2", len(got))
	}
	bent := Track{Keys: []Key{{0, mgl32.Vec4{}}, {0.4, mgl32.Vec4{1, 0, 0, 0}}, {1, mgl32.Vec4{0, 1, 0, 0}}}}
	keys := bent.LineKeys()
	for i := 1; i < len(keys); i++ {
		a, b := keys[i-1], keys[i]
		if b.Time <= a.Time {
			t.Fatalf("times don't rise: %v, %v", a.Time, b.Time)
		}
		for _, at := range []float32{0.1, 0.37, 0.5, 0.8} {
			line := a.Value.Mul(1 - at).Add(b.Value.Mul(at))
			if d := line.Sub(bent.At(a.Time + (b.Time-a.Time)*at)).Len(); d > 3*lineTolerance {
				t.Errorf("lines are %v m off the curve at %v", d, a.Time)
			}
		}
	}
	for _, k := range bent.Keys {
		found := false
		for _, l := range keys {
			found = found || l == k
		}
		if !found {
			t.Errorf("own key at %v is missing", k.Time)
		}
	}
}
