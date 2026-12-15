// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package usedin

import (
	"bytes"
	"context"
	"encoding/binary"
	"runtime"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/xypwn/filediver/stingray"
)

// ScanHit is a file whose main data holds the searched 64-bit value.
type ScanHit struct {
	ID      stingray.FileID
	Offsets []int // first few byte offsets of the value (up to 8)
	Count   int
}

// ScanSkip lists types Scan does not read: media and bulk data that never hold
// resource names (textures, videos, audio, meshes...).
var ScanSkip = map[stingray.Hash]bool{
	stingray.Sum("texture"):        true,
	stingray.Sum("bik"):            true,
	stingray.Sum("bk2"):            true,
	stingray.Sum("wwise_stream"):   true,
	stingray.Sum("wwise_bank"):     true,
	stingray.Sum("animation"):      true,
	stingray.Sum("strings"):        true,
	stingray.Sum("font"):           true,
	stingray.Sum("ttf"):            true,
	stingray.Sum("geometry_group"): true,
	stingray.Sum("bones"):          true,
}

// Scan reads the main data of every file of ids (except ScanSkip types and
// files over maxSize bytes, 0: no limit) and returns the files that hold the
// little-endian 64-bit value v anywhere, with where. It finds references no
// reader knows, such as entity data naming a unit; a hit may also be chance,
// though for a 64-bit name hash that is very rare. self is left out.
func Scan(ctx context.Context, ids []stingray.FileID, read ReadMain, size func(stingray.FileID) int, maxSize int, v uint64, self stingray.FileID, progress func(done, total int)) ([]ScanHit, error) {
	var needle [8]byte
	binary.LittleEndian.PutUint64(needle[:], v)
	var todo []stingray.FileID
	for _, id := range ids {
		if id == self || ScanSkip[id.Type] {
			continue
		}
		if maxSize > 0 && size != nil && size(id) > maxSize {
			continue
		}
		todo = append(todo, id)
	}
	var (
		mu   sync.Mutex
		hits []ScanHit
		next atomic.Int64
		done atomic.Int64
		wg   sync.WaitGroup
	)
	for range max(1, runtime.NumCPU()-1) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				i := int(next.Add(1) - 1)
				if i >= len(todo) || ctx.Err() != nil {
					return
				}
				id := todo[i]
				if data, err := read(id); err == nil {
					if h, ok := find(data, needle[:]); ok {
						h.ID = id
						mu.Lock()
						hits = append(hits, h)
						mu.Unlock()
					}
				}
				d := int(done.Add(1))
				if progress != nil {
					progress(d, len(todo))
				}
			}
		}()
	}
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	slices.SortFunc(hits, func(a, b ScanHit) int {
		if a.ID.Type != b.ID.Type {
			return cmpU64(a.ID.Type.Value, b.ID.Type.Value)
		}
		return a.ID.Cmp(b.ID)
	})
	return hits, nil
}

func find(data, needle []byte) (ScanHit, bool) {
	var h ScanHit
	off := 0
	for {
		i := bytes.Index(data[off:], needle)
		if i < 0 {
			break
		}
		if len(h.Offsets) < 8 {
			h.Offsets = append(h.Offsets, off+i)
		}
		h.Count++
		off += i + 1
	}
	return h, h.Count > 0
}
