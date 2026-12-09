// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package app

import (
	"context"
	"crypto/sha1"
	"encoding/binary"
	"encoding/gob"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sync"

	"github.com/xypwn/filediver/buildarchive"
	"github.com/xypwn/filediver/stingray"
)

// VersionHistory records, for every game file in a game version archive, in
// which builds it exists and in which builds its stored bytes changed.
// It covers a prefix of the store's builds (all of them once a scan is done).
type VersionHistory struct {
	// Builds scanned, in store order: label and index file size of each.
	Builds []VersionHistoryBuild
	// Runs of builds per game file, in build order.
	Files map[stingray.FileID][]VersionRun

	// Part states of the last scanned build, so that a later scan of new
	// builds only hashes what changed place.
	last map[partKey]partState
}

// VersionHistoryBuild names one scanned build.
type VersionHistoryBuild struct {
	Label     string
	IndexSize int64
}

// VersionRun is a stretch of consecutive builds that all contain a game file
// with the same stored bytes.
type VersionRun struct {
	First, Last int // indices into [VersionHistory.Builds], inclusive
	// ContentID identifies the contents of the file's main, stream and GPU
	// parts (a hash of their sizes and SHA-1s). Equal IDs mean equal contents.
	ContentID uint64
}

// RunIndex returns the index of the run in runs that holds build (an index into
// [VersionHistory.Builds]), or -1 if none does.
func RunIndex(runs []VersionRun, build int) int {
	return slices.IndexFunc(runs, func(r VersionRun) bool { return r.First <= build && build <= r.Last })
}

// Versions returns the runs of id (nil if it is in no scanned build).
func (h *VersionHistory) Versions(id stingray.FileID) []VersionRun {
	if h == nil {
		return nil
	}
	return h.Files[id]
}

// clone returns a copy of h that shares nothing it could change.
func (h *VersionHistory) clone() *VersionHistory {
	c := &VersionHistory{
		Builds: slices.Clone(h.Builds),
		Files:  make(map[stingray.FileID][]VersionRun, len(h.Files)),
		last:   maps.Clone(h.last),
	}
	for id, runs := range h.Files {
		c.Files[id] = slices.Clone(runs)
	}
	return c
}

// Matches reports whether h's builds are the first builds of store,
// unchanged, so that a scan can continue from h.
func (h *VersionHistory) Matches(store *buildarchive.Store) bool {
	if len(h.Builds) > len(store.Builds) {
		return false
	}
	for i, hb := range h.Builds {
		b := store.Builds[i]
		if hb.Label != b.Label() || hb.IndexSize != b.IndexSize() {
			return false
		}
	}
	return true
}

// add appends the contents of the next build.
func (h *VersionHistory) add(b *buildarchive.Build, ids map[stingray.FileID]uint64) {
	idx := len(h.Builds)
	h.Builds = append(h.Builds, VersionHistoryBuild{Label: b.Label(), IndexSize: b.IndexSize()})
	for id, cid := range ids {
		runs := h.Files[id]
		if n := len(runs); n > 0 && runs[n-1].Last == idx-1 && runs[n-1].ContentID == cid {
			runs[n-1].Last = idx
		} else {
			runs = append(runs, VersionRun{First: idx, Last: idx, ContentID: cid})
		}
		h.Files[id] = runs
	}
}

// partKey names one part (main, stream or GPU) of a game file.
type partKey struct {
	id  stingray.FileID
	typ stingray.DataType
}

// partState is what a scan remembers about a part from the build before:
// where its bytes were stored, and the SHA-1 of its contents.
type partState struct {
	placement [sha1.Size]byte
	content   [sha1.Size]byte
}

// scanPlacements opens one build's data directory and computes, for every
// part of every game file, an ID of where its bytes are stored (see
// [buildarchive.Build.RangeID]). Parts with the same placement ID in two
// builds have the same contents.
func scanPlacements(ctx context.Context, b *buildarchive.Build) (*stingray.DataDir, map[partKey][sha1.Size]byte, error) {
	fsys, err := b.DataFS()
	if err != nil {
		return nil, nil, err
	}
	dd, err := stingray.OpenDataDirFS(ctx, fsys, b.Label(), nil)
	if err != nil {
		return nil, nil, err
	}
	out := make(map[partKey][sha1.Size]byte, len(dd.Files))
	for id, infos := range dd.Files {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		for typ := range stingray.NumDataType {
			if !infos[0].Exists(typ) {
				continue
			}
			ranges, err := dd.RawRanges(infos[0], typ)
			if err != nil {
				return nil, nil, fmt.Errorf("%v: %016x.%016x: %w", b.Label(), id.Name.Value, id.Type.Value, err)
			}
			h := sha1.New()
			for _, r := range ranges {
				rid, err := b.RangeID("data/"+r.File, r.Offset, r.Size)
				if err != nil {
					return nil, nil, fmt.Errorf("%v: %w", b.Label(), err)
				}
				h.Write([]byte{byte(r.Compression)})
				h.Write(rid[:])
			}
			var pid [sha1.Size]byte
			h.Sum(pid[:0])
			out[partKey{id, typ}] = pid
		}
	}
	return dd, out, nil
}

// contentIDs works out the content ID of every game file of a build. Parts
// stored at the same place as in the build before (prev) keep their
// contents' SHA-1; all others are read and hashed, workers at a time.
// It returns the content IDs and the part states for the next build.
func contentIDs(ctx context.Context, dd *stingray.DataDir, placements map[partKey][sha1.Size]byte, prev map[partKey]partState, workers int) (map[stingray.FileID]uint64, map[partKey]partState, error) {
	states := make(map[partKey]partState, len(placements))
	var toHash []partKey
	for k, pid := range placements {
		if old, ok := prev[k]; ok && old.placement == pid {
			states[k] = old
		} else {
			toHash = append(toHash, k)
		}
	}

	hashes := make([][sha1.Size]byte, len(toHash))
	errs := make([]error, len(toHash))
	next := make(chan int)
	var wg sync.WaitGroup
	for range max(1, workers) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range next {
				k := toHash[i]
				data, err := dd.Read(k.id, k.typ)
				if err == nil {
					size := int(dd.Files[k.id][0].Files[k.typ].Size)
					if len(data) < size {
						err = fmt.Errorf("read %v of %v bytes", len(data), size)
					} else {
						hashes[i] = sha1.Sum(data[:size])
					}
				}
				if err != nil {
					errs[i] = fmt.Errorf("%016x.%016x %v: %w", k.id.Name.Value, k.id.Type.Value, k.typ, err)
				}
			}
		}()
	}
feed:
	for i := range toHash {
		select {
		case next <- i:
		case <-ctx.Done():
			break feed
		}
	}
	close(next)
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	if err := errors.Join(errs...); err != nil {
		return nil, nil, err
	}
	for i, k := range toHash {
		states[k] = partState{placement: placements[k], content: hashes[i]}
	}

	ids := make(map[stingray.FileID]uint64, len(dd.Files))
	var num [8]byte
	for id, infos := range dd.Files {
		h := sha1.New()
		for typ := range stingray.NumDataType {
			if !infos[0].Exists(typ) {
				continue
			}
			binary.LittleEndian.PutUint64(num[:], uint64(typ)<<32|uint64(infos[0].Files[typ].Size))
			h.Write(num[:])
			c := states[partKey{id, typ}].content
			h.Write(c[:])
		}
		ids[id] = binary.LittleEndian.Uint64(h.Sum(nil))
	}
	return ids, states, nil
}

// ScanVersionHistory scans the builds of store that prev (which may be nil)
// does not cover yet, at most maxBuilds of them (0: all), and returns the
// updated history; prev itself is not changed. workers (at least 1)
// is how many builds are opened at a time, and how many files are hashed at
// a time. onProgress, if not nil, is called after each build. When ctx is
// canceled or a build fails, the history of the builds before it is
// returned along with the error, so the work done so far can be kept.
//
// To tell real changes from files that only moved within their archive or
// bundle, a scan reads and hashes every file part stored at a different
// place than in the build before (and every part of the first build it
// scans). The first scan of a large archive therefore reads a good share of
// it; later scans only read new builds.
func ScanVersionHistory(ctx context.Context, store *buildarchive.Store, prev *VersionHistory, maxBuilds, workers int, onProgress func(done, total int)) (*VersionHistory, error) {
	h := &VersionHistory{Files: map[stingray.FileID][]VersionRun{}}
	if prev != nil && prev.Matches(store) {
		h = prev.clone()
	}
	todo := store.Builds[len(h.Builds):]
	if maxBuilds > 0 && len(todo) > maxBuilds {
		todo = todo[:maxBuilds]
	}
	if len(todo) == 0 {
		return h, nil
	}
	workers = max(1, workers)

	type opened struct {
		dd         *stingray.DataDir
		placements map[partKey][sha1.Size]byte
		err        error
	}
	var wg sync.WaitGroup
	defer wg.Wait() // runs after cancel below
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	results := make([]chan opened, len(todo))
	for i := range results {
		results[i] = make(chan opened, 1)
	}
	// At most workers builds are open and not yet merged, which bounds memory.
	slots := make(chan struct{}, workers)
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := range todo {
			select {
			case slots <- struct{}{}:
			case <-ctx.Done():
				return
			}
			wg.Add(1)
			go func() {
				defer wg.Done()
				dd, placements, err := scanPlacements(ctx, todo[i])
				results[i] <- opened{dd, placements, err}
			}()
		}
	}()

	states := h.last
	for i, b := range todo {
		var r opened
		select {
		case r = <-results[i]:
		case <-ctx.Done():
			return h, ctx.Err()
		}
		if r.err != nil {
			return h, r.err
		}
		ids, newStates, err := contentIDs(ctx, r.dd, r.placements, states, workers)
		if err != nil {
			return h, fmt.Errorf("%v: %w", b.Label(), err)
		}
		states = newStates
		h.add(b, ids)
		h.last = states
		<-slots
		if onProgress != nil {
			onProgress(len(h.Builds), len(store.Builds))
		}
	}
	return h, nil
}

// versionHistoryFormat changes whenever the saved form or the meaning of
// content IDs changes, so old caches are ignored.
const versionHistoryFormat = 2

type savedVersionHistory struct {
	Format  int
	History *VersionHistory
	Last    []savedPart
}

type savedPart struct {
	ID                 stingray.FileID
	Type               stingray.DataType
	Placement, Content [sha1.Size]byte
}

// VersionHistoryCachePath is where the version history of the store in
// storeDir is saved.
func VersionHistoryCachePath(storeDir string) (string, error) {
	cacheDir, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	abs, err := filepath.Abs(storeDir)
	if err != nil {
		return "", err
	}
	sum := sha1.Sum([]byte(filepath.Clean(abs)))
	return filepath.Join(cacheDir, "filediver", "version-history", fmt.Sprintf("%x.gob", sum[:8])), nil
}

// LoadVersionHistory reads a saved history. It returns (nil, nil) if there
// is none, or it is from an older format.
func LoadVersionHistory(path string) (*VersionHistory, error) {
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	defer f.Close()
	var saved savedVersionHistory
	if err := gob.NewDecoder(f).Decode(&saved); err != nil {
		return nil, fmt.Errorf("reading version history %v: %w", path, err)
	}
	if saved.Format != versionHistoryFormat || saved.History == nil {
		return nil, nil
	}
	if saved.History.Files == nil {
		saved.History.Files = map[stingray.FileID][]VersionRun{}
	}
	if len(saved.Last) > 0 {
		saved.History.last = make(map[partKey]partState, len(saved.Last))
		for _, p := range saved.Last {
			saved.History.last[partKey{p.ID, p.Type}] = partState{p.Placement, p.Content}
		}
	}
	return saved.History, nil
}

// SaveVersionHistory writes h to path, replacing the file only once it is
// written completely.
func SaveVersionHistory(path string, h *VersionHistory) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	saved := savedVersionHistory{Format: versionHistoryFormat, History: h}
	for k, st := range h.last {
		saved.Last = append(saved.Last, savedPart{k.id, k.typ, st.placement, st.content})
	}
	if err := gob.NewEncoder(tmp).Encode(saved); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
