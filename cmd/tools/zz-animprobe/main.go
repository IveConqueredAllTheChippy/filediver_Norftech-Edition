// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

// Command zz-animprobe decodes .animation files and dumps what the decoder
// sees, to find clips it skips or misreads.
//
//	zz-animprobe -src <data dir | archive store> [-build 2024-02-08] <mode> ...
//
// Modes:
//
//	-scan             decode every .animation, one line per clip with problems (or all with -v)
//	-units substr     units whose name contains substr: bones, state machine, clips
//	-anim h,h,...     full dump of the given clips (hash or name)
//	-users h          units whose state machine plays clip h
package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"flag"
	"fmt"
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"os"
	"slices"
	"sort"
	"strings"

	"github.com/xypwn/filediver/app"
	"github.com/xypwn/filediver/buildarchive"
	"github.com/xypwn/filediver/hashes"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/animation"
	"github.com/xypwn/filediver/stingray/bones"
	"github.com/xypwn/filediver/stingray/state_machine"
	"github.com/xypwn/filediver/stingray/unit"
)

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

func (e *env) parse(s string) stingray.Hash {
	if h, err := stingray.ParseHashLax(s); err == nil && len(strings.TrimPrefix(s, "0x")) == 16 {
		return h
	}
	return stingray.Sum(s)
}

func Open(src, build string) (*env, error) {
	ctx := context.Background()
	var dd *stingray.DataDir
	var err error
	if buildarchive.IsStore(src) {
		dd, _, err = app.OpenArchivedDataDir(ctx, src, build, nil)
	} else {
		dd, err = stingray.OpenDataDir(ctx, src, nil)
	}
	if err != nil {
		return nil, err
	}
	e := &env{dd: dd, names: map[stingray.Hash]string{}, thin: map[stingray.ThinHash]string{}}
	for _, s := range hashes.ParseHashes(hashes.Hashes) {
		e.names[stingray.Sum(s)] = s
	}
	for _, s := range hashes.ParseHashes(hashes.ThinHashes) {
		e.thin[stingray.Sum(s).Thin()] = s
	}
	return e, nil
}

func main() {
	if len(os.Args) > 4 && os.Args[1] == "-bytes" { // -bytes <src> <build> <clip>: raw main data to stdout
		e, err := Open(os.Args[2], os.Args[3])
		if err != nil {
			panic(err)
		}
		name, typ := os.Args[4], typeAnim
		if i := strings.LastIndexByte(name, '#'); i >= 0 { // name#type reads another type, e.g. x#unit
			name, typ = name[:i], stingray.Sum(name[i+1:])
		}
		b, err := e.read(e.parse(name), typ)
		if err != nil {
			panic(err)
		}
		if len(os.Args) > 6 && os.Args[5] == "-o" { // -bytes <src> <build> <clip> -o <file>
			if err := os.WriteFile(os.Args[6], b, 0o644); err != nil {
				panic(err)
			}
			return
		}
		os.Stdout.Write(b)
		return
	}
	src := flag.String("src", `<store>`, "game data folder or archive store")
	build := flag.String("build", "", "archived build")
	scan := flag.Bool("scan", false, "decode every animation")
	verbose := flag.Bool("v", false, "with -scan: print every clip")
	units := flag.String("units", "", "list units whose name contains this")
	anims := flag.String("anim", "", "dump these clips")
	users := flag.String("users", "", "units playing this clip")
	reuse := flag.String("reuse", "", "units sharing geometry, bones, state machine or a material with this unit")
	bonesF := flag.String("bones", "", "dump this .bones file")
	skinF := flag.String("skin", "", "unit: skinned nodes missing from its .bones")
	meshesF := flag.String("meshes", "", "unit: list its meshes")
	unmappedF := flag.Bool("unmapped", false, "units with mesh groups whose material slot is not mapped")
	orderF := flag.String("order", "", "unit: its .bones order against its node order")
	fitF := flag.String("fit", "", "unit,clip: compare the clip's first-key local positions with the unit's rest pose, bone by bone")
	dupsF := flag.String("dups", "", "type[:name part]: files stored in more than one archive")
	raw := flag.Bool("raw", false, "with -anim: list every entry")
	flag.Parse()
	e, err := Open(*src, *build)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	switch {
	case *scan:
		e.scan(*verbose)
	case *units != "":
		e.units(*units)
	case *anims != "":
		for _, s := range strings.Split(*anims, ",") {
			e.dump(e.parse(s), *raw)
		}
	case *users != "":
		e.users(e.parse(*users))
	case *reuse != "":
		e.reuse(e.parse(*reuse))
	case *dupsF != "":
		t, sub, _ := strings.Cut(*dupsF, ":")
		e.dups(stingray.Sum(t), sub)
	case *bonesF != "":
		e.bonesDump(e.parse(*bonesF))
	case *skinF != "":
		e.skinCheck(e.parse(*skinF))
	case *meshesF != "":
		e.meshes(e.parse(*meshesF))
	case *unmappedF:
		e.unmapped()
	case *orderF != "":
		e.order(e.parse(*orderF))
	case *fitF != "":
		u, c, _ := strings.Cut(*fitF, ",")
		e.fit(e.parse(u), e.parse(c))
	default:
		flag.Usage()
	}
}

// Stats is what Analyze finds in a clip.
type Stats struct {
	Err         error
	FileSize    int
	Consumed    int64 // bytes read by the decoder
	Bones       uint32
	Length      float32
	Unk00       uint32
	Unk02       uint16
	HdrSize     uint32
	Hashes      uint32
	Beats       uint32
	TrailerSize uint32
	Init        [3][2]int // pos/rot/scl: compressed, raw
	NaNScale    int       // bones whose initial scale is NaN (additive marker)
	RawSclNear0 int       // raw initial scales near 0 (would be deltas)
	RawSclNear1 int
	Entries     map[string]int
	BadBone     int     // entries with bone >= bone count
	MaxTime     float32 // latest key time
	Unsorted    int     // entries whose time goes back for the same bone/type
	Problems    []string
	Tail        string // what follows the decoded bytes, if anything
}

func Analyze(b []byte) Stats {
	var s Stats
	s.FileSize = len(b)
	r := bytes.NewReader(b)
	a, err := animation.LoadAnimation(r)
	s.Consumed = int64(len(b)) - int64(r.Len())
	if err != nil {
		s.Err = err
		s.Problems = append(s.Problems, "decode error: "+err.Error())
		if len(b) >= 24 {
			s.Unk00 = binary.LittleEndian.Uint32(b[0:])
			s.Bones = binary.LittleEndian.Uint32(b[4:])
			s.Length = math.Float32frombits(binary.LittleEndian.Uint32(b[8:]))
			s.HdrSize = binary.LittleEndian.Uint32(b[12:])
		}
		return s
	}
	h := a.Header
	s.Bones, s.Length, s.Unk00, s.Unk02, s.HdrSize, s.Hashes, s.Beats, s.TrailerSize = h.BoneCount, h.AnimationLength, h.Unk00, h.Unk02, h.Size, h.HashesCount, h.BeatCount, a.Size
	for i, t := range h.InitialTransforms {
		c := h.TransformCompressions[i]
		inc := func(k int, cmp bool) {
			if cmp {
				s.Init[k][0]++
			} else {
				s.Init[k][1]++
			}
		}
		inc(0, c.Position)
		inc(1, c.Rotation)
		inc(2, c.Scale)
		if t.IsAdditive() {
			s.NaNScale++
		}
		if !c.Scale && !t.IsAdditive() {
			sc := t.Scale(true)
			if absf(sc.X()) < 0.05 && absf(sc.Y()) < 0.05 && absf(sc.Z()) < 0.05 {
				s.RawSclNear0++
			} else if absf(sc.X()-1) < 0.05 {
				s.RawSclNear1++
			}
		}
	}
	s.Entries = map[string]int{}
	type key struct {
		bone uint16
		typ  string
	}
	last := map[key]uint32{}
	for _, en := range a.Entries {
		k := en.Header.Type().String()
		if en.Header.Type() == animation.EntryTypeExtended {
			k = fmt.Sprintf("ext%d", en.Header.Subtype())
		}
		s.Entries[k]++
		if uint32(en.Header.Bone()) >= h.BoneCount {
			s.BadBone++
		}
		t := en.Header.TimeMS()
		if f := float32(t) / 1000; f > s.MaxTime {
			s.MaxTime = f
		}
		kk := key{en.Header.Bone(), k}
		if p, ok := last[kk]; ok && t < p {
			s.Unsorted++
		}
		last[kk] = t
	}
	if s.Consumed != int64(len(b)) {
		s.Problems = append(s.Problems, fmt.Sprintf("decoder stopped at %d of %d bytes", s.Consumed, len(b)))
		s.Tail = describeTail(b, int(s.Consumed))
		s.Problems = append(s.Problems, "tail: "+s.Tail)
	}
	if s.BadBone > 0 {
		s.Problems = append(s.Problems, fmt.Sprintf("%d entries with bone >= %d", s.BadBone, h.BoneCount))
	}
	if s.MaxTime > s.Length+0.05 {
		s.Problems = append(s.Problems, fmt.Sprintf("keys up to %.3fs past length %.3fs", s.MaxTime, s.Length))
	}
	if s.Unsorted > 0 {
		s.Problems = append(s.Problems, fmt.Sprintf("%d out-of-order keys", s.Unsorted))
	}
	if s.NaNScale > 0 && s.NaNScale < int(h.BoneCount) {
		s.Problems = append(s.Problems, fmt.Sprintf("mixed additive: %d of %d bones NaN scale", s.NaNScale, h.BoneCount))
	}
	if s.RawSclNear0 > 0 {
		s.Problems = append(s.Problems, fmt.Sprintf("%d raw initial scales near 0", s.RawSclNear0))
	}
	if s.HdrSize != 0 && int(s.HdrSize) != len(b) {
		s.Problems = append(s.Problems, fmt.Sprintf("header size %d != file %d", s.HdrSize, len(b)))
	}
	return s
}

// describeTail says what follows the bytes the decoder read: a copy of the
// clip (with the header size field, bytes 12..16, ignored), or something else.
func describeTail(b []byte, n int) string {
	t := b[n:]
	if len(t) == n {
		d := -1
		for i := range t {
			if i >= 12 && i < 16 {
				continue
			}
			if t[i] != b[i] {
				d = i
				break
			}
		}
		sz := binary.LittleEndian.Uint32(t[12:])
		if d < 0 {
			return fmt.Sprintf("copy of clip (copy size field %d)", sz)
		}
		return fmt.Sprintf("same length, differs from byte %d (copy size field %d)", d, sz)
	}
	return fmt.Sprintf("%d extra bytes, starts % x", len(t), t[:min(16, len(t))])
}

func absf(f float32) float32 { return float32(math.Abs(float64(f))) }

func (s Stats) Line() string {
	ents := []string{}
	for k, v := range s.Entries {
		ents = append(ents, fmt.Sprintf("%s=%d", k, v))
	}
	sort.Strings(ents)
	return fmt.Sprintf("size=%d bones=%d len=%.3f unk00=%#x unk02=%#x hdrsize=%d hashes=%d beats=%d init(p c/r,r c/r,s c/r)=%v nanscl=%d ents[%s] maxt=%.3f",
		s.FileSize, s.Bones, s.Length, s.Unk00, s.Unk02, s.HdrSize, s.Hashes, s.Beats, s.Init, s.NaNScale, strings.Join(ents, " "), s.MaxTime)
}

func (e *env) animIDs() []stingray.Hash {
	var out []stingray.Hash
	for id := range e.dd.Files {
		if id.Type == typeAnim {
			out = append(out, id.Name)
		}
	}
	slices.SortFunc(out, func(a, b stingray.Hash) int { return strings.Compare(e.name(a), e.name(b)) })
	return out
}

func (e *env) scan(verbose bool) {
	ids := e.animIDs()
	nErr, nProb := 0, 0
	unk00 := map[uint32]int{}
	unk02 := map[uint16]int{}
	probKinds := map[string]int{}
	for _, h := range ids {
		b, err := e.read(h, typeAnim)
		if err != nil {
			fmt.Printf("%v\tREAD %v\n", e.name(h), err)
			nErr++
			continue
		}
		s := Analyze(b)
		unk00[s.Unk00]++
		unk02[s.Unk02]++
		if s.Err != nil {
			nErr++
		}
		if len(s.Problems) > 0 {
			nProb++
			for _, p := range s.Problems {
				k := p
				if i := strings.IndexAny(p, "0123456789"); i >= 0 {
					k = strings.TrimSpace(strings.Map(func(r rune) rune {
						if r >= '0' && r <= '9' || r == '.' {
							return -1
						}
						return r
					}, p))
				}
				probKinds[k]++
			}
		}
		if verbose || len(s.Problems) > 0 {
			fmt.Printf("%v\t%v\t%v\n", e.name(h), s.Line(), strings.Join(s.Problems, "; "))
		}
	}
	fmt.Printf("# %d clips, %d decode errors, %d with problems\n# unk00: %v\n# unk02: %v\n", len(ids), nErr, nProb, unk00, unk02)
	for k, v := range probKinds {
		fmt.Printf("# problem %q: %d\n", k, v)
	}
}

func (e *env) unitClips(ui *unit.Info) []stingray.Hash {
	if ui.StateMachine.Value == 0 {
		return nil
	}
	b, err := e.read(ui.StateMachine, typeSM)
	if err != nil {
		return nil
	}
	sm, err := state_machine.LoadStateMachine(bytes.NewReader(b))
	if err != nil {
		return nil
	}
	var out []stingray.Hash
	for _, l := range sm.Layers {
		for _, s := range l.States {
			for _, h := range s.AnimationHashes {
				if !slices.Contains(out, h) {
					out = append(out, h)
				}
			}
		}
	}
	return out
}

func (e *env) units(sub string) {
	for id := range e.dd.Files {
		if id.Type != typeUnit || !strings.Contains(e.name(id.Name), sub) {
			continue
		}
		b, err := e.read(id.Name, typeUnit)
		if err != nil {
			continue
		}
		ui, err := unit.LoadInfo(bytes.NewReader(b))
		if err != nil {
			fmt.Printf("%v\tunit err %v\n", e.name(id.Name), err)
			continue
		}
		clips := e.unitClips(ui)
		fmt.Printf("%v\tbones=%d bonesfile=%v sm=%v clips=%d\n", e.name(id.Name), len(ui.Bones), e.name(ui.BonesHash), e.name(ui.StateMachine), len(clips))
		for _, c := range clips {
			cb, err := e.read(c, typeAnim)
			if err != nil {
				fmt.Printf("\t%v\tREAD %v\n", e.name(c), err)
				continue
			}
			s := Analyze(cb)
			fmt.Printf("\t%v\t%v\t%v\n", e.name(c), s.Line(), strings.Join(s.Problems, "; "))
		}
	}
}

func (e *env) users(clip stingray.Hash) {
	for id := range e.dd.Files {
		if id.Type != typeUnit {
			continue
		}
		b, err := e.read(id.Name, typeUnit)
		if err != nil {
			continue
		}
		ui, err := unit.LoadInfo(bytes.NewReader(b))
		if err != nil {
			continue
		}
		if slices.Contains(e.unitClips(ui), clip) {
			fmt.Printf("%v\tbones=%d sm=%v\n", e.name(id.Name), len(ui.Bones), e.name(ui.StateMachine))
		}
	}
}

// dups lists files of the given type stored in more than one archive, and
// whether the copies differ (the reader always takes the first).
func (e *env) dups(typ stingray.Hash, sub string) {
	n, differ := 0, 0
	for id, fs := range e.dd.Files {
		if id.Type != typ || len(fs) < 2 || !strings.Contains(e.name(id.Name), sub) {
			continue
		}
		n++
		var sums []string
		same := true
		for i, f := range fs {
			fi := f.Files[stingray.DataMain]
			sums = append(sums, fmt.Sprintf("%v@%d+%d", f.ArchiveID, fi.Offset, fi.Size))
			if i > 0 && fi.Size != fs[0].Files[stingray.DataMain].Size {
				same = false
			}
		}
		if !same {
			differ++
		}
		fmt.Printf("%v\tcopies=%d sizes-differ=%v\t%s\n", e.name(id.Name), len(fs), !same, strings.Join(sums, " "))
	}
	fmt.Printf("# %d files in more than one archive, %d with different sizes\n", n, differ)
}

// bonesDump prints a .bones file: its counts, the float/int arrays and the names in order.
func (e *env) bonesDump(h stingray.Hash) {
	b, err := e.read(h, typeBones)
	if err != nil {
		fmt.Printf("%v: %v\n", e.name(h), err)
		return
	}
	count := binary.LittleEndian.Uint32(b[0:])
	unk := binary.LittleEndian.Uint32(b[4:])
	fmt.Printf("== %v size=%d count=%d unkCount=%d\n", e.name(h), len(b), count, unk)
	off := 8
	fl := make([]float32, unk)
	for i := range fl {
		fl[i] = math.Float32frombits(binary.LittleEndian.Uint32(b[off:]))
		off += 4
	}
	hs := make([]uint32, count)
	for i := range hs {
		hs[i] = binary.LittleEndian.Uint32(b[off:])
		off += 4
	}
	ints := make([]uint32, unk)
	for i := range ints {
		ints[i] = binary.LittleEndian.Uint32(b[off:])
		off += 4
	}
	fmt.Printf("floats %v\nints %v\n", fl, ints)
	names := bytes.Split(b[off:], []byte{0})
	for i := range hs {
		n := ""
		if i < len(names) {
			n = string(names[i])
		}
		fmt.Printf("  %2d %08x %s\n", i, hs[i], n)
	}
	if rest := len(b) - off; rest > 0 {
		fmt.Printf("names area %d bytes\n", rest)
	}
}

// reuse lists units that share the given unit's geometry group, bones,
// state machine or any material with it.
func (e *env) reuse(target stingray.Hash) {
	load := func(h stingray.Hash) *unit.Info {
		b, err := e.read(h, typeUnit)
		if err != nil {
			return nil
		}
		ui, err := unit.LoadInfo(bytes.NewReader(b))
		if err != nil {
			return nil
		}
		return ui
	}
	t := load(target)
	if t == nil {
		fmt.Printf("%v: cannot load unit\n", e.name(target))
		return
	}
	mats := map[stingray.Hash]bool{}
	for _, m := range t.Materials {
		mats[m] = true
	}
	fmt.Printf("target %v geo=%v bones=%v sm=%v meshes=%d\n", e.name(target), e.name(t.GeometryGroup), e.name(t.BonesHash), e.name(t.StateMachine), t.NumMeshes)
	var lines []string
	for id := range e.dd.Files {
		if id.Type != typeUnit || id.Name == target {
			continue
		}
		ui := load(id.Name)
		if ui == nil {
			continue
		}
		var why []string
		if ui.GeometryGroup.Value != 0 && ui.GeometryGroup == t.GeometryGroup {
			why = append(why, "geometry")
		}
		if ui.BonesHash.Value != 0 && ui.BonesHash == t.BonesHash {
			why = append(why, "bones")
		}
		if ui.StateMachine.Value != 0 && ui.StateMachine == t.StateMachine {
			why = append(why, "state_machine")
		}
		for _, m := range ui.Materials {
			if mats[m] {
				why = append(why, "material "+e.name(m))
				break
			}
		}
		if len(why) > 0 {
			lines = append(lines, fmt.Sprintf("%v\t%s\tbones=%d sm=%v", e.name(id.Name), strings.Join(why, ","), len(ui.Bones), e.name(ui.StateMachine)))
		}
	}
	sort.Strings(lines)
	for _, l := range lines {
		fmt.Println(l)
	}
}

func (e *env) dump(h stingray.Hash, raw bool) {
	b, err := e.read(h, typeAnim)
	if err != nil {
		fmt.Printf("%v: %v\n", e.name(h), err)
		return
	}
	s := Analyze(b)
	fmt.Printf("== %v (%v)\n%v\nproblems: %v\n", e.name(h), h, s.Line(), s.Problems)
	fmt.Printf("first 96 bytes: % x\n", b[:min(96, len(b))])
	if len(b) > 32 {
		fmt.Printf("last 32 bytes: % x\n", b[len(b)-32:])
	}
	a, err := animation.LoadAnimation(bytes.NewReader(b))
	if err != nil {
		return
	}
	for i, t := range a.Header.InitialTransforms {
		p, r, sc := t.Position(), t.Rotation(), t.Scale(true)
		fmt.Printf("  bone %3d cmp=%v pos=%.4v rot=%.4v scl=%.4v\n", i, a.Header.TransformCompressions[i], p, r, sc)
	}
	for i, hh := range a.Header.Hashes {
		fmt.Printf("  hash %d %v %v float=%v\n", i, hh, e.name(hh), a.Header.HashFloats[i])
	}
	for _, bt := range a.Header.Beats {
		fmt.Printf("  beat %.3f %v\n", bt.TimeStamp, e.thinName(bt.Name))
	}
	if raw {
		for _, en := range a.Entries {
			var v any
			switch {
			case en.Header.Type() == animation.EntryTypePosition || en.Header.Subtype() == animation.EntrySubtypePosition:
				v, _ = en.Position()
			case en.Header.Type() == animation.EntryTypeRotation || en.Header.Subtype() == animation.EntrySubtypeRotation:
				v, _ = en.Rotation()
			case en.Header.Type() == animation.EntryTypeScale || en.Header.Subtype() == animation.EntrySubtypeScale:
				v, _ = en.Scale()
			}
			fmt.Printf("  t=%.3f bone=%d %v/%#x %.4v\n", float32(en.Header.TimeMS())/1000, en.Header.Bone(), en.Header.Type(), uint16(en.Header.Kind), v)
		}
	}
}

// fit checks how a clip's bones line up with a unit: clip bone i is taken as
// the unit's .bones entry i (as the player does), and the clip's initial local
// position is compared with that unit bone's rest local translation. A clip
// that matches the skeleton gives small distances for (nearly) every bone.
func (e *env) fit(u, c stingray.Hash) {
	ub, err := e.read(u, typeUnit)
	if err != nil {
		fmt.Println("unit:", err)
		return
	}
	ui, err := unit.LoadInfo(bytes.NewReader(ub))
	if err != nil {
		fmt.Println("unit:", err)
		return
	}
	bb, err := e.read(ui.BonesHash, typeBones)
	if err != nil {
		fmt.Println("bones:", err)
		return
	}
	bi, err := bones.LoadBones(bytes.NewReader(bb))
	if err != nil {
		fmt.Println("bones:", err)
		return
	}
	cb, err := e.read(c, typeAnim)
	if err != nil {
		fmt.Println("clip:", err)
		return
	}
	a, err := animation.LoadAnimation(bytes.NewReader(cb))
	if err != nil {
		fmt.Println("clip:", err)
		return
	}
	byName := map[stingray.ThinHash]int{}
	for i, b := range ui.Bones {
		byName[b.NameHash] = i
	}
	fmt.Printf("unit %v: %d nodes; bones %v: %d; clip %v: %d bones\n", e.name(u), len(ui.Bones), e.name(ui.BonesHash), len(bi.Hashes), e.name(c), a.Header.BoneCount)
	good, bad, missing := 0, 0, 0
	for i, t := range a.Header.InitialTransforms {
		if i >= len(bi.Hashes) {
			fmt.Printf("  clip bone %d: past the end of .bones\n", i)
			missing++
			continue
		}
		h := bi.Hashes[i]
		ni, ok := byName[h]
		if !ok {
			fmt.Printf("  clip bone %d %s: not a unit node\n", i, bi.NameMap[h])
			missing++
			continue
		}
		d := t.Position().Sub(ui.Bones[ni].Transform.Translation).Len()
		mark := ""
		if d > 0.02 {
			mark = "  <-- off"
			bad++
		} else {
			good++
		}
		fmt.Printf("  clip bone %2d %-24s clip pos %.3v  rest %.3v  d=%.3f%s\n", i, bi.NameMap[h], t.Position(), ui.Bones[ni].Transform.Translation, d, mark)
	}
	fmt.Printf("# %d close, %d off by more than 2 cm, %d not found\n", good, bad, missing)
}

// skinCheck lists the unit nodes that meshes are skinned to (through the
// skeleton maps) but that the .bones file does not list. The mesh loader
// keeps such a node's unit index, which then clashes with .bones indices.
func (e *env) skinCheck(u stingray.Hash) {
	ub, err := e.read(u, typeUnit)
	if err != nil {
		fmt.Println("unit:", err)
		return
	}
	ui, err := unit.LoadInfo(bytes.NewReader(ub))
	if err != nil {
		fmt.Println("unit:", err)
		return
	}
	inBones := map[stingray.ThinHash]int{}
	if ui.BonesHash.Value != 0 {
		if bb, err := e.read(ui.BonesHash, typeBones); err == nil {
			if bi, err := bones.LoadBones(bytes.NewReader(bb)); err == nil {
				for i, h := range bi.Hashes {
					inBones[h] = i
				}
			}
		}
	}
	missing := map[uint32]bool{}
	used := 0
	for _, sm := range ui.SkeletonMaps {
		for _, ni := range sm.BoneIndices {
			used++
			if int(ni) >= len(ui.Bones) {
				continue
			}
			if _, ok := inBones[ui.Bones[ni].NameHash]; !ok {
				missing[uint32(ni)] = true
			}
		}
	}
	fmt.Printf("unit %v: %d nodes, %d in .bones, %d skeleton maps, %d skin references\n", e.name(u), len(ui.Bones), len(inBones), len(ui.SkeletonMaps), used)
	for ni := range missing {
		fmt.Printf("  skinned node %d %s (%v) is not in .bones: its index %d clashes with .bones bone %d\n", ni, e.thinName(ui.Bones[ni].NameHash), ui.Bones[ni].NameHash, ni, ni)
	}
	fmt.Printf("# %d skinned nodes missing from .bones\n", len(missing))

	// bind spaces: does a map's matrix equal the inverse rest pose of its node in unit
	// space (A), or that times the mesh node's rest pose (B: mesh space)?
	maxAbs := func(m mgl32.Mat4) float32 {
		w := float32(0)
		for _, x := range m {
			w = max(w, float32(math.Abs(float64(x))))
		}
		return w
	}
	for mi, m := range ui.MeshInfos {
		si := int(m.Header.SkeletonMapIdx)
		ti := int(m.Header.TransformIdx)
		if si < 0 || si >= len(ui.SkeletonMaps) || ti >= len(ui.Bones) {
			continue
		}
		sm := ui.SkeletonMaps[si]
		mesh := ui.Bones[ti].Matrix
		fitA, fitB, n := 0, 0, 0
		for k, ni := range sm.BoneIndices {
			if k >= len(sm.Matrices) || int(ni) >= len(ui.Bones) {
				continue
			}
			c := sm.Matrices[k]
			inv := mgl32.Mat4FromCols(c[0], c[1], c[2], c[3])
			rest := ui.Bones[ni].Matrix
			n++
			if maxAbs(inv.Mul4(rest).Sub(mgl32.Ident4())) < 1e-3 {
				fitA++
			}
			if maxAbs(inv.Mul4(mesh.Inv()).Mul4(rest).Sub(mgl32.Ident4())) < 1e-3 {
				fitB++
			}
		}
		fmt.Printf("  mesh %d %s: node %d %s, map %d: %d entries, unit-space fit %d, mesh-space fit %d, mesh node is identity %v\n",
			mi, e.thinName(m.Header.MeshName), ti, e.thinName(ui.Bones[ti].NameHash), si, n, fitA, fitB, maxAbs(mesh.Sub(mgl32.Ident4())) < 1e-4)
	}
}

// meshes lists a unit's meshes: name, type, node, skeleton map, layout,
// materials and groups, and whether the unit has GPU data.
func (e *env) meshes(u stingray.Hash) {
	ub, err := e.read(u, typeUnit)
	if err != nil {
		fmt.Println("unit:", err)
		return
	}
	ui, err := unit.LoadInfo(bytes.NewReader(ub))
	if err != nil {
		fmt.Println("unit:", err)
		return
	}
	gpu, gerr := e.dd.Read(stingray.NewFileID(u, typeUnit), stingray.DataGPU)
	fmt.Printf("unit %v: geometry group %v, NumMeshes %d, mesh infos %d, layouts %d, skeleton maps %d, LOD groups %d, gpu bytes %d (%v)\n",
		e.name(u), e.name(ui.GeometryGroup), ui.NumMeshes, len(ui.MeshInfos), len(ui.MeshLayouts), len(ui.SkeletonMaps), len(ui.LODGroups), len(gpu), gerr)
	for i, m := range ui.MeshInfos {
		node := "?"
		if int(m.Header.TransformIdx) < len(ui.Bones) {
			node = e.thinName(ui.Bones[m.Header.TransformIdx].NameHash)
		}
		var mats []string
		for _, mh := range m.Materials {
			mats = append(mats, e.thinName(mh)+"="+e.name(ui.Materials[mh]))
		}
		fmt.Printf("  mesh %2d %-22s type=%v node=%s skelmap=%d layout=%d groups=%d mats=%v\n",
			i, e.thinName(m.Header.MeshName), m.Header.MeshType, node, m.Header.SkeletonMapIdx, m.Header.LayoutIdx, len(m.Groups), mats)
	}
	for i, l := range ui.LODGroups {
		fmt.Printf("  lod group %d: %d entries\n", i, len(l.Entries))
	}
}

// unmapped counts mesh groups whose material slot the unit does not map.
func (e *env) unmapped() {
	units, meshes, groups := 0, 0, 0
	for id := range e.dd.Files {
		if id.Type != typeUnit {
			continue
		}
		b, err := e.read(id.Name, typeUnit)
		if err != nil {
			continue
		}
		ui, err := unit.LoadInfo(bytes.NewReader(b))
		if err != nil {
			continue
		}
		var names []string
		for _, m := range ui.MeshInfos {
			bad := 0
			for _, g := range m.Groups {
				if int(g.MaterialIdx) < len(m.Materials) {
					if _, ok := ui.Materials[m.Materials[g.MaterialIdx]]; !ok {
						bad++
					}
				}
			}
			if bad > 0 {
				meshes++
				groups += bad
				names = append(names, fmt.Sprintf("%s(%v)", e.thinName(m.Header.MeshName), m.Header.MeshType))
			}
		}
		if len(names) > 0 {
			units++
			fmt.Printf("%v\t%d of %d meshes\t%s\n", e.name(id.Name), len(names), len(ui.MeshInfos), strings.Join(names, " "))
		}
	}
	fmt.Printf("# %d units, %d meshes, %d groups with an unmapped material slot\n", units, meshes, groups)
}

// order compares a unit's .bones order with its node order: for each .bones
// index, the node index with the same name. Code that skips the .bones remap
// only works while the two agree.
func (e *env) order(u stingray.Hash) {
	ub, err := e.read(u, typeUnit)
	if err != nil {
		fmt.Println("unit:", err)
		return
	}
	ui, err := unit.LoadInfo(bytes.NewReader(ub))
	if err != nil {
		fmt.Println("unit:", err)
		return
	}
	bb, err := e.read(ui.BonesHash, typeBones)
	if err != nil {
		fmt.Println("bones:", err)
		return
	}
	bi, err := bones.LoadBones(bytes.NewReader(bb))
	if err != nil {
		fmt.Println("bones:", err)
		return
	}
	node := map[stingray.ThinHash]int{}
	for i, b := range ui.Bones {
		node[b.NameHash] = i
	}
	same := 0
	for i, h := range bi.Hashes {
		n, ok := node[h]
		if ok && n == i {
			same++
			continue
		}
		fmt.Printf("  .bones %2d %-22s node %d\n", i, bi.NameMap[h], n)
	}
	fmt.Printf("# %d of %d .bones indices equal the node index\n", same, len(bi.Hashes))
}
