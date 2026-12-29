// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package animation

import (
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/xypwn/filediver/stingray"
)

// oldClip poses every bone of r at a turn of its own on the new skeleton and writes that
// pose down the way the old one did, with two keys per bone.
func oldClip(r *oldRig) (tracks []BoneTracks, names []stingray.ThinHash, rest []mgl32.Vec3, want [][2]mgl32.Quat) {
	for i := range r.bones {
		b := &r.bones[i]
		turn, back := b.turn, mgl32.QuatIdent()
		if b.parent >= 0 {
			back = r.bones[b.parent].turn
		}
		var w [2]mgl32.Quat
		hub := r.hub != nil && r.hub.bone == i
		tr := BoneTracks{Rotation: Track{Rotation: true}}
		for k := range w {
			a := float32(i)*0.7 + float32(k)*0.4
			w[k] = mgl32.QuatRotate(a, mgl32.Vec3{float32(math.Sin(float64(i))), 0.5, 0.3}.Normalize())
			if hub {
				w[k] = mgl32.QuatIdent() // the old skeleton never turned it
			}
			q := back.Mul(w[k]).Mul(turn.Conjugate())
			tr.Rotation.add(float32(k), q.V.Vec4(q.W))
		}
		at := b.old
		if !b.mark { // some clips lack these bones: then old holds the new place
			at = back.Rotate(b.pos)
		}
		tr.Position.add(0, at.Vec4(0))
		tracks = append(tracks, tr)
		names = append(names, stingray.Sum(b.name).Thin())
		rest = append(rest, b.pos)
		want = append(want, w)
	}
	return
}

func TestFromOldRig(t *testing.T) {
	rigs, err := parseOldRigs(oldRigText)
	if err != nil {
		t.Fatal(err)
	}
	if len(rigs) != 2 {
		t.Fatalf("%d rigs, want 2", len(rigs))
	}
	for _, r := range rigs {
		tracks, names, rest, want := oldClip(r)

		// a unit that still has the old skeleton plays the clip as it is
		var own []mgl32.Vec3
		for i := range r.bones {
			own = append(own, r.bones[i].old)
		}
		if FromOldRig(tracks, names, own) {
			t.Errorf("%s: converted for a unit with the old skeleton", r.name)
		}

		if !FromOldRig(tracks, names, rest) {
			t.Fatalf("%s: old clip not found out", r.name)
		}
		for i := range r.bones {
			b := &r.bones[i]
			if b.keep {
				continue
			}
			for k := range want[i] {
				w := want[i][k]
				if b.rest {
					w = b.rot
				}
				got := tracks[i].Rotation.QuatAt(float32(k))
				if r.hub != nil && b.parent == r.hub.bone && !b.rest {
					got = tracks[b.parent].Rotation.QuatAt(float32(k)).Mul(got)
				}
				if r.hub != nil && i == r.hub.bone {
					continue // checked through its children
				}
				if d := math.Abs(float64(got.Dot(w))); d < 0.9999 {
					t.Errorf("%s: %s key %d turned %v, want %v", r.name, b.name, k, got, w)
				}
			}
			if b.parent >= 0 && !r.bones[b.parent].keep {
				if got := tracks[i].Position.Vec3At(0); got.Sub(b.pos).Len() > oldRigNear {
					t.Errorf("%s: %s at %v, want %v", r.name, b.name, got, b.pos)
				}
			}
		}
		if FromOldRig(tracks, names, rest) {
			t.Errorf("%s: converted twice", r.name)
		}
	}
}

func TestOldRigTable(t *testing.T) {
	for _, r := range oldRigs() {
		for i := range r.bones {
			b := &r.bones[i]
			if b.keep && b.parent >= 0 && !r.bones[b.parent].keep {
				t.Errorf("%s: %s is in root space, its parent is not", r.name, b.name)
			}
		}
	}
}
