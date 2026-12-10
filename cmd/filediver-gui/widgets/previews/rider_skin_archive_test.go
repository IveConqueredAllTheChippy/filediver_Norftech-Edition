// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package previews

// An opt-in check against real game data: it seats the diver the way AddRider does (diver
// .bones map, LoadMeshes, LoadSkeleton, a diver clip of the vehicle), samples the clip and
// skins the diver meshes on the CPU like object.vert, then reports how far the triangles
// stretch. A diver whose clip and bone map agree keeps its edges close to their rest length;
// "noodles" stretch them many times over.
//
//	FD_ARCHIVE=<store> FD_BUILDS=2026-11-11,2026-12-08 go test -run TestRiderSkinArchive -v ./cmd/filediver-gui/widgets/previews

import (
	"bytes"
	"context"
	"fmt"
	"math"
	"os"
	"sort"
	"strings"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/xypwn/filediver/app"
	"github.com/xypwn/filediver/extractor/vehicle_scene"
	"github.com/xypwn/filediver/hashes"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/animation"
	"github.com/xypwn/filediver/stingray/bones"
	"github.com/xypwn/filediver/stingray/unit"
)

func TestRiderSkinArchive(t *testing.T) {
	store := os.Getenv("FD_ARCHIVE")
	if store == "" {
		t.Skip("FD_ARCHIVE not set")
	}
	builds := strings.Split(os.Getenv("FD_BUILDS"), ",")
	vehicle := os.Getenv("FD_VEHICLE")
	if vehicle == "" {
		vehicle = "content/fac_helldivers/vehicles/combat_walker/combat_walker"
	}
	names := map[stingray.Hash]string{}
	for _, s := range hashes.ParseHashes(hashes.Hashes) {
		names[stingray.Sum(s)] = s
	}
	thin := map[stingray.ThinHash]string{}
	for _, s := range hashes.ParseHashes(hashes.ThinHashes) {
		thin[stingray.Sum(s).Thin()] = s
	}
	lookup := func(h stingray.Hash) string {
		if n, ok := names[h]; ok {
			return n
		}
		return h.String()
	}
	lookupThin := func(h stingray.ThinHash) string {
		if n, ok := thin[h]; ok {
			return n
		}
		return h.String()
	}
	for _, b := range builds {
		dd, _, err := app.OpenArchivedDataDir(context.Background(), store, b, nil)
		if err != nil {
			t.Fatalf("%s: %v", b, err)
		}
		read := func(id stingray.FileID, typ stingray.DataType) ([]byte, error) { return dd.Read(id, typ) }
		getResource := func(id stingray.FileID, typ stingray.DataType) ([]byte, bool, error) {
			data, err := dd.Read(id, typ)
			if err == stingray.ErrFileNotExist || err == stingray.ErrFileDataTypeNotExist {
				return nil, false, nil
			}
			return data, err == nil, err
		}
		vi, err := vehicle_scene.Inspect(read, lookup, lookupThin, stingray.Sum(vehicle))
		if err != nil {
			t.Fatalf("%s: inspect: %v", b, err)
		}
		avID := stingray.NewFileID(vehicle_scene.Avatar, UNIT)
		main, err := dd.Read(avID, stingray.DataMain)
		if err != nil {
			t.Fatal(err)
		}
		info, err := unit.LoadInfo(bytes.NewReader(main))
		if err != nil {
			t.Fatal(err)
		}
		bb, err := dd.Read(stingray.NewFileID(info.BonesHash, stingray.Sum("bones")), stingray.DataMain)
		if err != nil {
			t.Fatal(err)
		}
		bi, err := bones.LoadBones(bytes.NewReader(bb))
		if err != nil {
			t.Fatal(err)
		}
		boneMap := map[stingray.ThinHash]uint8{}
		for i, h := range bi.Hashes {
			boneMap[h] = uint8(i)
		}
		meshInfos, layouts, gpu, err := geometryGroupMeshInfos(getResource, info, avID, true)
		if err != nil {
			t.Fatalf("%s: geometry group: %v", b, err)
		}
		minLods, _, err := pickUnitMeshes(info, meshInfos, lookupThin)
		if err != nil {
			t.Fatal(err)
		}
		var ids []uint32
		for _, i := range minLods {
			ids = append(ids, uint32(i))
		}
		meshes, err := unit.LoadMeshes(bytes.NewReader(gpu), info, meshInfos, layouts, boneMap, ids)
		if err != nil {
			t.Fatalf("%s: meshes: %v", b, err)
		}
		for _, k := range ids {
			h := meshInfos[k].Header
			ti := int(h.TransformIdx)
			ident := ti < len(info.Bones) && info.Bones[ti].Matrix.ApproxEqualThreshold(mgl32.Ident4(), 1e-4)
			t.Logf("  drawn mesh %d %s: node %d (%s, identity %v), map %d", k, lookupThin(h.MeshName), ti, lookupThin(info.Bones[min(ti, len(info.Bones)-1)].NameHash), ident, h.SkeletonMapIdx)
		}
		for _, m := range info.MeshInfos {
			h := m.Header
			t.Logf("  unit mesh %s: node %d, map %d", lookupThin(h.MeshName), h.TransformIdx, h.SkeletonMapIdx)
		}
		t.Logf("%s: diver %d nodes, .bones %d, %d meshes, %d diver clips for %s", b, len(info.Bones), len(bi.Hashes), len(meshes), len(vi.DiverClips), lookup(stingray.Sum(vehicle)))
		for si, sm := range info.SkeletonMaps {
			off := 0
			for k, ni := range sm.BoneIndices {
				if int(ni) >= len(info.Bones) || k >= len(sm.Matrices) {
					continue
				}
				inv := mgl32.Mat4{}
				for c := 0; c < 4; c++ {
					for r := 0; r < 4; r++ {
						inv[c*4+r] = sm.Matrices[k][c][r]
					}
				}
				d := inv.Mul4(info.Bones[ni].Matrix).Sub(mgl32.Ident4())
				worst := float32(0)
				for _, x := range d {
					worst = max(worst, float32(math.Abs(float64(x))))
				}
				if k < 3 || k == len(sm.BoneIndices)-1 {
					t.Logf("    entry %d node %s: skinBind*nodeRest =\n%v", k, lookupThin(info.Bones[ni].NameHash), inv.Mul4(info.Bones[ni].Matrix))
				}
				if worst > 1e-2 {
					off++
					if off <= 5 {
						t.Logf("    skeleton map %d entry %d node %d %s: skin bind matrix differs from the node's rest matrix (%.3f)", si, k, ni, lookupThin(info.Bones[ni].NameHash), worst)
					}
				}
			}
			t.Logf("  skeleton map %d: %d entries, %d remap lists, %d bind matrices differ from the node rest pose", si, len(sm.BoneIndices), len(sm.RemapList), off)
			// the same, reading each entry as a .bones index
			nodeOf := map[stingray.ThinHash]int{}
			for i, nb := range info.Bones {
				nodeOf[nb.NameHash] = i
			}
			off2 := 0
			for k, bix := range sm.BoneIndices {
				if int(bix) >= len(bi.Hashes) || k >= len(sm.Matrices) {
					off2++
					continue
				}
				ni, ok := nodeOf[bi.Hashes[bix]]
				if !ok {
					off2++
					continue
				}
				inv := mgl32.Mat4{}
				for c := 0; c < 4; c++ {
					for r := 0; r < 4; r++ {
						inv[c*4+r] = sm.Matrices[k][c][r]
					}
				}
				d := inv.Mul4(info.Bones[ni].Matrix).Sub(mgl32.Ident4())
				for _, x := range d {
					if math.Abs(float64(x)) > 1e-2 {
						off2++
						break
					}
				}
			}
			t.Logf("  skeleton map %d read as .bones indices: %d of %d bind matrices differ", si, off2, len(sm.BoneIndices))
			// which node does each entry's bind matrix really belong to?
			var rows []string
			matched := 0
			for k := range sm.BoneIndices {
				if k >= len(sm.Matrices) {
					break
				}
				inv := mgl32.Mat4{}
				for c := 0; c < 4; c++ {
					for r := 0; r < 4; r++ {
						inv[c*4+r] = sm.Matrices[k][c][r]
					}
				}
				best, bestD := -1, float32(1e9)
				for n := range info.Bones {
					d := inv.Mul4(info.Bones[n].Matrix).Sub(mgl32.Ident4())
					w := float32(0)
					for _, x := range d {
						w = max(w, float32(math.Abs(float64(x))))
					}
					if w < bestD {
						best, bestD = n, w
					}
				}
				if best == int(sm.BoneIndices[k]) {
					matched++
				}
				bix := -1
				for i, h := range bi.Hashes {
					if h == info.Bones[best].NameHash {
						bix = i
					}
				}
				if k < 12 {
					rows = append(rows, fmt.Sprintf("entry %d: map says node %d (%s); bind fits node %d (%s, .bones %d) d=%.3f", k, sm.BoneIndices[k], lookupThin(info.Bones[sm.BoneIndices[k]].NameHash), best, lookupThin(info.Bones[best].NameHash), bix, bestD))
				}
			}
			t.Logf("  %d of %d entries: the map's node is the node the bind fits\n    %s", matched, len(sm.BoneIndices), strings.Join(rows, "\n    "))
		}
		n := 0
		for _, c := range vi.DiverClips {
			if n >= 6 {
				break
			}
			cb, err := dd.Read(stingray.NewFileID(c.Anim, stingray.Sum("animation")), stingray.DataMain)
			if err != nil {
				continue
			}
			clip, err := animation.LoadAnimation(bytes.NewReader(cb))
			if err != nil {
				continue
			}
			n++
			ap := NewAnimationPreview(lookup, lookupThin, AnimationController)
			ap.LoadSkeleton(info, boneMap)
			ap.Load(clip, stingray.NewFileID(c.Anim, ANIMATION))
			ap.sampleTime = min(0.5, clip.Header.AnimationLength/2)
			// as the GPU does: each mesh samples with its node's matrix as offset, and its
			// vertices go through that matrix after skinning
			meshNode := func(k uint32) mgl32.Mat4 {
				if int(k) < len(meshInfos) && int(meshInfos[k].Header.TransformIdx) < len(info.Bones) {
					return info.Bones[meshInfos[k].Header.TransformIdx].Matrix
				}
				return mgl32.Ident4()
			}
			p50, p99, worst := stretch(meshes, meshNode, func(k uint32, m mgl32.Mat4) []mgl32.Mat4 {
				return ap.SampleMesh(avID.Name, m, int(meshInfos[k].Header.SkeletonMapIdx))
			})
			t.Logf("  %-60s clip bones %3d  edge stretch median %.2f  p99 %.2f  max %.1f", c.Label, clip.Header.BoneCount, p50, p99, worst)
			// the preview binds with the skin's inverse bind matrices: before that the 2026-12-08
			// diver reached p99 12-24 here (noodles); a sound pose stays near 1-3
			if p99 > 4 {
				t.Errorf("%s: seated diver is stretched (p99 %.2f)", c.Label, p99)
			}
		}
	}
}

// stretch skins every mesh as object.vert does (sample gives the bone matrices for a mesh
// node matrix) and returns the median, 99th percentile and largest ratio of a triangle
// edge's skinned length to its length at rest.
func stretch(meshes map[uint32]unit.Mesh, meshNode func(uint32) mgl32.Mat4, sample func(uint32, mgl32.Mat4) []mgl32.Mat4) (float64, float64, float64) {
	var ratios []float64
	for k, m := range meshes {
		if len(m.BoneIndices) == 0 || len(m.BoneWeights) != len(m.Positions) {
			continue
		}
		node := meshNode(k)
		mats := sample(k, node)
		skinned := make([]mgl32.Vec3, len(m.Positions))
		for i, p := range m.Positions {
			v := mgl32.Vec3(p).Vec4(1)
			var s mgl32.Vec4
			for k := 0; k < 4; k++ {
				w := m.BoneWeights[i][k]
				if w == 0 {
					continue
				}
				bi := int(m.BoneIndices[0][i][k])
				if bi >= len(mats) {
					continue
				}
				s = s.Add(mats[bi].Mul4x1(v).Mul(w))
			}
			skinned[i] = node.Mul4x1(s).Vec3()
		}
		for _, idx := range m.Indices {
			for i := 0; i+2 < len(idx); i += 3 {
				for e := 0; e < 3; e++ {
					a, c := idx[i+e], idx[i+(e+1)%3]
					if int(a) >= len(m.Positions) || int(c) >= len(m.Positions) {
						continue
					}
					rest := node.Mul4x1(mgl32.Vec3(m.Positions[a]).Vec4(1)).Sub(node.Mul4x1(mgl32.Vec3(m.Positions[c]).Vec4(1))).Len()
					if rest < 1e-4 {
						continue
					}
					ratios = append(ratios, float64(skinned[a].Sub(skinned[c]).Len()/rest))
				}
			}
		}
	}
	if len(ratios) == 0 {
		return math.NaN(), math.NaN(), math.NaN()
	}
	sort.Float64s(ratios)
	return ratios[len(ratios)/2], ratios[len(ratios)*99/100], ratios[len(ratios)-1]
}

// bindVariants counts, for several readings of a skeleton map's matrices, how many entries
// fit their mapped node's rest pose (|M*rest - I| < 1cm).
func bindVariants(info *unit.Info, sm unit.SkeletonMap) map[string]int {
	out := map[string]int{}
	fits := func(m mgl32.Mat4, ni uint32) bool {
		if int(ni) >= len(info.Bones) {
			return false
		}
		d := m.Mul4(info.Bones[ni].Matrix).Sub(mgl32.Ident4())
		for _, x := range d {
			if math.Abs(float64(x)) > 1e-2 {
				return false
			}
		}
		return true
	}
	for k, ni := range sm.BoneIndices {
		if k >= len(sm.Matrices) {
			break
		}
		var m mgl32.Mat4
		for c := 0; c < 4; c++ {
			for r := 0; r < 4; r++ {
				m[c*4+r] = sm.Matrices[k][c][r]
			}
		}
		if fits(m, ni) {
			out["as read"]++
		}
		if fits(m.Transpose(), ni) {
			out["transposed"]++
		}
		if fits(m.Inv(), ni) {
			out["inverted (bind, not inverse bind)"]++
		}
		if fits(m.Transpose().Inv(), ni) {
			out["transposed+inverted"]++
		}
	}
	return out
}

func TestRiderBindVariants(t *testing.T) {
	store := os.Getenv("FD_ARCHIVE")
	if store == "" {
		t.Skip("FD_ARCHIVE not set")
	}
	for _, b := range strings.Split(os.Getenv("FD_BUILDS"), ",") {
		dd, _, err := app.OpenArchivedDataDir(context.Background(), store, b, nil)
		if err != nil {
			t.Fatal(err)
		}
		main, err := dd.Read(stingray.NewFileID(vehicle_scene.Avatar, UNIT), stingray.DataMain)
		if err != nil {
			t.Fatal(err)
		}
		info, err := unit.LoadInfo(bytes.NewReader(main))
		if err != nil {
			t.Fatal(err)
		}
		for si, sm := range info.SkeletonMaps {
			t.Logf("%s: skeleton map %d (%d entries, %d matrices): %v", b, si, len(sm.BoneIndices), len(sm.Matrices), bindVariants(info, sm))
		}
	}
}

// TestRiderNodeMatrices checks a unit's node matrices against its local joint transforms:
// Matrix(node) should equal Matrix(parent) * local(node).
func TestRiderNodeMatrices(t *testing.T) {
	store := os.Getenv("FD_ARCHIVE")
	if store == "" {
		t.Skip("FD_ARCHIVE not set")
	}
	for _, b := range strings.Split(os.Getenv("FD_BUILDS"), ",") {
		dd, _, err := app.OpenArchivedDataDir(context.Background(), store, b, nil)
		if err != nil {
			t.Fatal(err)
		}
		main, err := dd.Read(stingray.NewFileID(vehicle_scene.Avatar, UNIT), stingray.DataMain)
		if err != nil {
			t.Fatal(err)
		}
		info, err := unit.LoadInfo(bytes.NewReader(main))
		if err != nil {
			t.Fatal(err)
		}
		bad, asLocal := 0, 0
		for i, nb := range info.Bones {
			tr := nb.Transform
			local := mgl32.Translate3D(tr.Translation.Elem()).Mul4(tr.Rotation.Mat4()).Mul4(mgl32.Scale3D(tr.Scale.Elem()))
			parent := mgl32.Ident4()
			if int(nb.ParentIndex) != i && int(nb.ParentIndex) < len(info.Bones) {
				parent = info.Bones[nb.ParentIndex].Matrix
			}
			if !nb.Matrix.ApproxEqualThreshold(parent.Mul4(local), 1e-2) {
				bad++
				if nb.Matrix.ApproxEqualThreshold(local, 1e-3) {
					asLocal++
				}
				if bad <= 3 {
					t.Logf("%s: node %d %v: matrix\n%v\nparent*local\n%v", b, i, nb.NameHash, nb.Matrix, parent.Mul4(local))
				}
			}
		}
		t.Logf("%s: %d nodes, %d whose matrix is not parent*local (%d of them equal the local transform)", b, len(info.Bones), bad, asLocal)
	}
}
