// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

// Package soundinfo tells what the game knows about a sound: which Wwise events of a sound
// bank play it, how far they can be heard, how long they last and whether they loop. The
// numbers are in the build's wwise_metadata files (one for effects, one per language).
package soundinfo

import (
	"bytes"
	"cmp"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/xypwn/filediver/extractor/inspect"
	"github.com/xypwn/filediver/stingray"
	stingray_wwise "github.com/xypwn/filediver/stingray/wwise"
	"github.com/xypwn/filediver/wwise"
)

// The loop word of a wwise_metadata record.
const (
	loopNone  = 0
	loopAll   = 1
	loopMixed = 2
)

// noRadius is above any real hearing distance: the game writes a huge number for sounds that
// are not placed in the world.
const noRadius = 1e6

// Event is one Wwise event that plays a sound.
type Event struct {
	ID   uint32
	Name string // "" when it is not known
	// Info is the event's wwise_metadata record, nil when the build has none for it.
	Info *inspect.WwiseMetaRow
}

// Label is the event's name, or its id.
func (e Event) Label() string {
	if e.Name != "" {
		return e.Name
	}
	return fmt.Sprintf("event %08x", e.ID)
}

// Describe says in plain words what is known about the event, "" when nothing is.
func (e Event) Describe() string {
	if e.Info == nil {
		return ""
	}
	var parts []string
	switch r := e.Info.MaxRadius; {
	case e.Info.Flags[1] == 1:
		parts = append(parts, "2D (not placed in the world)")
	case r > 0 && r < noRadius:
		parts = append(parts, fmt.Sprintf("heard up to %.4g m away", r))
	}
	lo, hi := min(e.Info.DurationMin, e.Info.DurationMax), max(e.Info.DurationMin, e.Info.DurationMax)
	loop := e.Info.Flags[0]
	switch {
	case loop == loopAll:
		parts = append(parts, "loops")
	case hi <= 0 || hi >= noRadius:
	case fmt.Sprintf("%.1f", lo) == fmt.Sprintf("%.1f", hi):
		parts = append(parts, fmt.Sprintf("%.1f s", hi))
	default:
		parts = append(parts, fmt.Sprintf("%.1f to %.1f s", lo, hi))
	}
	if loop == loopMixed {
		parts = append(parts, "partly loops")
	}
	return strings.Join(parts, ", ")
}

// Index holds the event names and wwise_metadata of one build. The zero value is ready; it
// reads the files on first use and again when another build is asked for.
type Index struct {
	mu    sync.Mutex
	dd    *stingray.DataDir
	names map[uint32]string
	meta  map[uint32]inspect.WwiseMetaRow

	sources *sourceScan // FORK.md 267
}

func (ix *Index) load(dd *stingray.DataDir, thinNames map[stingray.ThinHash]string) {
	if ix.names == nil {
		// Wwise ids are the FNV-1 hash of the lower-case name; the known thin names
		// include the Wwise names.
		ix.names = make(map[uint32]string, len(thinNames))
		for _, n := range thinNames {
			id := wwise.FNV1Hash32(strings.ToLower(n))
			if have, ok := ix.names[id]; !ok || n < have {
				ix.names[id] = n
			}
		}
	}
	if ix.dd == dd && ix.meta != nil {
		return
	}
	ix.dd, ix.meta = dd, map[uint32]inspect.WwiseMetaRow{}
	if dd == nil {
		return
	}
	var files []stingray.FileID
	for id := range dd.Files {
		if id.Type == stingray.Sum("wwise_metadata") {
			files = append(files, id)
		}
	}
	slices.SortFunc(files, func(a, b stingray.FileID) int { return cmp.Compare(a.Name.Value, b.Name.Value) })
	for _, id := range files {
		b, err := dd.Read(id, stingray.DataMain)
		if err != nil {
			continue
		}
		rows, err := inspect.WwiseMetadata(b)
		if err != nil {
			continue
		}
		for _, r := range rows {
			if _, ok := ix.meta[r.Event]; !ok {
				ix.meta[r.Event] = r
			}
		}
	}
}

func readHirc(bank []byte) (*wwise.Hirc, error) {
	raw, err := stingray_wwise.OpenRawBnk(bytes.NewReader(bank))
	if err != nil {
		return nil, err
	}
	return wwise.ReadHirc(raw, &stingray_wwise.BkhdKey)
}

// event tells what is known about an event. ix.mu is held and the index loaded.
func (ix *Index) event(id uint32) Event {
	ev := Event{ID: id, Name: ix.names[id]}
	if r, ok := ix.meta[id]; ok {
		ev.Info = &r
	}
	return ev
}

func sortEvents(evs []Event) {
	slices.SortFunc(evs, func(a, b Event) int {
		return cmp.Or(cmp.Compare(a.Label(), b.Label()), cmp.Compare(a.ID, b.ID))
	})
}

// BankEvents lists, for the sounds of a wwise_bank file, the events that play them. The keys
// are the ids [stingray_wwise.BnkGetAllReferencedStreamData] gives the sounds: the source id,
// or the id of the bank's Sound object.
func (ix *Index) BankEvents(dd *stingray.DataDir, thinNames map[stingray.ThinHash]string, bank []byte) (map[uint32][]Event, error) {
	h, err := readHirc(bank)
	if err != nil {
		return nil, err
	}
	ix.mu.Lock()
	defer ix.mu.Unlock()
	ix.load(dd, thinNames)

	bySource := map[uint32][]Event{}
	for id, sources := range h.EventSources() {
		ev := ix.event(id)
		slices.Sort(sources)
		for _, s := range slices.Compact(sources) {
			bySource[s] = append(bySource[s], ev)
		}
	}
	for _, evs := range bySource {
		sortEvents(evs)
	}
	for _, e := range h.Entries {
		if e.Type != wwise.BnkHircObjectSound {
			continue
		}
		for _, s := range h.Sources(e) {
			if evs := bySource[s.SourceID]; len(evs) > 0 {
				bySource[e.ID] = evs
			}
		}
	}
	return bySource, nil
}
