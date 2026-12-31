// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package app

import (
	"os"
	"testing"
	"time"

	"github.com/xypwn/filediver/stingray"
)

func TestCacheDataDirWithoutFS(t *testing.T) {
	dir := t.TempDir()
	game := t.TempDir()
	os.MkdirAll(game+"/data/game", 0o755)
	key, _, err := readCache(game, dir)
	if err != nil {
		t.Fatal(err)
	}
	dd := &stingray.DataDir{Path: "x", Files: map[stingray.FileID][]stingray.FileInfo{}}
	if err := writeCache(dir, key, CacheData{Valid: true, DataDir: dd}); err != nil {
		t.Fatal(err)
	}
	_, cd, err := readCache(game, dir)
	if err != nil || !cd.Valid || cd.DataDir == nil || cd.DataDir.Path != "x" {
		t.Fatalf("cache not read back: %v %+v", err, cd.Valid)
	}
}

// The cache was thrown away at every start where local time is UTC, and
// whenever a mod was put into the game (FORK.md 289).
func TestCacheKept(t *testing.T) {
	was := time.Local
	t.Cleanup(func() { time.Local = was })
	for _, hours := range []int{0, 1, -5} {
		time.Local = time.FixedZone("here", hours*3600)
		dir, game := t.TempDir(), t.TempDir()
		os.MkdirAll(game+"/data/game", 0o755)
		file := game + "/data/9ba626afa44a3aa3"
		os.WriteFile(file, []byte("x"), 0o644)
		valid := func() bool {
			t.Helper()
			_, cd, err := readCache(game, dir)
			if err != nil {
				t.Fatal(err)
			}
			return cd.Valid
		}
		key, _, err := readCache(game, dir)
		if err != nil {
			t.Fatal(err)
		}
		if err := writeCache(dir, key, CacheData{Valid: true, DataDir: &stingray.DataDir{}}); err != nil {
			t.Fatal(err)
		}
		if !valid() {
			t.Errorf("UTC%+d: the cache is not used", hours)
		}
		os.WriteFile(file+".patch_0", []byte("a mod"), 0o644)
		if !valid() {
			t.Errorf("UTC%+d: a mod made the cache old", hours)
		}
		os.Chtimes(file, time.Now(), time.Now().Add(-time.Hour))
		if valid() {
			t.Errorf("UTC%+d: the cache is still used after a game update", hours)
		}
	}
}
