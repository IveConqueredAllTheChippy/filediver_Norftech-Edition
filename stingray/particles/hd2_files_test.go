// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package particles

import (
	"os"
	"path/filepath"
	"testing"
)

// TestHD2Files reads every particle file in the folder HD2_PARTICLES (extracted from the
// game by hand; game files don't belong in the repository).
func TestHD2Files(t *testing.T) {
	dir := os.Getenv("HD2_PARTICLES")
	if dir == "" {
		t.Skip("HD2_PARTICLES isn't set")
	}
	files, err := filepath.Glob(filepath.Join(dir, "*"))
	if err != nil {
		t.Fatal(err)
	}
	failed := 0
	for _, path := range files {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := Load(b); err != nil {
			if failed++; failed <= 20 {
				t.Errorf("%v: %v", filepath.Base(path), err)
			}
		}
	}
	t.Logf("%v files, %v failed", len(files), failed)
}

// TestHD2FilesPlay plays the start of every effect and looks for numbers that ran away.
func TestHD2FilesPlay(t *testing.T) {
	dir := os.Getenv("HD2_PARTICLES")
	if dir == "" {
		t.Skip("HD2_PARTICLES isn't set")
	}
	files, err := filepath.Glob(filepath.Join(dir, "*"))
	if err != nil {
		t.Fatal(err)
	}
	empty := 0
	for _, path := range files {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		e, err := Load(b)
		if err != nil {
			continue // TestHD2Files reports it
		}
		p := NewPlayer(e)
		seen, bad := 0, 0
		for range 30 {
			for s := range e.Systems {
				for v := range e.Systems[s].Visualizers {
					p.Sprites(s, v, func(sp Sprite) {
						seen++
						for _, x := range []float32{sp.Position[0], sp.Position[1], sp.Position[2], sp.Width, sp.Height, sp.Color[0], sp.Color[3]} {
							if x != x || x > 1e7 || x < -1e7 {
								bad++
							}
						}
					})
				}
			}
			p.Step(1. / 15)
		}
		if seen == 0 {
			empty++
			t.Logf("%v: nothing to see in 2 s", filepath.Base(path))
		}
		if bad > 0 {
			t.Errorf("%v: %v bad numbers", filepath.Base(path), bad)
		}
	}
	t.Logf("%v files, %v without particles", len(files), empty)
}
