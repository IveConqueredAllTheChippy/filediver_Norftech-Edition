// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package app

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestCacheKinds(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", filepath.Join(root, "user"))
	t.Setenv("LocalAppData", filepath.Join(root, "user"))
	userDir, err := os.UserCacheDir()
	if err != nil {
		t.Skip(err)
	}
	cacheDir := filepath.Join(root, "cache")
	write := func(path string) string {
		os.MkdirAll(filepath.Dir(path), 0o755)
		if err := os.WriteFile(path, make([]byte, 100), 0o644); err != nil {
			t.Fatal(err)
		}
		return path
	}
	caches := []string{
		write(filepath.Join(cacheDir, cacheKeyFilename)),
		write(filepath.Join(cacheDir, cacheDataFilename)),
		write(filepath.Join(cacheDir, "builds", "2024-02-08_1", buildCacheTablesFile)),
		write(filepath.Join(userDir, "filediver", "used-in", "index-0123.gob")),
		write(filepath.Join(userDir, "filediver", "build-index", "ab.gob.zst")),
		write(filepath.Join(userDir, "filediver", "version-history", "ab.gob")),
	}
	others := []string{
		write(filepath.Join(cacheDir, "mine.txt")),
		write(filepath.Join(cacheDir, "builds", "my folder", "mine.txt")),
		write(filepath.Join(userDir, "filediver", "used-in", "mine.txt")),
		write(filepath.Join(userDir, "filediver", "version-history", "mine.txt")),
	}
	var total int64
	for _, k := range CacheKinds(cacheDir) {
		total += k.Size()
		if err := k.Clear(); err != nil {
			t.Errorf("%v: %v", k.Name, err)
		}
		if n := k.Size(); n != 0 {
			t.Errorf("%v: %v bytes left", k.Name, n)
		}
	}
	if total != 600 {
		t.Errorf("caches take up %v bytes, want 600", total)
	}
	for _, p := range caches {
		if _, err := os.Stat(p); err == nil {
			t.Errorf("%v was not cleared", p)
		}
	}
	for _, p := range others {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("%v was removed", p)
		}
	}
}

func TestPruneFiles(t *testing.T) {
	dir := t.TempDir()
	for i, name := range []string{"new.gob", "mid.gob", "old.gob", "oldest.gob", "other.txt"} {
		p := filepath.Join(dir, name)
		os.WriteFile(p, make([]byte, 100), 0o644)
		at := time.Now().Add(-time.Duration(i) * time.Hour)
		os.Chtimes(p, at, at)
	}
	PruneFiles(dir, ".gob", 250, "oldest.gob")
	for name, want := range map[string]bool{"new.gob": true, "mid.gob": false, "old.gob": false, "oldest.gob": true, "other.txt": true} {
		if _, err := os.Stat(filepath.Join(dir, name)); (err == nil) != want {
			t.Errorf("%v kept=%v, want %v", name, err == nil, want)
		}
	}
}
