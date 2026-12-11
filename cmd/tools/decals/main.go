// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

// decals lists a build's decal sheets (package decals) as a table:
// texture hash, name (if known), slots, number of materials and units, and the
// first unit names. Reads a game data folder or a build of a BuildArchiver store.
//
//	decals -data "<game>/data"
//	decals -store <store> -build 2026-12-10 [-units]
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/xypwn/filediver/app"
	"github.com/xypwn/filediver/decals"
	"github.com/xypwn/filediver/hashes"
	"github.com/xypwn/filediver/stingray"
)

func main() {
	data := flag.String("data", "", "game data folder")
	store := flag.String("store", "", "BuildArchiver store")
	build := flag.String("build", app.NewestBuild, "build of -store (label)")
	allUnits := flag.Bool("units", false, "list every unit of each sheet, not just the first 3")
	sample := flag.Int("sample", 0, "quick check: read only every Nth material and unit")
	flag.Parse()
	ctx := context.Background()
	t0 := time.Now()
	var dd *stingray.DataDir
	var err error
	switch {
	case *data != "":
		dd, err = stingray.OpenDataDir(ctx, *data, nil)
	case *store != "":
		dd, _, err = app.OpenArchivedDataDir(ctx, *store, *build, nil)
	default:
		flag.Usage()
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "decals:", err)
		os.Exit(1)
	}
	fmt.Fprintf(os.Stderr, "opened in %v: %d files\n", time.Since(t0).Round(time.Millisecond), len(dd.Files))
	names, thin := hashes.NameMap(), hashes.ThinNameMap()
	lookup := func(h stingray.Hash) string {
		if n, ok := names[h]; ok {
			return n
		}
		return h.String()
	}
	files := dd.Files
	if *sample > 1 {
		files = map[stingray.FileID][]stingray.FileInfo{}
		i := 0
		for id, fi := range dd.Files {
			if id.Type == stingray.Sum("material") || id.Type == stingray.Sum("unit") {
				if i++; i%*sample != 0 {
					continue
				}
			}
			files[id] = fi
		}
	}
	t0 = time.Now()
	idx, err := decals.Scan(ctx, files, func(id stingray.FileID, typ stingray.DataType) ([]byte, bool, error) {
		if !dd.Files[id][0].Exists(typ) {
			return nil, false, nil
		}
		b, err := dd.Read(id, typ)
		return b, err == nil, err
	}, decals.Options{
		LookupHash: lookup,
		LookupThinHash: func(h stingray.ThinHash) string {
			if n, ok := thin[h]; ok {
				return n
			}
			return h.String()
		},
		Progress: func(done, total int) {
			if done%2048 == 0 {
				fmt.Fprintf(os.Stderr, "%d/%d %v\n", done, total, time.Since(t0).Round(time.Second))
			}
		},
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, "decals:", err)
		os.Exit(1)
	}
	fmt.Println("# texture\tname\tslots\tmaterials\tunits\tunit names")
	for _, s := range idx.Sheets {
		var us []string
		for i, u := range s.Units {
			if i == 3 && !*allUnits {
				us = append(us, "...")
				break
			}
			us = append(us, lookup(u))
		}
		fmt.Printf("%v\t%v\t%v\t%d\t%d\t%v\n", s.Texture, lookup(s.Texture), strings.Join(s.Slots, ","), len(s.Materials), len(s.Units), strings.Join(us, " "))
	}
	fmt.Fprintf(os.Stderr, "%d decal sheets from %d materials in %v\n", len(idx.Sheets), idx.Scanned, time.Since(t0).Round(time.Millisecond))
}
