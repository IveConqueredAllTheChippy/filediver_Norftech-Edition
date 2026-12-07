// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

// Package buildarchive reads game builds straight out of a deduplicating
// chunk store, without restoring them to disk first.
//
// Store layout (as written by the game version archive scripts):
//
//	<store>/index/<date>[_<hh-mm-ss>]_<branch>.json.gz   one index per build
//	<store>/chunks/<sha[:2]>/<sha>.z                    zlib-compressed chunk
//	<store>/chunks/<sha[:2]>/<sha>.raw                  or an uncompressed chunk
//
// A build index is a JSON object with "date", "branch", "title" and "files".
// Each file has "name" (slash separated, e.g. "data/9ba626afa44a3aa3"),
// "size", "sha" (SHA-1 of the whole file, hex) and "chunks", a list of
// [chunk SHA-1, offset, length] in file order. Chunks are named by the SHA-1
// of their uncompressed contents, which is checked on every read.
//
// A [Build]'s [Build.DataFS] can be passed to [stingray.OpenDataDirFS].
package buildarchive

import (
	"bytes"
	"cmp"
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
)

// Store is an opened chunk store.
type Store struct {
	Dir    string
	Builds []*Build // oldest first
	chunks *chunkCache
}

// Build is one archived game build.
type Build struct {
	store     *Store
	indexPath string
	indexSize int64
	// Date as given in the index file name, e.g. "2024-02-28" or "2024-02-28_14-03-00".
	Date string
	// Steam branch; "None" is the main branch.
	Branch string

	titleOnce   sync.Once
	peekedTitle string

	once  sync.Once
	err   error
	title string
	files map[string]*fileEntry // by lower-case name
	dirs  map[string][]string   // lower-case dir name -> lower-case child names
}

type fileEntry struct {
	Name   string     `json:"name"`
	Size   int64      `json:"size"`
	SHA    string     `json:"sha"`
	Chunks []chunkRef `json:"chunks"`
}

type chunkRef struct {
	SHA    string
	Offset int64
	Length int64
}

func (c *chunkRef) UnmarshalJSON(b []byte) error {
	var a []any
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	if err := dec.Decode(&a); err != nil {
		return err
	}
	if len(a) != 3 {
		return fmt.Errorf("chunk entry has %v fields, want 3", len(a))
	}
	sha, ok1 := a[0].(string)
	offN, ok2 := a[1].(json.Number)
	lenN, ok3 := a[2].(json.Number)
	if !ok1 || !ok2 || !ok3 {
		return errors.New("chunk entry is not [sha, offset, length]")
	}
	off, err := offN.Int64()
	if err != nil {
		return err
	}
	ln, err := lenN.Int64()
	if err != nil {
		return err
	}
	*c = chunkRef{SHA: strings.ToLower(sha), Offset: off, Length: ln}
	return nil
}

var indexNameRe = regexp.MustCompile(`^(\d{4}-\d{2}-\d{2}(?:_\d{2}-\d{2}-\d{2})?)_(.+)\.json\.gz$`)

// DefaultCacheBytes is the default size of the decompressed chunk cache.
const DefaultCacheBytes = 512 << 20

// Open opens the chunk store in dir. cacheBytes limits the memory used for
// decompressed chunks (0 means [DefaultCacheBytes]).
func Open(dir string, cacheBytes int64) (*Store, error) {
	if cacheBytes <= 0 {
		cacheBytes = DefaultCacheBytes
	}
	ents, err := os.ReadDir(filepath.Join(dir, "index"))
	if err != nil {
		return nil, fmt.Errorf("buildarchive: %v is not a chunk store: %w", dir, err)
	}
	if st, err := os.Stat(filepath.Join(dir, "chunks")); err != nil || !st.IsDir() {
		return nil, fmt.Errorf("buildarchive: %v is not a chunk store: no chunks folder", dir)
	}
	s := &Store{Dir: dir, chunks: newChunkCache(filepath.Join(dir, "chunks"), cacheBytes)}
	for _, ent := range ents {
		m := indexNameRe.FindStringSubmatch(ent.Name())
		if m == nil || !ent.Type().IsRegular() {
			continue
		}
		info, err := ent.Info()
		if err != nil {
			return nil, fmt.Errorf("buildarchive: %w", err)
		}
		s.Builds = append(s.Builds, &Build{
			store:     s,
			indexPath: filepath.Join(dir, "index", ent.Name()),
			indexSize: info.Size(),
			Date:      m[1],
			Branch:    m[2],
		})
	}
	if len(s.Builds) == 0 {
		return nil, fmt.Errorf("buildarchive: no build indexes in %v", filepath.Join(dir, "index"))
	}
	// Oldest first; on the same date the main branch first.
	slices.SortFunc(s.Builds, func(a, b *Build) int {
		if c := cmp.Compare(a.Date, b.Date); c != 0 {
			return c
		}
		if (a.Branch == "None") != (b.Branch == "None") {
			if a.Branch == "None" {
				return -1
			}
			return 1
		}
		return cmp.Compare(a.Branch, b.Branch)
	})
	return s, nil
}

// IsStore reports whether dir looks like a chunk store.
func IsStore(dir string) bool {
	st1, err1 := os.Stat(filepath.Join(dir, "index"))
	st2, err2 := os.Stat(filepath.Join(dir, "chunks"))
	return err1 == nil && err2 == nil && st1.IsDir() && st2.IsDir()
}

// Find returns the one build whose label starts with want, e.g. "2024-03"
// (if only one build is from that month) or "2025-12-02 prod_slim".
// An empty want returns the newest main-branch build.
func (s *Store) Find(want string) (*Build, error) {
	if want == "" {
		for i := len(s.Builds) - 1; i >= 0; i-- {
			if s.Builds[i].Branch == "None" {
				return s.Builds[i], nil
			}
		}
		return s.Builds[len(s.Builds)-1], nil
	}
	norm := func(x string) string { return strings.ToLower(strings.NewReplacer(" ", "_", ":", "-").Replace(x)) }
	var hits []*Build
	for _, b := range s.Builds {
		if norm(b.Label()) == norm(want) {
			return b, nil
		}
		if strings.HasPrefix(norm(b.Label()), norm(want)) {
			hits = append(hits, b)
		}
	}
	if len(hits) != 1 {
		return nil, fmt.Errorf("buildarchive: %v builds match %q", len(hits), want)
	}
	return hits[0], nil
}

// Store returns the store b belongs to.
func (b *Build) Store() *Store { return b.store }

// Index returns b's position in [Store.Builds].
func (b *Build) Index() int {
	return slices.Index(b.store.Builds, b)
}

// IndexSize is the size of the build's index file. Together with
// [Build.Label] it tells whether a cached result about the build is current.
func (b *Build) IndexSize() int64 { return b.indexSize }

// Label is the build's short name, e.g. "2024-02-28" or "2025-12-02 prod_slim".
func (b *Build) Label() string {
	if b.Branch == "None" {
		return b.Date
	}
	return b.Date + " " + b.Branch
}

// Title is the patch title recorded in the index ("" if unknown).
// It reads only the start of the index unless the build is already loaded.
func (b *Build) Title() string {
	b.titleOnce.Do(func() {
		b.peekedTitle = b.peekTitle()
	})
	return b.peekedTitle
}

// peekTitle reads top-level keys of the index until "title" (written
// before the long file list), falling back to a full load.
func (b *Build) peekTitle() string {
	f, err := os.Open(b.indexPath)
	if err != nil {
		return ""
	}
	defer f.Close()
	zr, err := gzip.NewReader(f)
	if err != nil {
		return ""
	}
	dec := json.NewDecoder(zr)
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return ""
	}
	for dec.More() {
		key, err := dec.Token()
		if err != nil {
			return ""
		}
		if key == "title" {
			var title string
			if dec.Decode(&title) != nil {
				return ""
			}
			return title
		}
		if key == "files" {
			break
		}
		var skip json.RawMessage
		if dec.Decode(&skip) != nil {
			return ""
		}
	}
	if b.load() != nil {
		return ""
	}
	return b.title
}

// File describes one file of a build as recorded in its index.
type File struct {
	Name string // slash separated, as recorded (e.g. "data/9ba626afa44a3aa3")
	Size int64
	SHA  string // SHA-1 of the whole file, lower-case hex ("" if not recorded)
}

// Files lists the build's files, sorted by name.
func (b *Build) Files() ([]File, error) {
	if err := b.load(); err != nil {
		return nil, err
	}
	out := make([]File, 0, len(b.files))
	for _, fe := range b.files {
		out = append(out, File{Name: fe.Name, Size: fe.Size, SHA: strings.ToLower(fe.SHA)})
	}
	slices.SortFunc(out, func(x, y File) int { return cmp.Compare(x.Name, y.Name) })
	return out, nil
}

func (b *Build) load() error {
	b.once.Do(func() {
		f, err := os.Open(b.indexPath)
		if err != nil {
			b.err = err
			return
		}
		defer f.Close()
		zr, err := gzip.NewReader(f)
		if err != nil {
			b.err = fmt.Errorf("buildarchive: %v: %w", filepath.Base(b.indexPath), err)
			return
		}
		var idx struct {
			Title string       `json:"title"`
			Files []*fileEntry `json:"files"`
		}
		if err := json.NewDecoder(zr).Decode(&idx); err != nil {
			b.err = fmt.Errorf("buildarchive: %v: %w", filepath.Base(b.indexPath), err)
			return
		}
		b.title = idx.Title
		b.files = make(map[string]*fileEntry, len(idx.Files))
		dirSets := make(map[string]map[string]struct{})
		for _, fe := range idx.Files {
			name := strings.ToLower(strings.ReplaceAll(fe.Name, "\\", "/"))
			if err := fe.check(); err != nil {
				b.err = fmt.Errorf("buildarchive: %v: %v: %w", filepath.Base(b.indexPath), fe.Name, err)
				return
			}
			b.files[name] = fe
			// register the file in its directory, and every directory in its parent
			for child := name; child != "."; {
				parent := path.Dir(child)
				if dirSets[parent] == nil {
					dirSets[parent] = make(map[string]struct{})
				}
				dirSets[parent][child] = struct{}{}
				child = parent
			}
		}
		b.dirs = make(map[string][]string, len(dirSets))
		for dir, set := range dirSets {
			b.dirs[dir] = slices.Sorted(maps.Keys(set))
		}
	})
	return b.err
}

// check verifies that the chunk list covers the file exactly once, in order.
func (fe *fileEntry) check() error {
	var pos int64
	for _, c := range fe.Chunks {
		if c.Offset != pos || c.Length <= 0 || len(c.SHA) != 40 {
			return errors.New("chunk list does not line up")
		}
		pos += c.Length
	}
	if pos != fe.Size {
		return fmt.Errorf("chunks cover %v bytes, file has %v", pos, fe.Size)
	}
	return nil
}
