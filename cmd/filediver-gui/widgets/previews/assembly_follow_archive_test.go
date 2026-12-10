// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package previews

// An opt-in check against real game data: for the Kit Assembler assemblies whose name
// contains FD_ASSEMBLY (default combat_walker), it plays every clip of the base and reports
// how far each part's attach node moves, next to how far the base's nodes move. A part
// whose attach node never moves while the body does cannot follow the body.
//
//	FD_ARCHIVE=<store> FD_BUILDS=2026-12-08 go test -run TestAssemblyFollowArchive -v ./cmd/filediver-gui/widgets/previews

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/xypwn/filediver/app"
	datalib "github.com/xypwn/filediver/datalibrary"
	"github.com/xypwn/filediver/extractor/vehicle_scene"
	"github.com/xypwn/filediver/hashes"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/animation"
	"github.com/xypwn/filediver/stingray/bones"
	"github.com/xypwn/filediver/stingray/unit"
)

func TestAssemblyFollowArchive(t *testing.T) {
	store := os.Getenv("FD_ARCHIVE")
	if store == "" {
		t.Skip("FD_ARCHIVE not set")
	}
	want := os.Getenv("FD_ASSEMBLY")
	if want == "" {
		want = "combat_walker"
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
	// FD_ENTDATA: an entity data file (app/entitydata/entities-<build>.bin.gz) to build the
	// assemblies from, as the Kit Assembler does for that build; default the live tables
	var ed *datalib.BuildEntityData
	if f := os.Getenv("FD_ENTDATA"); f != "" {
		r, err := os.Open(f)
		if err != nil {
			t.Fatal(err)
		}
		ed, err = app.DecodeEntityDataFile(r)
		r.Close()
		if err != nil {
			t.Fatal(err)
		}
	}
	list, err := MountAssembliesOf(ed, nil, lookup, lookupThin)
	if err != nil {
		t.Fatal(err)
	}
	if want == "?" {
		for _, asm := range list {
			t.Logf("%s (base %s, %d parts)", asm.Name, lookup(asm.Parts[0].Unit), len(asm.Parts))
		}
		return
	}
	for _, b := range strings.Split(os.Getenv("FD_BUILDS"), ",") {
		dd, _, err := app.OpenArchivedDataDir(context.Background(), store, b, nil)
		if err != nil {
			t.Fatalf("%s: %v", b, err)
		}
		read := func(id stingray.FileID, typ stingray.DataType) ([]byte, error) { return dd.Read(id, typ) }
		type skel struct {
			info *unit.Info
			bmap map[stingray.ThinHash]uint8
		}
		loadSkel := func(u stingray.Hash) (*skel, error) {
			main, err := dd.Read(stingray.NewFileID(u, UNIT), stingray.DataMain)
			if err != nil {
				return nil, err
			}
			info, err := unit.LoadInfo(bytes.NewReader(main))
			if err != nil {
				return nil, err
			}
			s := &skel{info: info}
			if info.BonesHash.Value != 0 {
				if bb, err := dd.Read(stingray.NewFileID(info.BonesHash, stingray.Sum("bones")), stingray.DataMain); err == nil {
					if bi, err := bones.LoadBones(bytes.NewReader(bb)); err == nil {
						s.bmap = map[stingray.ThinHash]uint8{}
						for i, h := range bi.Hashes {
							s.bmap[h] = uint8(i)
						}
					}
				}
			}
			return s, nil
		}
		seenBase := map[stingray.Hash]bool{}
		for _, asm := range list {
			if !(strings.Contains(asm.Name, want) || strings.Contains(lookup(asm.Parts[0].Unit), want)) || seenBase[asm.Parts[0].Unit] {
				continue
			}
			seenBase[asm.Parts[0].Unit] = true
			base, err := loadSkel(asm.Parts[0].Unit)
			if err != nil {
				t.Logf("%s: %s: base: %v", b, asm.Name, err)
				continue
			}
			t.Logf("%s: %s: base %s, %d nodes, bone map %v", b, asm.Name, lookup(asm.Parts[0].Unit), len(base.info.Bones), base.bmap != nil)
			baseID := stingray.NewFileID(asm.Parts[0].Unit, UNIT)
			var meshes map[uint32]unit.Mesh
			getResource := func(id stingray.FileID, typ stingray.DataType) ([]byte, bool, error) {
				data, err := dd.Read(id, typ)
				if err == stingray.ErrFileNotExist || err == stingray.ErrFileDataTypeNotExist {
					return nil, false, nil
				}
				return data, err == nil, err
			}
			meshInfos, layouts, gpu, err := geometryGroupMeshInfos(getResource, base.info, baseID, true)
			if base.info.GeometryGroup.Value == 0 {
				meshInfos, layouts = base.info.MeshInfos, base.info.MeshLayouts
				gpu, err = dd.Read(baseID, stingray.DataGPU)
			}
			if err != nil {
				t.Logf("  meshes: %v", err)
			} else {
				if minLods, _, err := pickUnitMeshes(base.info, meshInfos, lookupThin); err == nil {
					var ids []uint32
					for _, i := range minLods {
						ids = append(ids, uint32(i))
					}
					meshes, _ = unit.LoadMeshes(bytes.NewReader(gpu), base.info, meshInfos, layouts, base.bmap, ids)
				}
			}
			t.Logf("  %d base meshes", len(meshes))
			nodeIdx := map[stingray.ThinHash]int{}
			for i, n := range base.info.Bones {
				nodeIdx[n.NameHash] = i
			}
			for i, p := range asm.Parts[1:] {
				_, inBase := nodeIdx[p.AttachNode]
				ps, _ := loadSkel(p.Unit)
				own := ps != nil && len(ps.info.Bones) > 0
				t.Logf("  part %d parent %d @ %s (on base: %v) own skeleton %v sm %v: %s", i+1, p.Parent, lookupThin(p.AttachNode), inBase, own, ps != nil && ps.info.StateMachine.Value != 0, p.Label)
			}
			vi, err := vehicle_scene.Inspect(read, lookup, lookupThin, asm.Parts[0].Unit)
			if err != nil {
				t.Logf("  inspect: %v", err)
				continue
			}
			for ci, c := range vi.VehicleClips {
				if ci >= 12 {
					break
				}
				cb, err := dd.Read(stingray.NewFileID(c.Anim, ANIMATION), stingray.DataMain)
				if err != nil {
					continue
				}
				clip, err := animation.LoadAnimation(bytes.NewReader(cb))
				if err != nil {
					continue
				}
				ap := NewAnimationPreview(lookup, lookupThin, AnimationPreviewOnly)
				ap.LoadSkeleton(base.info, base.bmap)
				ap.Load(clip, stingray.NewFileID(c.Anim, ANIMATION))
				ap.restPose = false
				rest := make([]mgl32.Vec3, len(base.info.Bones))
				for i, n := range ap.skeleton {
					rest[i] = n.Matrix.Col(3).Vec3()
				}
				moved := make([]float32, len(ap.skeleton))
				for k := 0; k <= 8; k++ {
					ap.sampleTime = clip.Header.AnimationLength * float32(k) / 8
					ap.Sample(asm.Parts[0].Unit, mgl32.Ident4())
					for i := range ap.skeleton {
						if i < len(ap.globals) {
							moved[i] = max(moved[i], ap.globals[i].Col(3).Vec3().Sub(rest[i]).Len())
						}
					}
				}
				// the skinned body next to each socket, at rest vs mid-clip, skinned as the GPU
				// does (each mesh samples with its node matrix and goes through it after)
				skin := func() []mgl32.Vec3 {
					var out []mgl32.Vec3
					for _, k := range sortedKeys(meshes) {
						m := meshes[k]
						if len(m.BoneIndices) == 0 || len(m.BoneWeights) != len(m.Positions) {
							continue
						}
						node := mgl32.Ident4()
						if int(k) < len(meshInfos) && int(meshInfos[k].Header.TransformIdx) < len(base.info.Bones) {
							node = base.info.Bones[meshInfos[k].Header.TransformIdx].Matrix
						}
						skinMap := int(meshInfos[k].Header.SkeletonMapIdx)
						if os.Getenv("FD_REST_BIND") != "" {
							skinMap = -1 // bind with the rest pose, as before the skeleton-map binds
						}
						mats := ap.SampleMesh(asm.Parts[0].Unit, node, skinMap)
						for i, p := range m.Positions {
							v := mgl32.Vec3(p).Vec4(1)
							var s mgl32.Vec4
							for j := 0; j < 4; j++ {
								w := m.BoneWeights[i][j]
								bi := int(m.BoneIndices[0][i][j])
								if w == 0 || bi >= len(mats) {
									continue
								}
								s = s.Add(mats[bi].Mul4x1(v).Mul(w))
							}
							out = append(out, node.Mul4x1(s).Vec3())
						}
					}
					return out
				}
				span := func(vs []mgl32.Vec3) float32 {
					if len(vs) == 0 {
						return 0
					}
					lo, hi := vs[0], vs[0]
					for _, v := range vs {
						for a := 0; a < 3; a++ {
							lo[a], hi[a] = min(lo[a], v[a]), max(hi[a], v[a])
						}
					}
					return hi.Sub(lo).Len()
				}
				ap.restPose = false
				ap.sampleTime = 0
				rv := skin()
				restGlobals := slicesClone(ap.globals)
				ap.sampleTime = clip.Header.AnimationLength / 2
				mv := skin()
				midGlobals := slicesClone(ap.globals)
				if len(rv) > 0 {
					grow := span(mv) / span(rv)
					t.Logf("    body size mid-clip / start: %.2f", grow)
					if grow > 1.5 || grow < 0.67 {
						t.Errorf("%s: the skinned body changes size %.2fx", c.Label, grow)
					}
				}
				var near []string
				for _, p := range asm.Parts[1:] {
					ni, ok := nodeIdx[p.AttachNode]
					if !ok || p.Parent != 0 || len(rv) == 0 {
						continue
					}
					sr := restGlobals[ni].Col(3).Vec3()
					best, bd := 0, float32(1e9)
					for i, v := range rv {
						if d := v.Sub(sr).Len(); d < bd {
							best, bd = i, d
						}
					}
					sm := midGlobals[ni].Col(3).Vec3()
					near = append(near, fmt.Sprintf("%s: nearest body vertex %.2f m away at t0, %.2f m at mid (socket moved %.2f, vertex %.2f)",
						lookupThin(p.AttachNode), bd, mv[best].Sub(sm).Len(), sm.Sub(sr).Len(), mv[best].Sub(rv[best]).Len()))
				}
				if len(near) > 0 {
					t.Logf("    %s", strings.Join(near, "\n    "))
				}
				bodyMax := float32(0)
				for _, m := range moved {
					bodyMax = max(bodyMax, m)
				}
				var parts []string
				for _, p := range asm.Parts[1:] {
					if p.Parent != 0 {
						continue
					}
					if i, ok := nodeIdx[p.AttachNode]; ok {
						parts = append(parts, fmt.Sprintf("%s %.2f", lookupThin(p.AttachNode), moved[i]))
					}
				}
				t.Logf("  clip %-40s bones %3d  nodes move up to %.2f m; attach nodes: %s", c.Label, clip.Header.BoneCount, bodyMax, strings.Join(parts, ", "))
			}
		}
	}
}

func sortedKeys(m map[uint32]unit.Mesh) []uint32 {
	var ks []uint32
	for k := range m {
		ks = append(ks, k)
	}
	slices.Sort(ks)
	return ks
}

func slicesClone(m []mgl32.Mat4) []mgl32.Mat4 { return slices.Clone(m) }
