// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package gamestats

import (
	"strconv"
	"testing"

	"github.com/xypwn/filediver/dltables"
	"github.com/xypwn/filediver/stingray"
)

func leafU32(name string, off uint32, v uint32) *dltables.Node {
	return &dltables.Node{Name: name, Kind: dltables.KindLeaf, Text: strconv.FormatUint(uint64(v), 10), Num: float64(v), IsNum: true, Raw: uint64(v),
		TypeName: "uint32", Member: &dltables.Member{Name: name, Offset: off}}
}

func arr(name string, off, elemType uint32, elems ...*dltables.Node) *dltables.Node {
	for i, e := range elems {
		e.Name = "[" + strconv.Itoa(i) + "]"
		e.Member = nil
	}
	return &dltables.Node{Name: name, Kind: dltables.KindArray, Children: elems, Member: &dltables.Member{Name: name, Offset: off, TypeID: elemType}}
}

func unnamed(n *dltables.Node) *dltables.Node {
	if n.Member != nil {
		n.Member.Name = ""
		n.Name = dltables.MemberName(n.Member)
	}
	return n
}

// An 8.0.x-like stripped table: two segment lists of 112-byte segments, random
// entries of 20 bytes; names come from the offsets, ids from the thin hash names.
func TestVideosStripped(t *testing.T) {
	const segT, entT = 0x1111, 0x2222
	tl := &dltables.Typelib{Types: map[uint32]*dltables.Type{segT: {Hash: segT, Size: 112}, entT: {Hash: entT, Size: 20}}}
	thin := func(s string) uint32 { return stingray.Sum(s).Thin().Value }
	names := map[uint32]string{thin("ad_fl_hardwork_a"): "ad_fl_hardwork_a", thin("propagandacallout_superearth_a"): "propagandacallout_superearth_a"}
	b := &dltables.Build{TL: tl, Decoder: &dltables.Decoder{TL: tl, Res: dltables.Resolver{Hash32: func(h uint32) string { return names[h] }}}}
	r := &reader{b: b, text: func(id uint32) string {
		if id == 77 {
			return "For Super Earth!"
		}
		return ""
	}}

	entry := &dltables.Node{Kind: dltables.KindStruct, Children: []*dltables.Node{
		unnamed(leafU32("video_id", 0, thin("ad_fl_hardwork_a"))), unnamed(leafU32("vo_line_id", 0xc, 77)),
	}}
	randomSeg := &dltables.Node{Kind: dltables.KindStruct, Children: []*dltables.Node{
		unnamed(leafU32("video_id", 0, 0)),
		unnamed(arr("random_video_from_list", 8, entT, entry)),
	}}
	propSeg := &dltables.Node{Kind: dltables.KindStruct, Children: []*dltables.Node{
		unnamed(leafU32("video_id", 0, thin("propagandacallout_superearth_a"))),
		unnamed(arr("random_vo_from_list", 0x28, 0, leafU32("", 0, 77), leafU32("", 0, 78))),
		unnamed(leafU32("loop_until_vo_done", 0x44, 1)),
	}}
	root := &dltables.Node{Kind: dltables.KindStruct, Children: []*dltables.Node{
		unnamed(arr("a", 0, segT, randomSeg, propSeg)),
		unnamed(arr("b", 0x10, segT)),
	}}
	items := r.videosFrom([]*dltables.Node{root})
	if len(items) != 2 {
		t.Fatalf("got %d items, want 2", len(items))
	}
	if it := items[1]; it.Name != "propagandacallout_superearth_a" || it.Key != "video:Video segments:propagandacallout_superearth_a" {
		t.Errorf("propaganda item %q %q", it.Name, it.Key)
	}
	props := map[string]Prop{}
	for _, it := range items {
		for _, p := range it.Props {
			props[it.Key+"|"+p.Key] = p
		}
	}
	check := func(k, want string) {
		t.Helper()
		p, ok := props[k]
		if !ok {
			t.Errorf("no prop %q (have %v)", k, props)
			return
		}
		if p.Value != want {
			t.Errorf("%s = %q, want %q", k, p.Value, want)
		}
		if Unnamed(&p) {
			t.Errorf("%s counts as unnamed", k)
		}
	}
	check("video:Video segments:random:ad_fl_hardwork_a|seg.random_video_from_list.[0].video_id", "ad_fl_hardwork_a")
	check("video:Video segments:random:ad_fl_hardwork_a|seg.random_video_from_list.[0].vo_line_id", "77")
	check("video:Video segments:random:ad_fl_hardwork_a|random_videos", "1")
	check("video:Video segments:propagandacallout_superearth_a|seg.loop_until_vo_done", "1")
	check("video:Video segments:propagandacallout_superearth_a|voice_lines", "2")
	if p := props["video:Video segments:random:ad_fl_hardwork_a|seg.random_video_from_list.[0].vo_line_id"]; p.Comment == "" || !p.Guessed {
		t.Errorf("voice line: comment %q guessed %v", p.Comment, p.Guessed)
	}
}
