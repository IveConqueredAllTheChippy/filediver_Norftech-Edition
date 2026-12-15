// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package previews

import (
	"fmt"
	"path"
	"strings"
	"time"

	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/videosound"
)

// findVideoSounds lists the sounds of a video: first the ones the game's
// video flow settings name for it (FORK.md item 88), then Wwise sounds of
// the video's length (FORK.md item 73; how and why: package videosound).
// file is the video's file name hash, name its resource path ("" if unknown).
func findVideoSounds(ix *videosound.Index, dd *stingray.DataDir, lookupHash func(stingray.Hash) string, file stingray.Hash, name string, d time.Duration, all bool, progress func(string)) []VideoSound {
	out := tableVideoSounds(ix, dd, lookupHash, file, name, all, progress)
	have := map[uint32]bool{}
	for _, s := range out {
		have[s.sourceID] = true
	}
	for _, m := range ix.Find(dd, lookupHash, d, all, progress) {
		m := m
		if have[m.SourceID] {
			continue
		}
		where := "stream " + lookupHash(m.Stream.Name)
		if m.Stream == (stingray.FileID{}) {
			where = "inside the bank"
		}
		out = append(out, VideoSound{
			Title: fmt.Sprintf("Wwise %v %v (%+.3f s)", m.Bank, m.SourceID, m.Diff.Seconds()),
			Note: fmt.Sprintf("Found by length: this Wwise sound is %.3f s long, the video %.3f s (%+.3f s).\nBank %v, sound object %v, source %v, %v channel(s), %v.\nNo file names the sound of a video, so a sound of the same length may also be a different one.",
				m.Duration.Seconds(), d.Seconds(), m.Diff.Seconds(), m.Bank, m.Object, m.SourceID, m.Channels, where),
			Track:    -1,
			Wem:      func() ([]byte, error) { return m.Source.Wem(dd) },
			sourceID: m.SourceID,
		})
	}
	return out
}

// tableVideoSounds lists the sounds of the video's pairs in the video flow
// settings (package videosound, pairs.tsv).
//
// Only the cutscene and logo banks are read unless all is set ("Search all
// sound banks").
func tableVideoSounds(ix *videosound.Index, dd *stingray.DataDir, lookupHash func(stingray.Hash) string, file stingray.Hash, name string, all bool, progress func(string)) []VideoSound {
	var out []VideoSound
	for _, p := range videosound.PairsFor(file, name) {
		srcs := ix.FindEvent(dd, lookupHash, p.Start, all, progress)
		via := fmt.Sprintf("event %08x", p.Start)
		if len(srcs) == 0 {
			// The event's sounds couldn't be followed (e.g. a music object):
			// use the source ids the pair table names.
			for _, id := range p.Sources {
				if s, ok := ix.FindSource(dd, lookupHash, id, all, progress); ok {
					srcs = append(srcs, s)
				}
			}
			via = fmt.Sprintf("source of event %08x", p.Start)
		}
		srcs = preferEnglish(srcs)
		for i, s := range srcs {
			s := s
			title := "Game table: "
			switch p.How {
			case videosound.HowSegment:
				title += "video's sound"
			case videosound.HowVoiceLine:
				title += "ad voice-over"
			default:
				title += "same-length sound"
			}
			if len(srcs) > 1 {
				title += fmt.Sprintf(" %v", i+1)
			}
			title += fmt.Sprintf(" (%v, %v)", path.Base(s.Bank), s.SourceID)
			out = append(out, VideoSound{
				Title:    title,
				Note:     pairNote(p, s, via),
				Track:    -1,
				Wem:      func() ([]byte, error) { return s.Wem(dd) },
				sourceID: s.SourceID,
			})
		}
	}
	return out
}

// preferEnglish keeps the English bank's sounds when the event is in
// every language's bank.
func preferEnglish(srcs []videosound.Source) []videosound.Source {
	var lang, us, rest []videosound.Source
	for _, s := range srcs {
		dir := path.Base(path.Dir(s.Bank))
		switch {
		case dir == "us":
			us = append(us, s)
		case dir != "audio" && dir != "." && len(dir) <= 3:
			lang = append(lang, s)
		default:
			rest = append(rest, s)
		}
	}
	if len(us) > 0 {
		return append(us, rest...)
	}
	return append(lang, rest...)
}

func pairNote(p videosound.Pair, s videosound.Source, via string) string {
	var b strings.Builder
	switch p.How {
	case videosound.HowSegment:
		b.WriteString("Named by the game: the video flow settings table starts this sound with the video")
		if p.Stop != 0 {
			fmt.Fprintf(&b, " and stops it with event %08x", p.Stop)
		}
		b.WriteString(".")
	case videosound.HowVoiceLine:
		fmt.Fprintf(&b, "Ship ad with voice line %v in the video flow settings. Its sound is the cutscene event whose stored length (%.3f s) matches the video; the table does not name the event itself.", p.Line, p.Length.Seconds())
	default:
		fmt.Fprintf(&b, "The video flow settings give this video no sound key; this cutscene event has the video's stored length (%.3f s).", p.Length.Seconds())
	}
	fmt.Fprintf(&b, "\nWwise %v %08x, bank %v, source %v, %.3f s, %v channel(s).", via, p.Start, s.Bank, s.SourceID, s.Duration.Seconds(), s.Channels)
	return b.String()
}
