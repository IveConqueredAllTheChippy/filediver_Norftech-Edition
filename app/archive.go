// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package app

import (
	"context"
	"fmt"
	"hash/fnv"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/xypwn/filediver/buildarchive"
	"github.com/xypwn/filediver/stingray"
)

// NewestBuild is the [appconfig.Config.Build] value that selects the newest archived build.
const NewestBuild = "<newest>"

var (
	archiveStoresMu sync.Mutex
	archiveStores   = map[string]*buildarchive.Store{}
)

// OpenArchiveStore opens the game version archive (chunk store) in dir.
// Stores are kept open, so their chunk cache is shared between loads.
func OpenArchiveStore(dir string) (*buildarchive.Store, error) {
	dir = filepath.Clean(dir)
	archiveStoresMu.Lock()
	defer archiveStoresMu.Unlock()
	if s, ok := archiveStores[dir]; ok {
		return s, nil
	}
	s, err := buildarchive.Open(dir, 0)
	if err != nil {
		return nil, err
	}
	archiveStores[dir] = s
	return s, nil
}

// OpenArchivedDataDir opens the "data" directory of one build in a game
// version archive, reading straight from the chunk store.
// build "" or [NewestBuild] selects the newest build.
func OpenArchivedDataDir(ctx context.Context, storeDir, build string, onProgress func(curr, total int)) (*stingray.DataDir, *buildarchive.Build, error) {
	s, err := OpenArchiveStore(storeDir)
	if err != nil {
		return nil, nil, err
	}
	if build == NewestBuild {
		build = ""
	}
	b, err := s.Find(build)
	if err != nil {
		return nil, nil, err
	}
	fsys, err := b.DataFS()
	if err != nil {
		return nil, nil, err
	}
	dd, err := stingray.OpenDataDirFS(ctx, fsys, filepath.Join(storeDir, b.Label()), onProgress)
	if err != nil {
		return nil, nil, err
	}
	return dd, b, nil
}

// OpenGameSource is like [OpenGameDir], but gameDir may also be a game version
// archive; then build selects which archived build is opened ("" or
// [NewestBuild] for the newest), and the opened build is returned.
// With useCache, an archived build's file list and metadata are kept in their own
// cache folder under cacheDir (fork, FORK.md 118), so opening it again is as quick as
// the game folder; the [MaxBuildCaches] most recently opened builds are kept.
func OpenGameSource(ctx context.Context, gameDir, build string, hashStrings []string, thinhashes []string, language stingray.ThinHash, onProgress func(task string, curr, total int), useCache bool, cacheDir string) (*App, *buildarchive.Build, error) {
	if !buildarchive.IsStore(gameDir) {
		a, err := OpenGameDir(ctx, gameDir, hashStrings, thinhashes, language, onProgress, useCache, cacheDir)
		return a, nil, err
	}
	s, err := OpenArchiveStore(gameDir)
	if err != nil {
		return nil, nil, err
	}
	if build == NewestBuild {
		build = ""
	}
	b, err := s.Find(build)
	if err != nil {
		return nil, nil, err
	}
	fsys, err := b.DataFS()
	if err != nil {
		return nil, nil, err
	}
	dataPath := filepath.Join(gameDir, b.Label())

	var key CacheKey
	var cached CacheData
	buildDir := ""
	if useCache && cacheDir != "" {
		onProgress("reading cache", 0, 0)
		buildDir = buildCacheDir(cacheDir, b)
		key, cached, err = readCacheKeyed(buildDir, CacheKey{
			CacheDataStructHash: CacheDataStructHash,
			Build:               filepath.Clean(gameDir) + "|" + b.Label(),
			BuildIndexSize:      b.IndexSize(),
		})
		if err != nil {
			cached.Valid, buildDir = false, "" // an unusable cache folder: open without
		}
	}
	var dd *stingray.DataDir
	if cached.Valid && cached.DataDir != nil {
		dd = cached.DataDir
		dd.FS, dd.Path = fsys, dataPath // the file system is not part of the cache
		touchBuildCache(buildDir)
	} else {
		cached.Valid = false
		dd, err = stingray.OpenDataDirFS(ctx, fsys, dataPath, func(curr, total int) {
			onProgress("reading archived build", curr, total)
		})
		if err != nil {
			return nil, nil, err
		}
	}
	onProgress("processing data", 0, 0)
	a, err := openGameData(dd, hashStrings, thinhashes, language, cached)
	if err != nil {
		return nil, nil, err
	}
	if buildDir != "" && !cached.Valid && !Load.Quick {
		onProgress("writing cache", 0, 0)
		d := *dd
		d.FS = nil
		// a cache that cannot be written only costs speed next time
		if writeCache(buildDir, key, CacheData{Valid: true, Metadata: a.Metadata, DataDir: &d, SkinOverrideGroups: a.SkinOverrideGroups}) == nil {
			pruneBuildCaches(filepath.Dir(buildDir), MaxBuildCaches)
		}
		onProgress("done", 0, 0)
	}
	return a, b, nil
}

// MaxBuildCaches is how many archived builds keep a cache folder.
const MaxBuildCaches = 12

// buildCacheDir is the cache folder of an archived build: cacheDir/builds/<label>_<store>.
func buildCacheDir(cacheDir string, b *buildarchive.Build) string {
	h := fnv.New32a()
	h.Write([]byte(filepath.Clean(b.Store().Dir)))
	name := strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' {
			return r
		}
		return '_'
	}, b.Label())
	return filepath.Join(cacheDir, "builds", fmt.Sprintf("%s_%08x", name, h.Sum32()))
}

// touchBuildCache marks a build cache as just used (pruning keeps the newest).
func touchBuildCache(dir string) {
	now := time.Now()
	_ = os.Chtimes(dir, now, now)
}

// pruneBuildCaches removes all but the keep most recently used build cache folders in dir.
func pruneBuildCaches(dir string, keep int) {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	type entry struct {
		path string
		used time.Time
	}
	var list []entry
	for _, e := range ents {
		if !e.IsDir() {
			continue
		}
		if info, err := e.Info(); err == nil {
			list = append(list, entry{filepath.Join(dir, e.Name()), info.ModTime()})
		}
	}
	if len(list) <= keep {
		return
	}
	slices.SortFunc(list, func(a, b entry) int { return b.used.Compare(a.used) })
	for _, e := range list[keep:] {
		// only folders that are build caches (hold a cache file and nothing else)
		if isBuildCacheFolder(e.path) {
			_ = os.RemoveAll(e.path)
		}
	}
}

// isBuildCacheFolder says whether dir holds only cache files (so removing it removes
// nothing else).
func isBuildCacheFolder(dir string) bool {
	ents, err := os.ReadDir(dir)
	if err != nil || len(ents) == 0 {
		return false
	}
	for _, e := range ents {
		switch e.Name() {
		case cacheKeyFilename, cacheDataFilename, ".tmp." + cacheKeyFilename:
		default:
			return false
		}
	}
	return true
}
