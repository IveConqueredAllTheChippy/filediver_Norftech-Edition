// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package unit

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/xypwn/filediver/stingray"
)

// GuessSkinNodes guesses the node each raw vertex bone index of a mesh skins to, for a
// mesh whose unit has no skeleton map to translate them (fork, FORK.md 119: the bridge
// admiral, cha_admiral_male, lists no meshes and no skeleton maps in any build; its body
// comes from the "ship" geometry group, which holds no skin data either, so the raw
// indices picked unrelated bones and the body burst into shards when a clip played).
//
// Each raw index goes to the node whose bone lies closest, on average, to the vertices
// that index weights most. A node's bone runs from the node to each of its children,
// stopping at any other candidate node that lies on the way (a twist bone halfway down
// the forearm); a node without children reaches on past itself by half the length from
// its parent (finger tips). Candidates are the nodes named in boneMap (the unit's .bones
// file), or every node when boneMap is nil. positions must be in the unit's space.
//
// On the service technician, which has real maps, 76% of the indices of the plain
// nearest-bone guess matched; the misses were neighbouring bones (finger tip and middle,
// elbow and twist, boss and hips), so the guess animates close to the real thing.
func GuessSkinNodes(info *Info, boneMap map[stingray.ThinHash]uint8, positions [][3]float32, indices [][4]uint8, weights [][4]float32) map[uint8]int {
	world := make([]mgl32.Vec3, len(info.Bones))
	for i, b := range info.Bones {
		world[i] = b.Matrix.Col(3).Vec3()
	}
	var cands []int
	isCand := make([]bool, len(info.Bones))
	for i, b := range info.Bones {
		if _, ok := boneMap[b.NameHash]; ok || boneMap == nil {
			cands = append(cands, i)
			isCand[i] = true
		}
	}
	if len(cands) == 0 {
		return nil
	}
	type seg struct{ a, b mgl32.Vec3 }
	segs := make([][]seg, len(info.Bones))
	for _, n := range cands {
		b := info.Bones[n]
		a := world[n]
		for _, c := range b.Children {
			if int(c) >= len(world) || int(c) == n {
				continue
			}
			end := world[c]
			ab := end.Sub(a)
			l2 := ab.Dot(ab)
			if l2 > 1e-10 {
				// stop at another candidate on the way
				bestT := float32(1)
				for _, m := range cands {
					if m == n || m == int(c) {
						continue
					}
					am := world[m].Sub(a)
					t := am.Dot(ab) / l2
					if t <= 0.05 || t >= 0.95 || t >= bestT {
						continue
					}
					if perp := am.Sub(ab.Mul(t)).Len(); perp < 0.15*float32(math.Sqrt(float64(l2))) {
						bestT = t
					}
				}
				end = a.Add(ab.Mul(bestT))
			}
			segs[n] = append(segs[n], seg{a, end})
		}
		if len(segs[n]) == 0 {
			p := int(b.ParentIndex)
			if p >= 0 && p < len(world) && p != n {
				segs[n] = append(segs[n], seg{a, a.Add(a.Sub(world[p]).Mul(0.5))})
			} else {
				segs[n] = append(segs[n], seg{a, a})
			}
		}
	}
	segDist := func(p mgl32.Vec3, s seg) float32 {
		ab := s.b.Sub(s.a)
		l2 := ab.Dot(ab)
		if l2 < 1e-10 {
			return p.Sub(s.a).Len()
		}
		t := max(0, min(1, p.Sub(s.a).Dot(ab)/l2))
		return p.Sub(s.a.Add(ab.Mul(t))).Len()
	}
	verts := map[uint8][]int{}
	for v, bi := range indices {
		if v >= len(positions) {
			break
		}
		j := 0
		if v < len(weights) {
			for c := 1; c < 4; c++ {
				if weights[v][c] > weights[v][j] {
					j = c
				}
			}
		}
		for c := range 4 {
			// the main index, and others with a real share (indices only ever used as a
			// minor weight still need a node)
			if c == j || (v < len(weights) && weights[v][c] >= 0.25 && bi[c] != bi[j]) {
				verts[bi[c]] = append(verts[bi[c]], v)
			}
		}
	}
	out := make(map[uint8]int, len(verts))
	for raw, vs := range verts {
		best, bd := cands[0], float32(math.MaxFloat32)
		for _, n := range cands {
			var s float32
			for _, v := range vs {
				p := mgl32.Vec3(positions[v])
				d := float32(math.MaxFloat32)
				for _, sg := range segs[n] {
					d = min(d, segDist(p, sg))
				}
				s += d
				if s >= bd {
					break
				}
			}
			if s < bd {
				best, bd = n, s
			}
		}
		out[raw] = best
	}
	return out
}
