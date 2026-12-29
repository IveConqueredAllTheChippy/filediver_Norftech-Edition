// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

// Command levelsurvey reads every level of a game folder or archived build (offline, read
// only) and prints tab separated rows: LEVEL (counts), LAYER (units, prefabs, plants, tags),
// META (unit script data keys) and FAIL. With -closure it prints the files the named levels
// use instead, as "type:hash size" lines, for a loose test folder.
package main

import (
	"bytes"
	"flag"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/xypwn/filediver/hashes"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/deps"
	"github.com/xypwn/filediver/stingray/level"
)

func main() {
	dir := flag.String("dir", "", "game directory or version archive")
	build := flag.String("build", "", "archived build label")
	closure := flag.String("closure", "", "comma-separated type:name (or type:0xhash): print the files they use")
	pack := flag.String("pack", "", "with -closure: also write the files as a loose game folder (<dir>/data) that Filediver opens")
	cache := flag.String("cache", "", "file that keeps the build's table of contents between runs")
	planet := flag.String("planet", "", "with -closure: comma-separated planet setups (planet_forest_moor_base,...) whose own rocks, plants and ground to add")
	except := flag.String("except", "", "with -pack: a list this tool printed before; its files are left out")
	paint := flag.Bool("paint", false, "list the ground numbers painted on every terrain unit instead")
	materials := flag.Bool("materials", false, "count the units placed in all levels and prefabs, and the shaders they use, instead")
	missions := flag.String("missions", "", "make a sample mission of every kind of planet whose setup contains this text (all: every one) instead")
	pictures := flag.String("pictures", "", "with -missions: folder for pictures of their heights and ground")
	flag.Parse()
	dd, label, err := openSource(*dir, *build, *cache)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	names, thin := hashes.NameMap(), hashes.ThinNameMap()
	name := func(h stingray.Hash) string {
		if s, ok := names[h]; ok {
			return s
		}
		return h.String()
	}
	if *missions != "" {
		if err := surveyMissions(dd, names, name, *missions, *pictures); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	tname := func(h stingray.ThinHash) string {
		if s, ok := thin[h]; ok {
			return s
		}
		return h.String()
	}
	read := func(id stingray.FileID) ([]byte, error) { return dd.Read(id, stingray.DataMain) }
	size := func(id stingray.FileID) (n int64) {
		if fi := dd.Files[id]; len(fi) > 0 {
			for _, f := range fi[0].Files {
				n += int64(f.Size)
			}
		}
		return
	}
	if *paint {
		listPaint(dd, name)
		return
	}
	if *materials {
		listMaterials(dd, name, tname)
		return
	}
	if *closure != "" {
		var asked []stingray.FileID
		for _, s := range strings.Split(*closure, ",") {
			typ, n, _ := strings.Cut(s, ":")
			h, err := stingray.ParseHash(n)
			if err != nil {
				h = stingray.Sum(n)
			}
			asked = append(asked, stingray.NewFileID(h, stingray.Sum(typ)))
		}
		found, notes := deps.Closure(asked, deps.Options{
			Read: read,
			Has:  func(id stingray.FileID) bool { return len(dd.Files[id]) > 0 },
			Name: name,
		})
		ids := asked
		for _, d := range found {
			ids = append(ids, d.ID)
		}
		if *planet != "" {
			ids, err = addPlanets(dd, strings.Split(*planet, ","), ids, name, tname)
			if err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}
		}
		var total int64
		for _, id := range ids {
			n := size(id)
			total += n
			fmt.Printf("%s:%016x\t%d\t%s\n", name(id.Type), id.Name.Value, n, name(id.Name))
		}
		fmt.Fprintf(os.Stderr, "build %s: %d files, %.1f MB, %d notes\n", label, len(ids), float64(total)/1e6, len(notes))
		for _, n := range notes {
			fmt.Fprintln(os.Stderr, n)
		}
		if *pack != "" {
			archive := looseArchive
			if *except != "" {
				// for adding to an earlier pack, so under a name of its own
				archive = strings.TrimPrefix(stingray.Sum(*pack).String(), "0x")
				had, err := os.ReadFile(*except)
				if err != nil {
					fmt.Fprintln(os.Stderr, err)
					os.Exit(1)
				}
				ids = slices.DeleteFunc(ids, func(id stingray.FileID) bool {
					return bytes.Contains(had, fmt.Appendf(nil, "%s:%016x\t", name(id.Type), id.Name.Value))
				})
			}
			if err := writeLoose(dd, ids, *pack, archive); err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}
		}
		return
	}
	var ids []stingray.FileID
	for id := range dd.Files {
		if id.Type == deps.TypeLevel {
			ids = append(ids, id)
		}
	}
	slices.SortFunc(ids, func(a, b stingray.FileID) int { return a.Cmp(b) })
	inRange := func(list []level.HashIndexRange, h stingray.ThinHash) (n uint32) {
		for _, r := range list {
			if r.Hash == h && r.End > r.Start {
				n += r.End - r.Start
			}
		}
		return
	}
	metaCount := map[string]int{}
	for _, id := range ids {
		data, err := read(id)
		if err != nil {
			fmt.Printf("FAIL\t%s\t%v\n", name(id.Name), err)
			continue
		}
		lv, err := level.LoadLevel(bytes.NewReader(data), nil)
		if err != nil {
			fmt.Printf("FAIL\t%s\t%v\n", name(id.Name), err)
			continue
		}
		plants := 0
		for _, s := range lv.Speedtrees {
			plants += len(s.Transforms)
		}
		swapped, grounded, tilted := len(lv.MaterialOverrides), 0, 0
		stands := func(g level.Grounding) {
			if g.Mode&level.GroundHeight != 0 {
				grounded++
			}
			if g.Mode&level.GroundTilt != 0 {
				tilted++
			}
		}
		for _, u := range lv.Units {
			stands(u.Grounding)
			if u.Material.Value != 0 {
				swapped++
			}
		}
		for i := range lv.Prefabs {
			stands(lv.Prefabs[i].Grounding())
		}
		for i := range lv.EmbeddedPrefabs {
			stands(lv.EmbeddedPrefabs[i].Grounding())
		}
		fmt.Printf("LEVEL\t%016x\t%s\tunits=%d\tprefabs=%d\tembedded=%d\tplants=%d\tparticles=%d\tlayers=%d\tbackground=%d\tswaps=%d\tnested=%d\tgrounded=%d\ttilted=%d\n", id.Name.Value, name(id.Name),
			len(lv.Units), len(lv.Prefabs), len(lv.EmbeddedPrefabs), plants, len(lv.Particles), len(lv.Layers), lv.BackgroundUnits, swapped, len(lv.NestedLevels), grounded, tilted)
		for _, l := range lv.Layers {
			tags := make([]string, len(l.Tags))
			for i, t := range l.Tags {
				tags[i] = tname(t)
			}
			p := uint32(0)
			for _, s := range lv.Speedtrees {
				p += inRange(s.Layers, l.Name)
			}
			fmt.Printf("LAYER\t%016x\t%s\tunits=%d@%d\trange=%d\tprefabs=%d\tembedded=%d\tplants=%d\tparticles=%d\tflags=%x\t%s\n", id.Name.Value, tname(l.Name), l.UnitCount, l.UnitStart,
				inRange(lv.UnitHashIndexRange, l.Name), inRange(lv.PrefabHashIndexRange, l.Name), inRange(lv.EmbeddedPrefabHashIndexRange, l.Name), p,
				inRange(lv.ParticleHashIndexRange, l.Name), l.Flags, strings.Join(tags, ","))
		}
		for _, entries := range lv.Metadata {
			for i := range entries {
				metaCount[entries[i].Key(tname)]++
			}
		}
	}
	keys := make([]string, 0, len(metaCount))
	for k := range metaCount {
		keys = append(keys, k)
	}
	slices.SortFunc(keys, func(a, b string) int { return metaCount[b] - metaCount[a] })
	for _, k := range keys {
		fmt.Printf("META\t%s\t%d\n", k, metaCount[k])
	}
}
