// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

// Package videosound finds the Wwise sound that belongs to a game video.
package videosound

import (
	"bytes"
	"fmt"
	"io"
	"math"
	"path"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/xypwn/filediver/stingray"
	stingray_wwise "github.com/xypwn/filediver/stingray/wwise"
	"github.com/xypwn/filediver/wwise"
)

// Newer builds keep no sound inside their videos. The game plays a Wwise
// sound next to the video, and nothing in the files names which one: the
// Wwise event names are only hashes and no video-derived name matches one
// (checked on 8.0.0 and 2024-02-08). What does match is the length: the
// ship ads and news videos of 8.0.0 have a sound in the
// content/audio/<language>/cutscenes bank of exactly the video's length
// (within one frame); in 2024 the same videos still had that sound inside.
// So the search lists Wwise sounds whose length matches the video's, first
// in the cutscene and logo banks, and on request in all banks.

// MatchTol is how far a sound's length may be from the video's.
// One frame at 30 fps is 0.033 s; the real matches are within that.
const (
	MatchTol    = 70 * time.Millisecond
	MatchTolAll = 40 * time.Millisecond
	MaxResults  = 8
)

// IsVideoBank picks the banks searched by default.
func IsVideoBank(name string) bool {
	n := strings.ToLower(name)
	return strings.Contains(n, "cutscene") || strings.Contains(n, "intro_logo") ||
		strings.Contains(n, "video") || strings.Contains(n, "cinematic")
}

// Source is one Wwise sound with its length.
type Source struct {
	Bank     string
	BankID   stingray.FileID
	Object   uint32
	SourceID uint32          // the .wem ID
	Stream   stingray.FileID // zero when the sound is inside the bank
	Duration time.Duration
	Channels int
}

// Index holds the lengths of the Wwise sounds of one data dir. The zero
// value is ready to use; it is safe for concurrent use.
type Index struct {
	mu      sync.Mutex
	dd      *stingray.DataDir
	scanned map[stingray.FileID]bool // banks already read
	sources []Source
	// events: Wwise event id -> the sounds it plays, per bank read
	events map[uint32][]eventSounds
}

type eventSounds struct {
	bankID  stingray.FileID
	sources []uint32
}

func (ix *Index) reset(dd *stingray.DataDir) {
	if ix.dd != dd {
		ix.dd = dd
		ix.scanned = map[stingray.FileID]bool{}
		ix.sources = nil
		ix.events = map[uint32][]eventSounds{}
	}
}

// scan reads the banks (only video banks unless all) not yet read.
func (ix *Index) scan(dd *stingray.DataDir, lookupHash func(stingray.Hash) string, all bool, progress func(string)) {
	ix.mu.Lock()
	defer ix.mu.Unlock()
	ix.reset(dd)
	var banks []stingray.FileID
	for id := range dd.Files {
		if id.Type != stingray.Sum("wwise_bank") || ix.scanned[id] {
			continue
		}
		if !all && !IsVideoBank(lookupHash(id.Name)) {
			continue
		}
		banks = append(banks, id)
	}
	slices.SortFunc(banks, func(a, b stingray.FileID) int { return a.Name.Cmp(b.Name) })
	for i, id := range banks {
		if progress != nil && i%10 == 0 {
			progress(fmt.Sprintf("Reading sound banks %v/%v", i, len(banks)))
		}
		ix.scanned[id] = true
		srcs, events := readBankSources(dd, id, lookupHash(id.Name))
		ix.sources = append(ix.sources, srcs...)
		for ev, s := range events {
			ix.events[ev] = append(ix.events[ev], eventSounds{bankID: id, sources: s})
		}
	}
}

// readBankSources returns the bank's sounds with their lengths, and what
// sources each of its events plays.
func readBankSources(dd *stingray.DataDir, bankID stingray.FileID, bankName string) ([]Source, map[uint32][]uint32) {
	data, err := dd.Read(bankID, stingray.DataMain)
	if err != nil {
		return nil, nil
	}
	raw, err := stingray_wwise.OpenRawBnk(bytes.NewReader(data))
	if err != nil {
		return nil, nil
	}
	rawData, err := io.ReadAll(raw)
	if err != nil {
		return nil, nil
	}
	hirc, err := wwise.ParseHirc(rawData, &stingray_wwise.BkhdKey)
	if err != nil {
		return nil, nil
	}
	var bnk *wwise.Bnk // opened only if a sound lives in the bank
	var out []Source
	seen := map[uint32]bool{}
	for _, e := range hirc.Entries {
		for _, s := range hirc.Sources(e) {
			if seen[s.SourceID] {
				continue
			}
			seen[s.SourceID] = true
			info := Source{Bank: bankName, BankID: bankID, Object: e.ID, SourceID: s.SourceID}
			streamID := stingray.FileID{
				Name: stingray.Sum(path.Join(path.Dir(bankName), fmt.Sprint(s.SourceID))),
				Type: stingray.Sum("wwise_stream"),
			}
			var head []byte
			if files, ok := dd.Files[streamID]; ok && len(files) > 0 {
				info.Stream = streamID
				typ := stingray.DataMain
				if files[0].Exists(stingray.DataStream) {
					typ = stingray.DataStream
				}
				head, _ = dd.ReadAtMost(streamID, typ, 8192)
			} else {
				if bnk == nil {
					bnk, _ = wwise.OpenBnk(bytes.NewReader(rawData), &stingray_wwise.BkhdKey)
				}
				if bnk == nil {
					continue
				}
				head = bankFile(bnk, s.SourceID, 8192)
			}
			wi, err := wwise.ReadWemInfo(head)
			if err != nil || wi.Samples <= 0 {
				continue
			}
			info.Duration, info.Channels = wi.Duration(), wi.Channels
			out = append(out, info)
		}
	}
	return out, hirc.EventSources()
}

// bankFile returns (up to n bytes of) the bank-embedded .wem with this ID.
func bankFile(bnk *wwise.Bnk, id uint32, n int64) []byte {
	for i := 0; i < bnk.NumFiles(); i++ {
		if bnk.FileID(i) != id {
			continue
		}
		r, err := bnk.OpenFile(i)
		if err != nil {
			return nil
		}
		var buf bytes.Buffer
		if n < 0 {
			_, _ = io.Copy(&buf, r)
		} else {
			_, _ = io.CopyN(&buf, r, n)
		}
		return buf.Bytes()
	}
	return nil
}

// match lists the indexed sounds whose length is within tol of d, best
// first. Sounds of non-video banks (indexed by an earlier search with all)
// are left out unless all is set.
func (ix *Index) match(d, tol time.Duration, all bool) []Source {
	ix.mu.Lock()
	defer ix.mu.Unlock()
	var out []Source
	for _, s := range ix.sources {
		if !all && !IsVideoBank(s.Bank) {
			continue
		}
		if diff := s.Duration - d; diff >= -tol && diff <= tol {
			out = append(out, s)
		}
	}
	score := func(s Source) float64 {
		v := math.Abs((s.Duration - d).Seconds())
		if IsVideoBank(s.Bank) {
			v -= 0.01 // a cutscene sound beats an equally close other one
		}
		if strings.Contains(s.Bank, "/us/") {
			v -= 0.001 // English first when every language matches
		}
		return v
	}
	slices.SortStableFunc(out, func(a, b Source) int {
		sa, sb := score(a), score(b)
		switch {
		case sa < sb:
			return -1
		case sa > sb:
			return 1
		}
		return 0
	})
	if len(out) > MaxResults {
		out = out[:MaxResults]
	}
	return out
}

// Match is a sound whose length matches a video.
type Match struct {
	Source
	Diff time.Duration // sound length - video length
}

// Find returns the sounds matching a video of length d, best first. Only
// the cutscene and logo banks are read unless all is set.
func (ix *Index) Find(dd *stingray.DataDir, lookupHash func(stingray.Hash) string, d time.Duration, all bool, progress func(string)) []Match {
	if dd == nil {
		return nil
	}
	ix.scan(dd, lookupHash, all, progress)
	tol := MatchTol
	if all {
		tol = MatchTolAll
	}
	var out []Match
	for _, s := range ix.match(d, tol, all) {
		out = append(out, Match{Source: s, Diff: s.Duration - d})
	}
	return out
}

// Wem reads the sound's .wem data.
func (s Source) Wem(dd *stingray.DataDir) ([]byte, error) {
	if s.Stream != (stingray.FileID{}) {
		files := dd.Files[s.Stream]
		typ := stingray.DataMain
		if len(files) > 0 && files[0].Exists(stingray.DataStream) {
			typ = stingray.DataStream
		}
		return dd.Read(s.Stream, typ)
	}
	data, err := dd.Read(s.BankID, stingray.DataMain)
	if err != nil {
		return nil, err
	}
	bnk, err := stingray_wwise.OpenBnk(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	b := bankFile(bnk, s.SourceID, -1)
	if b == nil {
		return nil, fmt.Errorf("sound %v not found in bank", s.SourceID)
	}
	return b, nil
}

// FindEvent returns the sounds a Wwise event plays. Only the cutscene and
// logo banks are read unless all is set (reading every bank takes a while
// the first time, hence progress).
func (ix *Index) FindEvent(dd *stingray.DataDir, lookupHash func(stingray.Hash) string, event uint32, all bool, progress func(string)) []Source {
	if dd == nil || event == 0 {
		return nil
	}
	ix.scan(dd, lookupHash, all, progress)
	out, _ := ix.eventSources(event)
	return out
}

// eventSources looks up an event in the banks read so far. ok is false
// when no bank read holds the event.
func (ix *Index) eventSources(event uint32) (out []Source, ok bool) {
	ix.mu.Lock()
	defer ix.mu.Unlock()
	hits, ok := ix.events[event]
	for _, h := range hits {
		for _, id := range h.sources {
			if i := slices.IndexFunc(ix.sources, func(s Source) bool { return s.BankID == h.bankID && s.SourceID == id }); i >= 0 {
				out = append(out, ix.sources[i])
			}
		}
	}
	return out, ok
}

// FindSource returns the indexed sound with this .wem source id, or
// false. Only the cutscene and logo banks are read unless all is set.
func (ix *Index) FindSource(dd *stingray.DataDir, lookupHash func(stingray.Hash) string, sourceID uint32, all bool, progress func(string)) (Source, bool) {
	if dd == nil {
		return Source{}, false
	}
	ix.scan(dd, lookupHash, all, progress)
	ix.mu.Lock()
	defer ix.mu.Unlock()
	for _, s := range ix.sources {
		if s.SourceID == sourceID {
			return s, true
		}
	}
	return Source{}, false
}
