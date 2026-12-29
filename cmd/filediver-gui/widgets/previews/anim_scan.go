//go:build gridharness

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package previews

import (
	"bytes"
	"cmp"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/xypwn/filediver/cmd/filediver-gui/widgets/previews/common"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/animation"
	"github.com/xypwn/filediver/stingray/bones"
	"github.com/xypwn/filediver/stingray/state_machine"
	"github.com/xypwn/filediver/stingray/unit"
)

// AnimScanResult is how one clip deforms one unit's meshes in the Preview, worst sample
// time first (fork, FORK.md 121).
type AnimScanResult struct {
	Clip      stingray.Hash
	At        float32 // worst sample time, s
	Tracks    int     // clip tracks
	Bones     int     // unit .bones entries
	Retarget  bool    // played through a sibling skeleton (siblingTrackRemap)
	Additive  bool    // additive clip (layered on another in the game; scored on the rest pose)
	Stretched float64 // share of mesh edges more than StretchLimit times their rest length
	Streaks   int     // edges both over StretchLimit and longer than StreakSize of the unit: the long spikes and streaks you see
	Long      int     // streaks longer than LongStreak of the unit
	Extra     bool    // not in the unit's state machine: a clip of the unit's folder that fits its skeleton
	MaxRatio  float64 // longest edge stretch
	Growth    float64 // skinned box diagonal / rest box diagonal
	NaN       bool
	Err       string
	KeySpaced int      // tracks keyed in an ancestor's space (findKeySpaces, FORK.md 123)
	Why       []string // with AnimScanWhy: where the streaks are, worst first
}

// AnimScanWhy makes the scan name the meshes and bones between which the mesh tears.
var AnimScanWhy = false

type tear struct {
	mesh int
	a, b string // the bones that hold the edge's two ends
}

// AnimScanUnit is a unit's scan: its state machine's clips, scored.
type AnimScanUnit struct {
	Unit          stingray.Hash
	Meshes        int
	Vertices      int
	MaplessSkin   bool // a skinned mesh without a skeleton map of its own (indices guessed)
	TrackMismatch int  // clips whose track count fits neither the unit nor a sibling
	Clips         []AnimScanResult
	Err           string
}

// AnimScanNoRetarget turns siblingTrackRemap off in ScanUnitAnimations (the scanner's
// -nofix run, to score the old drawing).
var AnimScanNoRetarget = false

// StretchLimit is the edge stretch counted as broken: an arm or a finger bends, it does
// not double in length.
const StretchLimit = 2.0

// StreakSize is the length, as a share of the unit's rest size, from which a stretched edge
// shows as a streak. A dense mesh can tear a few big triangles across the body (the Bile
// Titan's torso in left_attack_aoe_01) with a tiny share of its edges, so the share alone
// passed it.
const StreakSize = 0.05

// LongStreak is the length, as a share of the unit's rest size, that no folded joint
// reaches. A leg tucked under a dense shell (the charger under ground), a crouching soldier
// or a folded robot has many streaks over StreakSize and is right; a bone that flies off
// (the Bile Titan's legs, 9 m away) has long ones (FORK.md 175).
const LongStreak = 0.2

// BrokenStreaks is the streak count from which a clip is worth a look.
const BrokenStreaks = 10

// TornStreaks is the streak count from which a clip visibly tears. On the full scans the
// clips seen torn in the preview (Bile Titan aoe, about 3,500) sit far above the deep
// crouches and seated clips that only stretch a joint (under about 150).
const TornStreaks = 300

// Broken says the clip is worth a look: it stretches some edges past the limit.
func (r AnimScanResult) Broken() bool {
	return r.Torn() || r.Stretched > 0.05 || r.Streaks >= BrokenStreaks
}

// Torn says the clip visibly tears the mesh.
func (r AnimScanResult) Torn() bool {
	return r.NaN || r.Long >= BrokenStreaks && (r.Stretched > 0.05 || r.Streaks >= TornStreaks)
}

// Verdict is "torn", "suspect" or "ok".
func (r AnimScanResult) Verdict() string {
	switch {
	case r.Torn():
		return "torn"
	case r.Broken():
		return "suspect"
	}
	return "ok"
}

// score ranks clips: streaks first, then share.
func (r AnimScanResult) score() float64 {
	return max(r.Stretched, float64(r.Streaks)/200)
}

type scanMesh struct {
	rest    [][3]float32
	idx     [][4]uint8
	wts     [][4]float32
	name    string
	edges   [][2]uint32
	restLen []float32
	matrix  mgl32.Mat4
	skinMap int
}

// ScanUnitAnimations plays every clip of a unit's state machine on its drawn meshes
// (LOD0, as the Preview picks them) at samples evenly spread over the clip, skins the
// vertices on the CPU as object.vert does, and measures how far mesh edges stretch.
// Broken skinning or a clip driving the wrong bones tears edges apart (the admiral's
// shards, a head pulled into a spike); real motion keeps them near their rest length.
//
// clips, if not nil, is the list to play instead (the harness's clip-first run gives each
// unit the clips it was picked to play, FORK.md 121); clips outside the state machine whose
// track count fits neither the unit's .bones nor a sibling are skipped.
func ScanUnitAnimations(id stingray.Hash, getResource common.GetResourceFunc, lookupHash func(stingray.Hash) string, lookupThinHash func(stingray.ThinHash) string, samples int, only []stingray.Hash) (res AnimScanUnit) {
	res.Unit = id
	fileID := stingray.NewFileID(id, UNIT)
	mainData, ok, err := getResource(fileID, stingray.DataMain)
	if err != nil || !ok {
		res.Err = "no unit data"
		return
	}
	info, err := unit.LoadInfo(bytes.NewReader(mainData))
	if err != nil {
		res.Err = err.Error()
		return
	}
	if info.BonesHash.Value == 0 {
		res.Err = "no bones"
		return
	}
	bonesData, ok, err := getResource(stingray.NewFileID(info.BonesHash, stingray.Sum("bones")), stingray.DataMain)
	if err != nil || !ok {
		res.Err = "no .bones"
		return
	}
	bi, err := bones.LoadBones(bytes.NewReader(bonesData))
	if err != nil {
		res.Err = err.Error()
		return
	}
	boneMap := make(map[stingray.ThinHash]uint8, len(bi.Hashes))
	for i, h := range bi.Hashes {
		boneMap[h] = uint8(i)
	}
	clips := StateMachineClips(info.StateMachine, getResource)
	smClips := clips
	if only != nil {
		clips = only
	}
	if len(clips) == 0 {
		res.Err = "no clips"
		return
	}

	meshInfos, layouts := info.MeshInfos, info.MeshLayouts
	var gpu []byte
	if len(info.MeshInfos) > 0 && info.GeometryGroup.Value == 0 {
		gpu, ok, err = getResource(fileID, stingray.DataGPU)
		if err != nil || !ok {
			res.Err = "no unit gpu data"
			return
		}
	} else if info.GeometryGroup.Value != 0 && info.GeometryGroup.Value != devGeometryGroup {
		meshInfos, layouts, gpu, err = geometryGroupMeshInfos(getResource, info, fileID, true)
		if err != nil {
			res.Err = err.Error()
			return
		}
	} else {
		res.Err = "no meshes"
		return
	}
	picks, _, err := pickUnitMeshes(info, meshInfos, lookupThinHash)
	if err != nil {
		res.Err = err.Error()
		return
	}
	var ids []uint32
	for _, i := range picks {
		ids = append(ids, uint32(i))
	}
	loaded, err := unit.LoadMeshes(bytes.NewReader(gpu), info, meshInfos, layouts, boneMap, ids)
	if err != nil {
		res.Err = err.Error()
		return
	}
	var meshes []scanMesh
	for _, m := range loaded {
		if len(m.BoneIndices) == 0 || len(m.BoneIndices[0]) != len(m.Positions) || len(m.BoneWeights) != len(m.Positions) {
			continue // rigid: moves with its node, cannot tear
		}
		if mi := int(m.Info.Header.SkeletonMapIdx); mi < 0 || mi >= len(info.SkeletonMaps) {
			res.MaplessSkin = true
		}
		sm := scanMesh{rest: m.Positions, idx: m.BoneIndices[0], wts: m.BoneWeights, skinMap: int(m.Info.Header.SkeletonMapIdx),
			name: lookupThinHash(m.Info.Header.MeshName)}
		if t := int(m.Info.Header.TransformIdx); t < len(info.Bones) {
			sm.matrix = info.Bones[t].Matrix
		} else {
			sm.matrix = mgl32.Ident4()
		}
		seen := map[[2]uint32]bool{}
		for _, grp := range m.Indices {
			for k := 0; k+2 < len(grp); k += 3 {
				tri := [3]uint32{grp[k], grp[k+1], grp[k+2]}
				for e := range 3 {
					a, b := tri[e], tri[(e+1)%3]
					if a > b {
						a, b = b, a
					}
					if a == b || int(b) >= len(m.Positions) || seen[[2]uint32{a, b}] {
						continue
					}
					l := mgl32.Vec3(m.Positions[a]).Sub(mgl32.Vec3(m.Positions[b])).Len()
					if l < 1e-3 {
						continue // tiny edges stretch by large factors without showing
					}
					seen[[2]uint32{a, b}] = true
					sm.edges = append(sm.edges, [2]uint32{a, b})
					sm.restLen = append(sm.restLen, l)
				}
			}
		}
		if len(sm.edges) > 0 {
			meshes = append(meshes, sm)
			res.Meshes++
			res.Vertices += len(m.Positions)
		}
	}
	if len(meshes) == 0 {
		res.Err = "no skinned meshes"
		return
	}
	restDiag := float64(0)
	{
		var acc boxAcc
		for _, m := range meshes {
			for _, p := range m.rest {
				acc.addPoint(m.matrix.Mul4x1(mgl32.Vec3(p).Vec4(1)).Vec3())
			}
		}
		b := acc.box()
		restDiag = float64(b[1].Sub(b[0]).Len())
	}

	player := NewAnimationPreview(lookupHash, lookupThinHash, AnimationPreviewOnly)
	player.LoadSkeleton(info, boneMap)
	skinned := [][3]float32{}
	slotName := map[int]string{}
	for i, b := range player.skeleton {
		if _, ok := slotName[b.Slot]; !ok || b.TargetIndex >= 0 {
			slotName[b.Slot] = fmt.Sprintf("%v(%d)", lookupThinHash(b.NameHash), i)
		}
	}
	holders := func(m *scanMesh, v uint32) string {
		var names []string
		for _, c := range slices.SortedFunc(slices.Values([]int{0, 1, 2, 3}), func(a, b int) int { return cmp.Compare(m.wts[v][b], m.wts[v][a]) }) {
			if m.wts[v][c] > 0.1 {
				names = append(names, slotName[int(m.idx[v][c])])
			}
		}
		return strings.Join(names, "+")
	}
	for _, clip := range clips {
		r := AnimScanResult{Clip: clip, Bones: len(boneMap), Extra: !slices.Contains(smClips, clip)}
		data, ok, err := getResource(stingray.NewFileID(clip, ANIMATION), stingray.DataMain)
		if err != nil || !ok {
			r.Err = "clip missing"
			res.Clips = append(res.Clips, r)
			continue
		}
		anim, err := animation.LoadAnimation(bytes.NewReader(data))
		if err != nil {
			r.Err = err.Error()
			res.Clips = append(res.Clips, r)
			continue
		}
		player.Load(anim, stingray.NewFileID(clip, ANIMATION))
		r.Tracks = int(anim.Header.BoneCount)
		r.Additive = player.additive
		if r.Extra && r.Tracks != len(boneMap) && siblingTrackRemap(getResource, lookupHash, info.BonesHash, boneMap, r.Tracks) == nil {
			continue // made for another skeleton
		}
		if r.Tracks != len(boneMap) && AnimScanNoRetarget {
			res.TrackMismatch++
		} else if r.Tracks != len(boneMap) {
			if trackOf := siblingTrackRemap(getResource, lookupHash, info.BonesHash, boneMap, r.Tracks); trackOf != nil {
				player.SetTrackRemap(trackOf)
				r.Retarget = true
			} else {
				res.TrackMismatch++
			}
		}
		n := max(samples, 1)
		for s := range n {
			t := player.duration * float32(s) / float32(max(n-1, 1))
			if n == 1 {
				t = player.duration / 2
			}
			player.sampleTime = t
			var over, total, streaks, long int
			streakLen := float32(StreakSize * restDiag)
			var maxRatio float64
			var acc boxAcc
			nan := false
			tears := map[tear]int{}
			for mi, m := range meshes {
				mats := player.SampleMesh(id, m.matrix, m.skinMap)
				skinned = skinned[:0]
				for v, p := range m.rest {
					pos := mgl32.Vec3(p).Vec4(1)
					var out mgl32.Vec4
					for c := range 4 {
						w := m.wts[v][c]
						if w == 0 {
							continue
						}
						j := int(m.idx[v][c])
						if j >= len(mats) {
							continue
						}
						out = out.Add(mats[j].Mul4x1(pos).Mul(w))
					}
					if out.W() == 0 {
						out = pos // no usable weights: bind pose, as the shader keeps it
					}
					sp := out.Vec3()
					if math.IsNaN(float64(sp[0])) || math.IsInf(float64(sp[0]), 0) {
						nan = true
					}
					skinned = append(skinned, [3]float32(sp))
					acc.addPoint(m.matrix.Mul4x1(sp.Vec4(1)).Vec3())
				}
				for e, ed := range m.edges {
					l := mgl32.Vec3(skinned[ed[0]]).Sub(mgl32.Vec3(skinned[ed[1]])).Len()
					ratio := float64(l / m.restLen[e])
					if ratio > StretchLimit {
						over++
						if l > streakLen {
							streaks++
							if float64(l) > LongStreak*restDiag {
								long++
							}
							if AnimScanWhy {
								tears[tear{mi, holders(&m, ed[0]), holders(&m, ed[1])}]++
							}
						}
					}
					if ratio > maxRatio {
						maxRatio = ratio
					}
					total++
				}
			}
			share := float64(over) / float64(max(total, 1))
			b := acc.box()
			growth := 0.0
			if restDiag > 0 {
				growth = float64(b[1].Sub(b[0]).Len()) / restDiag
			}
			cand := AnimScanResult{Stretched: share, Streaks: streaks}
			if nan || cand.score() > r.score() || (cand.score() == r.score() && maxRatio > r.MaxRatio) {
				r.Stretched, r.Streaks, r.Long, r.MaxRatio, r.Growth, r.At = share, streaks, long, maxRatio, growth, t
				r.Why = r.Why[:0]
				for _, k := range slices.SortedFunc(maps.Keys(tears), func(a, b tear) int { return tears[b] - tears[a] }) {
					if len(r.Why) == 8 {
						break
					}
					r.Why = append(r.Why, fmt.Sprintf("%d in mesh %s between %s and %s", tears[k], meshes[k.mesh].name, k.a, k.b))
				}
			}
			r.NaN = r.NaN || nan
		}
		for _, k := range player.keySpace {
			if k >= 0 {
				r.KeySpaced++
			}
		}
		res.Clips = append(res.Clips, r)
	}
	slices.SortFunc(res.Clips, func(a, b AnimScanResult) int {
		if a.score() != b.score() {
			if a.score() > b.score() {
				return -1
			}
			return 1
		}
		if a.MaxRatio > b.MaxRatio {
			return -1
		}
		if a.MaxRatio < b.MaxRatio {
			return 1
		}
		return 0
	})
	return
}

// String is one line for logs.
func (r AnimScanResult) String() string {
	return fmt.Sprintf("streaks %d stretched %.4f max %.1f growth %.2f at %.2f tracks %d/%d retarget %v additive %v nan %v %s", r.Streaks, r.Stretched, r.MaxRatio, r.Growth, r.At, r.Tracks, r.Bones, r.Retarget, r.Additive, r.NaN, r.Err)
}

// StateMachineClips lists the clips a state machine plays (nil when there is none).
func StateMachineClips(smHash stingray.Hash, getResource common.GetResourceFunc) []stingray.Hash {
	if smHash.Value == 0 {
		return nil
	}
	data, ok, err := getResource(stingray.NewFileID(smHash, stingray.Sum("state_machine")), stingray.DataMain)
	if err != nil || !ok {
		return nil
	}
	sm, err := state_machine.LoadStateMachine(bytes.NewReader(data))
	if err != nil {
		return nil
	}
	var clips []stingray.Hash
	for _, l := range sm.Layers {
		for _, st := range l.States {
			for _, h := range st.AnimationHashes {
				if h.Value != 0 && !slices.Contains(clips, h) {
					clips = append(clips, h)
				}
			}
		}
	}
	return clips
}
