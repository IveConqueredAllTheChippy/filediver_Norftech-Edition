// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

// Package usedin answers "which files use this one?": a reverse reference
// index of a game build. It reads every unit, material, state machine, level,
// prefab, SpeedTree plant and package once (the readers package deps follows
// forward) and records, for every file they name, who names it and how: a
// level places a unit as an object called x, a material samples a texture, a
// state machine plays an animation in state y. Archive membership comes for
// free from the data directory. Links the files cannot show (a video's voice
// line, subtitles and Wwise event) come from a table seeded by research
// (video_links.tsv). Scan finds raw 64-bit references in any file, for the
// rest (for example markers named by entity data).
package usedin

import (
	"bytes"
	"context"
	"encoding/gob"
	"errors"
	"fmt"
	"io"
	"runtime"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/bitmapfont"
	"github.com/xypwn/filediver/stingray/level"
	stingray_package "github.com/xypwn/filediver/stingray/package"
	"github.com/xypwn/filediver/stingray/particles"
	"github.com/xypwn/filediver/stingray/prefab"
	"github.com/xypwn/filediver/stingray/speedtree"
	"github.com/xypwn/filediver/stingray/state_machine"
	"github.com/xypwn/filediver/stingray/unit"
	"github.com/xypwn/filediver/stingray/unit/material"
)

var (
	typeUnit          = stingray.Sum("unit")
	typeMaterial      = stingray.Sum("material")
	typeTexture       = stingray.Sum("texture")
	typeBones         = stingray.Sum("bones")
	typeStateMachine  = stingray.Sum("state_machine")
	typeGeometryGroup = stingray.Sum("geometry_group")
	typeAnimation     = stingray.Sum("animation")
	typeLevel         = stingray.Sum("level")
	typePrefab        = stingray.Sum("prefab")
	typeSpeedtree     = stingray.Sum("speedtree")
	typeParticles     = stingray.Sum("particles")
	typePackage       = stingray.Sum("package")
	typeFont          = stingray.Sum("font")
)

// Kind says how a file uses another.
type Kind uint8

const (
	KindUnknown          Kind = iota
	KindBones                 // unit -> bones
	KindStateMachine          // unit -> state machine
	KindGeometryGroup         // unit -> geometry group
	KindMaterial              // unit -> material
	KindBaseMaterial          // material -> base material
	KindTexture               // material -> texture
	KindAnimation             // state machine -> animation (Detail: state name)
	KindPlacedUnit            // level or prefab -> unit (Detail: object name)
	KindPlacedPrefab          // level -> prefab (Detail: object name)
	KindEmbeddedUnit          // level -> unit, inside an embedded prefab
	KindEmbeddedPrefab        // level -> prefab, nested inside an embedded prefab
	KindNestedPrefab          // prefab -> prefab (Detail: object name)
	KindSpeedtree             // level -> SpeedTree plant
	KindParticles             // level -> particle effect
	KindMaterialOverride      // level -> material put on a placed unit
	KindPlantMaterial         // SpeedTree plant -> material
	KindPackage               // package -> any file it loads
	KindEffectModel           // particle effect -> unit
	KindSimplerEffect         // particle effect -> the effect that takes its place far away
	numKinds
)

var kindText = [numKinds]string{
	KindUnknown:          "uses",
	KindBones:            "bones of",
	KindStateMachine:     "state machine of",
	KindGeometryGroup:    "geometry group of",
	KindMaterial:         "material of",
	KindBaseMaterial:     "base material of",
	KindTexture:          "texture of",
	KindAnimation:        "animation in",
	KindPlacedUnit:       "placed in",
	KindPlacedPrefab:     "placed in",
	KindEmbeddedUnit:     "placed (embedded prefab) in",
	KindEmbeddedPrefab:   "nested (embedded prefab) in",
	KindNestedPrefab:     "nested in",
	KindSpeedtree:        "plant in",
	KindParticles:        "effect in",
	KindMaterialOverride: "material override in",
	KindPlantMaterial:    "material of plant",
	KindPackage:          "loaded by package",
	KindEffectModel:      "model in effect",
	KindSimplerEffect:    "simpler version of",
}

// String is how the use reads before the user's name ("texture of" material x).
func (k Kind) String() string {
	if k < numKinds {
		return kindText[k]
	}
	return "uses"
}

// Use is one file using another.
type Use struct {
	By     stingray.FileID
	Kind   Kind
	Count  uint32 // how many times (placed objects, states)
	Detail uint64 // first object name or state name (64-bit hash); 0: none
}

// Index is the reverse reference index of one build.
type Index struct {
	Users map[stingray.FileID][]Use
	// Read is how many files were read, Failed how many could not be read or parsed;
	// Unreadable is the part of Failed whose data could not be read at all (a lean
	// download without that file's chunks).
	Read, Failed, Unreadable int
	// Fingerprint names the build the index was made from (see Fingerprint).
	Fingerprint uint64
}

// ReadMain reads a file's main data.
type ReadMain func(id stingray.FileID) ([]byte, error)

// Indexed reports whether Build reads files of a type.
func Indexed(typ stingray.Hash) bool {
	switch typ {
	case typeUnit, typeMaterial, typeStateMachine, typeLevel, typePrefab, typeSpeedtree, typePackage, typeParticles, typeFont:
		return true
	}
	return false
}

// Fingerprint is a cheap id of a build's indexed files (names, archives and
// sizes), so a saved index is only reused for the same files.
func Fingerprint(dir *stingray.DataDir) uint64 {
	var h uint64 = 1469598103934665603 ^ indexVersion
	mix := func(v uint64) {
		h ^= v
		h *= 1099511628211
		h ^= h >> 29
	}
	var sum uint64
	for id, infos := range dir.Files {
		if !Indexed(id.Type) || len(infos) == 0 {
			continue
		}
		f := infos[0]
		v := id.Name.Value*31 + id.Type.Value
		v ^= f.ArchiveID.Value * 0x9e3779b97f4a7c15
		v += uint64(f.Files[stingray.DataMain].Size) << 1
		// the offset too: a patch that rewrites a file in place at the same size still
		// moves something in its archive more often than not
		v ^= f.Files[stingray.DataMain].Offset * 0xc2b2ae3d27d4eb4f
		sum += v * 0xff51afd7ed558ccd // order-free
	}
	mix(sum)
	mix(uint64(len(dir.Files)))
	return h
}

// indexVersion is mixed into Fingerprint: raise it whenever the readers (refs) or Use
// change, so indexes saved by an older Filediver are not loaded.
const indexVersion = 5

// edge is one reference found while reading a file.
type edge struct {
	to     stingray.FileID
	kind   Kind
	detail uint64
}

// Refs lists what one file references, with how. Exported for tests and tools.
func Refs(main []byte, id stingray.FileID) ([]stingray.FileID, []Kind, []uint64, error) {
	es, err := refs(main, id)
	if err != nil {
		return nil, nil, nil, err
	}
	ids := make([]stingray.FileID, len(es))
	kinds := make([]Kind, len(es))
	details := make([]uint64, len(es))
	for i, e := range es {
		ids[i], kinds[i], details[i] = e.to, e.kind, e.detail
	}
	return ids, kinds, details, nil
}

func refs(main []byte, id stingray.FileID) (out []edge, err error) {
	defer func() {
		if r := recover(); r != nil { // a reader that trips on an odd file must not stop the index
			err = fmt.Errorf("reader panic: %v", r)
		}
	}()
	add := func(name stingray.Hash, typ stingray.Hash, k Kind, detail uint64) {
		if name.Value != 0 {
			out = append(out, edge{stingray.FileID{Name: name, Type: typ}, k, detail})
		}
	}
	switch id.Type {
	case typeUnit:
		info, err := unit.LoadInfo(bytes.NewReader(main))
		if err != nil {
			return nil, err
		}
		add(info.BonesHash, typeBones, KindBones, 0)
		add(info.StateMachine, typeStateMachine, KindStateMachine, 0)
		add(info.GeometryGroup, typeGeometryGroup, KindGeometryGroup, 0)
		for _, m := range info.Materials {
			add(m, typeMaterial, KindMaterial, 0)
		}
	case typeMaterial:
		m, err := material.LoadMain(bytes.NewReader(main))
		if err != nil {
			return nil, err
		}
		add(m.BaseMaterial, typeMaterial, KindBaseMaterial, 0)
		for _, t := range m.Textures {
			add(t, typeTexture, KindTexture, 0)
		}
	case typeStateMachine:
		sm, err := state_machine.LoadStateMachine(bytes.NewReader(main))
		if err != nil {
			return nil, err
		}
		for _, l := range sm.Layers {
			for _, s := range l.States {
				for _, a := range s.AnimationHashes {
					add(a, typeAnimation, KindAnimation, s.Name.Value)
				}
			}
		}
	case typeLevel:
		lv, err := level.LoadLevel(bytes.NewReader(main), nil)
		if err != nil {
			return nil, err
		}
		for _, u := range lv.Units {
			add(u.Hash, typeUnit, KindPlacedUnit, u.Name.Value)
		}
		for _, p := range lv.Prefabs {
			add(p.Path, typePrefab, KindPlacedPrefab, p.Name.Value)
		}
		for _, p := range lv.EmbeddedPrefabs {
			for _, u := range p.Prefab.Units {
				add(u.Hash, typeUnit, KindEmbeddedUnit, u.Name.Value)
			}
			for _, n := range p.Prefab.NestedPrefabs {
				add(n.Path, typePrefab, KindEmbeddedPrefab, n.Name.Value)
			}
		}
		for _, t := range lv.Speedtrees {
			add(t.Hash, typeSpeedtree, KindSpeedtree, 0)
		}
		for _, p := range lv.Particles {
			add(p.Hash, typeParticles, KindParticles, 0)
		}
		for _, slots := range lv.MaterialOverrides {
			for _, m := range slots {
				add(m, typeMaterial, KindMaterialOverride, 0)
			}
		}
	case typePrefab:
		p, err := prefab.Load(bytes.NewReader(main))
		if err != nil {
			return nil, err
		}
		for _, u := range p.Units {
			add(u.Hash, typeUnit, KindPlacedUnit, u.Name.Value)
		}
		for _, n := range p.NestedPrefabs {
			add(n.Path, typePrefab, KindNestedPrefab, n.Name.Value)
		}
	case typePackage:
		p, err := stingray_package.LoadPackage(bytes.NewReader(main))
		if err != nil {
			return nil, err
		}
		for _, it := range p.Items {
			add(it.Name, it.Type, KindPackage, 0)
		}
	case typeSpeedtree:
		st, err := speedtree.LoadSpeedTree(bytes.NewReader(main))
		if err != nil {
			return nil, err
		}
		for _, m := range st.StingrayMaterials {
			add(m.Path, typeMaterial, KindPlantMaterial, 0)
		}
	case typeParticles: // fork (FORK.md 131, 182)
		e, err := particles.Load(main)
		if errors.Is(err, particles.ErrVersion) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		if e.Replacement.Value != 0 {
			add(e.Replacement, typeParticles, KindSimplerEffect, 0)
		}
		for _, s := range e.Systems {
			for _, v := range s.Visualizers {
				if e.HD2 {
					if v.Type == particles.Mesh {
						add(v.Unit, typeUnit, KindEffectModel, 0)
					}
					if v.UnitMaterial.Value != 0 {
						add(v.UnitMaterial, typeMaterial, KindMaterial, 0)
					}
					continue
				}
				switch v.Type {
				case particles.Billboard:
					add(id.Name, typeMaterial, KindMaterial, uint64(v.Material.Value))
				case particles.Mesh:
					add(v.Unit, typeUnit, KindPlacedUnit, 0)
				}
			}
		}
	case typeFont: // fork (FORK.md 130): Helldivers 1
		if _, err := bitmapfont.Load(main); err == nil {
			add(id.Name, typeTexture, KindTexture, 0)
		}
	}
	return out, nil
}

// Build reads every indexed file of ids and returns the reverse index.
// progress (may be nil) is called from worker goroutines with files done so far.
func Build(ctx context.Context, ids []stingray.FileID, read ReadMain, progress func(done, total int)) (*Index, error) {
	var todo []stingray.FileID
	for _, id := range ids {
		if Indexed(id.Type) {
			todo = append(todo, id)
		}
	}
	type result struct {
		from       stingray.FileID
		edges      []edge
		ok         bool
		unreadable bool
	}
	results := make([]result, len(todo))
	var next, done atomic.Int64
	var wg sync.WaitGroup
	workers := max(1, runtime.NumCPU()-1)
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				i := int(next.Add(1) - 1)
				if i >= len(todo) || ctx.Err() != nil {
					return
				}
				id := todo[i]
				results[i].from = id
				if main, err := read(id); err == nil {
					if es, err := refs(main, id); err == nil {
						results[i].edges, results[i].ok = es, true
					}
				} else {
					results[i].unreadable = true
				}
				d := int(done.Add(1))
				if progress != nil {
					progress(d, len(todo))
				}
			}
		}()
	}
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	idx := &Index{Users: make(map[stingray.FileID][]Use)}
	type key struct {
		to   stingray.FileID
		kind Kind
	}
	for _, r := range results {
		if !r.ok {
			idx.Failed++
			if r.unreadable {
				idx.Unreadable++
			}
			continue
		}
		idx.Read++
		// fold repeats: one Use per (target, kind) for this file, with a count
		pos := make(map[key]int, len(r.edges))
		for _, e := range r.edges {
			if e.to == r.from {
				continue
			}
			k := key{e.to, e.kind}
			if i, ok := pos[k]; ok {
				us := idx.Users[e.to]
				us[i].Count++
				if us[i].Detail == 0 {
					us[i].Detail = e.detail
				}
				continue
			}
			pos[k] = len(idx.Users[e.to])
			idx.Users[e.to] = append(idx.Users[e.to], Use{By: r.from, Kind: e.kind, Count: 1, Detail: e.detail})
		}
	}
	for to := range idx.Users {
		sortUses(idx.Users[to])
	}
	return idx, nil
}

func sortUses(us []Use) {
	slices.SortFunc(us, func(a, b Use) int {
		if (a.Kind == KindPackage) != (b.Kind == KindPackage) { // packages last
			if a.Kind == KindPackage {
				return 1
			}
			return -1
		}
		if a.By.Type != b.By.Type {
			return cmpU64(a.By.Type.Value, b.By.Type.Value)
		}
		if c := a.By.Cmp(b.By); c != 0 {
			return c
		}
		return int(a.Kind) - int(b.Kind)
	})
}

func cmpU64(a, b uint64) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

// UsersOf returns the files that use id (nil if none or idx is nil).
func (idx *Index) UsersOf(id stingray.FileID) []Use {
	if idx == nil {
		return nil
	}
	return idx.Users[id]
}

// Edges is the number of (user, used) pairs in the index.
func (idx *Index) Edges() int {
	n := 0
	for _, us := range idx.Users {
		n += len(us)
	}
	return n
}

// Save writes the index (gob) for a later Load.
func (idx *Index) Save(w io.Writer) error {
	return gob.NewEncoder(w).Encode(idx)
}

// Load reads an index written by Save.
func Load(r io.Reader) (*Index, error) {
	var idx Index
	if err := gob.NewDecoder(r).Decode(&idx); err != nil {
		return nil, err
	}
	return &idx, nil
}
