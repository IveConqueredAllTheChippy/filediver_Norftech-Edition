// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package main

import (
	"bytes"
	"fmt"
	"slices"
	"strings"

	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/deps"
	"github.com/xypwn/filediver/stingray/unit"
)

// listPaint prints which ground numbers each terrain unit is painted with (samples each).
// Terrain units are known by their folder: opening every unit takes minutes.
func listPaint(dd *stingray.DataDir, name func(stingray.Hash) string) {
	var ids []stingray.FileID
	for id := range dd.Files {
		if id.Type == deps.TypeUnit && strings.Contains(name(id.Name), "terrain_units/") {
			ids = append(ids, id)
		}
	}
	slices.SortFunc(ids, func(a, b stingray.FileID) int { return a.Cmp(b) })
	for _, id := range ids {
		data, err := dd.Read(id, stingray.DataMain)
		if err != nil {
			fmt.Printf("FAIL\t%s\t%v\n", name(id.Name), err)
			continue
		}
		info, err := unit.LoadInfo(bytes.NewReader(data))
		if err != nil {
			fmt.Printf("FAIL\t%s\t%v\n", name(id.Name), err)
			continue
		}
		for i := range info.TerrainInfos {
			tex, ok := info.TerrainInfos[i].PaintTexture()
			if !ok {
				continue
			}
			gpu, err := dd.Read(stingray.NewFileID(tex, deps.TypeTexture), stingray.DataGPU)
			if err != nil {
				fmt.Printf("FAIL\t%s\t%v\n", name(id.Name), err)
				continue
			}
			paint := unit.ReadTerrainPaint(gpu)
			side := int(info.TerrainInfos[i].Textures[0].Resolution)
			var edge [32]int // painted there: the ground numbers along the border
			for k := 0; k < min(len(paint), side*side); k++ {
				if x, y := k%side, k/side; x == 0 || y == 0 || x == side-1 || y == side-1 {
					edge[paint[k].A]++
				}
			}
			var n [32]int
			for _, p := range paint {
				n[p.A]++
				if p.Share != 0 {
					n[p.B]++
				}
			}
			fmt.Printf("PAINT\t%s\t%d", name(id.Name), info.TerrainInfos[i].Textures[0].Resolution)
			for k, c := range n {
				if c != 0 {
					fmt.Printf("\t%d=%d", k, c)
				}
			}
			for k, c := range edge {
				if c != 0 && k != unit.PaintNone {
					fmt.Printf("\tborder %d=%d%%", k, 100*c/(4*side-4))
				}
			}
			fmt.Println()
		}
	}
}
