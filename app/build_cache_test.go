// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package app

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/xypwn/filediver/buildarchive/buildarchivetest"
	"github.com/xypwn/filediver/stingray"
)

func TestBuildCacheTables(t *testing.T) {
	unit := stingray.Sum("unit")
	idA, idB := stingray.NewFileID(stingray.Sum("a"), unit), stingray.NewFileID(stingray.Sum("b"), unit)
	dir := buildarchivetest.WriteStore(t, map[string]map[string][]byte{"2024-01-01": {
		"data/9ba626afa44a3aa3": makeArchive(t, []stingray.FileID{idA, idB}, [][]byte{[]byte("hello"), []byte("world!")}),
	}}, 64)
	cacheDir := t.TempDir()
	ctx := context.Background()
	first, b, err := OpenArchivedDataDirCached(ctx, dir, "", cacheDir, nil)
	if err != nil {
		t.Fatal(err)
	}
	folder := buildCacheDir(cacheDir, b)
	if _, err := os.Stat(filepath.Join(folder, buildCacheTablesFile)); err != nil {
		t.Fatal("no cache written: ", err)
	}
	if !isBuildCacheFolder(folder) {
		t.Error("cache folder not recognised")
	}
	bc := openBuildCache(cacheDir, b)
	cached := bc.readTables(first.FS, first.Path)
	if cached == nil {
		t.Fatal("cache not read back")
	}
	if !reflect.DeepEqual(cached.Files, first.Files) || !reflect.DeepEqual(cached.Archives, first.Archives) {
		t.Error("cached tables differ")
	}
	if data, err := cached.Read(idB, stingray.DataMain); err != nil || string(data) != "world!" {
		t.Errorf("reading through cached tables: %q, %v", data, err)
	}

	bc.key.IndexSize++ // the build's index changed
	if bc.readTables(first.FS, first.Path) != nil {
		t.Error("outdated cache was used")
	}
	bc.key.IndexSize--
	path := filepath.Join(folder, buildCacheTablesFile)
	whole, _ := os.ReadFile(path)
	os.WriteFile(path, whole[:len(whole)/2], 0o644)
	if bc.readTables(first.FS, first.Path) != nil {
		t.Error("cut-off cache was used")
	}

	// files of the older cache layout go away when the cache is written again
	os.WriteFile(filepath.Join(folder, cacheDataFilename), []byte("old"), 0o644)
	if _, _, err := OpenArchivedDataDirCached(ctx, dir, "", cacheDir, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(folder, cacheDataFilename)); err == nil {
		t.Error("old cache file still there")
	}

	BuildCacheLimit.Store(0)
	defer BuildCacheLimit.Store(DefaultBuildCacheLimit)
	off := t.TempDir()
	if _, _, err := OpenArchivedDataDirCached(ctx, dir, "", off, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(off, "builds")); err == nil {
		t.Error("cache written although turned off")
	}
}

func TestPruneBuildCaches(t *testing.T) {
	root := t.TempDir()
	mk := func(name string, age time.Duration, files ...string) string {
		p := filepath.Join(root, name)
		os.MkdirAll(p, 0o755)
		for _, f := range files {
			os.WriteFile(filepath.Join(p, f), make([]byte, 100), 0o644)
		}
		at := time.Now().Add(-age)
		os.Chtimes(p, at, at)
		return p
	}
	newest := mk("a", time.Minute, buildCacheTablesFile, buildCacheMetaFile)
	mid := mk("b", time.Hour, cacheKeyFilename, cacheDataFilename)
	old := mk("c", 2*time.Hour, buildCacheTablesFile)
	kept := mk("k", 4*time.Hour, buildCacheTablesFile)
	foreign := mk("d", 3*time.Hour, "notes.txt", buildCacheTablesFile)
	pruneBuildCaches(root, 500, kept)
	for p, want := range map[string]bool{newest: true, mid: true, old: false, foreign: true, kept: true} {
		if _, err := os.Stat(p); (err == nil) != want {
			t.Errorf("%v kept=%v, want %v", filepath.Base(p), err == nil, want)
		}
	}
	pruneBuildCaches(root, 0, "")
	for p, want := range map[string]bool{newest: false, mid: false, foreign: true, kept: false} {
		if _, err := os.Stat(p); (err == nil) != want {
			t.Errorf("limit 0: %v kept=%v, want %v", filepath.Base(p), err == nil, want)
		}
	}
}
