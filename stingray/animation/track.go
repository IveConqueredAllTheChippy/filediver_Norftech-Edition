// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package animation

// A clip's keys sorted into one track per bone and channel, and the curve the engine draws
// through them (FORK.md 172): a cubic Hermite curve whose slope at a key is the line from the
// key before it to the key after it, corrected for uneven key times. The first pose is a key
// at time 0, the first and last slopes are one-sided, and the last value is held. Rotations
// use the same curve on x, y, z, w and are normalised after it.

import (
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/go-gl/mathgl/mgl32"
)

// Key is one key of a track. Rotations use all four parts (x, y, z, w), others three.
type Key struct {
	Time  float32
	Value mgl32.Vec4
}

// Track is one channel of one bone, keys in time order.
type Track struct {
	Keys     []Key
	Rotation bool
}

// BoneTracks holds the channels of one bone.
type BoneTracks struct {
	Position Track
	Rotation Track
	Scale    Track
}

func (t *Track) add(time float32, v mgl32.Vec4) {
	if t.Rotation && len(t.Keys) > 0 && t.Keys[len(t.Keys)-1].Value.Dot(v) < 0 {
		v = v.Mul(-1)
	}
	t.Keys = append(t.Keys, Key{Time: time, Value: v})
}

// Tracks returns the tracks of every bone of the clip.
func (a *Animation) Tracks() ([]BoneTracks, error) {
	out := make([]BoneTracks, len(a.Header.InitialTransforms))
	for i := range out {
		init := &a.Header.InitialTransforms[i]
		out[i].Rotation.Rotation = true
		q := init.Rotation()
		out[i].Position.add(0, init.Position().Vec4(0))
		out[i].Rotation.add(0, q.V.Vec4(q.W))
		out[i].Scale.add(0, init.Scale().Vec4(0))
	}
	for i := range a.Entries {
		e := &a.Entries[i]
		typ := e.Header.Type()
		if typ == EntryTypeExtended {
			switch e.Header.Subtype() {
			case EntrySubtypePosition:
				typ = EntryTypePosition
			case EntrySubtypeRotation:
				typ = EntryTypeRotation
			case EntrySubtypeScale:
				typ = EntryTypeScale
			default:
				continue // triggers and float tracks
			}
		}
		bone := e.Header.Bone()
		if uint64(bone) >= uint64(len(out)) {
			return nil, fmt.Errorf("key %d is for bone %d of %d", i, bone, len(out))
		}
		time := e.Header.Time()
		switch typ {
		case EntryTypePosition:
			v, err := e.Position()
			if err != nil {
				return nil, err
			}
			out[bone].Position.add(time, v.Vec4(0))
		case EntryTypeRotation:
			v, err := e.Rotation()
			if err != nil {
				return nil, err
			}
			out[bone].Rotation.add(time, v.V.Vec4(v.W))
		case EntryTypeScale:
			v, err := e.Scale()
			if err != nil {
				return nil, err
			}
			out[bone].Scale.add(time, v.Vec4(0))
		}
	}
	return out, nil
}

// Slope returns the curve's slope per second at key i.
func (t *Track) Slope(i int) mgl32.Vec4 {
	prev, next := t.Keys[max(i-1, 0)], t.Keys[min(i+1, len(t.Keys)-1)]
	dt := next.Time - prev.Time
	if !(dt > 0) {
		return mgl32.Vec4{}
	}
	return next.Value.Sub(prev.Value).Mul(1 / dt)
}

// At returns the curve's value at the given time.
func (t *Track) At(time float32) mgl32.Vec4 {
	if len(t.Keys) == 0 {
		if t.Rotation {
			return mgl32.Vec4{0, 0, 0, 1}
		}
		return mgl32.Vec4{}
	}
	// the first key later than time
	next, _ := slices.BinarySearchFunc(t.Keys, time, func(k Key, time float32) int {
		if k.Time <= time {
			return -1
		}
		return 1
	})
	if next == 0 {
		return t.finish(t.Keys[0].Value)
	}
	if next == len(t.Keys) {
		return t.finish(t.Keys[next-1].Value)
	}
	a, b := t.Keys[next-1], t.Keys[next]
	dt := b.Time - a.Time
	u := (time - a.Time) / dt
	u2, u3 := u*u, u*u*u
	return t.finish(a.Value.Mul(2*u3 - 3*u2 + 1).
		Add(t.Slope(next - 1).Mul((u3 - 2*u2 + u) * dt)).
		Add(b.Value.Mul(3*u2 - 2*u3)).
		Add(t.Slope(next).Mul((u3 - u2) * dt)))
}

func (t *Track) finish(v mgl32.Vec4) mgl32.Vec4 {
	if t.Rotation {
		if l := v.Len(); l > 1e-6 {
			return v.Mul(1 / l)
		}
		return mgl32.Vec4{0, 0, 0, 1}
	}
	return v
}

// Vec3At is At for positions and scales.
func (t *Track) Vec3At(time float32) mgl32.Vec3 { return t.At(time).Vec3() }

// QuatAt is At for rotations.
func (t *Track) QuatAt(time float32) mgl32.Quat {
	v := t.At(time)
	return mgl32.Quat{V: v.Vec3(), W: v[3]}
}

// Resample returns keys along the curve at an even rate, ending exactly at duration.
// A track that never moves gives its one key.
func (t *Track) Resample(rate int, duration float32) []Key {
	if len(t.Keys) <= 1 || rate <= 0 || !(duration > 0) {
		return slices.Clone(t.Keys)
	}
	n := int(math.Ceil(float64(duration)*float64(rate) - 1e-4))
	out := make([]Key, 0, n+1)
	for i := range n {
		time := float32(float64(i) / float64(rate))
		out = append(out, Key{time, t.At(time)})
	}
	return append(out, Key{duration, t.At(duration)})
}

// Largest difference between the curve and the straight lines of [Track.LineKeys]:
// 0.2 mm for positions, about 0.02 degrees for rotations.
const (
	lineTolerance    = 2e-4
	lineMinStep      = 1.0 / 240
	lineRotTolerance = 1.7e-4
)

// LineKeys returns the track's own keys plus as many points of the curve in between as it
// takes to follow it with straight lines. Straight stretches get no extra keys.
func (t *Track) LineKeys() []Key {
	keys, _ := t.CurveKeys()
	if len(keys) < 2 {
		return keys
	}
	tolerance := float32(lineTolerance)
	if t.Rotation {
		tolerance = lineRotTolerance
	}
	near := func(a, b Key, at float32) bool {
		line := t.finish(a.Value.Mul(1 - at).Add(b.Value.Mul(at)))
		curve := t.At(a.Time + (b.Time-a.Time)*at)
		return line.Sub(curve).Len() <= tolerance
	}
	out := []Key{keys[0]}
	var split func(a, b Key)
	split = func(a, b Key) {
		if b.Time-a.Time > 2*lineMinStep && !(near(a, b, 0.25) && near(a, b, 0.5) && near(a, b, 0.75)) {
			mid := (a.Time + b.Time) / 2
			m := Key{mid, t.At(mid)}
			split(a, m)
			split(m, b)
			return
		}
		out = append(out, b)
	}
	for i := 1; i < len(keys); i++ {
		split(keys[i-1], keys[i])
	}
	return out
}

// CurveKeys returns the keys with the slope at each, for formats that store Hermite curves.
// Of keys that share a time only the last is kept.
func (t *Track) CurveKeys() (keys []Key, slopes []mgl32.Vec4) {
	for i, k := range t.Keys {
		if i+1 < len(t.Keys) && t.Keys[i+1].Time <= k.Time {
			continue
		}
		keys = append(keys, k)
		slopes = append(slopes, t.Slope(i))
	}
	return keys, slopes
}

// WriteParts says which channels of a clip a state writes to the pose. Everything else keeps
// the value it had, whatever the clip holds.
type WriteParts uint32

const (
	WritePosition WriteParts = 1
	WriteRotation WriteParts = 2
	WriteScale    WriteParts = 4
	WriteAll                 = WritePosition | WriteRotation | WriteScale
)

func (p WriteParts) String() string {
	var s []string
	for i, name := range []string{"position", "rotation", "scale"} {
		if p&(1<<i) != 0 {
			s = append(s, name)
		}
	}
	if len(s) == 0 {
		return "nothing"
	}
	return strings.Join(s, ", ")
}

func (p WriteParts) MarshalText() ([]byte, error) { return []byte(p.String()), nil }
