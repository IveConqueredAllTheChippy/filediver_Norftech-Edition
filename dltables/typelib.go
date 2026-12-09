// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

// Package dltables reads the game's settings tables (data/game/generated_*.dl_bin) of any
// build generically, driven by that build's own dl_library.dl_typelib, so a table can be shown
// as named fields even when its layout changed between builds.
//
// Release-era typelibs carry their string table (type, member and enum value names and
// comments); later ones are stripped. [Names] carries names from the named typelibs over to
// stripped ones where the layout still fits. Sealed tables are opened by the caller (package
// tablekey); this package only reads plaintext.
package dltables

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"slices"
)

// Atom of a member: plain value, pointer-sized array, inline array or bitfield.
type Atom uint8

const (
	AtomPOD Atom = iota
	AtomArray
	AtomInlineArray
	AtomBitfield
)

// Storage of a member's (element) value.
type Storage uint8

const (
	Int8 Storage = iota
	Int16
	Int32
	Int64
	Uint8
	Uint16
	Uint32
	Uint64
	Float32
	Float64
	EnumInt8
	EnumInt16
	EnumInt32
	EnumInt64
	EnumUint8
	EnumUint16
	EnumUint32
	EnumUint64
	String
	Pointer
	Struct
)

// Size is the size in bytes of one value of storage s (0 for Struct, which has its type's size).
func (s Storage) Size() int {
	switch s {
	case Int8, Uint8, EnumInt8, EnumUint8:
		return 1
	case Int16, Uint16, EnumInt16, EnumUint16:
		return 2
	case Int32, Uint32, Float32, EnumInt32, EnumUint32:
		return 4
	case Int64, Uint64, Float64, EnumInt64, EnumUint64, String, Pointer:
		return 8
	}
	return 0
}

// IsEnum tells whether s holds an enum value.
func (s Storage) IsEnum() bool { return s >= EnumInt8 && s <= EnumUint64 }

func (s Storage) String() string {
	names := [...]string{"i8", "i16", "i32", "i64", "u8", "u16", "u32", "u64", "f32", "f64",
		"enum8", "enum16", "enum32", "enum64", "uenum8", "uenum16", "uenum32", "uenum64", "str", "ptr", "struct"}
	if int(s) < len(names) {
		return names[s]
	}
	return fmt.Sprintf("storage%d", s)
}

// Member is one field of a struct type.
type Member struct {
	Name    string // "" when the typelib is stripped (see Names)
	Comment string
	// NameLen is the length of the stripped name, derived from the string offsets (-1 unknown).
	NameLen int
	Atom    Atom
	Storage Storage
	// ArrayLen (inline arrays) or Bits and BitOffset (bitfields).
	ArrayLen  int
	Bits      int
	BitOffset int
	TypeID    uint32 // struct or enum type hash
	Size      uint32 // 64-bit size of the whole member
	Offset    uint32 // 64-bit offset in the struct
	Flags     uint32
}

// Type is a struct (or union) type.
type Type struct {
	Hash    uint32
	Name    string // from the typelib, or the hashed-name list, or "" when unknown
	Comment string
	Flags   uint32
	Size    uint32 // 64-bit
	Align   uint32
	Members []Member
}

// IsUnion tells whether t is a union (one member set, selected by a u32 after the largest).
func (t *Type) IsUnion() bool { return t.Flags&4 != 0 }

// EnumValue is one named value of an enum.
type EnumValue struct {
	Name    string
	Comment string
	Value   uint64
	// NameLen is the length of the stripped name (-1 unknown).
	NameLen int
}

// Enum is an enum type.
type Enum struct {
	Hash    uint32
	Name    string
	Storage Storage
	Values  []EnumValue
}

// ValueName returns the name of value v, or "".
func (e *Enum) ValueName(v uint64) string {
	for _, ev := range e.Values {
		if ev.Value == v {
			return ev.Name
		}
	}
	return ""
}

// Typelib is a parsed dl_library.dl_typelib.
type Typelib struct {
	Version  uint32
	Types    map[uint32]*Type
	Enums    map[uint32]*Enum
	HasNames bool // the typelib carries its string table
	// MemberDescSize is 52 (release-era typelibs) or 72 (later ones).
	MemberDescSize int
}

// Hash is the typelib's name hash (djb2 without the seed), used for type and enum names.
func Hash(name string) uint32 {
	h := uint32(5381)
	for i := 0; i < len(name); i++ {
		h = h*33 + uint32(name[i])
	}
	return h - 5381
}

// ParseTypelib parses a plaintext typelib. names maps type/enum hashes to names for stripped
// typelibs (may be nil).
func ParseTypelib(b []byte, names map[uint32]string) (*Typelib, error) {
	if len(b) < 36 || string(b[:4]) != "LTLD" {
		return nil, errors.New("dltables: not a typelib")
	}
	u32 := func(o int) uint32 { return binary.LittleEndian.Uint32(b[o:]) }
	ver, nt, ne, nm, nev, nal, ndef, nstr := u32(4), int(u32(8)), int(u32(12)), int(u32(16)), int(u32(20)), int(u32(24)), int(u32(28)), int(u32(32))
	const typeDesc, enumDesc, valueDesc, aliasDesc = 36, 32, 16, 8
	fixed := 36 + 4*nt + 4*ne + typeDesc*nt + enumDesc*ne + valueDesc*nev + aliasDesc*nal + ndef + nstr
	if nm == 0 || fixed > len(b) || (len(b)-fixed)%nm != 0 {
		return nil, fmt.Errorf("dltables: typelib sizes do not add up (%d bytes)", len(b))
	}
	md := (len(b) - fixed) / nm
	if md != 52 && md != 72 {
		return nil, fmt.Errorf("dltables: unknown member descriptor size %d", md)
	}
	o := 36
	typeHashes, enumHashes := o, o+4*nt
	o += 4*nt + 4*ne
	types, enums := o, o+typeDesc*nt
	o = enums + enumDesc*ne
	members := o
	o += md * nm
	values := o
	o += valueDesc * nev
	aliases := o
	o += aliasDesc * nal
	defaults := o
	_ = defaults
	o += ndef
	strs := b[o : o+nstr]
	str := func(off uint32) string {
		if off == math.MaxUint32 || int(off) >= len(strs) {
			return ""
		}
		end := int(off)
		for end < len(strs) && strs[end] != 0 {
			end++
		}
		return string(strs[off:end])
	}
	tl := &Typelib{Version: ver, Types: map[uint32]*Type{}, Enums: map[uint32]*Enum{}, HasNames: nstr > 0, MemberDescSize: md}

	// Stripped typelibs keep the string offsets, so a name's length is the distance to
	// the next string (every name and comment) minus its terminator.
	type lenFix struct {
		dst *int
		off uint32
	}
	var fix []lenFix
	offSet := map[uint32]bool{}
	note := func(o uint32) {
		if o != math.MaxUint32 {
			offSet[o] = true
		}
	}
	readMember := func(i int) (m Member, nameOff uint32) {
		p := members + md*i
		w := func(k int) uint32 { return binary.LittleEndian.Uint32(b[p+4*k:]) }
		var typ, tid, size, off, flags uint32
		nameOff = w(0)
		note(nameOff)
		note(w(1))
		m.Comment = str(w(1))
		if md == 52 { // name, comment, type, typeid, size32, size64, align32, align64, off32, off64, default off, default size, flags
			typ, tid, size, off, flags = w(2), w(3), w(5), w(9), w(12)
		} else { // name, comment, ?, type, typeid, size[2], align[2], off[2], default off, default size, flags, pad[16]
			typ, tid, size, off, flags = w(3), w(4), w(6), w(10), w(13)
		}
		m.Name = str(nameOff)
		m.Atom = Atom(typ & 0xff)
		m.Storage = Storage(typ >> 8 & 0xff)
		bf := typ >> 16
		m.ArrayLen = int(bf)
		m.Bits = int(bf & 0xff)
		m.BitOffset = int(bf >> 8)
		m.TypeID, m.Size, m.Offset, m.Flags = tid, size, off, flags
		m.NameLen = -1
		return
	}

	for i := 0; i < nt; i++ {
		h := binary.LittleEndian.Uint32(b[typeHashes+4*i:])
		p := types + typeDesc*i
		w := func(k int) uint32 { return binary.LittleEndian.Uint32(b[p+4*k:]) }
		t := &Type{Hash: h, Name: str(w(0)), Flags: w(1), Size: w(3), Align: w(5), Comment: str(w(8))}
		note(w(0))
		note(w(8))
		if t.Name == "" && names != nil {
			t.Name = names[h]
		}
		count, start := int(w(6)), int(w(7))
		if start+count > nm {
			return nil, fmt.Errorf("dltables: type %08x members out of range", h)
		}
		offs := make([]uint32, count)
		for j := 0; j < count; j++ {
			m, no := readMember(start + j)
			offs[j] = no
			t.Members = append(t.Members, m)
		}
		for j := range offs {
			fix = append(fix, lenFix{&t.Members[j].NameLen, offs[j]})
		}
		tl.Types[h] = t
	}
	var valueOffs []uint32
	for i := 0; i < ne; i++ {
		h := binary.LittleEndian.Uint32(b[enumHashes+4*i:])
		p := enums + enumDesc*i
		w := func(k int) uint32 { return binary.LittleEndian.Uint32(b[p+4*k:]) }
		e := &Enum{Hash: h, Name: str(w(0)), Storage: Storage(b[p+8])}
		note(w(0))
		note(w(7))
		if e.Name == "" && names != nil {
			e.Name = names[h]
		}
		count, start := int(w(3)), int(w(4))
		for j := 0; j < count && start+j < nev; j++ {
			q := values + valueDesc*(start+j)
			mainAlias := binary.LittleEndian.Uint32(b[q:])
			ev := EnumValue{Comment: str(binary.LittleEndian.Uint32(b[q+4:])), Value: binary.LittleEndian.Uint64(b[q+8:]), NameLen: -1}
			note(binary.LittleEndian.Uint32(b[q+4:]))
			no := uint32(math.MaxUint32)
			if int(mainAlias) < nal {
				no = binary.LittleEndian.Uint32(b[aliases+aliasDesc*int(mainAlias):])
				ev.Name = str(no)
			}
			e.Values = append(e.Values, ev)
			valueOffs = append(valueOffs, no)
		}
		for j := range e.Values {
			fix = append(fix, lenFix{&e.Values[j].NameLen, valueOffs[len(valueOffs)-len(e.Values)+j]})
		}
		tl.Enums[h] = e
	}
	for i := 0; i < nal; i++ {
		note(binary.LittleEndian.Uint32(b[aliases+aliasDesc*i:]))
	}
	if !tl.HasNames {
		sorted := make([]uint32, 0, len(offSet))
		for o := range offSet {
			sorted = append(sorted, o)
		}
		slices.Sort(sorted)
		for _, f := range fix {
			i, ok := slices.BinarySearch(sorted, f.off)
			if ok && i+1 < len(sorted) {
				*f.dst = int(sorted[i+1]-f.off) - 1
			}
		}
	}
	return tl, nil
}
