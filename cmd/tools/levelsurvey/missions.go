// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package main

import (
	"fmt"
	"image"
	"image/color"
	"image/png"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	datalib "github.com/xypwn/filediver/datalibrary"
	"github.com/xypwn/filediver/extractor/mission"
	"github.com/xypwn/filediver/extractor/planet_look"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/unit"
)

// surveyMissions makes a sample mission (FORK.md 260) of every kind of planet and prints what
// came of it. With a folder, it also draws each map's heights and ground numbers.
func surveyMissions(dd *stingray.DataDir, names map[stingray.Hash]string, name func(stingray.Hash) string, only, pictures string) error {
	catalog, err := planet_look.LoadCatalog()
	if err != nil {
		return err
	}
	read := func(id stingray.FileID, typ stingray.DataType) ([]byte, bool, error) {
		if f := dd.Files[id]; len(f) == 0 || !f[0].Exists(typ) {
			return nil, false, nil
		}
		data, err := dd.Read(id, typ)
		return data, err == nil, err
	}
	kinds := map[string]*datalib.PlanetData{}
	for i := range catalog.Planets {
		if p := &catalog.Planets[i]; p.Setup() != "" && kinds[p.Setup()] == nil {
			kinds[p.Setup()] = p
		}
	}
	places := mission.FindLocations(names, func(id stingray.FileID) bool { return len(dd.Files[id]) != 0 })
	for _, setup := range slices.Sorted(maps.Keys(kinds)) {
		if only != "all" && !strings.Contains(setup, only) {
			continue
		}
		start := time.Now()
		m, err := mission.Make(catalog, read, mission.Options{Planet: kinds[setup], Seed: 1, Size: 256, Places: -1, Locations: places, Names: name})
		if err != nil {
			fmt.Printf("%v\tFAILED\t%v\n", setup, err)
			continue
		}
		t, paint := m.Ground(read)
		n := paint.Size
		lo, hi := float32(1e9), float32(-1e9)
		heights := make([]float32, n*n)
		for i := range heights {
			heights[i], _, _ = t.HeightAt(t.Min[0]+float32(i%n)/2, t.Min[1]+float32(i/n)/2)
			lo, hi = min(lo, heights[i]), max(hi, heights[i])
		}
		var missing []string
		for h, times := range m.Missing {
			missing = append(missing, fmt.Sprintf("%v x%v", name(h), times))
		}
		slices.Sort(missing)
		fmt.Printf("%v\tzones %v\t%v blocks\t%v places\t%v units\t%v prefabs\theight %.1f to %.1f\t%v\tmissing %v\n", setup, m.Zones, m.Stamps, len(m.Places),
			len(m.Level.Units), len(m.Level.Prefabs)+len(m.Level.EmbeddedPrefabs), lo, hi, time.Since(start).Round(time.Millisecond), missing)
		if pictures != "" {
			if err := drawMission(filepath.Join(pictures, setup+".png"), heights, paint.Samples, n); err != nil {
				return err
			}
		}
	}
	return nil
}

func drawMission(file string, heights []float32, paint []unit.TerrainPaint, n int) error {
	img := image.NewNRGBA(image.Rect(0, 0, 2*n, n))
	for i, h := range heights {
		x, y := i%n, i/n
		light := float32(0.6)
		if x > 0 && y > 0 {
			light += 0.5*(h-heights[i-1]) - 0.4*(h-heights[i-n])
		}
		g := uint8(min(max(light, 0), 1) * 255)
		img.Set(x, n-1-y, color.NRGBA{g, g, g, 255})
		a, b, s := paint[i].A, paint[i].B, int(paint[i].Share)
		mix := func(k int) uint8 { return uint8(((int(a)*k%200+40)*(255-s) + (int(b)*k%200+40)*s) / 255) }
		img.Set(n+x, n-1-y, color.NRGBA{mix(67), mix(101), mix(151), 255})
	}
	f, err := os.Create(file)
	if err != nil {
		return err
	}
	defer f.Close()
	return png.Encode(f, img)
}
