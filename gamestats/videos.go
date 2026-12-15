// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package gamestats

// Videos group: the video flow settings table (generated_video_flow_settings,
// type VideoFlowSettings), which says what the ship's screens play: video
// segments with their video, random video playlists, the voice lines played over
// them and the sound event keys. Each segment is an item, so a patch that adds an
// ad to a playlist or swaps a voice line shows up like any stat change.
//
// Layouts: the 2024 launch typelibs name every member (VideoSegment: video_id,
// random_video_from_list, vo_event, vo_event_stop, random_vo_from_list, time,
// padding_after_vo, loop_until_vo_done, ui_ids, req_story_beat_id). Later
// typelibs are stripped and the segment grew from 88 to 112 bytes, so the
// 8.0.x members are named here by offset (found by the video sound work,
// docs/notes/lua-internals-research.md): the names are marked as guessed.

import (
	"fmt"
	"strconv"
	"strings"
	"sync"

	"github.com/xypwn/filediver/dltables"
	"github.com/xypwn/filediver/hashes"
	"github.com/xypwn/filediver/stingray"
)

// videoBaseNames maps the thin hash of every known video's base name to that name
// (content/videos/ship/ad_fl_hardwork_a -> thin("ad_fl_hardwork_a")), which is how the
// video flow table names its videos.
var videoBaseNames = sync.OnceValue(func() map[uint32]string {
	m := map[uint32]string{}
	for _, s := range hashes.ParseHashes(hashes.Hashes) {
		if !strings.HasPrefix(s, "content/videos/") {
			continue
		}
		base := s[strings.LastIndexByte(s, '/')+1:]
		m[stingray.Sum(base).Thin().Value] = base
	}
	return m
})

// GroupVideos is the group of video flow segments.
const GroupVideos = "Videos"

const videoFlowTable = "generated_video_flow_settings.dl_bin"

// videoSegmentNames name the members of the stripped 112-byte VideoSegment, by offset.
var videoSegmentNames = map[uint32]string{
	0x00: "video_id",
	0x08: "random_video_from_list",
	0x18: "vo_event",
	0x1c: "vo_event_stop",
	0x28: "random_vo_from_list",
	0x44: "loop_until_vo_done",
}

// videoEntryNames name the members of the 20-byte random video entry (8.0.x), by offset.
var videoEntryNames = map[uint32]string{
	0x00: "video_id",
	0x0c: "vo_line_id",
}

// nameUnnamed gives unnamed members of n the names in m, by offset.
func nameUnnamed(n *dltables.Node, m map[uint32]string) {
	for _, c := range n.Children {
		if c.Member == nil || c.Member.Name != "" {
			continue
		}
		if name, ok := m[c.Member.Offset]; ok {
			c.Name, c.NameGuessed = name, true
		}
	}
}

// nameByOffset names the members of n by offset from m, also over names that were
// carried from the 2024 layout by shape (those land on the wrong fields of the grown
// 8.0.x segment). A carried name that m puts at another offset falls back to the
// field's offset name, so no two fields share a name.
func nameByOffset(n *dltables.Node, m map[uint32]string) {
	taken := map[string]bool{}
	for _, name := range m {
		taken[name] = true
	}
	for _, c := range n.Children {
		if c.Member == nil || (c.Member.Name != "" && !c.NameGuessed) {
			continue
		}
		if name, ok := m[c.Member.Offset]; ok {
			c.Name, c.NameGuessed = name, true
		} else if taken[c.Name] {
			c.Name, c.NameGuessed = fmt.Sprintf("field_%x", c.Member.Offset), false
		}
	}
}

func (r *reader) typeSize(h uint32) uint32 {
	if t := r.b.TL.Types[h]; t != nil {
		return t.Size
	}
	return 0
}

// thinName names a 32-bit thin hash (video base names, sound event names), "" when unknown.
func (r *reader) thinName(v uint32) string {
	if v == 0 || r.b.Decoder == nil || r.b.Decoder.Res.Hash32 == nil {
		return ""
	}
	return r.b.Decoder.Res.Hash32(v)
}

func (r *reader) videos() []*Item {
	nodes, err := r.b.Decode(videoFlowTable)
	if err != nil {
		return nil
	}
	return r.videosFrom(nodes)
}

func (r *reader) videosFrom(nodes []*dltables.Node) []*Item {
	var out []*Item
	list := 0
	for _, root := range nodes {
		for _, c := range root.Children {
			switch c.Kind {
			case dltables.KindArray:
				list++
				sub := "Video segments"
				if c.Member != nil && c.Member.Name != "" {
					sub = humanize(c.Member.Name)
				} else if list > 1 {
					sub = fmt.Sprintf("Video segments %d", list)
				}
				elemSize := uint32(0)
				if c.Member != nil {
					elemSize = r.typeSize(c.Member.TypeID)
				}
				seen := map[string]int{}
				for i, seg := range c.Children {
					if elemSize == 112 {
						nameByOffset(seg, videoSegmentNames)
					}
					it, id := r.videoSegment(seg, sub, i)
					// Keyed by what the segment plays, so it stays the same item when a
					// patch reorders the list; a video listed twice gets (2), (3)...
					seen[id]++
					it.Key = "video:" + sub + ":" + id
					if n := seen[id]; n > 1 {
						it.Key += fmt.Sprintf(" (%d)", n)
						it.Name += fmt.Sprintf(" (%d)", n)
					}
					out = append(out, it)
				}
			case dltables.KindStruct:
				// planet_segments (2024): the planet news videos per planet type and faction
				name := humanize(c.Name)
				it := &Item{Key: "video:" + c.Name, Group: GroupVideos, Sub: "Planet videos", Name: name}
				r.videoProps(it, "Segment", "seg", c, 0)
				out = append(out, it)
			}
		}
	}
	return out
}

// videoSegment makes the item of one VideoSegment, and the id it is keyed by.
func (r *reader) videoSegment(seg *dltables.Node, sub string, i int) (*Item, string) {
	it := &Item{Group: GroupVideos, Sub: sub}
	video := ""
	if v := seg.Child("video_id"); v != nil && v.Raw != 0 {
		video = r.videoName(uint32(v.Raw))
	}
	randoms := seg.Child("random_video_from_list")
	nRandom := 0
	if randoms != nil {
		nRandom = len(randoms.Children)
		if randoms.Member != nil && r.typeSize(randoms.Member.TypeID) == 20 {
			for _, e := range randoms.Children {
				nameUnnamed(e, videoEntryNames)
			}
		}
	}
	vo := seg.Child("random_vo_from_list")
	nVO := 0
	if vo != nil {
		nVO = len(vo.Children)
	}
	id := ""
	switch {
	case video != "":
		it.Name, id = video, video
	case nRandom > 0:
		first := ""
		if e := randoms.Children[0]; e.Kind == dltables.KindLeaf {
			first = r.videoName(uint32(e.Raw))
		} else if v := e.Child("video_id"); v != nil {
			first = r.videoName(uint32(v.Raw))
		}
		it.Name = fmt.Sprintf("Random video from %d (first: %s)", nRandom, first)
		id = "random:" + first
	default:
		it.Name, id = "Segment without a video", "none"
	}
	it.add(Prop{Section: KeyStats, Key: "video", Label: "Video", Value: orDash(video)})
	it.add(Prop{Section: KeyStats, Key: "random_videos", Label: "Random videos", Value: strconv.Itoa(nRandom), Num: float64(nRandom), IsNum: true})
	it.add(Prop{Section: KeyStats, Key: "voice_lines", Label: "Voice lines", Value: strconv.Itoa(nVO), Num: float64(nVO), IsNum: true})
	it.add(Prop{Section: KeyStats, Key: "position", Label: "Position in the list", Value: strconv.Itoa(i + 1), Num: float64(i + 1), IsNum: true})
	r.videoProps(it, "Segment", "seg", seg, 0)
	return it, id
}

// videoLabels are friendlier labels for the segment's fields.
var videoLabels = map[string]string{
	"video_id":               "Video",
	"random_video_from_list": "Random videos",
	"random_vo_from_list":    "Voice lines",
	"vo_line_id":             "Voice line",
	"vo_event":               "Start sound",
	"vo_event_stop":          "Stop sound",
	"loop_until_vo_done":     "Loop until the voice line ends",
	"padding_after_vo":       "Pause after the voice line",
	"ui_ids":                 "Text overlays",
	"req_story_beat_id":      "Needs story beat",
}

func videoLabel(parent, c *dltables.Node) string {
	if c.Member != nil {
		if l, ok := videoLabels[c.Name]; ok {
			return l
		}
	}
	return labelOf(parent, c)
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

// videoName names a video id: the thin hash of the video's base name
// (content/videos/ship/ad_fl_hardwork_a -> thin("ad_fl_hardwork_a")).
func (r *reader) videoName(id uint32) string {
	if id == 0 {
		return ""
	}
	if s := videoBaseNames()[id]; s != "" {
		return s
	}
	if s := r.thinName(id); s != "" {
		if i := strings.LastIndexByte(s, '/'); i >= 0 {
			s = s[i+1:]
		}
		return s
	}
	return fmt.Sprintf("0x%08x", id)
}

// videoProps adds every leaf of n. Unlike flatten it keeps video, voice and sound
// fields (flatten leaves those out of weapon stats as noise).
func (r *reader) videoProps(it *Item, section, key string, n *dltables.Node, depth int) {
	r.videoPropsInto(it, section, key, n, depth, "")
}

func (r *reader) videoPropsInto(it *Item, section, key string, n *dltables.Node, depth int, pre string) {
	if depth > 6 {
		return
	}
	for _, c := range n.Children {
		ck := key + "." + c.Name
		switch c.Kind {
		case dltables.KindLeaf:
			if c.Text == "(out of range)" || c.Text == "(unknown type)" {
				continue
			}
			p := r.videoLeaf(section, ck, n, c)
			p.Label = pre + p.Label
			it.add(p)
		default:
			if c.Kind == dltables.KindArray && len(c.Children) == 0 {
				continue
			}
			r.videoPropsInto(it, section, ck, c, depth+1, pre+videoLabel(n, c)+" › ")
		}
	}
}

// videoLeaf makes the prop of one leaf, with ids shown by name where known: videos by
// their base name, sound event keys by event name, voice lines by their text (in the
// comment, so the value stays the id whatever language the texts came from).
func (r *reader) videoLeaf(section, key string, parent, c *dltables.Node) Prop {
	p := leafProp(section, key, videoLabel(parent, c), c)
	if m := c.Member; m != nil {
		p.Comment = strings.TrimSpace(strings.TrimPrefix(m.Comment, "["+m.Tag()+"]"))
	}
	p.Guessed = c.NameGuessed
	field := c.Name
	if c.Member == nil && parent.Member != nil { // array element: the array's field
		field = parent.Name
	}
	id := uint32(c.Raw)
	switch {
	case field == "video_id" || field == "random_video_from_list" ||
		strings.HasSuffix(field, "_video_id") || strings.HasSuffix(field, "_video"):
		if id != 0 && c.Kind == dltables.KindLeaf && !strings.HasPrefix(c.TypeName, "float") {
			p.Value, p.IsNum = r.videoName(id), false
		}
	case field == "vo_event" || field == "vo_event_stop":
		if id != 0 {
			if s := r.thinName(id); s != "" {
				p.Value = s
			} else {
				p.Value = fmt.Sprintf("0x%08x", id)
			}
			p.IsNum = false
		}
	case field == "random_vo_from_list" || field == "vo_line_id" || field == "loc_string":
		if id != 0 && r.text != nil {
			if t := strings.TrimSpace(r.text(id)); t != "" {
				p.Comment = strings.TrimSpace("“" + t + "” " + p.Comment)
			}
		}
		p.IsNum = false // an id, not an amount: no trend arrow
	}
	return p
}
