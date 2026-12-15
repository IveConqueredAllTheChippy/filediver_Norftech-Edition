// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package videosound

import (
	_ "embed"
	"fmt"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/xypwn/filediver/stingray"
)

// The game names the sound of a video in its video flow settings table
// (FORK.md item 88). pairs.tsv keeps only the ids derived from it; see the
// header of that file for what each column means.
//
//go:embed pairs.tsv
var pairsTSV string

// How tells how sure a pair is.
type How string

const (
	// HowSegment: the table's own start/stop sound of the video. Exact.
	HowSegment How = "segment"
	// HowVoiceLine: a ship ad with a voice line; its event is the cutscene
	// event of the video's stored length. Strong evidence, not a link.
	HowVoiceLine How = "voiceline"
	// HowLength: no sound key in the table; same stored length.
	HowLength How = "length"
)

// Pair is one video -> sound pair.
type Pair struct {
	Video   string // resource path, or 0x<thin> while the name is unknown
	Thin    uint32 // thin hash of the video's base name (the table's video id)
	How     How
	Start   uint32 // Wwise event that plays the sound (0: none known)
	Stop    uint32 // Wwise event that stops it (0: none)
	Line    uint32 // voice line id (0: none)
	Length  time.Duration
	Sources []uint32 // .wem source ids the event plays (hint)
	Bank    string   // bank holding the event (hint)
	// File is the video's 64-bit file name hash while its name is unknown
	// (matched by length, see pairs.tsv), else zero.
	File stingray.Hash
}

var pairs = sync.OnceValue(func() []Pair {
	p, err := parsePairs(pairsTSV)
	if err != nil {
		panic("videosound: pairs.tsv: " + err.Error())
	}
	return p
})

func parsePairs(s string) ([]Pair, error) {
	hex32 := func(f string) (uint32, error) {
		if f == "" {
			return 0, nil
		}
		v, err := strconv.ParseUint(f, 16, 32)
		return uint32(v), err
	}
	var out []Pair
	for n, line := range strings.Split(s, "\n") {
		line = strings.TrimRight(line, "\r")
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		f := strings.Split(line, "\t")
		if len(f) != 10 {
			return nil, fmt.Errorf("line %v: %v fields, want 10", n+1, len(f))
		}
		p := Pair{Video: f[0], How: How(f[2]), Bank: f[8]}
		var err error
		if p.Thin, err = hex32(f[1]); err != nil {
			return nil, fmt.Errorf("line %v: thin: %w", n+1, err)
		}
		if p.Start, err = hex32(f[3]); err != nil {
			return nil, fmt.Errorf("line %v: start: %w", n+1, err)
		}
		if p.Stop, err = hex32(f[4]); err != nil {
			return nil, fmt.Errorf("line %v: stop: %w", n+1, err)
		}
		if f[5] != "" {
			v, err := strconv.ParseUint(f[5], 10, 32)
			if err != nil {
				return nil, fmt.Errorf("line %v: line id: %w", n+1, err)
			}
			p.Line = uint32(v)
		}
		if f[6] != "" {
			v, err := strconv.ParseFloat(f[6], 64)
			if err != nil {
				return nil, fmt.Errorf("line %v: length: %w", n+1, err)
			}
			p.Length = time.Duration(v * float64(time.Second))
		}
		for _, src := range strings.Fields(strings.ReplaceAll(f[7], ",", " ")) {
			v, err := strconv.ParseUint(src, 10, 32)
			if err != nil {
				return nil, fmt.Errorf("line %v: source: %w", n+1, err)
			}
			p.Sources = append(p.Sources, uint32(v))
		}
		if f[9] != "" {
			v, err := strconv.ParseUint(f[9], 16, 64)
			if err != nil {
				return nil, fmt.Errorf("line %v: file: %w", n+1, err)
			}
			p.File = stingray.Hash{Value: v}
		}
		out = append(out, p)
	}
	return out, nil
}

// Pairs returns every known pair.
func Pairs() []Pair { return pairs() }

// VideoThin is the table id of a video: the thin hash of its base name.
func VideoThin(name string) uint32 {
	return stingray.Sum(path.Base(name)).Thin().Value
}

// PairsFor returns the pairs of a video, given its file name hash and its
// resource path (or base name; "" when unknown). Pairs without an event are
// left out.
func PairsFor(file stingray.Hash, name string) []Pair {
	var t uint32
	if name != "" {
		t = VideoThin(name)
	}
	var out []Pair
	for _, p := range pairs() {
		if p.Start == 0 {
			continue
		}
		if (name != "" && p.Thin == t) || (p.File.Value != 0 && p.File == file) {
			out = append(out, p)
		}
	}
	return out
}

// EventLabel names a Wwise event after the video it belongs to, for
// events whose real name is still unknown, e.g.
// "video ad_fl_hardwork_a: start (voice line 1155808605)".
func EventLabel(id uint32) (string, bool) {
	for _, p := range pairs() {
		var what string
		switch id {
		case 0:
			continue
		case p.Start:
			what = "start"
		case p.Stop:
			what = "stop"
		default:
			continue
		}
		label := "video " + path.Base(p.Video) + ": " + what
		switch p.How {
		case HowVoiceLine:
			label += fmt.Sprintf(" (voice line %v, same length)", p.Line)
		case HowLength:
			label += " (same length)"
		}
		return label, true
	}
	return "", false
}

// SourceLabel names a .wem source after the video whose paired event
// plays it, e.g. "sound of video ad_fl_hardwork_a (voice line 1155808605)".
// It uses the source ids recorded in pairs.tsv.
func SourceLabel(sourceID uint32) (string, bool) {
	for _, p := range pairs() {
		for _, s := range p.Sources {
			if s != sourceID || s == 0 {
				continue
			}
			label := "sound of video " + path.Base(p.Video)
			switch p.How {
			case HowSegment:
				label += fmt.Sprintf(" (event %08x)", p.Start)
			case HowVoiceLine:
				label += fmt.Sprintf(" (event %08x, voice line %v)", p.Start, p.Line)
			default:
				label += fmt.Sprintf(" (event %08x, same length)", p.Start)
			}
			return label, true
		}
	}
	return "", false
}
