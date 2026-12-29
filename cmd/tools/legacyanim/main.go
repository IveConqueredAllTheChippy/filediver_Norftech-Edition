// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

// Command legacyanim checks why a unit's clips play on the wrong bones, mostly for
// release-day (2024-02-08) units ("legacy animation preservation", FORK.md).
//
//	legacyanim -src <data dir | archive store> -build <label> -unit <hash|path> [-clip <hash|path>]
//	legacyanim -src ... -build <label> -scan        every unit with clips: what fails, one line each
//
// For one unit it prints each node (index, name, parent, .bones index, old and new matrix
// slot), the matrix slots that more than one node wrote with the old mapping, and, for
// each clip (or -clip), how its first keys fit the rest pose, rotations included.
package main

import (
	"bytes"
	"context"
	"flag"
	"fmt"
	"math"
	"os"
	"slices"
	"sort"
	"strings"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/xypwn/filediver/app"
	"github.com/xypwn/filediver/buildarchive"
	"github.com/xypwn/filediver/hashes"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/animation"
	"github.com/xypwn/filediver/stingray/bones"
	"github.com/xypwn/filediver/stingray/state_machine"
	"github.com/xypwn/filediver/stingray/unit"
)

var boneSearch = flag.Bool("bonesearch", false, "with -clip: score every .bones file of the clip's track count against the unit's rest pose")

var dumpDir = flag.String("dump", "", "write each clip's raw bytes (and the unit's .bones) into this folder")

var detail = flag.Bool("detail", false, "print the first key of each off track, against the rest pose and its parents")

var (
	typeAnim  = stingray.Sum("animation")
	typeUnit  = stingray.Sum("unit")
	typeSM    = stingray.Sum("state_machine")
	typeBones = stingray.Sum("bones")
)

type env struct {
	dd    *stingray.DataDir
	names map[stingray.Hash]string
	thin  map[stingray.ThinHash]string
}

func (e *env) name(h stingray.Hash) string {
	if n, ok := e.names[h]; ok {
		return n
	}
	return h.String()
}

func (e *env) thinName(h stingray.ThinHash) string {
	if n, ok := e.thin[h]; ok {
		return n
	}
	return h.String()
}

func (e *env) read(h, typ stingray.Hash) ([]byte, error) {
	return e.dd.Read(stingray.NewFileID(h, typ), stingray.DataMain)
}

func parse(s string) stingray.Hash {
	if h, err := stingray.ParseHash(s); err == nil && strings.HasPrefix(s, "0x") {
		return h
	}
	return stingray.Sum(s)
}

type loaded struct {
	info    *unit.Info
	bones   *bones.Info
	boneMap map[stingray.ThinHash]uint8
	clips   []stingray.Hash
}

func (e *env) load(u stingray.Hash) (*loaded, error) {
	ub, err := e.read(u, typeUnit)
	if err != nil {
		return nil, err
	}
	info, err := unit.LoadInfo(bytes.NewReader(ub))
	if err != nil {
		return nil, err
	}
	l := &loaded{info: info}
	if info.BonesHash.Value == 0 {
		return l, nil
	}
	bb, err := e.read(info.BonesHash, typeBones)
	if err != nil {
		return l, nil
	}
	if l.bones, err = bones.LoadBones(bytes.NewReader(bb)); err != nil {
		return l, nil
	}
	l.boneMap = map[stingray.ThinHash]uint8{}
	for i, h := range l.bones.Hashes {
		l.boneMap[h] = uint8(i)
	}
	if info.StateMachine.Value != 0 {
		if sb, err := e.read(info.StateMachine, typeSM); err == nil {
			if sm, err := state_machine.LoadStateMachine(bytes.NewReader(sb)); err == nil {
				for _, ly := range sm.Layers {
					for _, s := range ly.States {
						for _, h := range s.AnimationHashes {
							if !slices.Contains(l.clips, h) {
								l.clips = append(l.clips, h)
							}
						}
					}
				}
			}
		}
	}
	return l, nil
}

// fit compares a clip's first keys with the unit's rest pose, track by track (track i
// is .bones entry i). It returns lines and counts.
type fitResult struct {
	lines                       []string
	close, posOff, rotOff, gone int
	rotOffNames                 []string
}

func angle(a, b mgl32.Quat) float64 {
	d := math.Abs(float64(a.Normalize().Dot(b.Normalize())))
	return 2 * math.Acos(math.Min(1, d)) * 180 / math.Pi
}

func (e *env) fit(l *loaded, a *animation.Animation) fitResult {
	var r fitResult
	byName := map[stingray.ThinHash]int{}
	for i, b := range l.info.Bones {
		byName[b.NameHash] = i
	}
	for i, t := range a.Header.InitialTransforms {
		if i >= len(l.bones.Hashes) {
			r.lines = append(r.lines, fmt.Sprintf("  track %2d: past the end of .bones", i))
			r.gone++
			continue
		}
		h := l.bones.Hashes[i]
		ni, ok := byName[h]
		if !ok {
			r.lines = append(r.lines, fmt.Sprintf("  track %2d %-26s not a node of this unit", i, l.bones.NameMap[h]))
			r.gone++
			continue
		}
		rest := l.info.Bones[ni].Transform
		d := t.Position().Sub(rest.Translation).Len()
		restQ := mgl32.Mat4ToQuat(rest.Rotation.Mat4())
		ang := angle(t.Rotation(), restQ)
		mark := ""
		if d > 0.02 {
			mark += " pos-off"
			r.posOff++
		}
		if ang > 2 {
			mark += " rot-off"
			r.rotOff++
			r.rotOffNames = append(r.rotOffNames, l.bones.NameMap[h])
		}
		if mark == "" {
			r.close++
		}
		r.lines = append(r.lines, fmt.Sprintf("  track %2d %-26s node %2d  d=%.3f  rot %.1f°%s", i, l.bones.NameMap[h], ni, d, ang, mark))
		if mark != "" && *detail {
			// The key against the rest pose, and against the rest pose moved up one and
			// two parents (a key written in the grandparent's space fits those instead).
			kq := t.Rotation()
			r.lines = append(r.lines, fmt.Sprintf("      key  t=%v q=%v  cmp pos %v rot %v", t.Position(), kq, t.InitialCompression.Position, t.InitialCompression.Rotation))
			r.lines = append(r.lines, fmt.Sprintf("      rest t=%v q=%v", rest.Translation, restQ))
			m := mgl32.Translate3D(rest.Translation[0], rest.Translation[1], rest.Translation[2]).Mul4(restQ.Mat4())
			pi := int(l.info.Bones[ni].ParentIndex)
			for up := 1; up <= 3 && pi != ni; up++ {
				pt := l.info.Bones[pi].Transform
				pq := mgl32.Mat4ToQuat(pt.Rotation.Mat4())
				m = mgl32.Translate3D(pt.Translation[0], pt.Translation[1], pt.Translation[2]).Mul4(pq.Mat4()).Mul4(m)
				mt := m.Col(3).Vec3()
				mq := mgl32.Mat4ToQuat(m)
				r.lines = append(r.lines, fmt.Sprintf("      up%d (%s) t=%v d=%.3f rot %.1f°", up, e.thinName(l.info.Bones[pi].NameHash), mt, t.Position().Sub(mt).Len(), angle(kq, mq)))
				npi := int(l.info.Bones[pi].ParentIndex)
				if npi == pi {
					break
				}
				pi = npi
			}
		}
	}
	return r
}

func (e *env) one(u stingray.Hash, clip string) {
	l, err := e.load(u)
	if err != nil {
		fmt.Println("unit:", err)
		return
	}
	info := l.info
	fmt.Printf("unit %v: %d nodes, bones %v: %d entries, %d clips\n", e.name(u), len(info.Bones), e.name(info.BonesHash), len(l.boneMapOrNil()), len(l.clips))
	slots := unit.SkinSlots(info, l.boneMap)
	for i, b := range info.Bones {
		bi := "-"
		old := i
		if idx, ok := l.boneMap[b.NameHash]; ok {
			bi = fmt.Sprint(idx)
			old = int(idx)
		}
		q := mgl32.Mat4ToQuat(b.Transform.Rotation.Mat4())
		fmt.Printf("  node %2d %-26s parent %3d  .bones %3s  slot old %3d new %3d  rest t=%.3v q=%.3v s=%.3v\n", i, e.thinName(b.NameHash), int32(b.ParentIndex), bi, old, slots[i], b.Transform.Translation, q, b.Transform.Scale)
	}
	fmt.Printf("  mesh table %d meshes, %d skeleton maps, geometry group %v\n", len(info.MeshInfos), len(info.SkeletonMaps), e.name(info.GeometryGroup))
	for _, m := range info.MeshInfos {
		fmt.Printf("    mesh %v node %d map %d groups %d\n", e.thinName(m.Header.MeshName), m.Header.TransformIdx, m.Header.SkeletonMapIdx, len(m.Groups))
	}
	for si, sm := range info.SkeletonMaps {
		nz := 0
		for _, ni := range sm.BoneIndices {
			if int(ni) < len(info.Bones) {
				nz++
			}
		}
		fmt.Printf("    skeleton map %d: %d entries, %d bone indices (%d valid), %d remap lists\n", si, sm.Count, len(sm.BoneIndices), nz, len(sm.RemapList))
		if *detail {
			var n []string
			for _, ni := range sm.BoneIndices {
				if int(ni) < len(info.Bones) {
					n = append(n, e.thinName(info.Bones[ni].NameHash))
				}
			}
			fmt.Printf("      binds: %s\n", strings.Join(n, ", "))
			for ri, rl := range sm.RemapList {
				fmt.Printf("      remap %d: %v\n", ri, rl)
			}
		}
	}
	e.geoProbe(u, info)
	e.guessCheck(u, l)
	e.borrowCheck(u, l)
	if *detail {
		e.rawCheck(u, l)
	}
	for si, bs := range bindSpaces(info) {
		fmt.Printf("  skeleton map %d (mesh node %s): %d binds match mesh space, %d unit space, %d neither\n", si, bs.meshNode, bs.mesh, bs.unit, bs.neither)
	}
	cl := unit.SkinSlotClashes(info, l.boneMap)
	keys := make([]int, 0, len(cl))
	for k := range cl {
		keys = append(keys, k)
	}
	sort.Ints(keys)
	for _, s := range keys {
		var n []string
		for _, i := range cl[s] {
			n = append(n, e.thinName(info.Bones[i].NameHash))
		}
		fmt.Printf("  CLASH slot %d: %s\n", s, strings.Join(n, ", "))
	}
	fmt.Printf("# %d slots written by more than one node (old mapping)\n", len(cl))
	clips := l.clips
	if clip != "" {
		clips = []stingray.Hash{parse(clip)}
	}
	for _, c := range clips {
		cb, err := e.read(c, typeAnim)
		if err != nil {
			fmt.Printf("clip %v: %v\n", e.name(c), err)
			continue
		}
		a, err := animation.LoadAnimation(bytes.NewReader(cb))
		if err != nil {
			fmt.Printf("clip %v: %v\n", e.name(c), err)
			continue
		}
		if *dumpDir != "" {
			os.WriteFile(fmt.Sprintf("%s/%v.animation", *dumpDir, c), cb, 0o644)
			if bb, err := e.read(info.BonesHash, typeBones); err == nil {
				os.WriteFile(fmt.Sprintf("%s/%v.bones", *dumpDir, info.BonesHash), bb, 0o644)
			}
		}
		r := e.fit(l, a)
		if *boneSearch {
			e.bonesSearch(l, a)
		}
		fmt.Printf("clip %v: %d tracks\n", e.name(c), a.Header.BoneCount)
		if *detail {
			h := a.Header
			fmt.Printf("  header unk00 %#x unk02 %#x size %d hashes %d beats %d hashfloats %v\n", h.Unk00, h.Unk02, h.Size, h.HashesCount, h.BeatCount, h.HashFloats)
		}
		for _, s := range r.lines {
			fmt.Println(s)
		}
		fmt.Printf("# %d close, %d position off, %d rotation off, %d not nodes\n", r.close, r.posOff, r.rotOff, r.gone)
	}
}

func (l *loaded) boneMapOrNil() map[stingray.ThinHash]uint8 { return l.boneMap }

// scan prints one line per unit with clips that the two faults found for the hellpod racks
// hit: a skinned node sharing a matrix slot with another node (old slot mapping, fixed by
// unit.SkinSlots), and geometry-group meshes whose own skeleton map is not 0 (the preview
// used map 0 for them).
func (e *env) scan() {
	var ids []stingray.Hash
	for id := range e.dd.Files {
		if id.Type == typeUnit {
			ids = append(ids, id.Name)
		}
	}
	slices.SortFunc(ids, func(a, b stingray.Hash) int { return strings.Compare(e.name(a), e.name(b)) })
	n, hit := 0, 0
	for _, u := range ids {
		l, err := e.load(u)
		if err != nil || l.boneMap == nil || len(l.clips) == 0 {
			continue
		}
		n++
		skinned := map[int]bool{}
		for _, sm := range l.info.SkeletonMaps {
			for _, ni := range sm.BoneIndices {
				skinned[int(ni)] = true
			}
		}
		bad := 0
		var names []string
		for _, nodes := range unit.SkinSlotClashes(l.info, l.boneMap) {
			// a clash only shows when a skinned node is not the last writer (the recursion
			// visits nodes depth-first; the later one wins), so count every skinned node in it
			for _, ni := range nodes {
				if skinned[ni] {
					bad++
					names = append(names, e.thinName(l.info.Bones[ni].NameHash))
					break
				}
			}
		}
		geoMaps := 0
		if l.info.GeometryGroup.Value != 0 {
			for _, mi := range l.info.MeshInfos {
				if mi.Header.SkeletonMapIdx > 0 {
					geoMaps++
				}
			}
		}
		if bad == 0 && geoMaps == 0 {
			continue
		}
		hit++
		sort.Strings(names)
		fmt.Printf("%v\tnodes=%d bones=%d clips=%d\tskinned-clashes=%d\tgeo-meshes-off-map0=%d\t%s\tfirst-clip=%v\n", e.name(u), len(l.info.Bones), len(l.bones.Hashes), len(l.clips), bad, geoMaps, strings.Join(names, ","), e.name(l.clips[0]))
	}
	fmt.Printf("# %d units with clips, %d hit\n", n, hit)
}

func main() {
	src := flag.String("src", "", "game data folder or archive store (required)")
	build := flag.String("build", "", "archived build label")
	u := flag.String("unit", "", "unit (hash or path)")
	clip := flag.String("clip", "", "with -unit: only this clip")
	scan := flag.Bool("scan", false, "every unit with clips: one line for each that is hit")
	boneF := flag.String("bone", "", "units whose .bones names a bone containing this, and whether their clips move it")
	findF := flag.String("find", "", "clips whose name contains this (or tracks=N): track count, which tracks move")
	flag.Parse()
	unit.GuessUnmappedSkins = false // the probes compare the raw vertex bone indices
	if *src == "" {
		fmt.Fprintln(os.Stderr, "legacyanim: -src is required (game data folder or archive store)")
		os.Exit(2)
	}
	ctx := context.Background()
	var dd *stingray.DataDir
	var err error
	if buildarchive.IsStore(*src) {
		dd, _, err = app.OpenArchivedDataDir(ctx, *src, *build, nil)
	} else {
		dd, err = stingray.OpenDataDir(ctx, *src, nil)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	e := &env{dd: dd, names: map[stingray.Hash]string{}, thin: map[stingray.ThinHash]string{}}
	for _, s := range hashes.ParseHashes(hashes.Hashes) {
		e.names[stingray.Sum(s)] = s
	}
	for _, s := range hashes.ParseHashes(hashes.ThinHashes) {
		e.thin[stingray.Sum(s).Thin()] = s
	}
	switch {
	case *boneF != "":
		e.withBone(*boneF)
	case *findF != "":
		e.find(*findF)
	case *scan:
		e.scan()
	case *u != "":
		e.one(parse(*u), *clip)
	default:
		flag.Usage()
		os.Exit(2)
	}
}

type bindSpace struct {
	meshNode            string
	mesh, unit, neither int
}

func near(a, b mgl32.Mat4) bool {
	for i := range a {
		if math.Abs(float64(a[i]-b[i])) > 1e-3 {
			return false
		}
	}
	return true
}

// bindSpaces tells, per skeleton map, whether its bind matrices are in the space of the
// mesh's own vertices (rest⁻¹ · meshNode, what 2026-12-08 ships) or in unit space (rest⁻¹).
// Where the mesh node is identity the two agree and count as mesh space.
func bindSpaces(info *unit.Info) map[int]bindSpace {
	out := map[int]bindSpace{}
	for _, m := range info.MeshInfos {
		si, ti := int(m.Header.SkeletonMapIdx), int(m.Header.TransformIdx)
		if si < 0 || si >= len(info.SkeletonMaps) || ti >= len(info.Bones) {
			continue
		}
		if _, ok := out[si]; ok {
			continue
		}
		mesh := info.Bones[ti].Matrix
		bs := bindSpace{meshNode: fmt.Sprint(ti)}
		for ni, b := range info.SkinBinds()[si] {
			rinv := info.Bones[ni].Matrix.Inv()
			switch {
			case near(b, rinv.Mul4(mesh)):
				bs.mesh++
			case near(b, rinv):
				bs.unit++
			default:
				bs.neither++
			}
		}
		out[si] = bs
	}
	return out
}

// find lists the .animation files whose name contains sub (or, with sub "tracks=N", every
// clip with N tracks), with track count, length and how many keys each track has past the
// first frame, so clips that never reach the state machine still show up.
func (e *env) find(sub string) {
	want := -1
	fmt.Sscanf(sub, "tracks=%d", &want)
	for id := range e.dd.Files {
		if id.Type != typeAnim {
			continue
		}
		n := e.name(id.Name)
		if want < 0 && !strings.Contains(n, sub) {
			continue
		}
		b, err := e.read(id.Name, typeAnim)
		if err != nil {
			continue
		}
		a, err := animation.LoadAnimation(bytes.NewReader(b))
		if err != nil {
			fmt.Printf("%v\tdecode error %v\n", n, err)
			continue
		}
		if want >= 0 && int(a.Header.BoneCount) != want {
			continue
		}
		keys := map[int]int{}
		for _, en := range a.Entries {
			keys[int(en.Header.Bone())]++
		}
		var moving []string
		for t := 0; t < int(a.Header.BoneCount); t++ {
			if keys[t] > 2 {
				moving = append(moving, fmt.Sprintf("%d:%d", t, keys[t]))
			}
		}
		fmt.Printf("%v\ttracks=%d len=%.2f\tmoving tracks (track:keys) %s\n", n, a.Header.BoneCount, a.Header.AnimationLength, strings.Join(moving, " "))
	}
}

// withBone lists the .bones files that name a bone whose name contains sub, the units
// using each, and for each unit's clips which of those tracks move.
func (e *env) withBone(sub string) {
	for id := range e.dd.Files {
		if id.Type != typeUnit {
			continue
		}
		l, err := e.load(id.Name)
		if err != nil || l.bones == nil {
			continue
		}
		var tracks []int
		for i, h := range l.bones.Hashes {
			if strings.Contains(l.bones.NameMap[h], sub) {
				tracks = append(tracks, i)
			}
		}
		if len(tracks) == 0 {
			continue
		}
		fmt.Printf("%v\tbones=%v\t%d matching tracks\n", e.name(id.Name), e.name(l.info.BonesHash), len(tracks))
		for _, c := range l.clips {
			b, err := e.read(c, typeAnim)
			if err != nil {
				continue
			}
			a, err := animation.LoadAnimation(bytes.NewReader(b))
			if err != nil {
				continue
			}
			keys := map[int]int{}
			for _, en := range a.Entries {
				keys[int(en.Header.Bone())]++
			}
			moving := 0
			for _, t := range tracks {
				if keys[t] > 2 {
					moving++
				}
			}
			fmt.Printf("\t%v\tlen=%.2f\t%d of %d matching tracks move\n", e.name(c), a.Header.AnimationLength, moving, len(tracks))
		}
	}
}
