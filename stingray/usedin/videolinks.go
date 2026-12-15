// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package usedin

import (
	_ "embed"
	"strconv"
	"strings"

	"github.com/xypwn/filediver/stingray"
)

//go:embed video_links.tsv
var videoLinksTSV string

// VideoLink is one row of the seed table: a ship video, the voice line it
// plays (whose text is the video's timed subtitles) and the Wwise event of its
// sound. Values that are not known are zero or empty.
type VideoLink struct {
	Segment string
	// Video is the video's resource path, or "0x..." (thin hash) for an unnamed video.
	Video     string
	VideoName stingray.Hash // stingray.Sum(Video), 0 for an unnamed video
	VideoThin uint32        // thin hash of the base name (the id the table uses)
	VideoLen  float64       // seconds
	Line      uint32        // VO line id (a strings id), 0: none
	Bank      string        // Wwise bank resource path
	BankName  stingray.Hash
	Source    uint32   // Wwise source id
	Events    []uint32 // Wwise event ids
	EventLens []float64
}

var videoLinks = parseVideoLinks(videoLinksTSV)

// VideoLinks returns the whole seed table (build 8.0.1).
func VideoLinks() []VideoLink { return videoLinks }

func parseVideoLinks(tsv string) []VideoLink {
	var out []VideoLink
	header := true
	for _, line := range strings.Split(strings.ReplaceAll(tsv, "\r", ""), "\n") {
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if header {
			header = false
			continue
		}
		f := strings.Split(line, "\t")
		for len(f) < 8 {
			f = append(f, "")
		}
		l := VideoLink{Segment: f[0], Video: f[1], Bank: f[4]}
		if strings.HasPrefix(l.Video, "0x") {
			v, _ := strconv.ParseUint(l.Video[2:], 16, 32)
			l.VideoThin = uint32(v)
		} else if l.Video != "" {
			l.VideoName = stingray.Sum(l.Video)
			base := l.Video[strings.LastIndexByte(l.Video, '/')+1:]
			l.VideoThin = stingray.Sum(base).Thin().Value
		}
		l.VideoLen, _ = strconv.ParseFloat(f[2], 64)
		if v, err := strconv.ParseUint(f[3], 10, 32); err == nil {
			l.Line = uint32(v)
		}
		if l.Bank != "" {
			l.BankName = stingray.Sum(l.Bank)
		}
		if v, err := strconv.ParseUint(f[5], 10, 32); err == nil {
			l.Source = uint32(v)
		}
		for _, e := range strings.Split(f[6], ",") {
			if v, err := strconv.ParseUint(strings.TrimPrefix(e, "0x"), 16, 32); err == nil && e != "" {
				l.Events = append(l.Events, uint32(v))
			}
		}
		for _, e := range strings.Split(f[7], ",") {
			if v, err := strconv.ParseFloat(e, 64); err == nil {
				l.EventLens = append(l.EventLens, v)
			}
		}
		out = append(out, l)
	}
	return out
}

// VideoLinksOf returns the seed rows that concern a file: a video's own rows
// (by its name), or, for a Wwise bank, the rows whose sound is in it.
func VideoLinksOf(id stingray.FileID) []VideoLink {
	var out []VideoLink
	for _, l := range videoLinks {
		if (l.VideoName.Value != 0 && l.VideoName == id.Name) || (l.BankName.Value != 0 && l.BankName == id.Name) {
			out = append(out, l)
		}
	}
	return out
}
