// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package planetview

import (
	"math"
	"os"
	"testing"

	"github.com/xypwn/filediver/app"
)

func TestWar(t *testing.T) {
	w, err := LoadWar()
	if err != nil {
		t.Fatal(err)
	}
	c, err := LoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	if w.Days() < 1000 || w.Date(0) != "2024-03-02" {
		t.Fatalf("%d days from %v", w.Days(), w.Date(0))
	}
	names := map[string]bool{}
	outside := 0
	for _, day := range []int{0, 300, 600, w.Days() - 1} {
		planets := w.At(day)
		if len(planets) < 250 {
			t.Errorf("%v: only %d planets", w.Date(day), len(planets))
		}
		number := map[int]bool{}
		for _, p := range planets {
			number[p.Number] = true
		}
		for _, p := range planets {
			names[p.Name] = true
			if c.Find(p.Name) == nil {
				t.Errorf("%v: %q is not in the list of planets", w.Date(day), p.Name)
			}
			if math.Hypot(p.X, p.Y) > 1 {
				outside++
			}
			if p.Owner == SideNone || p.Health < 0 || p.Health > 100 {
				t.Errorf("%v: %+v", w.Date(day), *p)
			}
			for _, n := range append(p.Links, p.Attacks...) {
				if !number[n] {
					t.Errorf("%v: %v leads to planet %d, which is not there", w.Date(day), p.Name, n)
				}
			}
		}
	}
	if outside > 0 {
		t.Errorf("%d planets off the disc", outside)
	}
	for _, f := range w.Fates {
		if c.Find(f.Planet) == nil {
			t.Errorf("fate of an unknown planet %q", f.Planet)
		}
	}
}

func TestMeridiaWandered(t *testing.T) {
	w, err := LoadWar()
	if err != nil {
		t.Fatal(err)
	}
	at := func(date string) (x, y float64) {
		for _, p := range w.At(w.DayOf(date)) {
			if p.Name == "MERIDIA" {
				return p.X, p.Y
			}
		}
		t.Fatalf("no Meridia on %v", date)
		return
	}
	x0, y0 := at("2024-06-05")
	x1, y1 := at("2025-06-01")
	if math.Hypot(x1-x0, y1-y0) < 0.2 {
		t.Errorf("Meridia went from %v %v to %v %v", x0, y0, x1, y1)
	}
	if f := w.FateOf("Meridia", "2024-06-04"); f != nil {
		t.Errorf("fate before it happened: %+v", f)
	}
	if f := w.FateOf("Meridia", "2024-06-05"); f == nil || f.Kind != FateBlackHole {
		t.Errorf("Meridia is no black hole: %+v", f)
	}
	if f := w.FateOf("Keid", "2026-08-23"); f != nil {
		t.Errorf("Keid came back, but: %+v", f)
	}
}

func TestSectors(t *testing.T) {
	seen := map[uint8]int{}
	for _, ring := range sectorMap() {
		for _, id := range ring {
			seen[uint8(id)]++
		}
	}
	if len(seen) != sectorCount {
		t.Errorf("%d sectors, want %d", len(seen), sectorCount)
	}
	if SectorAt(0, 0) < 0 || SectorAt(2, 0) >= 0 {
		t.Error("the middle is in a sector and the outside is not")
	}
	// The planets of one named sector lie in one area of the map, but for a few that
	// the war has moved or that stand right on a border.
	w, err := LoadWar()
	if err != nil {
		t.Fatal(err)
	}
	count := map[string]map[int]int{}
	planets := w.At(0)
	for _, p := range planets {
		if count[p.Sector] == nil {
			count[p.Sector] = map[int]int{}
		}
		count[p.Sector][SectorAt(p.X, p.Y)]++
	}
	good := 0
	for _, n := range count {
		most := 0
		for _, k := range n {
			most = max(most, k)
		}
		good += most
	}
	if good < len(planets)*95/100 {
		t.Errorf("only %d of %d planets lie in their sector", good, len(planets))
	}
	t.Logf("%d of %d planets in their sector", good, len(planets))
}

func TestZoomSizes(t *testing.T) {
	if r := ballRadius(zoomFar); math.Abs(r-0.0225/1.3) > 1e-9 {
		t.Errorf("radius %v on the whole map", r)
	}
	for z := zoomFar; z < maxZoom; z += 0.5 { // smaller on the map, bigger on the screen
		if ballRadius(z+0.5) >= ballRadius(z) || ballRadius(z+0.5)*(z+0.5) <= ballRadius(z)*z {
			t.Errorf("size jumps at zoom %v", z)
		}
	}
}

func TestReadGalaxy(t *testing.T) {
	dir := os.Getenv("HD2_GAME_DATA")
	if dir == "" {
		t.Skip("HD2_GAME_DATA is not set")
	}
	dd, _, err := app.OpenDataSource(t.Context(), dir, "")
	if err != nil {
		t.Fatal(err)
	}
	c, err := LoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	var balls []string
	for _, p := range c.Planets {
		balls = append(balls, p.Ball)
	}
	d, err := readGalaxy(ReadFrom(dd), balls)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%d ball looks, %d pictures", len(d.looks), len(d.textures))
}
func BenchmarkWarAt(b *testing.B) {
	w, _ := LoadWar()
	for b.Loop() {
		w.At(w.Days() - 1)
	}
}
