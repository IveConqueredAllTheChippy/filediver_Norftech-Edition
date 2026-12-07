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
// The cache (useCache, cacheDir) is only used for plain game folders.
func OpenGameSource(ctx context.Context, gameDir, build string, hashStrings []string, thinhashes []string, language stingray.ThinHash, onProgress func(task string, curr, total int), useCache bool, cacheDir string) (*App, *buildarchive.Build, error) {
	if !buildarchive.IsStore(gameDir) {
		a, err := OpenGameDir(ctx, gameDir, hashStrings, thinhashes, language, onProgress, useCache, cacheDir)
		return a, nil, err
	}
	dd, b, err := OpenArchivedDataDir(ctx, gameDir, build, func(curr, total int) {
		onProgress("reading archived build", curr, total)
	})
	if err != nil {
		return nil, nil, err
	}
	onProgress("processing data", 0, 0)
	a, err := OpenGameData(dd, hashStrings, thinhashes, language)
	if err != nil {
		return nil, nil, err
	}
	return a, b, nil
}
