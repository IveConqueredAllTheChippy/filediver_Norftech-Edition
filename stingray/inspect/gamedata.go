// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package inspect

import (
	"fmt"

	"github.com/xypwn/filediver/stingray/camera_shake"
	"github.com/xypwn/filediver/stingray/font"
	"github.com/xypwn/filediver/stingray/havok"
	"github.com/xypwn/filediver/stingray/tables"
	"github.com/xypwn/filediver/stingray/texture_atlas"
)

// Readable trees of the types in FORK.md 212-215.
func init() {
	register("camera_shake", "Camera shake", decodeCameraShake)
	register("font", "Bitmap font", decodeFont)
	register("texture_atlas", "Texture atlas", decodeAtlas)
	for _, typ := range tables.Types() {
		if typ != "havok_physics_properties" { // the whole of it is Havok data
			register(typ, "table file", func(main []byte, lk Lookup) ([]*Node, error) { return decodeTables(typ, main, lk) })
		}
	}
	for _, typ := range []string{"havok_physics_properties", "havok_ai_properties", "ragdoll_profile", "ik_skeleton", "cloth"} {
		register(typ, "Havok data", decodeHavok)
	}
}

func decodeCameraShake(main []byte, _ Lookup) ([]*Node, error) {
	s, err := camera_shake.Load(main)
	if err != nil {
		return nil, err
	}
	words := N("In plain words", "")
	for i, line := range s.Describe() {
		words.Add(N(fmt.Sprint(i+1), line))
	}
	channels := N("Channels", "")
	for i, c := range s.Channels {
		unit := "radians"
		if i >= 3 {
			unit = "metres"
		}
		channels.Add(N(camera_shake.ChannelNames[i], fmt.Sprintf("%v %v, %v swings per second, %v", FormatFloat(c.Strength), unit, FormatFloat(c.Frequency), c.Wave)))
	}
	e := s.Envelope
	return []*Node{words, channels, N("Fade", "",
		N("in", FormatFloat(e.Attack)+" s"), N("down to the held level", FormatFloat(e.Decay)+" s"),
		N("held level", FormatFloat(e.Sustain)), N("out", FormatFloat(e.Release)+" s"), N("length", FormatFloat(s.Length)+" s"))}, nil
}

func decodeFont(main []byte, _ Lookup) ([]*Node, error) {
	f, err := font.Load(main)
	if f == nil {
		return nil, err
	}
	head := N("Font", "", N("size", FormatFloat(f.Size)), N("line height", FormatFloat(f.LineHeight)),
		N("picture", fmt.Sprintf("%v x %v", f.Width, f.Height)), N("kerning pairs", fmt.Sprint(len(f.Kerning))))
	chars := N("Characters", fmt.Sprint(len(f.Glyphs)))
	for _, g := range f.Glyphs {
		chars.Add(N(fmt.Sprintf("U+%04X", g.Rune), fmt.Sprintf("%c   at %v, %v   size %v x %v   advance %v",
			g.Rune, FormatFloat(g.X), FormatFloat(g.Y), FormatFloat(g.Width), FormatFloat(g.Height), FormatFloat(g.Advance))))
	}
	return []*Node{head, chars}, err
}

func decodeAtlas(main []byte, lk Lookup) ([]*Node, error) {
	pics, err := texture_atlas.Load(main)
	if err != nil {
		return nil, err
	}
	list := N("Pictures", fmt.Sprint(len(pics)))
	for _, p := range pics {
		list.Add(N(lk.HashName(p.Name), fmt.Sprintf("%v x %v, in texture %v", p.Width, p.Height, lk.HashName(p.Atlas))))
	}
	return []*Node{list}, nil
}

func decodeTables(typ string, main []byte, lk Lookup) ([]*Node, error) {
	list, err := tables.Read(typ, main, tables.Names{Hash: lk.HashName, Thin: lk.ThinName})
	if err != nil {
		return nil, err
	}
	const shown = 20
	var out []*Node
	for _, t := range list {
		n := N(t.Title, fmt.Sprintf("%v rows", t.N))
		for i := range min(t.N, shown) {
			row := N(fmt.Sprintf("row %v", i+1), "")
			for c, v := range t.Row(i) {
				if v != "" {
					row.Add(N(t.Columns[c], v))
				}
			}
			n.Add(row)
		}
		if t.N > shown {
			n.Add(N("...", fmt.Sprintf("%v more; export the file for all of them", t.N-shown)))
		}
		out = append(out, n)
	}
	return out, nil
}

// decodeHavok shows the objects of every tagfile in the file by field name.
func decodeHavok(main []byte, lk Lookup) ([]*Node, error) {
	var out []*Node
	budget := 60_000 // nodes in all
	for i, off := range havok.Find(main) {
		f, err := havok.Open(main, off)
		if err != nil {
			out = append(out, NO(off, fmt.Sprintf("Havok file %v", i+1), "not read: "+err.Error()))
			continue
		}
		file := NO(off, fmt.Sprintf("Havok file %v", i+1), "")
		if r, ok := f.Root(); ok {
			file.Value = f.TypeName(r.Type)
		}
		t := havokTree{f: f, budget: &budget, base: off}
		for n, it := range f.Items {
			if n == 0 || it.Type == 0 {
				continue
			}
			if k, _ := f.KindOf(it.Type); it.Count == 0 || k != havok.KindRecord {
				continue // plain numbers and text are shown where they are used
			}
			name := fmt.Sprintf("#%v %v", n, f.TypeName(it.Type))
			if it.Count == 1 {
				file.Add(t.node(name, havok.Ref{F: f, Type: it.Type, Offset: it.Offset}, 0))
				continue
			}
			list := NO(it.Offset, name, fmt.Sprintf("%v entries", it.Count))
			size := f.SizeOf(it.Type)
			for e := range it.Count {
				if budget <= 0 {
					break
				}
				list.Add(t.node(fmt.Sprint(e), havok.Ref{F: f, Type: it.Type, Offset: it.Offset + e*size}, 0))
			}
			file.Add(list)
		}
		out = append(out, file)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("no Havok data inside")
	}
	if budget <= 0 {
		out = append(out, N("...", "too much to show; export the file for all of it"))
	}
	return out, nil
}

type havokTree struct {
	f      *havok.File
	budget *int
	base   int
}

func (t *havokTree) node(label string, r havok.Ref, depth int) *Node {
	*t.budget--
	n := NO(r.Offset, label, "")
	k, fixed := t.f.KindOf(r.Type)
	switch {
	case *t.budget <= 0:
	case k == havok.KindRecord && depth < 16:
		for _, m := range t.f.Members(r.Type) {
			n.Add(t.node(m.Name, havok.Ref{F: t.f, Type: m.Type, Offset: r.Offset + m.Offset}, depth+1))
		}
		if len(n.Children) == 0 {
			n.Value = "(empty)"
		}
	case k == havok.KindArray && !fixed:
		a, err := r.Array()
		if err != nil {
			n.Value = "not read: " + err.Error()
			return n
		}
		if ek, _ := t.f.KindOf(a.Type); ek == havok.KindRecord {
			i, _ := r.ItemIndex()
			n.Value = fmt.Sprintf("%v entries, see #%v", a.Count, i)
			return n
		}
		const shown = 64
		full := a.Count
		n.Value = fmt.Sprintf("%v values", full)
		for i := range min(full, shown) {
			*t.budget--
			n.Add(NO(a.At(i).Offset, fmt.Sprint(i), clip(a.At(i).Text())))
		}
		if full > shown {
			n.Add(N("...", fmt.Sprintf("%v more", full-shown)))
		}
	default:
		n.Value = clip(r.Text())
	}
	return n
}

func clip(s string) string {
	if len(s) > 200 {
		return s[:200] + "..."
	}
	return s
}
