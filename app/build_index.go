// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package app

// BuildIndex (FORK.md 202) says which builds of a game version archive hold a file.
// It is made from the builds' file tables alone, so it needs a small part of the reading
// a [VersionHistory] does; in return it sees a changed file only when a size changed.

import (
	"context"
	"encoding/gob"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/xypwn/filediver/buildarchive"
	"github.com/xypwn/filediver/stingray"
)

// BuildRun is a stretch of consecutive builds that all hold a file with the same sizes.
type BuildRun struct {
	First, Last uint16 // indices into [BuildIndex.Builds], inclusive
	Sizes       [stingray.NumDataType]uint32
}

// Size is the file's size in these builds, all parts together.
func (r BuildRun) Size() int64 {
	var n int64
	for _, s := range r.Sizes {
		n += int64(s)
	}
	return n
}

// BuildIndex lists, for every file of the builds it covers, the builds that hold it.
// It is not changed once made.
type BuildIndex struct {
	Builds []VersionHistoryBuild
	Files  map[stingray.FileID][]BuildRun
}

// Covers reports whether the index was made from exactly the store's builds.
func (x *BuildIndex) Covers(store *buildarchive.Store) bool {
	return x != nil && slices.EqualFunc(x.Builds, store.Builds, sameBuild)
}

func sameBuild(x VersionHistoryBuild, b *buildarchive.Build) bool {
	return x.Label == b.Label() && x.IndexSize == b.IndexSize()
}

// BuildPresence sums up in which builds a file is.
type BuildPresence struct {
	First, Last int // indices of the first and last build that hold it
	Count       int // builds that hold it
	Gaps        int // times it went missing and came back, not counting test branches
	SizeChanges int // times its size changed from one build that holds it to the next
}

// Presence sums up runs, which must not be empty.
func (x *BuildIndex) Presence(runs []BuildRun) BuildPresence {
	p := BuildPresence{First: int(runs[0].First), Last: int(runs[len(runs)-1].Last)}
	for i, r := range runs {
		p.Count += int(r.Last-r.First) + 1
		if i > 0 {
			if x.anyMainBuild(int(runs[i-1].Last)+1, int(r.First)) {
				p.Gaps++
			}
			if r.Sizes != runs[i-1].Sizes {
				p.SizeChanges++
			}
		}
	}
	return p
}

// anyMainBuild says whether one of the builds from (inclusive) to to (exclusive) is of the
// main branch. The archive's test branch builds lack thousands of files that the main
// builds before and after them have.
func (x *BuildIndex) anyMainBuild(from, to int) bool {
	for _, b := range x.Builds[from:to] {
		if !strings.Contains(b.Label, " ") { // see [buildarchive.Build.Label]
			return true
		}
	}
	return false
}

// In returns the run holding build (nil if the file is not in that build).
func In(runs []BuildRun, build int) *BuildRun {
	for i := range runs {
		if int(runs[i].First) <= build && build <= int(runs[i].Last) {
			return &runs[i]
		}
	}
	return nil
}

// scanCacheBytes is the memory for unpacked chunks during a scan.
const scanCacheBytes = 256 << 20

type fileSizes = [stingray.NumDataType]uint32

// tableEntry is one file listed in an archive's table of contents.
type tableEntry struct {
	id    stingray.FileID
	sizes fileSizes
}

// tableScanner reads the file tables of a store's builds. Tables that are stored in the
// same chunks as in a build read before are not read again.
type tableScanner struct {
	workers int
	sizes   map[[20]byte]int64        // table size by the chunk an archive starts with
	tables  map[[20]byte][]tableEntry // table by where it is stored
}

// build returns the files of b with their sizes.
func (s *tableScanner) build(ctx context.Context, b *buildarchive.Build) (map[stingray.FileID]fileSizes, error) {
	fsys, err := b.DataFS()
	if err != nil {
		return nil, err
	}
	if _, err := fs.Stat(fsys, "9ba626afa44a3aa3"); errors.Is(err, fs.ErrNotExist) {
		// The slim edition keeps its archives in bundles.
		dd, err := stingray.OpenDataDirFS(ctx, fsys, b.Label(), nil)
		if err != nil {
			return nil, err
		}
		out := make(map[stingray.FileID]fileSizes, len(dd.Files))
		for id, infos := range dd.Files {
			var sz fileSizes
			for t := range sz {
				sz[t] = infos[0].Files[t].Size
			}
			out[id] = sz
		}
		return out, nil
	} else if err != nil {
		return nil, err
	}

	// Loose archives, in the order [stingray.OpenDataDirFS] reads them.
	ents, err := fs.ReadDir(fsys, ".")
	if err != nil {
		return nil, err
	}
	var names []string
	for _, e := range ents {
		if e.Type().IsRegular() && path.Ext(e.Name()) == "" {
			names = append(names, e.Name())
		}
	}
	tables := make([][]tableEntry, len(names))
	errs := make([]error, len(names))
	var mu sync.Mutex // guards s.sizes and s.tables
	next := make(chan int)
	var wg sync.WaitGroup
	for range max(1, s.workers) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range next {
				tables[i], errs[i] = s.archive(&mu, b, fsys, names[i])
			}
		}()
	}
feed:
	for i := range names {
		select {
		case next <- i:
		case <-ctx.Done():
			break feed
		}
	}
	close(next)
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	n := 0
	for _, t := range tables {
		n = max(n, len(t))
	}
	out := make(map[stingray.FileID]fileSizes, n)
	for _, t := range tables {
		for _, e := range t {
			if _, ok := out[e.id]; !ok { // the first archive counts, as in the Browser
				out[e.id] = e.sizes
			}
		}
	}
	return out, nil
}

func (s *tableScanner) archive(mu *sync.Mutex, b *buildarchive.Build, fsys fs.FS, name string) ([]tableEntry, error) {
	full := "data/" + name
	start, err := b.RangeID(full, 0, 1)
	if err != nil {
		return nil, err
	}
	mu.Lock()
	size, known := s.sizes[start]
	mu.Unlock()
	if known {
		if at, err := b.RangeID(full, 0, size); err == nil {
			mu.Lock()
			t, ok := s.tables[at]
			mu.Unlock()
			if ok {
				return t, nil
			}
		}
	}
	f, err := fsys.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	ar, err := stingray.LoadArchive(name, f)
	if err != nil {
		return nil, fmt.Errorf("%v: %w", name, err)
	}
	t := make([]tableEntry, len(ar.Files))
	for i, fd := range ar.Files {
		t[i] = tableEntry{fd.ID, fd.Sizes}
	}
	size = int64(ar.TableSize())
	at, err := b.RangeID(full, 0, size)
	if err != nil {
		return nil, err
	}
	mu.Lock()
	s.sizes[start], s.tables[at] = size, t
	mu.Unlock()
	return t, nil
}

// buildFiles gives back the files of build i of the index.
func (x *BuildIndex) buildFiles(i int) map[stingray.FileID]fileSizes {
	out := map[stingray.FileID]fileSizes{}
	for id, runs := range x.Files {
		if r := In(runs, i); r != nil {
			out[id] = r.Sizes
		}
	}
	return out
}

// UpdateBuildIndex makes the index of store's builds. Builds that prev (may be nil)
// covers are taken from it; prev is not changed. workers is how many archives are read at
// a time. onProgress (may be nil) is called after each build. When ctx is cancelled or a
// build can't be read, the index of the builds before it is returned with the error.
func UpdateBuildIndex(ctx context.Context, store *buildarchive.Store, prev *BuildIndex, workers int, onProgress func(done, total int)) (*BuildIndex, error) {
	if len(store.Builds) > math.MaxUint16 {
		return nil, errors.New("too many builds")
	}
	x := &BuildIndex{Files: map[stingray.FileID][]BuildRun{}}
	if prev != nil {
		// The usual case: prev covers the first builds, and new ones came after them.
		n := len(prev.Builds)
		if n <= len(store.Builds) && slices.EqualFunc(prev.Builds, store.Builds[:n], sameBuild) {
			x.Builds = slices.Clone(prev.Builds)
			x.Files = make(map[stingray.FileID][]BuildRun, len(prev.Files))
			for id, runs := range prev.Files {
				x.Files[id] = slices.Clone(runs)
			}
			prev = nil
		}
	}
	scan := &tableScanner{workers: workers, sizes: map[[20]byte]int64{}, tables: map[[20]byte][]tableEntry{}}
	// Read through a store of our own: the builds' chunk lists take a lot of memory
	// together, and here each can go as soon as its build is done.
	var own *buildarchive.Store
	for i := len(x.Builds); i < len(store.Builds); i++ {
		if err := ctx.Err(); err != nil {
			return x, err
		}
		b := store.Builds[i]
		var files map[stingray.FileID]fileSizes
		if prev != nil {
			if j := slices.IndexFunc(prev.Builds, func(p VersionHistoryBuild) bool { return sameBuild(p, b) }); j >= 0 {
				files = prev.buildFiles(j)
			}
		}
		if files == nil {
			var err error
			if own == nil {
				if own, err = buildarchive.Open(store.Dir, scanCacheBytes); err != nil {
					return x, err
				}
			}
			j := slices.IndexFunc(own.Builds, func(o *buildarchive.Build) bool {
				return o != nil && o.Label() == b.Label() && o.IndexSize() == b.IndexSize()
			})
			if j < 0 {
				return x, fmt.Errorf("%v: the archive changed while it was read", b.Label())
			}
			if files, err = scan.build(ctx, own.Builds[j]); err != nil {
				return x, fmt.Errorf("%v: %w", b.Label(), err)
			}
			own.Builds[j] = nil
		}
		x.add(VersionHistoryBuild{Label: b.Label(), IndexSize: b.IndexSize()}, files)
		if onProgress != nil {
			onProgress(i+1, len(store.Builds))
		}
	}
	return x, nil
}

// add appends the next build.
func (x *BuildIndex) add(b VersionHistoryBuild, files map[stingray.FileID]fileSizes) {
	i := uint16(len(x.Builds))
	x.Builds = append(x.Builds, b)
	for id, sizes := range files {
		runs := x.Files[id]
		if n := len(runs); n > 0 && runs[n-1].Last+1 == i && runs[n-1].Sizes == sizes {
			runs[n-1].Last = i
		} else {
			x.Files[id] = append(runs, BuildRun{First: i, Last: i, Sizes: sizes})
		}
	}
}

const buildIndexFormat = 1

// savedBuildIndex is the index in columns, sorted by file, which packs well.
type savedBuildIndex struct {
	Format   int
	Builds   []VersionHistoryBuild
	Types    []uint64
	Type     []uint16 // of each file, index into Types
	NameStep []uint64 // of each file, its name hash minus that of the one before
	NumRuns  []uint16 // of each file
	First    []uint16 // of each run
	Length   []uint16
	Sizes    [stingray.NumDataType][]uint32
}

// BuildIndexPath is where the index of the store in storeDir is saved.
func BuildIndexPath(storeDir string) (string, error) {
	p, err := VersionHistoryCachePath(storeDir)
	if err != nil {
		return "", err
	}
	name := filepath.Base(p)
	return filepath.Join(filepath.Dir(filepath.Dir(p)), "build-index", name+".zst"), nil
}

// SaveBuildIndex writes x to path.
func SaveBuildIndex(path string, x *BuildIndex) error {
	s := savedBuildIndex{Format: buildIndexFormat, Builds: x.Builds}
	ids := make([]stingray.FileID, 0, len(x.Files))
	for id := range x.Files {
		ids = append(ids, id)
	}
	slices.SortFunc(ids, func(a, b stingray.FileID) int { return a.Cmp(b) })
	types := map[uint64]uint16{}
	var last uint64
	for _, id := range ids {
		t, ok := types[id.Type.Value]
		if !ok {
			if len(types) > math.MaxUint16 {
				return errors.New("too many file types")
			}
			t = uint16(len(types))
			types[id.Type.Value] = t
			s.Types = append(s.Types, id.Type.Value)
		}
		runs := x.Files[id]
		s.Type = append(s.Type, t)
		s.NameStep = append(s.NameStep, id.Name.Value-last)
		last = id.Name.Value
		s.NumRuns = append(s.NumRuns, uint16(len(runs)))
		for _, r := range runs {
			s.First = append(s.First, r.First)
			s.Length = append(s.Length, r.Last-r.First)
			for t := range r.Sizes {
				s.Sizes[t] = append(s.Sizes[t], r.Sizes[t])
			}
		}
	}
	return writeZstdGob(path, s)
}

// LoadBuildIndex reads a saved index. It returns (nil, nil) when there is none, or
// it is from another version of filediver.
func LoadBuildIndex(path string) (*BuildIndex, error) {
	var s savedBuildIndex
	err := readZstdGob(path, func(dec *gob.Decoder) error { return dec.Decode(&s) })
	if errors.Is(err, os.ErrNotExist) || err == nil && s.Format != buildIndexFormat {
		return nil, nil
	} else if err != nil {
		return nil, fmt.Errorf("reading build index %v: %w", path, err)
	}
	broken := fmt.Errorf("build index %v is damaged", path)
	nRuns := len(s.First)
	if len(s.Type) != len(s.NameStep) || len(s.Type) != len(s.NumRuns) || len(s.Length) != nRuns {
		return nil, broken
	}
	for _, sz := range s.Sizes {
		if len(sz) != nRuns {
			return nil, broken
		}
	}
	x := &BuildIndex{Builds: s.Builds, Files: make(map[stingray.FileID][]BuildRun, len(s.Type))}
	all := make([]BuildRun, nRuns)
	for i := range all {
		all[i] = BuildRun{First: s.First[i], Last: s.First[i] + s.Length[i]}
		if int(s.First[i])+int(s.Length[i]) >= len(s.Builds) {
			return nil, broken
		}
		for t := range s.Sizes {
			all[i].Sizes[t] = s.Sizes[t][i]
		}
	}
	var name uint64
	for i := range s.Type {
		n := int(s.NumRuns[i])
		if n == 0 || n > len(all) || int(s.Type[i]) >= len(s.Types) {
			return nil, broken
		}
		name += s.NameStep[i]
		id := stingray.NewFileID(stingray.Hash{Value: name}, stingray.Hash{Value: s.Types[s.Type[i]]})
		x.Files[id] = all[:n:n] // full slice: appending a run copies it
		all = all[n:]
	}
	if len(all) != 0 {
		return nil, broken
	}
	return x, nil
}
