// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package planetview

import (
	"github.com/xypwn/filediver/app"
	"math"
	"os"
	"slices"
	"testing"
)

func catalog(t *testing.T) *Catalog {
	c, err := LoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// The city spots worked out in the research thread (FORK.md item 134).
func TestCitySpots(t *testing.T) {
	c := catalog(t)
	for id, want := range map[uint32][]int{
		cyberstanLayout: {193, 227, 236, 271, 316, 344, 444, 491},
		2336540421:      {47, 61, 191, 201}, 3463670213: {174, 344, 399, 465}, 3054623436: {59, 165, 169, 359},
		2317967701: {167, 236, 346, 441}, 1072966297: {91, 162, 420, 424}, 2831802146: {52, 95, 258, 476},
		164549210: {129, 271, 452, 475}, 3978489598: {123, 185, 435, 469}, 1205901388: {64, 73, 372, 497},
	} {
		if got := c.Layouts[id].CitySpots(); !slices.Equal(got, want) {
			t.Errorf("layout %v: %v, want %v", id, got, want)
		}
	}
	if n := len(c.Layouts[superEarthLayout].CitySpots()); n != 7 {
		t.Errorf("Super Earth has %d city spots", n)
	}
}

func TestCatalog(t *testing.T) {
	c := catalog(t)
	if len(c.Planets) != 438 || len(c.Layouts) != 11 {
		t.Fatalf("%d planets, %d layouts", len(c.Planets), len(c.Layouts))
	}
	cities, planets := 0, 0
	for _, p := range c.Planets {
		spots := c.Layouts[p.Layout].CitySpots()
		for _, city := range p.Cities {
			if city.Number >= len(spots) {
				t.Errorf("%v: no spot for city %d", p.Name, city.Number)
			}
		}
		if len(p.Cities) > 0 {
			planets++
			cities += len(p.Cities)
		}
	}
	if planets != 84 || cities != 212 {
		t.Errorf("%d cities on %d planets, want 212 on 84", cities, planets)
	}
	// The shader looks a region up on a coarse grid and corrects by stepping to neighbours.
	for id, l := range c.Layouts {
		guess := guessGrid(l)
		for i := range 4000 {
			p := fibonacci(i, 4000)
			if got, want := shaderCellAt(l, guess, p), l.CellAt(p); got != want {
				t.Fatalf("layout %v: grid lookup %d, want %d", id, got, want)
			}
		}
	}
}

func fibonacci(i, n int) vec3 {
	z := 1 - (2*float64(i)+1)/float64(n)
	s, c := math.Sincos(float64(i) * math.Pi * (3 - math.Sqrt(5)))
	r := math.Sqrt(1 - z*z)
	return vec3{r * c, r * s, z}
}

// meshArea is the area on the plane, and the largest stretch (longest over shortest axis)
// of the triangles that lie within latMax degrees of the equator.
func meshArea(m *flatMesh, latMax float64) (area, stretch float64) {
	v := func(i uint32) (x, y float64, p vec3) {
		f := m.vertices[i*flatVertexFloats:]
		return float64(f[0]), float64(f[1]), vec3{float64(f[2]), float64(f[3]), float64(f[4])}
	}
	for i := 0; i < len(m.indices); i += 3 {
		ax, ay, ap := v(m.indices[i])
		bx, by, bp := v(m.indices[i+1])
		cx, cy, cp := v(m.indices[i+2])
		area += math.Abs((bx-ax)*(cy-ay)-(cx-ax)*(by-ay)) / 2
		if math.Abs(ap[2]) > math.Sin(latMax*math.Pi/180) {
			continue
		}
		for _, e := range [][4]float64{{bx - ax, by - ay, dot(ap, bp)}, {cx - ax, cy - ay, dot(ap, cp)}} {
			if arc := math.Acos(min(1, e[2])); arc > 1e-3 {
				r := math.Hypot(e[0], e[1]) / arc
				stretch = max(stretch, r, 1/r)
			}
		}
	}
	return
}

func TestProjections(t *testing.T) {
	for i := range Projections {
		pr := &Projections[i]
		m := pr.build(defaultTurns)
		for _, f := range m.vertices {
			if f != f || math.IsInf(float64(f), 0) {
				t.Fatalf("%v: bad vertex", pr.Name)
			}
		}
		if area, _ := meshArea(m, 0); slices.Contains([]string{"Orange wedges", "Sinusoidal", "Mollweide"}, pr.Name) &&
			math.Abs(area/(4*math.Pi)-1) > 0.005 {
			t.Errorf("%v: area is %.3f of the sphere", pr.Name, area/(4*math.Pi))
		}
		size := max(m.max[0]-m.min[0], m.max[1]-m.min[1])
		bad := 0
		for i := range 2000 {
			p := fibonacci(i, 2000)
			x, y, ok := m.project(p)
			if !ok {
				continue
			}
			q, ok := m.nearest(x, y, size)
			if !ok || dot(p, q) < math.Cos(3*math.Pi/180) {
				bad++
			}
		}
		if bad > 20 { // a few sit on a seam
			t.Errorf("%v: %d of 2000 places come back wrong", pr.Name, bad)
		}
	}
}

// A thinner strip must be laid flat with less stretching, and its area must be the sphere's.
func TestSpiralPeel(t *testing.T) {
	last := math.Inf(1)
	for _, turns := range []int{5, 10, 20, 40} {
		area, stretch := meshArea(buildSpiral(turns), 60)
		t.Logf("%d turns: area %.4f of the sphere, worst stretch %.4f", turns, area/(4*math.Pi), stretch)
		if math.Abs(area/(4*math.Pi)-1) > 0.03 {
			t.Errorf("%d turns: area is %.3f of the sphere", turns, area/(4*math.Pi))
		}
		if stretch >= last {
			t.Errorf("%d turns: stretch %.4f did not shrink from %.4f", turns, stretch, last)
		}
		last = stretch
	}
}

func TestTurn(t *testing.T) {
	for i := range Projections {
		pr := &Projections[i]
		r := pr.turn(0.6, 1.1)
		x, y, z := r[0], r[1], r[2]
		if c := cross(x, y); math.Abs(dot(c, z)-1) > 1e-9 {
			t.Errorf("%v: not a rotation", pr.Name)
		}
	}
}

// TestReadPlanets reads every planet type from a game folder or version archive.
func TestReadPlanets(t *testing.T) {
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
	seen := map[string]bool{}
	for _, p := range c.Planets {
		if seen[p.Material] {
			continue
		}
		seen[p.Material] = true
		if _, err := readPlanet(ReadFrom(dd), p.Material); err != nil {
			t.Error(err)
		}
	}
	t.Logf("%d planet types", len(seen))
}
