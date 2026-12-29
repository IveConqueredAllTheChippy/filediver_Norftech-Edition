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
	"github.com/xypwn/filediver/stingray/physics"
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
			nodes = append(nodes, actorsNode(main, tg.off, lk))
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

// actorsNode lists the actors, their shapes and the size of each piece of collision geometry.
func actorsNode(main []byte, tag int, lk Lookup) *Node {
	n := NO(tag, "Actors", "")
	c, err := physics.LoadCollision(main)
	if err != nil {
		n.Note = err.Error()
	}
	if c == nil {
		n.Value = "not readable"
		return n
	}
	n.Value = fmt.Sprintf("%v, %v triangles in all", len(c.Actors), c.Triangles())
	var totalMass float32
	heavy := 0
	for i := range c.Actors {
		a := &c.Actors[i]
		an := NO(a.Offset(), fmt.Sprintf("actor %v", i), lk.ThinName(a.Name))
		an.Add(
			NO(a.Offset()+4, "type", lk.ThinName(a.Type)),
			NO(a.Offset()+8, "joint", lk.ThinName(a.Joint)),
			NO(a.Offset()+12, "flags", fmt.Sprintf("0x%x", a.Flags)),
		)
		if sane(a.Mass) {
			an.Add(NO(a.Offset()+0x10, "mass", FormatFloat(a.Mass)))
			if a.Mass > 0 {
				totalMass += a.Mass
				heavy++
				an.Value += fmt.Sprintf("  (mass %v)", FormatFloat(a.Mass))
			}
		}
		sn := NO(a.Offset()+0x38, "shapes", fmt.Sprint(len(a.Shapes)))
		pieces := make([][]*Node, len(a.Shapes))
		for j := range a.Solids {
			s := &a.Solids[j]
			lo, hi := s.Bounds()
			size := hi.Sub(lo)
			mid := lo.Add(hi).Mul(0.5)
			pieces[s.Shape] = append(pieces[s.Shape], N("geometry", fmt.Sprintf("%v, %v points, %v faces", s.Kind, len(s.Vertices), len(s.Faces)),
				N("size", floatsText(size[:])), N("centre", floatsText(mid[:]))))
		}
		for j := range a.Shapes {
			s := &a.Shapes[j]
			v := s.Kind.String()
			if s.InSet() {
				v += ", " + s.Role().String()
			}
			if s.IsChild() {
				v += ", piece"
			}
			shn := NO(s.Offset(), fmt.Sprintf("shape %v", j), v,
				NO(s.Offset()+4, "material", lk.ThinName(s.Material)),
				NO(s.Offset()+8, "filter", lk.ThinName(s.Filter)),
				NO(s.Offset()+12, "name", lk.ThinName(s.Name)),
			)
			if pos := s.Matrix.Col(3); pos[0] != 0 || pos[1] != 0 || pos[2] != 0 {
				shn.Add(NO(s.Offset()+0x40, "position", floatsText(pos[:3])))
			}
			switch s.Kind {
			case physics.ShapeSphere:
				shn.Add(NO(s.Offset()+0x58, "radius", FormatFloat(s.Size[0])))
			case physics.ShapeBox:
				shn.Add(NO(s.Offset()+0x58, "half size", floatsText(s.Size[:3])))
			case physics.ShapeCapsule:
				shn.Add(NO(s.Offset()+0x58, "radius, height", floatsText(s.Size[:2])))
			}
			if s.DataSize > 0 {
				shn.Add(NO(s.Offset()+0x88, "Havok data", sizeText(int(s.DataSize))))
			}
			sn.Add(shn.Add(pieces[j]...))
		}
		n.Add(an.Add(sn))
	}
	if heavy > 0 {
		n.Children = append([]*Node{N("with mass", fmt.Sprintf("%v actors, %v total", heavy, FormatFloat(totalMass)))}, n.Children...)
	}
	return n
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
