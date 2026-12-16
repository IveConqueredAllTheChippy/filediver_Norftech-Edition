// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

// Package config reads Stingray's compiled config files (types config and render_config):
// the binary form of an SJSON tree.
//
// Layout (little endian, offsets from the start of the main data): the file starts with
// the root value as (type u32, value u32). A value is inline for nil (0), bool (1), integer
// (2, int32) and float (3, float32 bits); for string (4) it is the offset of a zero-ended
// UTF-8 string, for array (5) the offset of (element type u32, count u32, count values),
// for object (6) the offset of (count u32, count x (key string offset u32, type u32, value u32)).
// Arrays hold one element type. Object entries keep the file's order.
package config

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
)

// Value types.
const (
	TypeNil    = 0
	TypeBool   = 1
	TypeInt    = 2
	TypeFloat  = 3
	TypeString = 4
	TypeArray  = 5
	TypeObject = 6
)

// Member is one key of an object.
type Member struct {
	Key   string
	Value any
}

// Object is an object with its keys in file order. Values are nil, bool, int32,
// float32, string, []any or Object.
type Object []Member

// Get gives the value of a key.
func (o Object) Get(key string) (any, bool) {
	for _, m := range o {
		if m.Key == key {
			return m.Value, true
		}
	}
	return nil, false
}

// MarshalJSON writes the object with its keys in file order.
func (o Object) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, m := range o {
		if i > 0 {
			b.WriteByte(',')
		}
		k, _ := json.Marshal(m.Key)
		b.Write(k)
		b.WriteByte(':')
		v, err := marshalValue(m.Value)
		if err != nil {
			return nil, err
		}
		b.Write(v)
	}
	b.WriteByte('}')
	return b.Bytes(), nil
}

func marshalValue(v any) ([]byte, error) {
	switch v := v.(type) {
	case float32:
		f := float64(v)
		if math.IsInf(f, 0) || math.IsNaN(f) {
			return json.Marshal(strconv.FormatFloat(f, 'g', -1, 32))
		}
		return []byte(strconv.FormatFloat(f, 'g', -1, 32)), nil
	case []any:
		var b bytes.Buffer
		b.WriteByte('[')
		for i, e := range v {
			if i > 0 {
				b.WriteByte(',')
			}
			x, err := marshalValue(e)
			if err != nil {
				return nil, err
			}
			b.Write(x)
		}
		b.WriteByte(']')
		return b.Bytes(), nil
	default:
		return json.Marshal(v)
	}
}

// Marshal gives a value as JSON (floats as float32, keys in file order).
func Marshal(v any) ([]byte, error) { return marshalValue(v) }

// MarshalIndent gives a value as indented JSON.
func MarshalIndent(v any) ([]byte, error) {
	raw, err := marshalValue(v)
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	if err := json.Indent(&out, raw, "", "  "); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// ErrNotConfig is returned for data that does not read as a config tree.
var ErrNotConfig = errors.New("not a Stingray config tree")

const maxDepth = 256

type reader struct {
	b       []byte
	nodes   int
	strings map[uint32]string // by offset: many values can name one string
	strUse  int               // bytes of strings handed out, against a budget
}

// strBudget bounds the text a tree can give: values may name one long string many times,
// which a crafted file could use to blow up memory in the decoded tree and its JSON.
func (r *reader) strBudget() int { return 64*len(r.b) + 1<<20 }

func (r *reader) u32(off uint32) (uint32, error) {
	if uint64(off)+4 > uint64(len(r.b)) {
		return 0, fmt.Errorf("%w: offset %#x past the end", ErrNotConfig, off)
	}
	return binary.LittleEndian.Uint32(r.b[off:]), nil
}

func (r *reader) str(off uint32) (string, error) {
	if s, ok := r.strings[off]; ok {
		return r.use(s)
	}
	if uint64(off) >= uint64(len(r.b)) {
		return "", fmt.Errorf("%w: string offset %#x past the end", ErrNotConfig, off)
	}
	end := bytes.IndexByte(r.b[off:], 0)
	if end < 0 {
		return "", fmt.Errorf("%w: string at %#x has no end", ErrNotConfig, off)
	}
	s := string(r.b[off : int(off)+end])
	if r.strings == nil {
		r.strings = map[uint32]string{}
	}
	r.strings[off] = s
	return r.use(s)
}

func (r *reader) use(s string) (string, error) {
	r.strUse += len(s)
	if r.strUse > r.strBudget() {
		return "", fmt.Errorf("%w: too much text", ErrNotConfig)
	}
	return s, nil
}

func (r *reader) value(typ, v uint32, depth int) (any, error) {
	if depth > maxDepth {
		return nil, fmt.Errorf("%w: nested too deep", ErrNotConfig)
	}
	r.nodes++
	if r.nodes > len(r.b) { // every node takes at least a byte: a loop otherwise
		return nil, fmt.Errorf("%w: too many values", ErrNotConfig)
	}
	switch typ {
	case TypeNil:
		return nil, nil
	case TypeBool:
		if v > 1 {
			return nil, fmt.Errorf("%w: bool value %v", ErrNotConfig, v)
		}
		return v == 1, nil
	case TypeInt:
		return int32(v), nil
	case TypeFloat:
		return math.Float32frombits(v), nil
	case TypeString:
		return r.str(v)
	case TypeArray:
		et, err := r.u32(v)
		if err != nil {
			return nil, err
		}
		n, err := r.u32(v + 4)
		if err != nil {
			return nil, err
		}
		if uint64(v)+8+4*uint64(n) > uint64(len(r.b)) {
			return nil, fmt.Errorf("%w: array at %#x runs past the end", ErrNotConfig, v)
		}
		out := make([]any, 0, n)
		for i := uint32(0); i < n; i++ {
			e, err := r.value(et, binary.LittleEndian.Uint32(r.b[v+8+4*i:]), depth+1)
			if err != nil {
				return nil, err
			}
			out = append(out, e)
		}
		return out, nil
	case TypeObject:
		n, err := r.u32(v)
		if err != nil {
			return nil, err
		}
		if uint64(v)+4+12*uint64(n) > uint64(len(r.b)) {
			return nil, fmt.Errorf("%w: object at %#x runs past the end", ErrNotConfig, v)
		}
		out := make(Object, 0, n)
		for i := uint32(0); i < n; i++ {
			e := r.b[v+4+12*i:]
			key, err := r.str(binary.LittleEndian.Uint32(e))
			if err != nil {
				return nil, err
			}
			val, err := r.value(binary.LittleEndian.Uint32(e[4:]), binary.LittleEndian.Uint32(e[8:]), depth+1)
			if err != nil {
				return nil, fmt.Errorf("%v: %w", key, err)
			}
			out = append(out, Member{key, val})
		}
		return out, nil
	}
	return nil, fmt.Errorf("%w: unknown value type %v", ErrNotConfig, typ)
}

// Decode reads a compiled config file into nil, bool, int32, float32, string, []any or Object.
func Decode(b []byte) (any, error) {
	r := &reader{b: b}
	typ, err := r.u32(0)
	if err != nil {
		return nil, err
	}
	v, err := r.u32(4)
	if err != nil {
		return nil, err
	}
	if typ != TypeObject && typ != TypeArray {
		return nil, fmt.Errorf("%w: root is type %v", ErrNotConfig, typ)
	}
	return r.value(typ, v, 0)
}
