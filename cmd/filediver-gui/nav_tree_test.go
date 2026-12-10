// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package main

import (
	"fmt"
	"testing"
	"time"

	"github.com/xypwn/filediver/stingray"
)

func testNavNames(known map[stingray.Hash]string) navNames {
	return navNames{
		name: func(h stingray.Hash) (string, bool) {
			s, ok := known[h]
			return s, ok
		},
		typeName: func(h stingray.Hash) string {
			switch h {
			case stingray.Sum("unit"):
				return "unit"
			case stingray.Sum("texture"):
				return "texture"
			}
			return h.String()
		},
	}
}

func TestNavTreeBuild(t *testing.T) {
	unit, tex := stingray.Sum("unit"), stingray.Sum("texture")
	paths := []string{
		"content/fac_helldivers/capes/medium_cape",
		"content/fac_helldivers/capes/shock_trooper_cape",
		"content/fac_bugs/warrior",
		"Content/zebra",
		"toplevel_file",
		"//odd//slashes",
	}
	known := map[stingray.Hash]string{}
	var ids []stingray.FileID
	for _, p := range paths {
		known[stingray.Sum(p)] = p
		ids = append(ids, stingray.NewFileID(stingray.Sum(p), unit))
	}
	ids = append(ids, stingray.NewFileID(stingray.Sum("content/fac_bugs/warrior"), tex))
	raw1 := stingray.NewFileID(stingray.Hash{Value: 0x1234}, unit)
	raw2 := stingray.NewFileID(stingray.Hash{Value: 0x5678}, tex)
	ids = append(ids, raw1, raw2)

	tr := newNavTree()
	tr.build(ids, testNavNames(known))

	if tr.root.count != len(ids) {
		t.Fatalf("root count %d, want %d", tr.root.count, len(ids))
	}
	var top []string
	for _, f := range tr.root.folders {
		top = append(top, f.name)
	}
	want := []string{"Content", "content", "odd", unnamedFolderLabel}
	if fmt.Sprint(top) != fmt.Sprint(want) {
		t.Fatalf("top folders %q, want %q", top, want)
	}
	if n := tr.byPath["content/fac_bugs"]; n == nil || n.count != 2 || len(n.files) != 2 {
		t.Fatalf("content/fac_bugs: %+v", n)
	}
	if n := tr.byPath["content"]; n.count != 4 {
		t.Fatalf("content count %d, want 4", n.count)
	}
	if len(tr.root.files) != 1 {
		t.Fatalf("root files %d, want 1", len(tr.root.files))
	}
	un := tr.byPath[unnamedFolderKey]
	if un == nil || un.count != 2 || len(un.folders) != 2 {
		t.Fatalf("unnamed folder: %+v", un)
	}
	if un.folders[0].name != "texture" || un.folders[1].name != "unit" {
		t.Fatalf("unnamed types %q %q", un.folders[0].name, un.folders[1].name)
	}
	if tr.parentOf[raw1] != un.folders[1] {
		t.Fatalf("raw unit in the wrong folder")
	}
	// Three named top folders: none opened at first.
	rows := tr.visibleRows()
	if len(rows) != 5 { // 4 folders + 1 root file
		t.Fatalf("rows %d, want 5", len(rows))
	}
	// reveal opens the path to a file.
	med := stingray.NewFileID(stingray.Sum(paths[0]), unit)
	if !tr.reveal(med) {
		t.Fatal("reveal failed")
	}
	i := tr.rowOfFile(med)
	if i < 0 || tr.rows[i].depth != 3 {
		t.Fatalf("revealed row %d", i)
	}
	if tr.rowOfFolder("content/fac_helldivers/capes") != i-1 {
		t.Fatalf("capes folder row not before its file")
	}
	// The open folders stay open after a rebuild.
	tr.build(ids, testNavNames(known))
	if tr.rowOfFile(med) < 0 {
		t.Fatal("folders closed by a rebuild")
	}
	if got := tr.byPath["content/fac_helldivers"].filterText(); got != "content/fac_helldivers/" {
		t.Fatalf("filterText %q", got)
	}
	if bc := tr.byPath["content/fac_helldivers/capes"].breadcrumb(); len(bc) != 3 || bc[0].name != "content" {
		t.Fatalf("breadcrumb %v", bc)
	}
	tr.setExpandedBelow(tr.byPath["content"], false)
	if tr.rowOfFile(med) >= 0 {
		t.Fatal("still visible after closing content")
	}
}

func TestNavTreeFirstBuildOpensFewTopFolders(t *testing.T) {
	unit := stingray.Sum("unit")
	known := map[stingray.Hash]string{}
	var ids []stingray.FileID
	for _, p := range []string{"content/a/x", "content/b/y"} {
		known[stingray.Sum(p)] = p
		ids = append(ids, stingray.NewFileID(stingray.Sum(p), unit))
	}
	tr := newNavTree()
	tr.build(ids, testNavNames(known))
	if !tr.expanded["content"] {
		t.Fatal("content not opened on first build")
	}
	if len(tr.visibleRows()) != 3 {
		t.Fatalf("rows %d, want 3", len(tr.visibleRows()))
	}
}

// The tree is built again whenever the search changes, so it must stay fast on a whole
// build (HD2 8.0.0 has about 300k files).
func TestNavTreeBuildSpeed(t *testing.T) {
	if testing.Short() {
		t.Skip("short")
	}
	unit := stingray.Sum("unit")
	known := map[stingray.Hash]string{}
	var ids []stingray.FileID
	for i := range 300000 {
		h := stingray.Hash{Value: uint64(i)*0x9E3779B97F4A7C15 + 1}
		if i%3 != 0 {
			known[h] = fmt.Sprintf("content/fac_%d/sub_%d/deep_%d/file_%d", i%7, i%50, i%400, i)
		}
		ids = append(ids, stingray.NewFileID(h, unit))
	}
	names := testNavNames(known)
	tr := newNavTree()
	start := time.Now()
	tr.build(ids, names)
	tr.expandAll()
	rows := len(tr.visibleRows())
	took := time.Since(start)
	t.Logf("300k files: build + open all + flatten %v, %d rows", took, rows)
	if took > 3*time.Second {
		t.Fatalf("too slow: %v", took)
	}
}
