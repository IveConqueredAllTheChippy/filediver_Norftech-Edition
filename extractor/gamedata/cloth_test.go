// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package gamedata

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWriteClothOBJ(t *testing.T) {
	var b strings.Builder
	m := ClothMesh{Name: "cape", Positions: [][3]float32{{1, 2, 3}, {0, 0, 0}, {1, 0, 0}}, Triangles: [][3]uint32{{0, 1, 2}}, Fixed: map[uint32]bool{0: true}}
	if err := WriteClothOBJ(&b, []ClothMesh{m, {Name: "low", Positions: m.Positions, Triangles: m.Triangles}}); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"o cape\nv 1.000000 3.000000 -2.000000 1 0 0\n", "f 1 2 3\n", "o low\nv 1.000000 3.000000 -2.000000 1 1 1\n", "f 4 5 6\n"} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("%q is missing in:\n%s", want, b.String())
		}
	}
}

// CLOTH_TEST_DIR is a folder of raw .cloth main files.
func TestClothFiles(t *testing.T) {
	dir := os.Getenv("CLOTH_TEST_DIR")
	if dir == "" {
		t.Skip("CLOTH_TEST_DIR is not set")
	}
	files, _ := filepath.Glob(filepath.Join(dir, "*"))
	for _, p := range files {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		cloths, err := Cloths(b)
		if err != nil || len(cloths) == 0 {
			t.Errorf("%s: %d cloths, %v", p, len(cloths), err)
		}
		for _, c := range cloths {
			t.Logf("%s: %s %d points, %d triangles, %d fixed", filepath.Base(p), c.Name, len(c.Positions), len(c.Triangles), len(c.Fixed))
		}
		if out := os.Getenv("CLOTH_TEST_OUT"); out != "" {
			f, err := os.Create(filepath.Join(out, filepath.Base(p)+".cloth.obj"))
			if err != nil {
				t.Fatal(err)
			}
			if err := WriteClothOBJ(f, cloths); err != nil {
				t.Error(err)
			}
			f.Close()
		}
	}
}
