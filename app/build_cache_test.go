// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package app

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/xypwn/filediver/stingray"
)

func TestBuildCacheKeyed(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "builds", "2024-02-08_00000000")
	key := CacheKey{CacheDataStructHash: CacheDataStructHash, Build: "store|2024-02-08", BuildIndexSize: 100}
	_, cd, err := readCacheKeyed(dir, key)
	if err != nil || cd.Valid {
		t.Fatalf("empty cache read as valid: %v", err)
	}
	dd := &stingray.DataDir{Path: "x", Files: map[stingray.FileID][]stingray.FileInfo{}}
	if err := writeCache(dir, key, CacheData{Valid: true, DataDir: dd}); err != nil {
		t.Fatal(err)
	}
	if _, cd, _ := readCacheKeyed(dir, key); !cd.Valid {
		t.Fatal("cache not read back")
	}
	key.BuildIndexSize = 101 // the build's index changed
	if _, cd, _ := readCacheKeyed(dir, key); cd.Valid {
		t.Fatal("stale cache read as valid")
	}
}

func TestPruneBuildCaches(t *testing.T) {
	root := t.TempDir()
	mk := func(name string, age time.Duration, files ...string) string {
		p := filepath.Join(root, name)
		os.MkdirAll(p, 0o755)
		for _, f := range files {
			os.WriteFile(filepath.Join(p, f), []byte("x"), 0o644)
		}
		at := time.Now().Add(-age)
		os.Chtimes(p, at, at)
		return p
	}
	newest := mk("a", time.Minute, cacheKeyFilename, cacheDataFilename)
	mid := mk("b", time.Hour, cacheKeyFilename, cacheDataFilename)
	old := mk("c", 2*time.Hour, cacheKeyFilename, cacheDataFilename)
	foreign := mk("d", 3*time.Hour, "notes.txt")
	pruneBuildCaches(root, 2)
	for p, want := range map[string]bool{newest: true, mid: true, old: false, foreign: true} {
		if _, err := os.Stat(p); (err == nil) != want {
			t.Errorf("%v kept=%v, want %v", filepath.Base(p), err == nil, want)
		}
	}
}
