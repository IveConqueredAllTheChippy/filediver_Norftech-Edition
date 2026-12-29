// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package main

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/xypwn/filediver/buildarchive"
	"github.com/xypwn/filediver/buildarchive/buildarchivetest"
	"github.com/xypwn/filediver/cmd/filediver-gui/widgets/previews"
	"github.com/xypwn/filediver/stingray"
)

// The cut grid groups cut units by their first build, follows the cut
// list's filter, and opens the builds in archive order (not list order).
func TestCutGridIndexAndBuilds(t *testing.T) {
	labels := []string{"2024-01-01", "2024-02-01", "2024-03-01"}
	builds := map[string]map[string][]byte{}
	for _, l := range labels {
		builds[l] = map[string][]byte{"data/0000000000000001": []byte("x")}
	}
	store, err := buildarchive.Open(buildarchivetest.WriteStore(t, builds, 64), 0)
	if err != nil {
		t.Fatal(err)
	}
	h := func(n string) stingray.Hash { return stingray.Sum(n) }
	var tsv strings.Builder
	tsv.WriteString("hash\ttype\tfirst build\tlast build\tbuilds\tnote\tarchive (first build)\tsize (first build)\tname\n")
	row := func(name, typ, first string) {
		fmt.Fprintf(&tsv, "%v\t%v\t%v\t2024-03-01\t1\t\t\t10\t%v\n", h(name), typ, first, name)
	}
	row("content/z/late", "unit", "2024-03-01") // sorts first by name, but its build is last
	row("content/a/early", "unit", "2024-01-01")
	row("content/b/mid", "unit", "2024-02-01")
	row("content/a/early_tex", "texture", "2024-01-01")
	rows, err := parseCutContent(strings.NewReader(tsv.String()), "test")
	if err != nil {
		t.Fatal(err)
	}
	a := &guiApp{}
	a.versions.store = store
	a.cut.active = true
	a.cut.rows = rows
	a.cut.path = "test"
	a.cut.dirty = true
	if !a.cutGridShowing() {
		t.Fatal("cut grid not showing in cut mode")
	}
	a.cutGridIndex()
	if n := len(a.cutG.rowOf); n != 3 {
		t.Fatalf("%v cut units indexed, want 3 (textures are not tiles)", n)
	}
	ids := a.cutGridIDs(nil)
	if len(ids) != 3 {
		t.Fatalf("%v ids, want 3", len(ids))
	}
	if got := a.cutGridBuilds(ids); !slices.Equal(got, labels) {
		t.Errorf("builds %v, want archive order %v", got, labels)
	}
	// The list's filter decides which builds are needed.
	a.cut.query = "mid"
	a.cut.dirty = true
	ids = a.cutGridIDs(nil)
	if len(ids) != 1 || ids[0] != h("content/b/mid") {
		t.Fatalf("filtered ids %v", ids)
	}
	if got := a.cutGridBuilds(ids); !slices.Equal(got, []string{"2024-02-01"}) {
		t.Errorf("filtered builds %v", got)
	}
	// Same list: the index (and the fill) is kept.
	a.cutG.state["2024-02-01"] = cutBuildDone
	a.cutGridIndex()
	if a.cutG.state["2024-02-01"] != cutBuildDone {
		t.Error("index rebuilt for the same list")
	}
	// Another list: the fill starts over.
	a.cut.rows = slices.Clone(rows)
	a.cutGridIndex()
	if len(a.cutG.state) != 0 {
		t.Error("fill state kept for another list")
	}
}

// animatedUnits survives units that do not load.
func TestAnimatedUnitsJunk(t *testing.T) {
	dd := &stingray.DataDir{Files: map[stingray.FileID][]stingray.FileInfo{}}
	got := animatedUnits(context.Background(), dd, []stingray.Hash{stingray.Sum("nothing")}, nil)
	if len(got) != 0 {
		t.Errorf("got %v", got)
	}
}

// The cut grid's tabs sort units by what was read from their build; units
// of builds not read yet are pending and only show under All.
func TestCutGridTabs(t *testing.T) {
	h := func(n string) stingray.Hash { return stingray.Sum(n) }
	names := []string{"content/fac_helldivers/vehicles/old/old", "content/env/rock", "content/markers/x", "content/env/unread"}
	a := &guiApp{gameData: &GameData{}}
	g := &a.cutG
	g.rowOf = map[stingray.Hash]int{}
	var ids []stingray.Hash
	for i, n := range names {
		a.cut.rows = append(a.cut.rows, cutRow{id: stingray.NewFileID(h(n), unitTypeHash), name: n, first: "b"})
		g.rowOf[h(n)] = i
		ids = append(ids, h(n))
	}
	g.resetFill()
	g.probes[ids[0]] = previews.UnitProbe{Shown: 1, Extent: 3}
	g.probes[ids[1]] = previews.UnitProbe{Shown: 1, Extent: 300}
	g.probes[ids[2]] = previews.UnitProbe{NoView: previews.NoViewNoMeshes}
	for _, c := range []struct {
		tab  gridTab
		want []stingray.Hash
	}{
		{gridTabAll, ids},
		{gridTabVehicles, ids[:1]},
		{gridTabBuildings, ids[1:2]},
		{gridTabNoView, ids[2:3]},
		{gridTabUnits, nil},
	} {
		g.tab = c.tab
		got, pending := a.splitCutGridTabs(slices.Clone(ids))
		if !slices.Equal(got, c.want) || pending != 1 {
			t.Errorf("tab %v: %v units, %v pending; want %v and 1", c.tab, len(got), pending, len(c.want))
		}
	}
	// decals: known only once the build's units were checked
	if _, known := a.cutGridHasDecals(ids[0]); known {
		t.Error("decals known before the build was read")
	}
	g.decals[ids[0]], g.animDone["b"] = true, true
	if has, known := a.cutGridHasDecals(ids[0]); !has || !known {
		t.Error("decals not found")
	}
}
