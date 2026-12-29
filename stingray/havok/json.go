// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package havok

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"strconv"
)

// WriteJSON writes every object with its field names. Objects something points to are
// listed one by one and named "#N" where they are used; arrays, text and nested records
// are written in place. Floats JSON has no form for (NaN, infinity) are written as text.
func (f *File) WriteJSON(w io.Writer) error {
	bw := bufio.NewWriterSize(w, 1<<16)
	j := jsonWriter{f: f, w: bw}
	j.raw("{\n  \"format\": \"Havok tagfile\",\n  \"sdk\": " + quote(f.SDK) + ",\n  \"objects\": {")
	first := true
	for i, it := range f.Items {
		if it.Type == 0 || !it.Pointer && !(first && i <= 1) {
			continue
		}
		if !first {
			j.raw(",")
		}
		first = false
		j.raw("\n    " + quote("#"+strconv.Itoa(i)) + ": {\"class\": " + quote(f.TypeName(it.Type)) + ", \"data\": ")
		j.value(Ref{f, it.Type, it.Offset}, 0)
		j.raw("}")
	}
	j.raw("\n  }\n}\n")
	if j.err != nil {
		return j.err
	}
	return bw.Flush()
}

type jsonWriter struct {
	f   *File
	w   *bufio.Writer
	n   int // values written
	err error
}

func (j *jsonWriter) raw(s string) {
	if j.err == nil {
		_, j.err = j.w.WriteString(s)
	}
}

func quote(s string) string {
	b, err := json.Marshal(s)
	if err != nil {
		return `""`
	}
	return string(b)
}

func jsonFloat(v float64, bits int) string {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return quote(fmt.Sprint(v))
	}
	return strconv.FormatFloat(v, 'g', -1, bits)
}

func (j *jsonWriter) value(r Ref, depth int) {
	// Real files stay far below this; a broken type table could ask for endless values.
	const maxValues = 100_000_000
	if j.n++; j.n > maxValues && j.err == nil {
		j.err = errors.New("too many values for one file")
	}
	if j.err != nil {
		return
	}
	if depth > 32 {
		j.raw(`"nested too deep"`)
		return
	}
	k, fixed := j.f.KindOf(r.Type)
	size := j.f.SizeOf(r.Type)
	switch k {
	case KindBool, KindInt, KindFloat:
		b, err := r.bytes(size)
		if err != nil {
			j.fail(err)
			return
		}
		j.raw(j.number(k, r.Type, b))
	case KindString:
		a, err := r.Array()
		if err != nil {
			j.fail(err)
			return
		}
		if a.Count == 0 {
			j.raw("null")
			return
		}
		s := a.Bytes()
		for i, c := range s {
			if c == 0 {
				s = s[:i]
				break
			}
		}
		j.raw(quote(string(s)))
	case KindPointer:
		_, i, ok, err := r.Deref()
		switch {
		case err != nil:
			j.fail(err)
		case !ok:
			j.raw("null")
		default:
			j.raw(quote("#" + strconv.Itoa(i)))
		}
	case KindRecord:
		j.raw("{")
		for i, m := range j.f.Members(r.Type) {
			if i > 0 {
				j.raw(", ")
			}
			j.raw(quote(m.Name) + ": ")
			j.value(Ref{j.f, m.Type, r.Offset + m.Offset}, depth+1)
		}
		j.raw("}")
	case KindArray:
		var a Array
		if fixed {
			sub := j.f.subType(r.Type)
			a = Array{Ref: Ref{j.f, sub, r.Offset}, Count: int(j.f.format(r.Type) >> 8), Stride: j.f.SizeOf(sub)}
			if _, err := r.bytes(a.Count * a.Stride); err != nil {
				j.fail(err)
				return
			}
		} else {
			var err error
			if a, err = r.Array(); err != nil {
				j.fail(err)
				return
			}
		}
		if a.Stride == 0 {
			a.Count = 0
		}
		j.raw("[")
		for i := range a.Count {
			if i > 0 {
				j.raw(", ")
			}
			j.value(a.At(i), depth+1)
		}
		j.raw("]")
	default: // void and opaque types hold nothing that can be read
		j.raw("null")
	}
}

// fail writes a value that could not be read as text, so the file stays whole.
func (j *jsonWriter) fail(err error) { j.raw(quote("unreadable: " + err.Error())) }

func (j *jsonWriter) number(k Kind, t int, b []byte) string {
	var u uint64
	switch len(b) {
	case 1:
		u = uint64(b[0])
	case 2:
		u = uint64(binary.LittleEndian.Uint16(b))
	case 4:
		u = uint64(binary.LittleEndian.Uint32(b))
	case 8:
		u = binary.LittleEndian.Uint64(b)
	default:
		return "null"
	}
	switch k {
	case KindBool:
		return strconv.FormatBool(u != 0)
	case KindFloat:
		switch len(b) {
		case 2:
			// hkHalf16 is the top half of a 4-byte float
			return jsonFloat(float64(math.Float32frombits(uint32(u)<<16)), 32)
		case 4:
			return jsonFloat(float64(math.Float32frombits(uint32(u))), 32)
		case 8:
			return jsonFloat(math.Float64frombits(u), 64)
		}
		return "null"
	}
	if j.f.format(t)&0x200 != 0 { // signed
		shift := 64 - 8*len(b)
		return strconv.FormatInt(int64(u<<shift)>>shift, 10)
	}
	return strconv.FormatUint(u, 10)
}

// Text gives a value as short text: strings and numbers plain, everything else as JSON.
func (r Ref) Text() string {
	var b bytes.Buffer
	j := jsonWriter{f: r.F, w: bufio.NewWriter(&b)}
	j.value(r, 0)
	j.w.Flush()
	var s string
	if json.Unmarshal(b.Bytes(), &s) == nil {
		return s
	}
	return b.String()
}
