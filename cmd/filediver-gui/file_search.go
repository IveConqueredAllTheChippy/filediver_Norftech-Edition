// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package main

// The Browser's search (FORK.md 200). The names of a build's files are put in
// order once, when the build is opened, so a search only walks them and its
// results need no sorting. The walk is shared out over the CPU's cores.

import (
	"cmp"
	"runtime"
	"slices"
	"strings"
	"sync"

	"github.com/xypwn/filediver/cmd/filediver-gui/textutils"
	"github.com/xypwn/filediver/stingray"
)

// fileSearchEntry is one file with the texts a search looks in.
type fileSearchEntry struct {
	id    stingray.FileID
	texts [3]string // lower-case: known name, hash name, name with armour label ("" if none)
	ascii bool      // texts hold only ASCII
}

// fileSearchIndex holds a build's files ordered by known name.
type fileSearchIndex struct {
	entries []fileSearchEntry
	posOnce sync.Once
	pos     map[stingray.FileID]int32 // for the archive filter, made when first needed
}

// parallelChunks splits 0..n into ranges and runs f on them, one goroutine per core.
func parallelChunks(n int, f func(chunk, from, to int)) (chunks int) {
	const minChunk = 2048
	chunks = max(1, min(runtime.GOMAXPROCS(0), n/minChunk))
	var wg sync.WaitGroup
	for c := 1; c < chunks; c++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			f(c, n*c/chunks, n*(c+1)/chunks)
		}()
	}
	f(0, 0, n/chunks)
	wg.Wait()
	return chunks
}

// newFileSearchIndex makes the index. texts returns a file's three lower-case texts
// and must be safe to call from several goroutines.
func newFileSearchIndex(ids []stingray.FileID, texts func(stingray.FileID) [3]string) *fileSearchIndex {
	x := &fileSearchIndex{entries: make([]fileSearchEntry, len(ids))}
	byName := func(a, b fileSearchEntry) int {
		return cmp.Or(strings.Compare(a.texts[0], b.texts[0]), a.id.Cmp(b.id))
	}
	var bounds [][2]int
	var mu sync.Mutex
	parallelChunks(len(ids), func(_, from, to int) {
		for i := from; i < to; i++ {
			t := texts(ids[i])
			x.entries[i] = fileSearchEntry{id: ids[i], texts: t, ascii: textutils.IsASCII(t[:]...)}
		}
		slices.SortFunc(x.entries[from:to], byName)
		mu.Lock()
		bounds = append(bounds, [2]int{from, to})
		mu.Unlock()
	})
	// Merge the sorted chunks, two neighbours at a time.
	slices.SortFunc(bounds, func(a, b [2]int) int { return a[0] - b[0] })
	src, dst := x.entries, make([]fileSearchEntry, len(ids))
	for len(bounds) > 1 {
		var next [][2]int
		var wg sync.WaitGroup
		for i := 0; i < len(bounds); i += 2 {
			if i+1 == len(bounds) {
				copy(dst[bounds[i][0]:bounds[i][1]], src[bounds[i][0]:bounds[i][1]])
				next = append(next, bounds[i])
				continue
			}
			l, r := bounds[i], bounds[i+1]
			next = append(next, [2]int{l[0], r[1]})
			wg.Add(1)
			go func() {
				defer wg.Done()
				a, b, out := src[l[0]:l[1]], src[r[0]:r[1]], dst[l[0]:r[1]]
				for k := range out {
					if len(b) == 0 || (len(a) > 0 && byName(a[0], b[0]) <= 0) {
						out[k], a = a[0], a[1:]
					} else {
						out[k], b = b[0], b[1:]
					}
				}
			}()
		}
		wg.Wait()
		src, dst, bounds = dst, src, next
	}
	x.entries = src
	return x
}

// position returns where id is in entries (-1: not a file of the build).
func (x *fileSearchIndex) position(id stingray.FileID) int {
	x.posOnce.Do(func() {
		x.pos = make(map[stingray.FileID]int32, len(x.entries))
		for i := range x.entries {
			x.pos[x.entries[i].id] = int32(i)
		}
	})
	if p, ok := x.pos[id]; ok {
		return int(p)
	}
	return -1
}

// fileSearchFilter narrows a search down; every field may be left out.
type fileSearchFilter struct {
	only    []bool // by position: only files marked true
	types   map[stingray.Hash]struct{}
	held    map[stingray.FileID]bool
	matches func(stingray.FileID) (bool, error) // asked last; called from several goroutines
}

// search appends the matching files to out, ordered by known name. When
// filter.matches fails, the results before the failing file and the error are returned.
func (x *fileSearchIndex) search(out []stingray.FileID, query textutils.Query, filter fileSearchFilter) ([]stingray.FileID, error) {
	pos, err := x.positions(query, filter)
	out = slices.Grow(out, len(pos))
	for _, i := range pos {
		out = append(out, x.entries[i].id)
	}
	return out, err
}

// positions is search, giving the places of the matching files in entries.
func (x *fileSearchIndex) positions(query textutils.Query, filter fileSearchFilter) ([]int32, error) {
	n := len(x.entries)
	if query.Empty() && filter.only == nil && len(filter.types) == 0 && filter.held == nil && filter.matches == nil {
		out := make([]int32, n)
		for i := range out {
			out[i] = int32(i)
		}
		return out, nil
	}
	found := make([][]int32, runtime.GOMAXPROCS(0)+1)
	errs := make([]error, len(found))
	chunks := parallelChunks(n, func(c, from, to int) {
		var res []int32
		for i := from; i < to; i++ {
			e := &x.entries[i]
			if filter.only != nil && !filter.only[i] {
				continue
			}
			if len(filter.types) > 0 {
				if _, ok := filter.types[e.id.Type]; !ok {
					continue
				}
			}
			if filter.held != nil && !filter.held[e.id] {
				continue
			}
			if !query.MatchesAnyLower(e.ascii, e.texts[:]...) {
				continue
			}
			if filter.matches != nil {
				ok, err := filter.matches(e.id)
				if err != nil {
					errs[c] = err
					break
				}
				if !ok {
					continue
				}
			}
			res = append(res, int32(i))
		}
		found[c] = res
	})
	var out []int32
	for c := range chunks {
		out = append(out, found[c]...)
		if errs[c] != nil {
			return out, errs[c]
		}
	}
	return out, nil
}
