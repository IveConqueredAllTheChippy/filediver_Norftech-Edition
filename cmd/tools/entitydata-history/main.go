// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

// entitydata-history shows how entities' units, mounts and visibility masks change
// across game builds, from entity data files (entitydata-export output, one or more per
// build, in build order).
//
//	entitydata-history -match vehicles/ edout/*/entities-*.bin.gz
//
// An entity is printed for the first build that has it and for each build where its
// unit, mounts or masks differ from the build before.
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/xypwn/filediver/app"
	datalib "github.com/xypwn/filediver/datalibrary"
	"github.com/xypwn/filediver/hashes"
	"github.com/xypwn/filediver/stingray"
)

func main() {
	match := flag.String("match", "", "only entities whose name contains this")
	flag.Parse()
	names := map[stingray.Hash]string{}
	for _, l := range strings.Split(hashes.Hashes, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			names[stingray.Sum(l)] = l
		}
	}
	thin := map[stingray.ThinHash]string{}
	for _, l := range strings.Split(hashes.ThinHashes, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			thin[stingray.Sum(l).Thin()] = l
		}
	}
	name := func(h stingray.Hash) string {
		if n, ok := names[h]; ok {
			return n
		}
		return h.String()
	}
	thinName := func(h stingray.ThinHash) string {
		if n, ok := thin[h]; ok {
			return n
		}
		return h.String()
	}
	describe := func(d *datalib.BuildEntityData, e stingray.Hash) string {
		var b strings.Builder
		u := d.Units[e].UnitPath
		fmt.Fprintf(&b, "    unit %v\n", name(u))
		for _, m := range d.Mounts[e].Infos {
			if m.Path.Value != 0 {
				fmt.Fprintf(&b, "    mount %v at %v: %v\n", thinName(m.Name), thinName(m.AttachNode), name(m.Path))
			}
		}
		mask, ok := d.Masks[e]
		if !ok {
			mask, ok = d.Masks[u]
		}
		if ok {
			var ms []string
			for _, mi := range mask.MaskInfos {
				if mi.Name.Value == 0 {
					break
				}
				s := fmt.Sprintf("%v=%v", thinName(mi.Name), mi.Index)
				if mi.StartHidden != 0 {
					s += "(hidden)"
				}
				ms = append(ms, s)
			}
			fmt.Fprintf(&b, "    masks (%d): %v\n", len(ms), strings.Join(ms, " "))
		}
		return b.String()
	}
	prev := map[stingray.Hash]string{}
	for _, path := range flag.Args() {
		f, err := os.Open(path)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		d, err := app.DecodeEntityDataFile(f)
		f.Close()
		if err != nil {
			fmt.Fprintf(os.Stderr, "%v: %v\n", path, err)
			os.Exit(1)
		}
		build := d.Build
		if build == "" {
			build = filepath.Base(filepath.Dir(path))
		}
		var ents []stingray.Hash
		for e := range d.Units {
			if strings.Contains(name(e), *match) {
				ents = append(ents, e)
			}
		}
		slices.SortFunc(ents, func(a, b stingray.Hash) int { return strings.Compare(name(a), name(b)) })
		seen := map[stingray.Hash]bool{}
		for _, e := range ents {
			seen[e] = true
			s := describe(d, e)
			if p, ok := prev[e]; ok && p == s {
				continue
			}
			what := "new"
			if _, ok := prev[e]; ok {
				what = "changed"
			}
			fmt.Printf("%v %v %v\n%v", build, what, name(e), s)
			prev[e] = s
		}
		for e := range prev {
			if !seen[e] {
				fmt.Printf("%v removed %v\n", build, name(e))
				delete(prev, e)
			}
		}
	}
}
