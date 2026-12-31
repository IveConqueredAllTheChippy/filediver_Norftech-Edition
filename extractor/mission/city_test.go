// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package mission

import (
	"math"
	"strings"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	datalib "github.com/xypwn/filediver/datalibrary"
)

func TestCityPlans(t *testing.T) {
	if len(cityPlans) < 15 {
		t.Fatalf("%v plans", len(cityPlans))
	}
	seen, used := map[string]bool{}, 0
	for i := range cityPlans {
		p := &cityPlans[i]
		if seen[p.Name] {
			t.Errorf("two plans called %v", p.Name)
		}
		seen[p.Name] = true
		if p.used {
			used++
		}
		if len(p.blocks) < 10 || len(p.districts) != p.size*p.size {
			t.Errorf("%v: %v blocks, %v district numbers for a map of %v", p.Name, len(p.blocks), len(p.districts), p.size)
		}
		for _, b := range p.blocks {
			if b.at[0] < 0 || b.at[1] < 0 || b.at[0] > mapSize || b.at[1] > mapSize || b.street < 0 || b.street > 40 {
				t.Errorf("%v: block at %v with a street of %v m", p.Name, b.at, b.street)
			}
		}
	}
	if used == 0 {
		t.Error("the game uses no plan")
	}
}

func TestDamagedCityPlans(t *testing.T) {
	for _, text := range []string{"1 2 3", "plan A X 1", "district X A 2 1\n1 2 3\nplan A A 1", "district X", "district X A 1 1\n1\nplan A A 1\n5 5 x"} {
		if _, err := readPlans(text); err == nil {
			t.Errorf("%q was read", strings.ReplaceAll(text, "\n", "|"))
		}
	}
}

// grid is a city of square cells.
func grid(n int, wide, street float32) *city {
	c := &city{plan: &CityPlan{}}
	for y := range n {
		for x := range n {
			c.cells = append(c.cells, cell{at: mgl32.Vec2{float32(x) * wide, float32(y) * wide}, built: true, street: street})
		}
	}
	return c
}

func TestBlocksLeaveRoomForStreets(t *testing.T) {
	c := grid(3, 60, 12)
	s := c.outline(4, func(j int) float32 { return c.street(4, j) / 2 })
	if len(s) != 4 {
		t.Fatalf("%v corners", len(s))
	}
	for _, q := range s {
		if d := q.at.Sub(c.cells[4].at); math.Abs(math.Abs(float64(d[0]))-24) > 0.01 || math.Abs(math.Abs(float64(d[1]))-24) > 0.01 {
			t.Errorf("corner at %v from the middle, want 24 m each way", d)
		}
	}
}

func TestBoxes(t *testing.T) {
	a := box{at: mgl32.Vec2{0, 0}, half: mgl32.Vec2{5, 5}}
	for _, c := range []struct {
		b    box
		want bool
	}{
		{box{at: mgl32.Vec2{9, 0}, half: mgl32.Vec2{5, 5}}, true},
		{box{at: mgl32.Vec2{11, 0}, half: mgl32.Vec2{5, 5}}, false},
		{box{at: mgl32.Vec2{11, 0}, half: mgl32.Vec2{5, 5}, turn: math.Pi / 4}, true},
		{box{at: mgl32.Vec2{9.5, 9.5}, half: mgl32.Vec2{5, 5}, turn: math.Pi / 4}, false},
	} {
		if a.hits(c.b) != c.want || c.b.hits(a) != c.want {
			t.Errorf("%+v: want %v", c.b, c.want)
		}
	}
}

func TestSpots(t *testing.T) {
	lo, hi := mgl32.Vec2{0, 0}, mgl32.Vec2{20, 10}
	out := spots(lo, hi, 2, true)
	seen := map[mgl32.Vec2]bool{}
	for _, p := range out {
		if p[0] < 2 || p[0] > 18 || p[1] < 2 || p[1] > 8 {
			t.Errorf("%v is too near the rim", p)
		}
		if seen[p] {
			t.Errorf("%v comes twice", p)
		}
		seen[p] = true
	}
	if len(out) != 16*6 {
		t.Errorf("%v spots, want %v", len(out), 16*6)
	}
	if spots(lo, hi, 6, true) != nil {
		t.Error("room for something wider than the block")
	}
}

func TestCityRecipes(t *testing.T) {
	regions, err := datalib.LoadRegionSettings(nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	n := map[Kind]int{}
	for _, r := range regions {
		for _, k := range []Kind{City, Megafactory} {
			if s := citySettings(&r, k); s != nil {
				n[k]++
			}
		}
	}
	if n[City] < 60 || n[Megafactory] < 60 {
		t.Errorf("recipes: %v", n)
	}
}
