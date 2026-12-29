// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package app

// The caches Filediver keeps on disk, for the list in Preferences (FORK.md 203).

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// CacheKind is one kind of cache.
type CacheKind struct {
	Name string
	Help string
	Slow bool // takes long to make again

	dir     string
	folders bool // dir holds a folder per build instead of the files themselves
	isCache func(name string) bool
}

// CacheKinds lists the caches: cacheDir is the one given to [OpenGameSource].
func CacheKinds(cacheDir string) []CacheKind {
	kinds := []CacheKind{
		{
			Name: "Game folder", Help: "File list and search data of the game folder opened last.\nMade again the next time it is opened.",
			dir: cacheDir, isCache: func(n string) bool {
				return n == cacheKeyFilename || n == cacheDataFilename || n == buildCacheTmpPrefix+cacheKeyFilename
			},
		},
		{
			Name: "Archived builds", Help: "File lists and search data of the archived builds opened last.\nMade again when a build is opened.",
			dir: filepath.Join(cacheDir, "builds"), folders: true,
		},
	}
	if d, err := os.UserCacheDir(); err == nil {
		d = filepath.Join(d, "filediver")
		kinds = append(kinds,
			CacheKind{
				Name: "Used in", Help: "What uses what, one file per build looked at in the Used in window.",
				dir: filepath.Join(d, "used-in"), isCache: func(n string) bool {
					return strings.HasPrefix(n, "index-") && (strings.HasSuffix(n, ".gob") || strings.HasSuffix(n, ".gob.tmp"))
				},
			},
			CacheKind{
				Name: "All builds index", Help: "Which archived build holds which file (All builds window).", Slow: true,
				dir: filepath.Join(d, "build-index"), isCache: func(n string) bool {
					return strings.HasSuffix(n, ".gob.zst") || strings.HasPrefix(n, buildCacheTmpPrefix)
				},
			},
			CacheKind{
				Name: "Version history", Help: "When each file changed (Find versions in all builds).\nMaking it again reads a good part of the archive.", Slow: true,
				dir: filepath.Join(d, "version-history"), isCache: func(n string) bool {
					return strings.HasSuffix(n, ".gob") || strings.HasSuffix(n, ".tmp")
				},
			})
	}
	return kinds
}

// Size adds up the cache's files.
func (k CacheKind) Size() (bytes int64) {
	for _, d := range k.dirs() {
		n, _ := folderSize(d, k.isCache)
		bytes += n
	}
	return bytes
}

func (k CacheKind) dirs() []string {
	if !k.folders {
		return []string{k.dir}
	}
	ents, _ := os.ReadDir(k.dir)
	var out []string
	for _, e := range ents {
		if d := filepath.Join(k.dir, e.Name()); e.IsDir() && isBuildCacheFolder(d) {
			out = append(out, d)
		}
	}
	return out
}

// Clear removes the cache's files, and nothing else that may be in its folder.
func (k CacheKind) Clear() error {
	var errs []error
	for _, d := range k.dirs() {
		if k.folders {
			errs = append(errs, os.RemoveAll(d))
			continue
		}
		ents, err := os.ReadDir(d)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			errs = append(errs, err)
		}
		for _, e := range ents {
			if e.Type().IsRegular() && k.isCache(e.Name()) {
				errs = append(errs, os.Remove(filepath.Join(d, e.Name())))
			}
		}
	}
	return errors.Join(errs...)
}

// PruneFiles removes the files in dir with the given name ending that were not changed for
// longest, until the rest take up at most limit bytes. keep (a file name) always stays.
func PruneFiles(dir, ending string, limit int64, keep string) {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	type entry struct {
		name string
		used time.Time
		size int64
	}
	var list []entry
	var total int64
	for _, e := range ents {
		if !e.Type().IsRegular() || !strings.HasSuffix(e.Name(), ending) {
			continue
		}
		if info, err := e.Info(); err == nil {
			list = append(list, entry{e.Name(), info.ModTime(), info.Size()})
			total += info.Size()
		}
	}
	slices.SortFunc(list, func(a, b entry) int { return a.used.Compare(b.used) })
	for _, e := range list {
		if total <= limit {
			return
		}
		if e.name != keep && os.Remove(filepath.Join(dir, e.name)) == nil {
			total -= e.size
		}
	}
}
