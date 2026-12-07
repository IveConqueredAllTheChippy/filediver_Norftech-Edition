// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package app

import (
	"os"
	"testing"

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
