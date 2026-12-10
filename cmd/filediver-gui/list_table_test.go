// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package main

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestListTableFilterAndSort(t *testing.T) {
	names := []string{"Tank", "cape", "", "Rifle", "tank_turret"}
	types := []string{"unit", "texture", "unit", "unit", "unit"}
	sizes := []int64{500, 20, 7, 3000, 500}
	src := cellSource{
		text: func(r, c int) string {
			switch c {
			case 0:
				return names[r]
			case 1:
				return types[r]
			}
			return ""
		},
		num: func(r, c int) int64 { return sizes[r] },
	}
	tab := newListTable("t", []listCol{{name: "Name", kind: colText}, {name: "Type", kind: colValues}, {name: "Size", kind: colBytes}})
	pass := func() []int {
		var out []int
		for r := range names {
			if tab.passes(r, src, -1) {
				out = append(out, r)
			}
		}
		return out
	}
	if got := pass(); len(got) != 5 {
		t.Fatalf("no filter: %v", got)
	}
	tab.filters[0].text = "tank -turret"
	tab.queries[0] = parseQuery(tab.filters[0].text)
	if got := pass(); !slices.Equal(got, []int{0}) {
		t.Fatalf("text filter: %v", got)
	}
	tab.clearFilters()
	tab.filters[1].excluded = map[string]bool{"texture": true}
	tab.filters[2].hasMin, tab.filters[2].minV = true, 100
	if got := pass(); !slices.Equal(got, []int{0, 3, 4}) {
		t.Fatalf("values + min: %v", got)
	}
	// the Type column's own filter is skipped when counting its values
	if !tab.passes(1, cellSource{text: src.text, num: func(int, int) int64 { return 1000 }}, 1) {
		t.Fatal("skip column")
	}

	rows := []int{0, 1, 2, 3, 4}
	tab.sortCol, tab.sortDesc = 2, true
	tab.sortRows(rows, src)
	if !slices.Equal(rows, []int{3, 0, 4, 1, 2}) { // stable for the two 500s
		t.Fatalf("size desc: %v", rows)
	}
	tab.sortCol, tab.sortDesc = 0, false
	tab.sortRows(rows, src)
	if !slices.Equal(rows, []int{1, 3, 0, 4, 2}) { // case-insensitive, empty last
		t.Fatalf("name asc: %v", rows)
	}
	tab.sortDesc = true
	tab.sortRows(rows, src)
	if !slices.Equal(rows, []int{4, 0, 3, 1, 2}) { // empty last also when reversed
		t.Fatalf("name desc: %v", rows)
	}
}

func TestParseAmount(t *testing.T) {
	for _, c := range []struct {
		s     string
		bytes bool
		want  int64
		ok    bool
	}{
		{"100", true, 100, true},
		{"10 MB", true, 10 << 20, true},
		{"1.5mib", true, 3 << 19, true},
		{"500k", true, 500 << 10, true},
		{"2 GiB", true, 2 << 30, true},
		{"1,000", false, 1000, true},
		{"", true, 0, false},
		{"abc", true, 0, false},
	} {
		got, ok := parseAmount(c.s, c.bytes)
		if got != c.want || ok != c.ok {
			t.Errorf("parseAmount(%q) = %v, %v; want %v, %v", c.s, got, ok, c.want, c.ok)
		}
	}
}

func TestExportSizesLearn(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "a.png")
	if err := os.WriteFile(out, make([]byte, 3000), 0o644); err != nil {
		t.Fatal(err)
	}
	sub := filepath.Join(dir, "folder")
	os.MkdirAll(sub, 0o755)
	os.WriteFile(filepath.Join(sub, "x"), make([]byte, 1000), 0o644)

	a := &guiApp{}
	a.extractorConfig.Texture.Format = "png"
	a.exportSizes.load(filepath.Join(dir, "export-sizes.json"))
	if est, measured := a.estimateExport("texture", 1000); est != 1000 || measured {
		t.Fatalf("before any export: %v %v", est, measured)
	}
	a.exportSizes.record("texture", "png", 1000, []string{out, sub})
	if est, measured := a.estimateExport("texture", 500); est != 2000 || !measured {
		t.Fatalf("after one export (4000 written for 1000): %v %v", est, measured)
	}
	if err := a.exportSizes.saveIfDirty(); err != nil {
		t.Fatal(err)
	}
	b := &guiApp{}
	b.extractorConfig.Texture.Format = "png"
	b.exportSizes.load(filepath.Join(dir, "export-sizes.json"))
	if est, _ := b.estimateExport("texture", 500); est != 2000 {
		t.Fatalf("reloaded: %v", est)
	}
	b.extractorConfig.Texture.Format = "raw"
	if est, measured := b.estimateExport("texture", 500); est != 500 || !measured {
		t.Fatalf("raw: %v %v", est, measured)
	}
}
