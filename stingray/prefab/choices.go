// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package prefab

import (
	"encoding/binary"
	"fmt"
	"github.com/xypwn/filediver/stingray/damaged"
	"io"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/xypwn/filediver/stingray"
)

// Groups and choices (fork, FORK.md 154): a prefab does not always spawn all it holds. Its
// things are sorted into groups, and a random group spawns one of its choices only. Every
// prefab stored in a level starts with a random group. The layout was worked out for the
// fork author's HD2 map editor (docs/notes/prefab-format.md there).

// Kind is what a Choice points at.
type Kind uint32

const (
	KindUnit Kind = iota
	KindEffect
	KindTree
	KindPrefab
	KindGroup
	KindRandom
)

// Choice is one possible outcome of a random group.
type Choice struct {
	Weight float32
	Index  uint32
	Kind   Kind
}

// Span is a part of one of the prefab's lists.
type Span struct{ Start, Count uint32 }

// Group is a folder of the prefab. An ordinary one spawns all that is in its spans, a random
// one spawns one of its Choices.
type Group struct {
	Units, Effects, Prefabs, Trees, Groups, Randoms, Choices Span
	Weight                                                   float32 // of all choices together
}

// Tree is a SpeedTree plant.
type Tree struct {
	Path       stingray.Hash
	Position   mgl32.Vec3
	Scale      float32
	Rotation   mgl32.Vec4 // x, y, z, w
	Up         mgl32.Vec3
	GroundMode uint32 // see level.Grounding
}

// Placement is where the plant stands.
func (t *Tree) Placement() stingray.Transform {
	return stingray.Transform{PositionVec: t.Position, RotationVec: t.Rotation, ScaleVec: mgl32.Vec3{t.Scale, t.Scale, t.Scale}}
}

// maxItems is a sanity limit for list lengths.
const maxItems = 1 << 16

// allPosters holds 13 posters on one spot and is not marked as random, unlike its twin
// se_posters_all_random with the same posters. In the game one covers the rest.
var allPosters = stingray.Sum("content/env_super_earth/prefabs/se_posters_all_01")

func (p *Prefab) loadChoices(r io.ReadSeeker, base int64, hdr Header) error {
	p.Random = hdr.Unk00>>32 != 0 || hdr.PrefabHash == allPosters
	// list goes to the first item of a {count, offset} section.
	list := func(section uint32) (uint32, error) {
		if section == 0 {
			return 0, nil
		}
		var head struct{ Count, Offset uint32 }
		if _, err := r.Seek(base+int64(section), io.SeekStart); err != nil {
			return 0, err
		}
		if err := binary.Read(r, binary.LittleEndian, &head); err != nil {
			return 0, err
		}
		if head.Count > maxItems {
			return 0, fmt.Errorf("prefab list of %v items", head.Count)
		}
		_, err := r.Seek(base+int64(section)+int64(head.Offset), io.SeekStart)
		return head.Count, err
	}
	read := func(section uint32, items func(n uint32) any) error {
		n, err := list(section)
		if err != nil || n == 0 {
			return err
		}
		return binary.Read(r, binary.LittleEndian, items(n))
	}
	for _, err := range []error{
		read(hdr.TreeListOffset, func(n uint32) any { p.Trees = make([]Tree, n); return p.Trees }),
		read(hdr.ChoiceListOffset, func(n uint32) any { p.Choices = make([]Choice, n); return p.Choices }),
		read(hdr.GroupListOffset, func(n uint32) any { p.Groups = make([]Group, n); return p.Groups }),
	} {
		if err != nil {
			return fmt.Errorf("prefab groups: %w", err)
		}
	}
	if hdr.SwapListOffset == 0 {
		return nil
	}
	var count uint32
	section := base + int64(hdr.SwapListOffset)
	if _, err := r.Seek(section, io.SeekStart); err != nil {
		return err
	}
	if err := binary.Read(r, binary.LittleEndian, &count); err != nil || count > maxItems {
		return fmt.Errorf("prefab material swaps: %v sets, %v", count, err)
	}
	offsets := damaged.Make[uint32](r, count)
	if err := binary.Read(r, binary.LittleEndian, offsets); err != nil {
		return err
	}
	p.Swaps = map[int]map[stingray.ThinHash]stingray.Hash{}
	for _, o := range offsets {
		var head struct{ Unit, Count uint32 }
		if _, err := r.Seek(section+int64(o), io.SeekStart); err != nil {
			return err
		}
		if err := binary.Read(r, binary.LittleEndian, &head); err != nil || head.Count > maxItems {
			return fmt.Errorf("prefab material swap set: %v slots, %v", head.Count, err)
		}
		swaps := make([]struct {
			Slot     stingray.ThinHash
			_        uint32
			Material stingray.Hash
		}, head.Count)
		if err := binary.Read(r, binary.LittleEndian, swaps); err != nil {
			return err
		}
		if int(head.Unit) >= len(p.Units) {
			continue
		}
		set := p.Swaps[int(head.Unit)]
		if set == nil {
			set = map[stingray.ThinHash]stingray.Hash{}
			p.Swaps[int(head.Unit)] = set
		}
		for _, s := range swaps {
			set[s.Slot] = s.Material
		}
	}
	return nil
}

// Spawned tells which things of a prefab are there at once.
type Spawned struct{ Units, Prefabs, Trees []bool }

// Spawn picks what the prefab spawns. roll is asked for a number from 0 up to 1 for every
// random group. A prefab without groups spawns all it holds.
func (p *Prefab) Spawn(roll func() float32) Spawned {
	s := Spawned{make([]bool, len(p.Units)), make([]bool, len(p.NestedPrefabs)), make([]bool, len(p.Trees))}
	if len(p.Groups) == 0 {
		for _, list := range [][]bool{s.Units, s.Prefabs, s.Trees} {
			for i := range list {
				list[i] = true
			}
		}
		return s
	}
	mark := func(list []bool, span Span) {
		for i := uint64(span.Start); i < min(uint64(span.Start)+uint64(span.Count), uint64(len(list))); i++ {
			list[i] = true
		}
	}
	type visit struct {
		group  uint32
		random bool
	}
	seen := map[visit]bool{} // a damaged file could point back
	var walk func(v visit)
	walk = func(v visit) {
		if int(v.group) >= len(p.Groups) || seen[v] {
			return
		}
		seen[v] = true
		g := &p.Groups[v.group]
		if !v.random {
			mark(s.Units, g.Units)
			mark(s.Prefabs, g.Prefabs)
			mark(s.Trees, g.Trees)
			for i := range min(g.Groups.Count, uint32(len(p.Groups))) {
				walk(visit{g.Groups.Start + i, false})
			}
			for i := range min(g.Randoms.Count, uint32(len(p.Groups))) {
				walk(visit{g.Randoms.Start + i, true})
			}
			return
		}
		c := p.choose(g, roll())
		if c == nil {
			return
		}
		one := Span{c.Index, 1}
		switch c.Kind {
		case KindUnit:
			mark(s.Units, one)
		case KindPrefab:
			mark(s.Prefabs, one)
		case KindTree:
			mark(s.Trees, one)
		case KindGroup:
			walk(visit{c.Index, false})
		case KindRandom:
			walk(visit{c.Index, true})
		}
	}
	walk(visit{0, p.Random})
	return s
}

func (p *Prefab) choose(g *Group, roll float32) *Choice {
	first, end := uint64(g.Choices.Start), uint64(g.Choices.Start)+uint64(g.Choices.Count)
	if g.Choices.Count == 0 || end > uint64(len(p.Choices)) {
		return nil
	}
	choices := p.Choices[first:end]
	roll *= g.Weight
	for i := range choices {
		if roll < choices[i].Weight {
			return &choices[i]
		}
		roll -= choices[i].Weight
	}
	return &choices[len(choices)-1]
}
