// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package inspect

import (
	"bytes"
	"cmp"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/xypwn/filediver/internal/lebuf"
	"github.com/xypwn/filediver/stingray"
)

// Physics files are a Stingray wrapper with Havok tagfiles inside. The layout
// below is the one worked out for the hub's vehicle tools (header, actor and
// vehicle blocks); every part checks its own values and says so when they don't fit, so a wrong
// guess shows up as a note, never as made-up numbers. Read only: editing physics
// belongs to the hub's vehicle tools, not Filediver.

func init() {
	register("physics", "Stingray physics (hub layout)", decodePhysics)
}

const unverified = "layout from hub notes; values checked for sense only"

func decodePhysics(main []byte, lk Lookup) ([]*Node, error) {
	b := lebuf.Buf(main)
	var nodes []*Node

	// Header: upstream's struct; bytes 8-15 are the file's own name (AGP-09).
	hdr := NO(0, "Header", "")
	if v, err := b.U64(0); err == nil {
		hdr.Add(NO(0, "type or id", lk.HashName(stingray.Hash{Value: v})))
	}
	if v, err := b.U64(8); err == nil {
		hdr.Add(NO(8, "own name", lk.HashName(stingray.Hash{Value: v})))
	}
	if v, err := b.U32(16); err == nil {
		hdr.Add(NO(16, "size field", fmt.Sprint(v)))
	}
	if b.Ok(0x20, 24) {
		// The end of the source name, as text (upstream's NameEnd).
		end := bytes.IndexByte(main[0x20:0x38], 0)
		if end < 0 {
			end = 24
		}
		if s := string(main[0x20 : 0x20+end]); s != "" && isPrintable([]byte(s)) {
			hdr.Add(NO(0x20, "name ending", s))
		}
	}
	for i, label := range []string{"pointer list offset", "first section offset", "second section offset"} {
		off := 0x4c + 4*i
		if v, err := b.U32(off); err == nil {
			hdr.Add(NO(off, label, fmt.Sprintf("0x%x", v)))
		}
	}
	nodes = append(nodes, hdr)

	tags := findTags(main, []string{"AR  ", "SH  ", "VR  ", "VRW ", "VRE ", "VRT ", "VRB "})
	if len(tags) > 0 {
		t := N("Blocks", "")
		for _, tg := range tags {
			t.Add(NO(tg.off, strings.TrimSpace(tg.tag), blockName(tg.tag)))
		}
		t.Value = fmt.Sprint(len(tags))
		nodes = append(nodes, t)
	}

	for _, tg := range tags {
		if tg.tag == "AR  " {
			nodes = append(nodes, actorsNode(b, tg.off, lk))
			break
		}
	}
	if v := vehicleNode(b, tags); v != nil {
		nodes = append(nodes, v)
	}
	if len(tags) == 0 {
		nodes = append(nodes, N("No actor or vehicle blocks", "this file holds other physics data (movers, single shapes); see names and first bytes"))
	}
	return nodes, nil
}

func blockName(tag string) string {
	return map[string]string{
		"AR  ": "actors",
		"SH  ": "shape data (wraps a Havok tagfile)",
		"VR  ": "vehicle",
		"VRW ": "wheels",
		"VRE ": "engine",
		"VRT ": "gears",
		"VRB ": "brakes",
	}[tag]
}

type tagPos struct {
	off int
	tag string
}

// maxTagsEach caps the matches of one tag, so a file full of one tag's bytes
// still lists the others.
const maxTagsEach = 4096

func findTags(b []byte, tags []string) []tagPos {
	var out []tagPos
	for _, tag := range tags {
		pos := 0
		for range maxTagsEach {
			i := bytes.Index(b[pos:], []byte(tag))
			if i < 0 {
				break
			}
			out = append(out, tagPos{pos + i, tag})
			pos += i + 4
		}
	}
	// Different 4-byte tags never start at the same offset, so the order is total.
	slices.SortFunc(out, func(a, b tagPos) int { return cmp.Compare(a.off, b.off) })
	return out
}

func f32s(b lebuf.Buf, off, n int) []float32 {
	out := make([]float32, 0, n)
	for i := 0; i < n; i++ {
		f, err := b.F32(off + 4*i)
		if err != nil {
			break
		}
		out = append(out, f)
	}
	return out
}

func floatsText(fs []float32) string {
	s := make([]string, len(fs))
	for i, f := range fs {
		s[i] = FormatFloat(f)
	}
	return strings.Join(s, ", ")
}

func sane(f float32) bool {
	return !math.IsNaN(float64(f)) && !math.IsInf(float64(f), 0) && math.Abs(float64(f)) < 1e7
}

// actorsNode reads the AR block: u32 count, u32 offsets relative to the tag.
// Per actor: name, template (thin hashes), node, flags, f32 mass at +0x10,
// shape count at +0x38, shape offsets at +0x3c (EN6-04).
func actorsNode(b lebuf.Buf, tag int, lk Lookup) *Node {
	n := NO(tag, "Actors", "")
	n.Note = unverified
	count, err := b.U32(tag + 4)
	if err != nil || count > 4096 {
		n.Value = "count does not fit; layout differs here"
		return n
	}
	n.Value = fmt.Sprint(count)
	var totalMass float32
	dynamic := 0
	for i := 0; i < int(count); i++ {
		rel, err := b.U32(tag + 8 + 4*i)
		if err != nil {
			n.Add(N("...", "file ends inside the actor list"))
			break
		}
		a := tag + int(rel)
		if !b.Ok(a, 0x40) {
			n.Add(N(fmt.Sprintf("actor %v", i), fmt.Sprintf("offset 0x%x is outside the file", a)))
			continue
		}
		name, _ := b.U32(a)
		tmpl, _ := b.U32(a + 4)
		node, _ := b.U32(a + 8)
		flags, _ := b.U32(a + 12)
		mass, _ := b.F32(a + 0x10)
		nShapes, _ := b.U32(a + 0x38)
		an := NO(a, fmt.Sprintf("actor %v", i), lk.ThinName(stingray.ThinHash{Value: name}))
		an.Add(
			NO(a+4, "template", lk.ThinName(stingray.ThinHash{Value: tmpl})),
			NO(a+8, "node", fmt.Sprint(node)),
			NO(a+12, "flags", fmt.Sprintf("0x%x", flags)),
		)
		if sane(mass) {
			an.Add(NO(a+0x10, "mass", FormatFloat(mass)))
			if mass > 0 {
				totalMass += mass
				dynamic++
				an.Value += fmt.Sprintf("  (mass %v)", FormatFloat(mass))
			}
		} else {
			an.Add(NO(a+0x10, "mass", "not a sane float here"))
		}
		if nShapes <= 256 {
			sn := NO(a+0x38, "shapes", fmt.Sprint(nShapes))
			for s := 0; s < int(nShapes); s++ {
				sn.Add(shapeNode(b, a, tag, a+0x3c+4*s, s, lk))
			}
			an.Add(sn)
		} else {
			an.Add(NO(a+0x38, "shapes", "count does not fit"))
		}
		n.Add(an)
	}
	if dynamic > 0 {
		n.Children = append([]*Node{N("with mass", fmt.Sprintf("%v actors, %v total", dynamic, FormatFloat(totalMass)))}, n.Children...)
	}
	return n
}

// shapeNode reads one shape: type, material, filter, node; 4x4 matrix at +0x10;
// size and data offset at +0x88. The offset base is tried as the actor first, then the tag.
func shapeNode(b lebuf.Buf, actor, tag, offField, idx int, lk Lookup) *Node {
	rel, err := b.U32(offField)
	if err != nil {
		return N(fmt.Sprintf("shape %v", idx), "file ends")
	}
	for _, base := range []int{actor, tag} {
		s := base + int(rel)
		if !b.Ok(s, 0x90) {
			continue
		}
		typ, _ := b.U32(s)
		if typ > 64 {
			continue
		}
		m := f32s(b, s+0x10, 16)
		pos, ok := matrixPosition(m)
		if !ok {
			continue
		}
		mat, _ := b.U32(s + 4)
		filter, _ := b.U32(s + 8)
		node, _ := b.U32(s + 12)
		size, _ := b.U32(s + 0x88)
		data, _ := b.U32(s + 0x8c)
		sn := NO(s, fmt.Sprintf("shape %v", idx), fmt.Sprintf("type %v", typ))
		sn.Add(
			NO(s+4, "material", lk.ThinName(stingray.ThinHash{Value: mat})),
			NO(s+8, "filter", lk.ThinName(stingray.ThinHash{Value: filter})),
			NO(s+12, "node", fmt.Sprint(node)),
			NO(s+0x10, "position", floatsText(pos[:])),
			NO(s+0x88, "shape data", fmt.Sprintf("%v at 0x%x", sizeText(int(size)), data)),
		)
		return sn
	}
	return NO(offField, fmt.Sprintf("shape %v", idx), fmt.Sprintf("offset 0x%x: no shape that fits the hub layout", rel))
}

// matrixPosition accepts a 4x4 matrix stored either way round when its
// last row or column is (0,0,0,1), and returns its translation.
func matrixPosition(m []float32) ([3]float32, bool) {
	if len(m) != 16 {
		return [3]float32{}, false
	}
	for _, f := range m {
		if !sane(f) {
			return [3]float32{}, false
		}
	}
	near := func(a, b float32) bool { return math.Abs(float64(a-b)) < 1e-3 }
	if near(m[3], 0) && near(m[7], 0) && near(m[11], 0) && near(m[15], 1) {
		return [3]float32{m[12], m[13], m[14]}, true
	}
	if near(m[12], 0) && near(m[13], 0) && near(m[14], 0) && near(m[15], 1) {
		return [3]float32{m[3], m[7], m[11]}, true
	}
	return [3]float32{}, false
}

var massMarker = append(bytes.Repeat([]byte{0xff}, 28), 0x44, 0, 0, 0)

// vehicleNode reads the vehicle values the community stat tools edit (AGP-13).
func vehicleNode(b lebuf.Buf, tags []tagPos) *Node {
	n := N("Vehicle", "")
	n.Note = unverified
	if i := bytes.Index(b, massMarker); i >= 4 {
		mass, _ := b.F32(i - 4)
		if sane(mass) && mass > 0 {
			n.Add(NO(i-4, "chassis mass", FormatFloat(mass)))
			if com := f32s(b, i-4+56, 3); len(com) == 3 {
				n.Add(NO(i-4+56, "centre of mass (x, y, z; z up, -y front)", floatsText(com)))
			}
		}
	}
	hasVR := false
	for _, t := range tags {
		switch t.tag {
		case "VR  ":
			hasVR = true
			if z, err := b.U64(t.off + 4); err == nil && z == 0 && !hasTag(tags, "VRE ") {
				n.Value = "not a vehicle (empty vehicle block)"
			}
		case "VRE ":
			e := NO(t.off, "engine", "")
			if f, err := b.F32(t.off + 24); err == nil {
				e.Add(NO(t.off+24, "top rpm", FormatFloat(f)))
			}
			if f, err := b.F32(t.off + 28); err == nil {
				e.Add(NO(t.off+28, "peak torque", FormatFloat(f)))
			}
			n.Add(e)
		case "VRT ":
			g := NO(t.off, "gears", "")
			if c, err := b.U32(t.off + 52); err == nil && c <= 32 {
				g.Value = fmt.Sprint(c)
				g.Add(NO(t.off+56, "ratios", floatsText(f32s(b, t.off+56, int(c)))))
			} else {
				g.Value = "count does not fit"
			}
			n.Add(g)
		case "VRB ":
			br := NO(t.off, "brakes", "")
			if f, err := b.F32(t.off + 16); err == nil {
				br.Add(NO(t.off+16, "brake torque 1", FormatFloat(f)))
			}
			if f, err := b.F32(t.off + 32); err == nil {
				br.Add(NO(t.off+32, "brake torque 2", FormatFloat(f)))
			}
			n.Add(br)
		case "VRW ":
			w := NO(t.off, "wheels", "")
			c, err := b.U32(t.off + 4)
			if err != nil || c > 32 {
				w.Value = "count does not fit"
				n.Add(w)
				continue
			}
			w.Value = fmt.Sprint(c)
			for i := 0; i < int(c); i++ {
				rel, err := b.U32(t.off + 8 + 4*i)
				if err != nil {
					break
				}
				o := t.off + int(rel)
				fs := f32s(b, o, 24)
				wn := NO(o, fmt.Sprintf("wheel %v", i), "")
				// The hub names fields from a "position field" whose start inside the
				// record is not pinned yet, so the record is shown as numbered floats.
				for r := 0; r+4 <= len(fs); r += 4 {
					wn.Add(NO(o+4*r, fmt.Sprintf("+%d", 4*r), floatsText(fs[r:r+4])))
				}
				w.Add(wn)
			}
			w.Note = "per-wheel field names (grip +24, radius +28, spring +72...) count from a position field not yet pinned; raw floats shown"
			n.Add(w)
		}
	}
	if len(n.Children) == 0 && !hasVR {
		return nil
	}
	if n.Value == "" && len(n.Children) == 0 {
		n.Value = "vehicle block without known parts"
	}
	return n
}

func hasTag(tags []tagPos, tag string) bool {
	for _, t := range tags {
		if t.tag == tag {
			return true
		}
	}
	return false
}
