// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package app

import (
	"context"
	"path/filepath"
	"sync"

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
	return OpenArchivedDataDirCached(ctx, storeDir, build, "", onProgress)
}

// OpenArchivedDataDirCached is [OpenArchivedDataDir] using the build caches in cacheDir
// ("" for none), which it shares with [OpenGameSource].
func OpenArchivedDataDirCached(ctx context.Context, storeDir, build, cacheDir string, onProgress func(curr, total int)) (*stingray.DataDir, *buildarchive.Build, error) {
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
	dataPath := filepath.Join(storeDir, b.Label())
	var bc *buildCache
	if cacheDir != "" {
		bc = openBuildCache(cacheDir, b)
		if dd := bc.readTables(fsys, dataPath); dd != nil {
			bc.used(false)
			return dd, b, nil
		}
	}
	dd, err := stingray.OpenDataDirFS(ctx, fsys, dataPath, onProgress)
	if err != nil {
		return nil, nil, err
	}
	if bc != nil {
		bc.used(bc.writeTables(dd) == nil)
	}
	return dd, b, nil
}

// OpenGameSource is like [OpenGameDir], but gameDir may also be a game version
// archive; then build selects which archived build is opened ("" or
// [NewestBuild] for the newest), and the opened build is returned.
// With useCache, an archived build's file list and metadata are kept in their own
// cache folder under cacheDir (fork, FORK.md 118 and 201), so opening it again is as
// quick as the game folder; see [BuildCacheLimit].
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

	var bc *buildCache
	var cached CacheData
	var dd *stingray.DataDir
	if useCache && cacheDir != "" {
		onProgress("reading cache", 0, 0)
		bc = openBuildCache(cacheDir, b)
		var meta buildCacheMeta
		metaRead := make(chan bool, 1)
		go func() { metaRead <- bc.read(buildCacheMetaFile, &meta) }()
		dd = bc.readTables(fsys, dataPath)
		if <-metaRead && dd != nil {
			cached = CacheData{Valid: true, Metadata: meta.Metadata, SkinOverrideGroups: meta.SkinOverrideGroups}
		}
	}
	tablesCached := dd != nil
	if dd == nil {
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
	if bc != nil {
		// a cache that cannot be written only costs speed next time
		wrote := false
		if !tablesCached {
			onProgress("writing cache", 0, 0)
			wrote = bc.writeTables(dd) == nil
		}
		if !cached.Valid && !Load.Quick {
			onProgress("writing cache", 0, 0)
			wrote = bc.write(buildCacheMetaFile, buildCacheMeta{Metadata: a.Metadata, SkinOverrideGroups: a.SkinOverrideGroups}) == nil || wrote
		}
		bc.used(wrote)
		onProgress("done", 0, 0)
	}
	return a, b, nil
}
