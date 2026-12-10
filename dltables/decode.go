// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package dltables

import (
	"encoding/binary"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Kind of a decoded node.
type Kind uint8

const (
	KindLeaf Kind = iota
	KindStruct
	KindArray
)

// Node is a decoded value.
type Node struct {
	Name     string // member name, "[i]" for array elements
	TypeName string // struct or enum type name, or the storage
	Kind     Kind
	Text     string  // leaves: the value as text
	Num      float64 // leaves: the number (enum value, hash as is), NaN for strings
	IsNum    bool    // Num is meaningful (ints, floats, bools; not hashes, strings)
	Raw      uint64  // leaves: the stored bits (hashes, ids, enum values)
	Children []*Node
	Member   *Member // nil for roots and array elements
	// NameGuessed: the member name was carried over from another build's typelib with a
	// layout change (see Names); it is likely but not certain.
	NameGuessed bool
}

// Child returns the child with name n, or nil.
func (n *Node) Child(name string) *Node {
	if n == nil {
		return nil
	}
	for _, c := range n.Children {
		if c.Name == name {
			return c
		}
	}
	return nil
}

// Path follows dotted member names ("a.b.c"; "[2]" for elements) and returns the node or nil.
func (n *Node) Path(p string) *Node {
	for _, part := range strings.Split(p, ".") {
		if n == nil {
			return nil
		}
		if strings.HasPrefix(part, "[") {
			i, err := strconv.Atoi(strings.Trim(part, "[]"))
			if err != nil || i < 0 || i >= len(n.Children) {
				return nil
			}
			n = n.Children[i]
			continue
		}
		n = n.Child(part)
	}
	return n
}

// Float returns a leaf's number (0 if n is nil or not numeric).
func (n *Node) Float() float64 {
	if n == nil || !n.IsNum {
		return 0
	}
	return n.Num
}

// Uint returns a leaf's raw unsigned value (hashes and ids too), 0 if unknown.
func (n *Node) Uint() uint64 {
	if n == nil || n.Kind != KindLeaf {
		return 0
	}
	return n.Raw
}

// Resolver turns hashes into names; any field may be nil.
type Resolver struct {
	Hash64 func(uint64) string // stingray resource hashes (unit, material, ...)
	Hash32 func(uint32) string // thin hashes ([string] tagged fields)
}

// Decoder decodes instances of one build's tables.
type Decoder struct {
	TL  *Typelib
	Res Resolver
	// MaxArray caps the elements decoded per array (0 = 100000).
	MaxArray int
	guessed  map[uint32]map[int]bool // type -> member indexes whose names are guessed
}

// SetGuessed records which member names of which types are guesses (set by Names.Apply).
func (d *Decoder) SetGuessed(g map[uint32]map[int]bool) { d.guessed = g }

// DecodeInstance decodes an instance's root struct.
func (d *Decoder) DecodeInstance(in Instance) (*Node, error) {
	t := d.TL.Types[in.Type]
	if t == nil {
		return nil, fmt.Errorf("dltables: root type %08x not in typelib", in.Type)
	}
	if int(t.Size) > len(in.Data) {
		return nil, fmt.Errorf("dltables: %v: instance is %d bytes, type is %d", d.typeName(in.Type), len(in.Data), t.Size)
	}
	n := &Node{Name: d.typeName(in.Type), TypeName: d.typeName(in.Type), Kind: KindStruct}
	d.structInto(n, t, in.Data, 0, 0)
	return n, nil
}

// DecodeStruct decodes a struct of type typeHash at off in data (offsets in it are relative
// to the start of data).
func (d *Decoder) DecodeStruct(typeHash uint32, data []byte, off int) *Node {
	n := &Node{Name: d.typeName(typeHash), TypeName: d.typeName(typeHash), Kind: KindStruct}
	t := d.TL.Types[typeHash]
	if t == nil {
		n.Kind = KindLeaf
		n.Text = "(unknown type)"
		return n
	}
	d.structInto(n, t, data, off, 0)
	return n
}

func (d *Decoder) typeName(h uint32) string {
	if t := d.TL.Types[h]; t != nil && t.Name != "" {
		return t.Name
	}
	if e := d.TL.Enums[h]; e != nil && e.Name != "" {
		return e.Name
	}
	return fmt.Sprintf("%08x", h)
}

// MemberName returns m's name, or field_<offset> when unknown (field_<offset>_bit<n> for
// a bitfield flag: all flags of one word share the offset).
func MemberName(m *Member) string {
	if m.Name != "" {
		return m.Name
	}
	if m.Atom == AtomBitfield {
		return fmt.Sprintf("field_%x_bit%d", m.Offset, m.BitOffset)
	}
	return fmt.Sprintf("field_%x", m.Offset)
}

const maxDepth = 24

func (d *Decoder) structInto(n *Node, t *Type, data []byte, off int, depth int) {
	if depth > maxDepth || off < 0 || off+int(t.Size) > len(data) {
		n.Kind = KindLeaf
		n.Text = "(out of range)"
		return
	}
	members := t.Members
	pick := -1
	if t.IsUnion() && len(members) > 0 {
		sel := int64(binary.LittleEndian.Uint32(data[off+int(t.Size)-4:])) - int64(t.Hash) - 1
		if sel < 0 || sel >= int64(len(members)) {
			n.Kind = KindLeaf
			n.Text = "(unset)"
			return
		}
		pick = int(sel)
	}
	for i := range members {
		if pick >= 0 && i != pick {
			continue
		}
		m := &members[i]
		c := d.member(m, data, off, depth)
		c.Member = m
		c.NameGuessed = d.guessed[t.Hash][i]
		n.Children = append(n.Children, c)
	}
}

func (d *Decoder) member(m *Member, data []byte, base int, depth int) *Node {
	n := &Node{Name: MemberName(m)}
	off := base + int(m.Offset)
	switch m.Atom {
	case AtomPOD:
		d.value(n, m, data, off, depth)
	case AtomBitfield:
		n.TypeName = "bits"
		sz := m.Storage.Size()
		if off+sz > len(data) || sz == 0 {
			n.Text = "(out of range)"
			return n
		}
		v := readUint(data[off:], sz)
		v = v >> uint(m.BitOffset) & (1<<uint(m.Bits) - 1)
		n.Raw = v
		n.Num, n.IsNum = float64(v), true
		if m.Bits == 1 {
			n.Text = strconv.FormatBool(v != 0)
		} else {
			n.Text = strconv.FormatUint(v, 10)
		}
	case AtomInlineArray:
		n.Kind = KindArray
		esz := d.elemSize(m)
		count := m.ArrayLen
		if esz <= 0 || count <= 0 {
			break
		}
		for i := 0; i < count; i++ {
			c := &Node{Name: "[" + strconv.Itoa(i) + "]"}
			d.value(c, m, data, off+i*esz, depth+1)
			n.Children = append(n.Children, c)
		}
	case AtomArray:
		n.Kind = KindArray
		if off+16 > len(data) {
			n.Text = "(out of range)"
			return n
		}
		aoff := int64(binary.LittleEndian.Uint64(data[off:]))
		count := int(binary.LittleEndian.Uint32(data[off+8:])) // u32 count, 4 bytes padding
		esz := d.elemSize(m)
		max := d.MaxArray
		if max == 0 {
			max = 100000
		}
		if aoff < 0 || esz <= 0 || count <= 0 {
			break
		}
		if count > max || int(aoff)+count*esz > len(data) {
			n.Text = fmt.Sprintf("(%d elements not decoded)", count)
			break
		}
		for i := 0; i < count; i++ {
			c := &Node{Name: "[" + strconv.Itoa(i) + "]"}
			d.value(c, m, data, int(aoff)+i*esz, depth+1)
			n.Children = append(n.Children, c)
		}
	}
	return n
}

func (d *Decoder) elemSize(m *Member) int {
	if m.Storage == Struct {
		if t := d.TL.Types[m.TypeID]; t != nil {
			return int(t.Size)
		}
		return 0
	}
	return m.Storage.Size()
}

func readUint(b []byte, sz int) uint64 {
	switch sz {
	case 1:
		return uint64(b[0])
	case 2:
		return uint64(binary.LittleEndian.Uint16(b))
	case 4:
		return uint64(binary.LittleEndian.Uint32(b))
	case 8:
		return binary.LittleEndian.Uint64(b)
	}
	return 0
}

// Tag returns the [tag] at the start of a member comment ("material", "bool", "unit", ...).
func (m *Member) Tag() string {
	if m == nil || !strings.HasPrefix(m.Comment, "[") {
		return ""
	}
	if i := strings.IndexByte(m.Comment, ']'); i > 0 {
		return m.Comment[1:i]
	}
	return ""
}

func fmtFloat(f float64, bits int) string {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return strconv.FormatFloat(f, 'g', -1, bits)
	}
	return strconv.FormatFloat(f, 'g', -1, bits)
}

func (d *Decoder) value(n *Node, m *Member, data []byte, off int, depth int) {
	s := m.Storage
	if s == Struct {
		t := d.TL.Types[m.TypeID]
		n.TypeName = d.typeName(m.TypeID)
		n.Kind = KindStruct
		if t == nil {
			n.Kind = KindLeaf
			n.Text = "(unknown type)"
			return
		}
		d.structInto(n, t, data, off, depth+1)
		return
	}
	sz := s.Size()
	if off < 0 || off+sz > len(data) {
		n.Text = "(out of range)"
		return
	}
	n.TypeName = s.String()
	raw := readUint(data[off:], sz)
	n.Raw = raw
	tag := m.Tag()
	switch {
	case s == Float32:
		f := float64(math.Float32frombits(uint32(raw)))
		n.Num, n.IsNum, n.Text = f, true, fmtFloat(f, 32)
	case s == Float64:
		f := math.Float64frombits(raw)
		n.Num, n.IsNum, n.Text = f, true, fmtFloat(f, 64)
	case s.IsEnum():
		n.TypeName = d.typeName(m.TypeID)
		n.Num, n.IsNum = float64(raw), true
		if e := d.TL.Enums[m.TypeID]; e != nil {
			if name := e.ValueName(raw); name != "" {
				n.Text = name
				return
			}
			if e.Name != "" {
				n.Text = e.Name + "_#" + strconv.FormatUint(raw, 10)
				return
			}
		}
		n.Text = strconv.FormatUint(raw, 10)
	case s == String:
		p := int64(raw)
		if p < 0 || int(p) >= len(data) {
			n.Text = ""
			return
		}
		end := int(p)
		for end < len(data) && data[end] != 0 {
			end++
		}
		n.Text = string(data[p:end])
	case s == Pointer:
		p := int64(raw)
		if p < 0 {
			n.Text = "(null)"
			return
		}
		t := d.TL.Types[m.TypeID]
		if t == nil || depth > 4 {
			n.Text = fmt.Sprintf("-> %d", p)
			return
		}
		n.TypeName = d.typeName(m.TypeID)
		n.Kind = KindStruct
		d.structInto(n, t, data, int(p), depth+1)
	case tag == "bool":
		n.Num, n.IsNum, n.Text = float64(raw), true, strconv.FormatBool(raw != 0)
	case sz == 8 && (s == Uint64 || s == Int64) && (tag != "" || raw > 1<<40):
		// resource hashes
		n.Text = fmt.Sprintf("0x%016x", raw)
		if d.Res.Hash64 != nil && raw != 0 {
			if name := d.Res.Hash64(raw); name != "" {
				n.Text = name
			}
		}
	case sz == 4 && (tag == "string" || tag == "wwise"):
		n.Text = fmt.Sprintf("0x%08x", raw)
		if raw == 0 {
			n.Text = "0"
		} else if tag == "string" && d.Res.Hash32 != nil {
			if name := d.Res.Hash32(uint32(raw)); name != "" {
				n.Text = name
			}
		}
	case s == Int8 || s == Int16 || s == Int32 || s == Int64:
		v := int64(raw)
		switch sz {
		case 1:
			v = int64(int8(raw))
		case 2:
			v = int64(int16(raw))
		case 4:
			v = int64(int32(raw))
		}
		n.Num, n.IsNum, n.Text = float64(v), true, strconv.FormatInt(v, 10)
	default:
		n.Num, n.IsNum, n.Text = float64(raw), true, strconv.FormatUint(raw, 10)
	}
}
