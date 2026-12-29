// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package animation

import (
	_ "embed"
	"fmt"
	"math"
	"strconv"
	"strings"
	"sync"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/xypwn/filediver/stingray"
)

// Clips made for an older skeleton (FORK.md 178).
//
// A few cut clips were made before the skeleton of their unit was rebuilt: 23 Helldiver
// clips (the civilian car, the cyborg vehicles, the stratagem launcher, some sync deaths)
// and two of the Illusionist. The old skeleton had the same bones with the same names, but
// their local axes pointed elsewhere (the left arm along -X instead of +X, the chest a
// quarter turn about X), so played as they are the clips twist the body into streaks.
//
// The old axes follow from the clips. Every bone b has one fixed turn C with
// new world rotation = old world rotation * C, which gives
//
//	new local rotation = C(parent)^-1 * old local rotation * C(b)
//	new local position = C(parent)^-1 * old local position
//
// A clip stores the offset of every bone, in the axes of its parent: where a bone has
// children in several directions, the old and the new offsets of those give C exactly (they
// agree to 0.3 mm on the Helldiver's hands). Where there is only one child, the offsets
// leave a twist about the bone open, and that is the one with which the clips' poses look
// like the poses of the unit's other clips. oldrig.txt holds the result.

//go:embed oldrig.txt
var oldRigText string

type oldRigBone struct {
	name   string
	parent int
	keep   bool // the same in both skeletons (root space)
	rest   bool // not worth converting (capes, holsters, aim helpers): put in its new place
	mark   bool // offset tells the old skeleton from the new one
	old    mgl32.Vec3
	turn   mgl32.Quat // C
	pos    mgl32.Vec3 // the new skeleton's
	rot    mgl32.Quat
}

type oldRig struct {
	name  string
	bones []oldRigBone
	index map[stingray.ThinHash]int
	hub   *oldRigHub
}

// oldRigHub is a bone that the old skeleton never turned while its two children did all the
// turning. The current one turns it halfway between them, and the skin of the belly hangs on
// it: left as it was, the belly stays behind when the body turns round.
type oldRigHub struct {
	bone int
	kids [2]int
	to   [2]mgl32.Quat // from the child's turn to the hub's, on average
}

// oldRigNear is how close (m) an offset has to be to count as the same.
const oldRigNear = 0.003

func (r *oldRig) find(name string) int {
	for i := range r.bones {
		if r.bones[i].name == name {
			return i
		}
	}
	return -1
}

func parseOldRigs(text string) ([]*oldRig, error) {
	var rigs []*oldRig
	for n, line := range strings.Split(text, "\n") {
		f := strings.Fields(line)
		if len(f) == 0 || f[0][0] == '#' {
			continue
		}
		if f[0] == "rig" && len(f) == 4 {
			rigs = append(rigs, &oldRig{name: f[1], index: map[stingray.ThinHash]int{}})
			continue
		}
		numbers := func(f []string) (v []float32, err error) {
			for _, s := range f {
				x, err := strconv.ParseFloat(s, 32)
				if err != nil {
					return nil, fmt.Errorf("line %d: %v", n+1, err)
				}
				v = append(v, float32(x))
			}
			return v, nil
		}
		quat := func(q []float32) mgl32.Quat {
			return mgl32.Quat{V: mgl32.Vec3{q[0], q[1], q[2]}, W: q[3]}.Normalize()
		}
		if len(rigs) > 0 && f[0] == "hub" && len(f) == 12 {
			r := rigs[len(rigs)-1]
			hub := &oldRigHub{bone: r.find(f[1])}
			for i := range hub.kids {
				q, err := numbers(f[3+5*i : 7+5*i])
				if err != nil {
					return nil, err
				}
				hub.kids[i], hub.to[i] = r.find(f[2+5*i]), quat(q)
				if hub.kids[i] < 0 || hub.bone < 0 || r.bones[hub.kids[i]].parent != hub.bone {
					return nil, fmt.Errorf("line %d: no such hub", n+1)
				}
			}
			r.hub = hub
			continue
		}
		if len(rigs) == 0 || len(f) != 18 {
			return nil, fmt.Errorf("line %d: %d fields", n+1, len(f))
		}
		v, err := numbers(f[4:])
		if err != nil {
			return nil, err
		}
		parent, err := strconv.Atoi(f[1])
		if err != nil {
			return nil, fmt.Errorf("line %d: %v", n+1, err)
		}
		r := rigs[len(rigs)-1]
		r.index[stingray.Sum(f[0]).Thin()] = len(r.bones)
		r.bones = append(r.bones, oldRigBone{
			name: f[0], parent: parent, keep: f[2] == "keep", rest: f[2] == "rest", mark: f[3] == "m",
			old: mgl32.Vec3{v[0], v[1], v[2]}, turn: quat(v[3:7]),
			pos: mgl32.Vec3{v[7], v[8], v[9]}, rot: quat(v[10:14]),
		})
	}
	for _, r := range rigs {
		for i := range r.bones {
			if p := r.bones[i].parent; p >= len(r.bones) {
				return nil, fmt.Errorf("%s: bone %s has no parent %d", r.name, r.bones[i].name, p)
			}
		}
	}
	return rigs, nil
}

var oldRigs = sync.OnceValue(func() []*oldRig {
	rigs, err := parseOldRigs(oldRigText)
	if err != nil {
		panic("oldrig.txt: " + err.Error()) // part of the program; the test reads it
	}
	return rigs
})

// fits reports whether the unit has the current skeleton, or at least the given share of it
// (an armour piece has a part of the Helldiver's).
func (r *oldRig) fits(names []stingray.ThinHash, rest []mgl32.Vec3, share float32) bool {
	seen, now := 0, 0
	for t := range min(len(names), len(rest)) {
		if i, ok := r.index[names[t]]; ok && r.bones[i].mark {
			seen++
			if rest[t].Sub(r.bones[i].pos).Len() < oldRigNear {
				now++
			}
		}
	}
	marks := 0
	for i := range r.bones {
		if r.bones[i].mark {
			marks++
		}
	}
	return float32(seen) >= share*float32(marks) && 4*now >= 3*seen
}

// made reports whether tracks, of the bones named by names, were made for the old skeleton:
// its telling offsets are all there, bar a few. rest holds where the unit's own skeleton has
// the bones: a unit that still has the old one (the Illuminate with the staff has the old
// Illusionist's) plays the clip as it is.
func (r *oldRig) made(tracks []BoneTracks, names []stingray.ThinHash, rest []mgl32.Vec3) bool {
	seen, fit := 0, 0
	for t := range min(len(tracks), len(names), len(rest)) {
		i, ok := r.index[names[t]]
		if !ok || !r.bones[i].mark {
			continue
		}
		seen++
		if tracks[t].Position.Vec3At(0).Sub(r.bones[i].old).Len() < oldRigNear {
			fit++
		}
	}
	return seen > 0 && 4*fit >= 3*seen && r.fits(names, rest, 0.5)
}

// FromOldRig converts the tracks of a clip made for an older skeleton to the current one, in
// place. names holds the bone of every track, rest where the unit that plays the clip has it
// at rest, relative to its parent. It returns false, and changes nothing, for all other clips.
func FromOldRig(tracks []BoneTracks, names []stingray.ThinHash, rest []mgl32.Vec3) bool {
	for _, r := range oldRigs() {
		if r.made(tracks, names, rest) {
			r.convert(tracks, names)
			r.turnHub(tracks, names)
			return true
		}
		if r.turnHubOnly(tracks, names, rest) {
			return true
		}
	}
	return false
}

func (r *oldRig) convert(tracks []BoneTracks, names []stingray.ThinHash) {
	for t := range min(len(tracks), len(names)) {
		i, ok := r.index[names[t]]
		if !ok || r.bones[i].keep {
			continue
		}
		b, tr := &r.bones[i], &tracks[t]
		back := mgl32.QuatIdent()
		if b.parent >= 0 {
			back = r.bones[b.parent].turn.Conjugate()
		}
		still := true
		first := tr.Position.Vec3At(0)
		for _, k := range tr.Position.Keys {
			still = still && k.Value.Vec3().Sub(first).Len() < oldRigNear
		}
		if b.rest {
			tr.Position.Keys = []Key{{Value: b.pos.Vec4(0)}}
			tr.Rotation.Keys = []Key{{Value: b.rot.V.Vec4(b.rot.W)}}
			continue
		}
		// Bones that the old skeleton did not have yet were added to the clips later, in the
		// new one's rest pose: nothing to convert.
		if still && first.Sub(b.pos).Len() < oldRigNear && back.Rotate(first).Sub(b.pos).Len() > 2*oldRigNear {
			continue
		}
		// Turning is linear in the key, so the curves between the keys stay what they were.
		for k := range tr.Rotation.Keys {
			v := &tr.Rotation.Keys[k].Value
			q := back.Mul(mgl32.Quat{V: v.Vec3(), W: v.W()}).Mul(b.turn)
			*v = q.V.Vec4(q.W)
		}
		if still && b.parent >= 0 && !r.bones[b.parent].keep {
			// a joint: the current body's bone lengths, or its skin stretches
			tr.Position.Keys = []Key{{Value: b.pos.Vec4(0)}}
			continue
		}
		for k := range tr.Position.Keys {
			v := &tr.Position.Keys[k].Value
			*v = back.Rotate(v.Vec3()).Vec4(0)
		}
	}
}

// oldRigRate is how densely the hub and its children are written, per second.
const oldRigRate = 60

// hubTracks finds the hub's track and those of its two children. ok is false if one is
// missing, or if the clip turns the hub itself.
func (r *oldRig) hubTracks(tracks []BoneTracks, names []stingray.ThinHash) (hub *BoneTracks, kids [2]*BoneTracks, ok bool) {
	if r.hub == nil {
		return
	}
	for t := range min(len(tracks), len(names)) {
		switch i, known := r.index[names[t]]; {
		case !known:
		case i == r.hub.bone:
			hub = &tracks[t]
		case i == r.hub.kids[0]:
			kids[0] = &tracks[t]
		case i == r.hub.kids[1]:
			kids[1] = &tracks[t]
		}
	}
	if hub == nil || kids[0] == nil || kids[1] == nil {
		return
	}
	for _, k := range hub.Rotation.Keys {
		if d := k.Value.Dot(hub.Rotation.Keys[0].Value); d < 0.9999 && d > -0.9999 {
			return hub, kids, false
		}
	}
	return hub, kids, true
}

// hubLeftBehind is how far both children turn away from a hub that never turns before
// turnHubOnly steps in. civilian_car/driver_turn gets to 84 degrees, no other clip of the
// current skeleton beyond 48.
const hubLeftBehind = 65

// turnHubOnly mends a clip that was moved to the current skeleton without its hub: all bones
// fit, but the hub still never turns (civilian_car/driver_turn). Only on the whole skeleton:
// the crew's shares the names, not the way its hub turns.
func (r *oldRig) turnHubOnly(tracks []BoneTracks, names []stingray.ThinHash, rest []mgl32.Vec3) bool {
	hub, kids, ok := r.hubTracks(tracks, names)
	if !ok || math.Abs(float64(hub.Rotation.QuatAt(0).W)) < 0.9999 || !r.fits(names, rest, 1) {
		return false
	}
	for i, k := range kids {
		if w := math.Abs(float64(k.Rotation.QuatAt(0).Mul(r.hub.to[i]).W)); 2*math.Acos(min(w, 1)) < hubLeftBehind*math.Pi/180 {
			return false
		}
	}
	r.turnHub(tracks, names)
	return true
}

// turnHub gives the hub of a converted clip its turn and takes it off its children again:
// all but the hub stay where they were.
func (r *oldRig) turnHub(tracks []BoneTracks, names []stingray.ThinHash) {
	hub, kids, ok := r.hubTracks(tracks, names)
	if !ok {
		return
	}
	end := float32(0)
	for _, k := range kids {
		end = max(end, k.Rotation.Keys[len(k.Rotation.Keys)-1].Time)
	}
	steps := int(end*oldRigRate + 0.5)
	old := hub.Rotation.QuatAt(0)
	out := [3]Track{{Rotation: true}, {Rotation: true}, {Rotation: true}}
	for s := 0; s <= steps; s++ {
		time := float32(0)
		if steps > 0 {
			time = end * float32(s) / float32(steps)
		}
		a, b := kids[0].Rotation.QuatAt(time), kids[1].Rotation.QuatAt(time)
		x, y := a.Mul(r.hub.to[0]), b.Mul(r.hub.to[1])
		if x.Dot(y) < 0 {
			y = y.Scale(-1)
		}
		turn := x.Add(y).Normalize()
		for i, q := range []mgl32.Quat{old.Mul(turn), turn.Conjugate().Mul(a), turn.Conjugate().Mul(b)} {
			out[i].add(time, q.V.Vec4(q.W))
		}
	}
	hub.Rotation, kids[0].Rotation, kids[1].Rotation = out[0], out[1], out[2]
}
