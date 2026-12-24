// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

// Package hd1 turns the resources of the first Helldivers game (2015, Bitsquid
// engine) into the layouts Helldivers 2 uses, so the rest of Filediver can show
// and export them with the code it already has.
//
// Importing the package registers it with package stingray: files read from a
// Helldivers 1 data directory are converted on the fly. Types that need no
// conversion, or that have no counterpart, are returned as they are.
// [stingray.DataDir.ReadRaw] always returns the original bytes.
package hd1

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"

	"github.com/xypwn/filediver/stingray"
)

func init() {
	stingray.ConvertHD1 = Convert
}

var (
	typeAnimation    = stingray.Sum("animation")
	typeBones        = stingray.Sum("bones")
	typeMaterial     = stingray.Sum("material")
	typeStateMachine = stingray.Sum("state_machine")
	typeStrings      = stingray.Sum("strings")
	typeLevel        = stingray.Sum("level")
	typePackage      = stingray.Sum("package")
	typeShadingEnv   = stingray.Sum("shading_environment")
	typeTexture      = stingray.Sum("texture")
	typeUnit         = stingray.Sum("unit")
)

// Convert returns the contents of a Helldivers 1 file in Helldivers 2's layout.
func Convert(d *stingray.DataDir, id stingray.FileID, typ stingray.DataType, raw []byte) (res []byte, err error) {
	defer func() {
		if err != nil {
			err = fmt.Errorf("converting Helldivers 1 %v: %w", typeName(id.Type), err)
		}
	}()
	name, part := id.Name, stingray.HD1Part{}
	if d != nil {
		if p, ok := d.HD1Parts[id]; ok {
			name, part = p.File, p
		}
	}
	switch id.Type {
	case typeUnit:
		main, gpu, err := convertUnit(d, name, raw)
		if typ == stingray.DataGPU {
			return gpu, err
		}
		return main, err
	case typeMaterial:
		return convertMaterial(raw, part.Index)
	case typeTexture:
		return convertTexture(raw)
	case typeAnimation:
		use := clipUses(d)[name]
		var rest []boneRest
		if use.avatar {
			rest = avatarRest(d)
		}
		return convertAnimation(raw, use.additive, rest)
	case typeStateMachine:
		return convertStateMachine(raw)
	case typeBones:
		return convertBones(raw)
	case typeStrings:
		return convertStrings(raw, part.Properties)
	case typeLevel:
		return convertLevel(d, name, raw)
	case typePackage:
		return convertPackage(raw)
	case typeShadingEnv:
		return convertShadingEnvironment(raw)
	}
	return raw, nil
}

func typeName(h stingray.Hash) string {
	for _, name := range []string{"unit", "material", "texture", "animation", "state_machine", "bones", "strings",
		"level", "package", "shading_environment"} {
		if stingray.Sum(name) == h {
			return name
		}
	}
	return h.String()
}

var errTruncated = errors.New("unexpected end of file")

// reader reads little endian values. The first failed read sets err, after
// which all reads return zero values.
type reader struct {
	b   []byte
	pos int
	err error
}

func (r *reader) bytes(n int) []byte {
	if r.err != nil || n < 0 || n > len(r.b)-r.pos {
		if r.err == nil {
			r.err = fmt.Errorf("%w: %v bytes at %#x", errTruncated, n, r.pos)
		}
		return nil
	}
	b := r.b[r.pos : r.pos+n]
	r.pos += n
	return b
}

func (r *reader) u8() uint8 {
	if b := r.bytes(1); b != nil {
		return b[0]
	}
	return 0
}

func (r *reader) u16() uint16 {
	if b := r.bytes(2); b != nil {
		return binary.LittleEndian.Uint16(b)
	}
	return 0
}

func (r *reader) u32() uint32 {
	if b := r.bytes(4); b != nil {
		return binary.LittleEndian.Uint32(b)
	}
	return 0
}

func (r *reader) u64() uint64 {
	if b := r.bytes(8); b != nil {
		return binary.LittleEndian.Uint64(b)
	}
	return 0
}

func (r *reader) f32() float32            { return math.Float32frombits(r.u32()) }
func (r *reader) thin() stingray.ThinHash { return stingray.ThinHash{Value: r.u32()} }

// count reads the length of a list whose items take at least minSize bytes each.
func (r *reader) count(minSize int) int {
	n := r.u32()
	if r.err == nil && uint64(n)*uint64(minSize) > uint64(len(r.b)-r.pos) {
		r.err = fmt.Errorf("%w: list of %v at %#x", errTruncated, n, r.pos-4)
	}
	if r.err != nil {
		return 0
	}
	return int(n)
}

func (r *reader) u32s() []uint32 {
	n := r.count(4)
	res := make([]uint32, n)
	for i := range res {
		res[i] = r.u32()
	}
	return res
}

// writer builds little endian data.
type writer struct{ b []byte }

func (w *writer) len() uint32 { return uint32(len(w.b)) }

func (w *writer) u32(vs ...uint32) {
	for _, v := range vs {
		w.b = binary.LittleEndian.AppendUint32(w.b, v)
	}
}

func (w *writer) u16(v uint16)  { w.b = binary.LittleEndian.AppendUint16(w.b, v) }
func (w *writer) u64(v uint64)  { w.b = binary.LittleEndian.AppendUint64(w.b, v) }
func (w *writer) f32(v float32) { w.u32(math.Float32bits(v)) }

// put appends a value of fixed size.
func (w *writer) put(v any) {
	b, err := binary.Append(w.b, binary.LittleEndian, v)
	if err != nil {
		panic(err) // not a fixed size type
	}
	w.b = b
}

func (w *writer) align(n int) {
	for len(w.b)%n != 0 {
		w.b = append(w.b, 0)
	}
}

// reserve appends n 32-bit values to be filled in with set.
func (w *writer) reserve(n int) uint32 {
	pos := w.len()
	w.b = append(w.b, make([]byte, 4*n)...)
	return pos
}

func (w *writer) set(pos, v uint32) { binary.LittleEndian.PutUint32(w.b[pos:], v) }
