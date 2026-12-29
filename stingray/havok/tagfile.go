// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

// Package havok reads Havok binary tagfiles ("TAG0"), the format of the Havok data inside
// physics, ragdoll_profile, ik_skeleton and cloth files. A tagfile carries its own type
// table, so every object in it can be read by name without the Havok SDK.
package havok

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"strings"
)

// Kind is the basic form of a type's data.
type Kind uint8

const (
	KindVoid Kind = iota
	KindOpaque
	KindBool
	KindString
	KindInt
	KindFloat
	KindPointer
	KindRecord
	KindArray // a growing array, or with the inline bit a fixed one
)

const inlineArray = 0x20 // format bit: the elements sit in place

// Member is one named field of a record type.
type Member struct {
	Name   string
	Flags  uint32
	Offset int
	Type   int
}

// Type is one entry of the file's type table.
type Type struct {
	Name     string
	Template []TemplateArg
	Parent   int
	Format   uint32
	Sub      int
	Version  uint32
	Size     int
	Align    int
	Members  []Member

	hasFormat bool
	hasBody   bool
}

// TemplateArg is a template parameter: a type when Name starts with "t", else a number.
type TemplateArg struct {
	Name  string
	Value int
}

// Item is one object (or array of objects) in the data section.
type Item struct {
	Type    int
	Pointer bool // a single object something points to; otherwise an array
	Offset  int  // in the buffer the file was opened from
	Count   int
}

// File is an opened tagfile. Item 0 is always empty (the null pointer).
type File struct {
	SDK   string // SDK version, e.g. "20190100"
	Types []Type // index 0 is unused
	Items []Item

	buf     []byte
	dataEnd int
}

var errShort = errors.New("tagfile ends too early")

type section struct{ start, end int }

// Size gives the byte length of the tagfile that starts b, or 0 when b does not start one.
func Size(b []byte) int {
	if len(b) < 8 || string(b[4:8]) != "TAG0" {
		return 0
	}
	n := int(binary.BigEndian.Uint32(b) & 0x3fffffff)
	if n < 8 || n > len(b) {
		return 0
	}
	return n
}

// Find gives the offset of every tagfile in b.
func Find(b []byte) []int {
	var out []int
	for pos := 4; ; {
		i := bytes.Index(b[min(pos, len(b)):], []byte("TAG0"))
		if i < 0 {
			return out
		}
		at := pos + i - 4
		if n := Size(b[at:]); n > 0 {
			out = append(out, at)
			pos = at + n + 4
			continue
		}
		pos += i + 4
	}
}

// Open reads the sections, types and items of the tagfile that starts at off in b. Item
// offsets count from the start of b.
func Open(b []byte, off int) (f *File, err error) {
	defer func() {
		if p := recover(); p != nil {
			f, err = nil, fmt.Errorf("broken tagfile: %v", p)
		}
	}()
	if off < 0 || off >= len(b) {
		return nil, errShort
	}
	size := Size(b[off:])
	if size == 0 {
		return nil, errors.New("no TAG0 tagfile here")
	}
	f = &File{buf: b}
	secs := map[string]section{}
	if err := walkSections(b, off+8, off+size, secs, 0); err != nil {
		return nil, err
	}
	if s, ok := secs["SDKV"]; ok {
		f.SDK = strings.TrimRight(string(b[s.start:s.end]), "\x00")
	}
	data, ok := secs["DATA"]
	if !ok {
		return nil, errors.New("tagfile without data")
	}
	f.dataEnd = data.end
	if err := f.readTypes(secs); err != nil {
		return nil, err
	}
	if s, ok := secs["ITEM"]; ok {
		for p := s.start; p+12 <= s.end; p += 12 {
			w := binary.LittleEndian.Uint32(b[p:])
			it := Item{
				Type:    int(w & 0xffffff),
				Pointer: w>>24&0x10 != 0,
				Offset:  data.start + int(binary.LittleEndian.Uint32(b[p+4:])),
				Count:   int(binary.LittleEndian.Uint32(b[p+8:])),
			}
			if it.Type >= len(f.Types) {
				return nil, fmt.Errorf("item %v has unknown type %v", len(f.Items), it.Type)
			}
			if it.Type != 0 && (it.Offset > data.end || it.Count < 0 || it.Count > data.end-it.Offset && f.SizeOf(it.Type) > 0) {
				return nil, fmt.Errorf("item %v lies outside the data", len(f.Items))
			}
			f.Items = append(f.Items, it)
		}
	}
	return f, nil
}

func walkSections(b []byte, pos, end int, out map[string]section, depth int) error {
	for pos+8 <= end {
		h := binary.BigEndian.Uint32(b[pos:])
		n := int(h & 0x3fffffff)
		if n < 8 || pos+n > end {
			return fmt.Errorf("section at 0x%x does not fit", pos)
		}
		tag := string(b[pos+4 : pos+8])
		if _, seen := out[tag]; !seen {
			out[tag] = section{pos + 8, pos + n}
		}
		if h>>30 == 0 && depth < 8 { // holds further sections
			if err := walkSections(b, pos+8, pos+n, out, depth+1); err != nil {
				return err
			}
		}
		pos += n
	}
	return nil
}

// packed reads Havok's variable-length integers.
type packed struct {
	b   []byte
	pos int
}

func (p *packed) next() int {
	x := p.b[p.pos]
	var n int // extra bytes
	var v uint64
	switch {
	case x < 0x80:
		n, v = 0, uint64(x)
	case x < 0xc0:
		n, v = 1, uint64(x&0x3f)
	case x < 0xe0:
		n, v = 2, uint64(x&0x1f)
	case x < 0xe8:
		n, v = 3, uint64(x&7)
	case x < 0xf0:
		n, v = 4, uint64(x&7)
	case x < 0xf8:
		n, v = 7, uint64(x&7)
	default:
		n, v = 8, 0
	}
	for i := 1; i <= n; i++ {
		v = v<<8 | uint64(p.b[p.pos+i])
	}
	p.pos += n + 1
	return int(v)
}

func splitStrings(b []byte) []string { return strings.Split(string(b), "\x00") }

func (f *File) readTypes(secs map[string]section) error {
	f.Types = []Type{{}}
	tna, ok := secs["TNA1"]
	if !ok {
		return errors.New("tagfile without its own type table")
	}
	names := splitStrings(f.buf[secs["TST1"].start:secs["TST1"].end])
	fields := splitStrings(f.buf[secs["FST1"].start:secs["FST1"].end])
	p := packed{f.buf[:tna.end], tna.start}
	count := p.next()
	if count < 1 || count > 1<<20 {
		return fmt.Errorf("%v types", count)
	}
	for range count - 1 {
		t := Type{Name: names[p.next()]}
		for range p.next() {
			t.Template = append(t.Template, TemplateArg{Name: names[p.next()], Value: p.next()})
		}
		f.Types = append(f.Types, t)
	}
	body, ok := secs["TBDY"]
	if !ok {
		return errors.New("tagfile without type bodies")
	}
	p = packed{f.buf[:body.end], body.start}
	for p.pos < body.end {
		id := p.next()
		if id == 0 {
			continue
		}
		t := &f.Types[id]
		t.hasBody = true
		t.Parent = p.next()
		opt := p.next()
		if opt&0x01 != 0 {
			t.Format, t.hasFormat = uint32(p.next()), true
		}
		if opt&0x02 != 0 {
			t.Sub = p.next()
		}
		if opt&0x04 != 0 {
			t.Version = uint32(p.next())
		}
		if opt&0x08 != 0 {
			t.Size, t.Align = p.next(), p.next()
		}
		if opt&0x10 != 0 {
			p.next() // type flags
		}
		if opt&0x20 != 0 {
			for range p.next() {
				m := Member{Name: fields[p.next()], Flags: uint32(p.next())}
				if m.Flags&0x80 != 0 {
					p.next()
				}
				m.Offset, m.Type = p.next(), p.next()
				t.Members = append(t.Members, m)
			}
		}
		if opt&0x40 != 0 {
			for range p.next() {
				p.next()
				p.next()
			}
		}
		if opt&0x80 != 0 {
			p.next()
		}
	}
	// Every type number must exist and no parent chain may loop: everything below walks them.
	known := func(t int) bool { return t >= 0 && t < len(f.Types) }
	for i := range f.Types {
		t := &f.Types[i]
		ok := known(t.Parent) && known(t.Sub) && t.Size >= 0
		for _, m := range t.Members {
			ok = ok && known(m.Type) && m.Offset >= 0
		}
		if !ok {
			return fmt.Errorf("type %v refers to types that do not exist", i)
		}
	}
	for i := range f.Types {
		n := 0
		for t := i; t != 0; t = f.Types[t].Parent {
			if n > 64 {
				return errors.New("type table loops")
			}
			n++
		}
	}
	return nil
}

func (f *File) inherit(t int, has func(*Type) bool) *Type {
	for ; t != 0; t = f.Types[t].Parent {
		if has(&f.Types[t]) {
			return &f.Types[t]
		}
	}
	return &f.Types[0]
}

// SizeOf gives a type's byte size.
func (f *File) SizeOf(t int) int { return f.inherit(t, func(t *Type) bool { return t.Size != 0 }).Size }

func (f *File) format(t int) uint32 {
	return f.inherit(t, func(t *Type) bool { return t.hasFormat }).Format
}

func (f *File) subType(t int) int {
	return f.inherit(t, func(t *Type) bool { return t.Sub != 0 }).Sub
}

// KindOf gives the basic form of a type's data; fixed tells arrays stored in place.
func (f *File) KindOf(t int) (k Kind, fixed bool) {
	v := f.format(t)
	return Kind(v & 0x1f), v&inlineArray != 0
}

// Members lists a record's fields, inherited ones first.
func (f *File) Members(t int) []Member {
	ty := &f.Types[t]
	if ty.Parent == 0 {
		return ty.Members
	}
	return append(append([]Member(nil), f.Members(ty.Parent)...), ty.Members...)
}

// TypeName writes a type with its template arguments.
func (f *File) TypeName(t int) string { return f.typeName(t, 0) }

func (f *File) typeName(t, depth int) string {
	if t <= 0 || t >= len(f.Types) {
		return "void"
	}
	ty := &f.Types[t]
	if len(ty.Template) == 0 || depth > 8 {
		return ty.Name
	}
	args := make([]string, len(ty.Template))
	for i, a := range ty.Template {
		if strings.HasPrefix(a.Name, "t") && a.Value != 0 {
			args[i] = f.typeName(a.Value, depth+1)
		} else {
			args[i] = fmt.Sprint(a.Value)
		}
	}
	return ty.Name + "<" + strings.Join(args, ",") + ">"
}

// Is tells whether t is the named class or inherits from it.
func (f *File) Is(t int, name string) bool {
	for ; t != 0; t = f.Types[t].Parent {
		if f.Types[t].Name == name {
			return true
		}
	}
	return false
}

// Ref is a place in the data with its type.
type Ref struct {
	F      *File
	Type   int
	Offset int
}

// Root gives the first object, which owns the rest.
func (f *File) Root() (Ref, bool) {
	for _, it := range f.Items {
		if it.Type != 0 {
			return Ref{f, it.Type, it.Offset}, true
		}
	}
	return Ref{}, false
}

// Field steps into a named member of a record.
func (r Ref) Field(name string) (Ref, error) {
	for t := r.Type; t != 0; t = r.F.Types[t].Parent {
		for _, m := range r.F.Types[t].Members {
			if m.Name == name {
				return Ref{r.F, m.Type, r.Offset + m.Offset}, nil
			}
		}
	}
	return Ref{}, fmt.Errorf("%v has no field %v", r.F.TypeName(r.Type), name)
}

func (r Ref) bytes(n int) ([]byte, error) {
	if r.Offset < 0 || n < 0 || r.Offset+n > r.F.dataEnd {
		return nil, errShort
	}
	return r.F.buf[r.Offset : r.Offset+n], nil
}

// ItemIndex reads a pointer or array header: the item it stands for, 0 = none.
func (r Ref) ItemIndex() (int, error) {
	b, err := r.bytes(4)
	if err != nil {
		return 0, err
	}
	i := int(binary.LittleEndian.Uint32(b))
	if i >= len(r.F.Items) {
		return 0, fmt.Errorf("item %v of %v", i, len(r.F.Items))
	}
	return i, nil
}

// Deref follows a pointer. ok is false for a null pointer.
func (r Ref) Deref() (to Ref, index int, ok bool, err error) {
	i, err := r.ItemIndex()
	if err != nil || i == 0 || r.F.Items[i].Type == 0 {
		return Ref{}, 0, false, err
	}
	it := r.F.Items[i]
	return Ref{r.F, it.Type, it.Offset}, i, true, nil
}

// Array is the contents of a growing array.
type Array struct {
	Ref
	Count, Stride int
}

// At gives element i.
func (a Array) At(i int) Ref { return Ref{a.F, a.Type, a.Offset + i*a.Stride} }

// Bytes gives all elements' bytes.
func (a Array) Bytes() []byte {
	if a.Count == 0 { // also a null array, which has no file
		return nil
	}
	return a.F.buf[a.Offset : a.Offset+a.Count*a.Stride]
}

// Array reads an array field.
func (r Ref) Array() (Array, error) {
	to, i, ok, err := r.Deref()
	if err != nil || !ok {
		return Array{}, err
	}
	a := Array{Ref: to, Count: r.F.Items[i].Count, Stride: r.F.SizeOf(to.Type)}
	if _, err := to.bytes(a.Count * a.Stride); err != nil {
		return Array{}, err
	}
	return a, nil
}

// ArrayField is Field followed by Array.
func (r Ref) ArrayField(name string) (Array, error) {
	x, err := r.Field(name)
	if err != nil {
		return Array{}, err
	}
	return x.Array()
}

// U32 reads a 4-byte whole number.
func (r Ref) U32() (uint32, error) {
	b, err := r.bytes(4)
	if err != nil {
		return 0, err
	}
	return binary.LittleEndian.Uint32(b), nil
}

// Floats reads n 4-byte floats.
func (r Ref) Floats(n int) ([]float32, error) {
	b, err := r.bytes(4 * n)
	if err != nil {
		return nil, err
	}
	out := make([]float32, n)
	for i := range out {
		out[i] = math.Float32frombits(binary.LittleEndian.Uint32(b[4*i:]))
	}
	return out, nil
}
