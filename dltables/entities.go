// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package dltables

import (
	"encoding/binary"
	"fmt"
	"sort"
	"strings"
)

// ComponentTable is one <X>ComponentData block of generated_entities.dl_bin: a hash map from
// entity resource to an element of its data array.
type ComponentTable struct {
	Index    uint32 // the block's component index (the u32 in front of it)
	Name     string // the component type name without "Data", e.g. "WeaponDataComponent"
	ElemType uint32
	data     []byte // the block's data
	dataOff  int    // offset of the data array
	elemSize int
	lookup   map[uint64]int
}

type patch struct {
	off  int
	data []byte
}

// Entities gives the components of each entity of a build, with entity deltas applied.
type Entities struct {
	b       *Build
	ByIndex map[uint32]*ComponentTable
	ByName  map[string]*ComponentTable
	// Components lists each entity's component indexes (EntitySettingsHashmap).
	Components map[uint64][]uint32
	deltas     map[uint64]map[uint32][]patch
	scratch    map[uint32][]byte
}

func u64(b []byte, o int) uint64 { return binary.LittleEndian.Uint64(b[o:]) }
func u32(b []byte, o int) uint32 { return binary.LittleEndian.Uint32(b[o:]) }

// Entities reads generated_entities.dl_bin and generated_entity_deltas.dl_bin.
func (b *Build) Entities() (*Entities, error) {
	ins, err := b.Instances("generated_entities.dl_bin")
	if err != nil {
		return nil, err
	}
	e := &Entities{b: b, ByIndex: map[uint32]*ComponentTable{}, ByName: map[string]*ComponentTable{},
		Components: map[uint64][]uint32{}, deltas: map[uint64]map[uint32][]patch{}, scratch: map[uint32][]byte{}}
	cid := Hash("ComponentIndexData")
	for _, in := range ins {
		t := b.TL.Types[in.Type]
		if t == nil {
			continue
		}
		if t.Hash == Hash("EntitySettingsHashmap") && len(t.Members) == 1 {
			e.readSettings(t, in.Data)
			continue
		}
		if len(t.Members) < 2 || t.Members[0].TypeID != cid || t.Members[0].Atom != AtomInlineArray ||
			t.Members[1].Atom != AtomInlineArray || t.Members[1].Storage != Struct {
			continue
		}
		et := b.TL.Types[t.Members[1].TypeID]
		if et == nil {
			continue
		}
		name := strings.TrimSuffix(t.Name, "Data")
		if name == "" {
			name = fmt.Sprintf("component_%08x", et.Hash)
		}
		if et.Name != "" {
			name = et.Name
		}
		if in.Index < 0 {
			continue
		}
		ct := &ComponentTable{Index: uint32(in.Index), Name: name, ElemType: et.Hash, data: in.Data,
			dataOff: int(t.Members[1].Offset), elemSize: int(et.Size), lookup: map[uint64]int{}}
		hm := int(t.Members[0].Offset)
		for i := 0; i < t.Members[0].ArrayLen && hm+16*i+12 <= len(in.Data); i++ {
			res := u64(in.Data, hm+16*i)
			if res != 0 {
				ct.lookup[res] = int(u32(in.Data, hm+16*i+8))
			}
		}
		e.ByIndex[ct.Index] = ct
		e.ByName[ct.Name] = ct
	}
	if err := e.readDeltas(); err != nil {
		return e, err
	}
	return e, nil
}

func (e *Entities) readSettings(t *Type, d []byte) {
	// settings[]: resource_id u64, components (i64 offset, u64 count) of u16, game_object_id
	m := t.Members[0]
	st := e.b.TL.Types[m.TypeID]
	if st == nil || st.Size < 24 {
		return
	}
	for i := 0; i < m.ArrayLen; i++ {
		p := int(m.Offset) + i*int(st.Size)
		if p+24 > len(d) {
			break
		}
		res := u64(d, p)
		if res == 0 {
			continue
		}
		off, n := int(int64(u64(d, p+8))), int(u32(d, p+16))
		if off < 0 || n < 0 || n > 4096 || off+2*n > len(d) {
			continue
		}
		list := make([]uint32, n)
		for j := range list {
			list[j] = uint32(binary.LittleEndian.Uint16(d[off+2*j:]))
		}
		e.Components[res] = list
	}
}

func (e *Entities) readDeltas() error {
	ins, err := e.b.Instances("generated_entity_deltas.dl_bin")
	if err != nil || len(ins) == 0 {
		return nil // older builds may lack it
	}
	d := ins[0].Data
	if len(d) < 80 {
		return nil
	}
	arr := func(k int) (int, int) { return int(int64(u64(d, 16*k))), int(u32(d, 16*k+8)) }
	hmOff, hmN := arr(0)
	stOff, _ := arr(1)
	csOff, _ := arr(2)
	dlOff, _ := arr(3)
	dataOff, _ := arr(4)
	in := func(o, n int) bool { return o >= 0 && n >= 0 && n <= len(d) && o+n <= len(d) }
	if hmN < 0 || hmN > len(d)/16 {
		return fmt.Errorf("dltables: entity deltas: bad hashmap count %d", hmN)
	}
	for i := 0; i < hmN; i++ {
		p := hmOff + 16*i
		if !in(p, 16) {
			break
		}
		res := u64(d, p)
		if res == 0 {
			continue
		}
		s := stOff + 8*int(u32(d, p+8))
		if !in(s, 8) {
			continue
		}
		count, first := int(u32(d, s)), int(u32(d, s+4))
		for c := 0; c < count; c++ {
			q := csOff + 12*(first+c)
			if !in(q, 12) {
				break
			}
			comp, fd, nd := u32(d, q), int(u32(d, q+4)), int(u32(d, q+8))
			for k := 0; k < nd; k++ {
				r := dlOff + 12*(fd+k)
				if !in(r, 12) {
					break
				}
				off, size, at := int(u32(d, r)), int(u32(d, r+4)), dataOff+int(u32(d, r+8))
				if !in(at, size) {
					continue
				}
				if e.deltas[res] == nil {
					e.deltas[res] = map[uint32][]patch{}
				}
				e.deltas[res][comp] = append(e.deltas[res][comp], patch{off, d[at : at+size]})
			}
		}
	}
	return nil
}

// Has tells whether entity res has the named component.
func (e *Entities) Has(res uint64, component string) bool {
	ct := e.ByName[component]
	if ct == nil {
		return false
	}
	_, ok := ct.lookup[res]
	return ok
}

// With lists the entities that have the named component, sorted.
func (e *Entities) With(component string) []uint64 {
	ct := e.ByName[component]
	if ct == nil {
		return nil
	}
	out := make([]uint64, 0, len(ct.lookup))
	for r := range ct.lookup {
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// Component decodes entity res's component (by type name, e.g. "WeaponDataComponent"), with the
// entity's deltas applied. nil if the entity has none.
func (e *Entities) Component(res uint64, component string) *Node {
	return e.ComponentWith(res, component, nil)
}

// HasDeltas tells whether resource r (an entity, or an attachment's add_path) carries deltas.
func (e *Entities) HasDeltas(r uint64) bool { return len(e.deltas[r]) > 0 }

// ComponentWith is Component with the deltas of further resources applied on top, in order
// (a weapon's default attachments: their add_path resources key their deltas).
func (e *Entities) ComponentWith(res uint64, component string, extra []uint64) *Node {
	ct := e.ByName[component]
	if ct == nil {
		return nil
	}
	idx, ok := ct.lookup[res]
	if !ok {
		return nil
	}
	off := ct.dataOff + idx*ct.elemSize
	if off < 0 || off+ct.elemSize > len(ct.data) {
		return nil
	}
	ps := e.deltas[res][ct.Index]
	for _, x := range extra {
		ps = append(ps[:len(ps):len(ps)], e.deltas[x][ct.Index]...)
	}
	if len(ps) == 0 {
		return e.b.Decoder.DecodeStruct(ct.ElemType, ct.data, off)
	}
	// Patch a private copy of the block (offsets inside the element may point elsewhere in it).
	buf := e.scratch[ct.Index]
	if buf == nil {
		buf = append([]byte(nil), ct.data...)
		e.scratch[ct.Index] = buf
	}
	orig := append([]byte(nil), buf[off:off+ct.elemSize]...)
	for _, p := range ps {
		if p.off >= 0 && p.off+len(p.data) <= ct.elemSize {
			copy(buf[off+p.off:], p.data)
		}
	}
	n := e.b.Decoder.DecodeStruct(ct.ElemType, buf, off)
	copy(buf[off:], orig)
	return n
}

// DebugDeltas lists a resource's patches per component index (offset:size).
func (e *Entities) DebugDeltas(r uint64) map[uint32][]string {
	out := map[uint32][]string{}
	for c, ps := range e.deltas[r] {
		for _, p := range ps {
			out[c] = append(out[c], fmt.Sprintf("%d:%d", p.off, len(p.data)))
		}
	}
	return out
}
