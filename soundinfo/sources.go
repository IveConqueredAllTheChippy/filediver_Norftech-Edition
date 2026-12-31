// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package soundinfo

import (
	"slices"
	"sync"

	"github.com/xypwn/filediver/stingray"
)

// A single sound file does not say what plays it: that is in the sound banks, any of them.
// The first question reads them all, in the background (FORK.md 267).

// Source is what plays a sound file.
type Source struct {
	Events []Event
	Banks  []stingray.Hash // the banks these events are in
}

type sourceScan struct {
	dd   *stingray.DataDir
	done chan struct{}
	// by source id, the events and banks that play it; complete once done is closed
	events map[uint32][]uint32
	banks  map[uint32][]stingray.Hash
}

func (sc *sourceScan) add(bank stingray.Hash, eventSources map[uint32][]uint32) {
	for event, sources := range eventSources {
		for _, s := range sources {
			if !slices.Contains(sc.events[s], event) {
				sc.events[s] = append(sc.events[s], event)
			}
			if !slices.Contains(sc.banks[s], bank) {
				sc.banks[s] = append(sc.banks[s], bank)
			}
		}
	}
}

func (sc *sourceScan) run() {
	defer close(sc.done)
	var mu sync.Mutex
	var wg sync.WaitGroup
	banks := make(chan stingray.FileID)
	for range 2 {
		wg.Go(func() {
			for id := range banks {
				b, err := sc.dd.Read(id, stingray.DataMain)
				if err != nil {
					continue
				}
				h, err := readHirc(b)
				if err != nil {
					continue // a bank that can't be read is a bank less, nothing more
				}
				found := h.EventSources()
				mu.Lock()
				sc.add(id.Name, found)
				mu.Unlock()
			}
		})
	}
	for id := range sc.dd.Files {
		if id.Type == stingray.Sum("wwise_bank") {
			banks <- id
		}
	}
	close(banks)
	wg.Wait()
}

// Source says what plays the sound file with that source id. ok is false while the banks
// are still being read: ask again later.
func (ix *Index) Source(dd *stingray.DataDir, thinNames map[stingray.ThinHash]string, id uint32) (src Source, ok bool) {
	if dd == nil {
		return Source{}, true
	}
	ix.mu.Lock()
	defer ix.mu.Unlock()
	if ix.sources == nil || ix.sources.dd != dd {
		ix.sources = &sourceScan{dd: dd, done: make(chan struct{}), events: map[uint32][]uint32{}, banks: map[uint32][]stingray.Hash{}}
		go ix.sources.run()
	}
	select {
	case <-ix.sources.done:
	default:
		return Source{}, false
	}
	ix.load(dd, thinNames)
	for _, e := range ix.sources.events[id] {
		src.Events = append(src.Events, ix.event(e))
	}
	sortEvents(src.Events)
	src.Banks = slices.SortedFunc(slices.Values(ix.sources.banks[id]), stingray.Hash.Cmp)
	return src, true
}
