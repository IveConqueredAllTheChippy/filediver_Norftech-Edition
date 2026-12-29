// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package planetview

import (
	_ "embed"
	"fmt"
	"math"
	"strconv"
	"strings"
	"sync"
)

// What the war's archive does not keep: gloom, flags, the Democracy Space Station and who
// holds which city, on one day. Plain facts from the community's war API
// (github.com/helldivers-2/api); names of the effects from github.com/helldivers-2/json (MIT).
//
//go:embed data/snapshot.tsv
var snapshotTSV string

// Flag marks a special enemy force, or the SEAF, on a planet.
type Flag struct {
	Side Side
	Icon string // picture in presenceFolder
	Name string
}

// CityState is who holds a city and how much of its defence is left, in percent.
type CityState struct {
	Owner  Side
	Health int
	Open   bool // can be fought for
}

// Snapshot is the war's extras on one day, by planet name.
type Snapshot struct {
	Date    string
	Gloom   map[string]float32 // 0 to 1
	Flags   map[string][]Flag  // the one the table shows comes first
	Station string             // planet the Democracy Space Station is at
	Cities  map[string]map[int]CityState
}

// LoadSnapshot reads the bundled snapshot (once).
var LoadSnapshot = sync.OnceValues(func() (*Snapshot, error) {
	rows, err := tsvRows(snapshotTSV, 6)
	if err != nil {
		return nil, fmt.Errorf("war snapshot: %w", err)
	}
	s := &Snapshot{Gloom: map[string]float32{}, Flags: map[string][]Flag{}, Cities: map[string]map[int]CityState{}}
	for _, f := range rows {
		planet, side := f[1], SideNone
		if f[3] != "" {
			if !strings.Contains("-HTAI", f[3]) || len(f[3]) != 1 {
				return nil, fmt.Errorf("war snapshot: unknown side %q", f[3])
			}
			side = sideOf(f[3])
		}
		switch f[0] {
		case "date":
			s.Date = f[4]
		case "gloom":
			v, err := strconv.Atoi(f[4])
			if err != nil {
				return nil, fmt.Errorf("war snapshot: %w", err)
			}
			s.Gloom[planet] = float32(v) / 100
		case "flag":
			s.Flags[planet] = append(s.Flags[planet], Flag{side, f[4], f[5]})
		case "station":
			s.Station = planet
		case "city":
			n, err := strconv.Atoi(f[2])
			if err != nil {
				return nil, fmt.Errorf("war snapshot: %w", err)
			}
			v, err := strconv.Atoi(f[4])
			if err != nil {
				return nil, fmt.Errorf("war snapshot: %w", err)
			}
			if s.Cities[planet] == nil {
				s.Cities[planet] = map[int]CityState{}
			}
			s.Cities[planet][n] = CityState{side, v, f[5] == "open"}
		default:
			return nil, fmt.Errorf("war snapshot: unknown row %q", f[0])
		}
	}
	return s, nil
})

const (
	gloomSize = 256
	gloomBlur = 5 // texels, one sigma
)

// gloomMap is the gloom over the disc's square, row 0 at the bottom: every planet fills the
// places nearest to it, then the edges are blurred. The game does the same.
func gloomMap(planets []*WarPlanet, gloom map[string]float32) []float32 {
	out := make([]float32, gloomSize*gloomSize)
	for y := range gloomSize {
		for x := range gloomSize {
			px, py := (float64(x)+0.5)/gloomSize*2.4-1.2, (float64(y)+0.5)/gloomSize*2.4-1.2
			best, name := math.Inf(1), ""
			for _, p := range planets {
				if d := (p.X-px)*(p.X-px) + (p.Y-py)*(p.Y-py); d < best {
					best, name = d, p.Name
				}
			}
			out[y*gloomSize+x] = gloom[name]
		}
	}
	var kernel [6*gloomBlur + 1]float32
	sum := float32(0)
	for i := range kernel {
		d := float64(i-3*gloomBlur) / gloomBlur
		kernel[i] = float32(math.Exp(-d * d / 2))
		sum += kernel[i]
	}
	for _, step := range [2][2]int{{1, 0}, {0, 1}} {
		in := out
		out = make([]float32, len(in))
		for y := range gloomSize {
			for x := range gloomSize {
				v := float32(0)
				for i, k := range kernel {
					sx := max(0, min(gloomSize-1, x+(i-3*gloomBlur)*step[0]))
					sy := max(0, min(gloomSize-1, y+(i-3*gloomBlur)*step[1]))
					v += in[sy*gloomSize+sx] * k
				}
				out[y*gloomSize+x] = v / sum
			}
		}
	}
	return out
}
