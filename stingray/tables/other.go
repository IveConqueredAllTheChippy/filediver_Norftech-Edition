// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package tables

import (
	"fmt"
	"math"
	"strings"

	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/havok"
)

// levelTags reads "geleta" files (generated level tags): every placed object that matters to
// the level generator, by level stamp and by prefab, and which prefabs a level uses.
//
//	u32 7, u32 rows, rows x 68 bytes
//	u32 slots, slots x 64: level   {.., name at 0x20, rows first+count at 0x28, extra 0x30, prefabs 0x38}
//	u32 slots, slots x 56: prefab  {.., name at 0x20, rows first+count at 0x28, linked 0x30}
//	u32 slots, slots x 16; u32 n, n x u64 (extra); u32 n, n x u64 (prefabs)
func levelTags(d data, names Names) ([]Table, error) {
	if d.u32(0) != 7 {
		return nil, ErrLayout
	}
	const rowSize = 68
	n := int(d.u32(4))
	rows := d.list(8, n, rowSize)
	o := 8 + len(rows)
	next := func(size int) data {
		l := d.list(o+4, int(d.u32(o)), size)
		o += 4 + len(l)
		return l
	}
	levels, prefabs, links, _, used := next(64), next(56), next(16), next(8), next(8)
	if o != len(d) {
		return nil, ErrLayout
	}
	type owner struct {
		first, count int
		name         uint64
		kind         string
	}
	owners := make([]owner, n) // per row
	var uses []owner
	add := func(m data, size int, kind string) {
		for s := 0; s < len(m); s += size {
			name := m.u64(s + 0x20)
			if name == 0 {
				continue
			}
			ow := owner{int(m.u32(s + 0x28)), int(m.u32(s + 0x2c)), name, kind}
			for i := range ow.count {
				owners[ow.first+i] = ow
			}
			if size == 64 {
				if u := (owner{int(m.u32(s + 0x38)), int(m.u32(s + 0x3c)), name, kind}); u.count > 0 {
					uses = append(uses, u)
				}
			}
		}
	}
	add(levels, 64, "level")
	add(prefabs, 56, "prefab")
	total := 0
	starts := make([]int, len(uses))
	for i, u := range uses {
		used.list(8*u.first, u.count, 8)
		starts[i] = total
		total += u.count
	}
	findUse := func(i int) int {
		lo, hi := 0, len(starts)
		for hi-lo > 1 {
			if m := (lo + hi) / 2; starts[m] <= i {
				lo = m
			} else {
				hi = m
			}
		}
		return lo
	}
	_ = links
	return []Table{
		{"tags", "Tagged objects of every level stamp and prefab",
			[]string{"in", "kind", "object", "flags", "layer", "unit", "id", "marker", "a", "b", "c", "part"}, n, func(i int) []string {
				r := rows[rowSize*i:]
				ow := owners[i]
				return []string{names.hash(ow.name), ow.kind, itoa(r.u16(0)), fmt.Sprintf("0x%x", r.u16(2)), names.thin(r.u32(8)), names.thin(r.u32(12)),
					nonzero(r.u32(16)), names.thin(r.u32(20)), nonzero(r.u32(28)), names.thin(r.u32(32)), nonzero(r.u32(44)), names.thin(r.u32(56))}
			}},
		{"prefabs", "The tagged prefabs each level stamp uses", []string{"level", "prefab"}, total, func(i int) []string {
			u := uses[findUse(i)]
			return []string{names.hash(u.name), names.hash(used.u64(8 * (u.first + i - starts[findUse(i)])))}
		}},
	}, nil
}

// wwiseProperties reads the custom settings of sound events: count, the event ids, then 64
// bytes per event. An event can point to up to 12 others.
func wwiseProperties(d data, names Names) ([]Table, error) {
	n := int(d.u32(0))
	if n > len(d)/68 || 4+68*n > len(d) || len(d)-4-68*n > 8 {
		return nil, ErrLayout
	}
	ids, rows := d.list(4, n, 4), d.list(4+4*n, n, 64)
	const none, noName = 0xffffffff, 0x811c9dc5 // no event, and Wwise's hash of an empty name
	return []Table{{"events", "Custom settings of Wwise sound events", []string{"event", "event (hex)", "value a", "value b", "group", "flags", "linked events"}, n,
		func(i int) []string {
			r := rows[64*i:]
			var linked []string
			for k := range 12 {
				if v := r.u32(16 + 4*k); v != none {
					linked = append(linked, itoa(v))
				}
			}
			group := ""
			if v := r.u32(8); v != noName {
				group = hex32(v)
			}
			return []string{itoa(ids.u32(4 * i)), hex32(ids.u32(4 * i)), ftoa(r.f32(0)), ftoa(r.f32(4)), group, fmt.Sprintf("0x%x", r.u32(12)), strings.Join(linked, " ")}
		}}}, nil
}

// networkConfig reads the value types of the network description: how many bits a value of
// each type takes and its range, then the objects and calls that use them.
func networkConfig(d data, names Names) ([]Table, error) {
	const size = 24
	for _, h := range []int{0x16, 0x1e} { // the live build has a hash before the counts
		if len(d) < h {
			break
		}
		n := int(d.u16(h - 4))
		if n == 0 || n > (len(d)-h)/size || d.u16(h-6) != 4 {
			continue
		}
		rows := d.list(h, n, size)
		good := true
		for i := range n {
			good = good && rows.u32(size*i+4) == math.MaxUint32>>1-0x800000 // float32 max
		}
		if !good {
			continue
		}
		kinds := map[byte]string{0: "yes/no", 1: "whole number", 2: "number", 3: "position", 4: "rotation", 9: "64-bit id", 10: "list", 11: "direction"}
		typeName := func(t uint32) string {
			if int(t) < n {
				return names.thin(rows.u32(size*int(t) + 8))
			}
			return "type " + itoa(t)
		}
		types := Table{"types", "Value types and how the game packs them", []string{"type", "kind", "bits", "flags", "step", "min", "max"}, n, func(i int) []string {
			r := rows[size*i:]
			out := []string{names.thin(r.u32(8)), kinds[r[0]], itoa(r[1]), nonzero(uint32(r.u16(2))), "", "", ""}
			if out[1] == "" {
				out[1] = "kind " + itoa(r[0])
			}
			switch r[0] {
			case 2, 3, 4, 11:
				out[4], out[5], out[6] = ftoa(r.f32(12)), ftoa(r.f32(16)), ftoa(r.f32(20))
			case 10:
				out[1] = "list of " + typeName(r.u32(16))
				out[6] = itoa(r.u32(20))
			}
			return out
		}}
		return append([]Table{types}, networkUses(d, h+size*n, h == 0x16, names, typeName)...), nil
	}
	return nil, ErrLayout
}

// networkUses reads the objects and calls after the value types. Older builds also hold the
// object names as text.
func networkUses(d data, o int, old bool, names Names, typeName func(uint32) string) []Table {
	next := func() int { v := int(d.u32(o)); o += 4; return v }
	block := func(size int) data { n := next(); r := d.list(o, n, size); o += len(r); return r }
	text := map[uint32]string{}
	if old {
		block(2) // text positions, they overflow
		for _, s := range strings.Split(string(block(1)), "\x00") {
			text[stingray.Sum(s).Thin().Value] = s
		}
	} else {
		block(4)
		block(1)
	}
	block(1)
	thin := func(h uint32) string {
		if s := text[h]; s != "" {
			return s
		}
		return names.thin(h)
	}
	var objects, calls [][]string
	for range next() {
		name := thin(d.u32(o))
		o += 20
		types := block(4)
		fields := block(4)
		o += 4
		for i := 0; i < len(types); i += 4 {
			field := ""
			if i < len(fields) {
				field = thin(fields.u32(i))
			}
			objects = append(objects, []string{name, field, typeName(types.u32(i))})
		}
		if len(types) == 0 {
			objects = append(objects, []string{name, "", ""})
		}
	}
	for range next() {
		name, _, _ := strings.Cut(string(d[o+10:o+74]), "\x00")
		o += 74
		var args []string
		types := block(4)
		for i := 0; i < len(types); i += 4 {
			args = append(args, typeName(types.u32(i)))
		}
		calls = append(calls, []string{name, strings.Join(args, ", ")})
	}
	if o != len(d) {
		panic("unknown data at the end")
	}
	rows := func(r [][]string) func(int) []string { return func(i int) []string { return r[i] } }
	return []Table{
		{"objects", "Kinds of objects and their fields", []string{"object", "field", "type"}, len(objects), rows(objects)},
		{"calls", "Calls and the types of their values", []string{"call", "values"}, len(calls), rows(calls)},
	}
}

// physicsProperties reads the game-wide surface materials and motion presets.
func physicsProperties(d data, _ Names) ([]Table, error) {
	var out []Table
	for _, o := range havok.Find(d) {
		f, err := havok.Open(d, o)
		if err != nil {
			return out, err
		}
		root, ok := f.Root()
		if !ok {
			continue
		}
		list, err := root.Array()
		if err != nil || list.Count == 0 {
			continue
		}
		t := Table{N: list.Count}
		var fields []string
		switch {
		case f.Is(list.Type, "hknpMaterial"):
			t.Name, t.Title = "surfaces", "Surface materials: grip, bounce and how two surfaces combine"
			fields = []string{"name", "dynamicFriction", "staticFriction", "restitution", "frictionCombinePolicy", "restitutionCombinePolicy",
				"weldingTolerance", "maxContactImpulse", "fractionOfClippedImpulseToApply", "massChangerCategory", "massChangerHeavyObjectFactor",
				"softContactForceFactor", "softContactDampFactor"}
			t.Columns = []string{"surface", "sliding friction", "resting friction", "bounce", "friction rule", "bounce rule",
				"welding tolerance", "max contact impulse", "clipped impulse part", "mass changer", "heavy object factor", "soft force", "soft damping"}
		case f.Is(list.Type, "hknpMotionProperties"):
			t.Name, t.Title = "motion", "Motion presets: gravity, top speeds and damping"
			fields = []string{"", "gravityFactor", "timeFactor", "maxLinearSpeed", "maxAngularSpeed", "linearDamping", "angularDamping",
				"solverStabilizationSpeedThreshold", "solverStabilizationSpeedReduction"}
			t.Columns = []string{"preset", "gravity", "time", "top speed (m/s)", "top spin (rad/s)", "damping", "spin damping", "stabilization threshold", "stabilization reduction"}
		default:
			continue
		}
		t.Row = func(i int) []string {
			row := make([]string, len(fields))
			for c, name := range fields {
				if name == "" {
					row[c] = itoa(i)
				} else if r, err := list.At(i).Field(name); err == nil {
					row[c] = r.Text()
				}
			}
			return row
		}
		out = append(out, t)
	}
	if len(out) == 0 {
		return nil, ErrLayout
	}
	return out, nil
}

// vectorField reads a wind program: its constants and its instructions.
func vectorField(d data, names Names) ([]Table, error) {
	constBytes, n := int(d.u32(8)), int(d.u32(0x0c))
	if constBytes%4 != 0 || 0x10+constBytes+8*n != len(d) {
		return nil, ErrLayout
	}
	consts, code := d.list(0x10, constBytes/4, 4), d.list(0x10+constBytes, n, 8)
	return []Table{
		{"constants", "Constants of the vector field program", []string{"number", "as float", "as integer"}, constBytes / 4, func(i int) []string {
			return []string{itoa(i), ftoa(consts.f32(4 * i)), itoa(consts.u32(4 * i))}
		}},
		{"instructions", "Instructions of the vector field program (not decoded)", []string{"number", "operation", "argument"}, n, func(i int) []string {
			return []string{itoa(i), names.thin(code.u32(8 * i)), "0x" + hex32(code.u32(8*i+4))}
		}},
	}, nil
}

// renderable reads the field list of an engine render object: names with their type, size
// and place.
func renderable(d data, names Names) ([]Table, error) {
	if len(d) < 0x18 || d.u32(0) != 1 || d.u32(4) != 0x18 {
		return nil, ErrLayout
	}
	var out []Table
	for i, name := range []string{"inputs", "values"} {
		n, o := int(d.u32(8+8*i)), int(d.u32(4+8*i))
		_ = d.list(o, n, 8)
		h, p := d.list(o, n, 4), d.list(o+4*n, n, 4)
		out = append(out, Table{name, "Fields of the render object", []string{"field", "raw"}, n, func(i int) []string {
			return []string{names.thin(h.u32(4 * i)), "0x" + hex32(p.u32(4*i))}
		}})
	}
	return out, nil
}
