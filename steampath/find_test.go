// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package steampath

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

func write(t *testing.T, path, s string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(s), 0666); err != nil {
		t.Fatal(err)
	}
}

func TestFindApp(t *testing.T) {
	valid := func(dir string) error {
		_, err := os.Stat(filepath.Join(dir, "game.txt"))
		return err
	}
	find := func(root string, extra ...string) (string, error) {
		return findApp([]string{root}, "7", "Game", valid, extra)
	}
	check := func(name, want, got string, err error) {
		t.Helper()
		if err != nil || got != want {
			t.Errorf("%v: got %q, %v; want %q", name, got, err, want)
		}
	}

	// The list doesn't name the app yet, and has an entry that isn't a library.
	root, other := t.TempDir(), t.TempDir()
	write(t, filepath.Join(root, "steamapps", "libraryfolders.vdf"),
		"\"libraryfolders\"\n{\n\"contentstatsid\" \"123\"\n\"0\"\n{\n\"path\" "+strconv.Quote(root)+
			"\n\"apps\"\n{\n}\n}\n\"1\"\n{\n\"path\" "+strconv.Quote(other)+"\n}\n}\n")
	if _, err := find(root); err == nil {
		t.Error("found a game that isn't there")
	}
	want := filepath.Join(other, "steamapps", "common", "Game")
	write(t, filepath.Join(want, "game.txt"), "")
	got, err := find(root)
	check("second library", want, got, err)

	// No list at all, and a folder name only the manifest knows.
	root = t.TempDir()
	want = filepath.Join(root, "steamapps", "common", "Game_2")
	write(t, filepath.Join(want, "game.txt"), "")
	write(t, filepath.Join(root, "steamapps", "appmanifest_7.acf"), "\"AppState\"\n{\n\"appid\" \"7\"\n\"installdir\" \"Game_2\"\n}\n")
	got, err = find(root)
	check("manifest", want, got, err)

	extra := t.TempDir()
	want = filepath.Join(extra, "Game")
	write(t, filepath.Join(want, "game.txt"), "")
	got, err = find(t.TempDir(), extra)
	check("next to another game", want, got, err)
}
