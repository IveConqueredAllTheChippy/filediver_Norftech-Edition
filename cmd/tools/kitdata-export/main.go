// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

// kitdata-export writes the plain kit data (app/kitdata) of game builds whose armour
// tables are sealed. It needs the table key (FILEDIVER_HD2_KEYFILE) and writes only the
// extracted ids and values, never the tables or the key.
//
//	kitdata-export -out app/kitdata <build dir>...
//
// Each build dir holds data/game/{generated_customization_armor_sets.dl_bin,
// generated_customization_passive_bonuses.dl_bin, dl_library.dl_typelib}; its base name
// is used as the build name. Builds with the same kit data share one file. Existing
// entries of index.json are kept.
package main

import (
	"crypto/sha256"
	"encoding/json"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"

	"github.com/xypwn/filediver/app"
	datalib "github.com/xypwn/filediver/datalibrary"
	"github.com/xypwn/filediver/tablekey"
)

func extract(dataFS fs.FS, keys *tablekey.Keys) (d *datalib.KitData, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("panic: %v", r)
		}
	}()
	return app.ExtractBuildKitData(dataFS, keys)
}

func main() {
	out := flag.String("out", "app/kitdata", "output folder")
	flag.Parse()
	keys, err := tablekey.FromEnvOptional()
	if err != nil {
		fmt.Fprintln(os.Stderr, "key:", err)
		os.Exit(1)
	}
	idxPath := filepath.Join(*out, app.KitDataIndexName)
	idx := map[string]string{}
	if b, err := os.ReadFile(idxPath); err == nil {
		if err := json.Unmarshal(b, &idx); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}
	type group struct {
		data   *datalib.KitData
		builds []string
		shas   []string
	}
	groups := map[[32]byte]*group{}
	var order [][32]byte
	dirs := flag.Args()
	sort.Strings(dirs)
	for _, dir := range dirs {
		build := filepath.Base(filepath.Clean(dir))
		dataFS := os.DirFS(filepath.Join(dir, "data"))
		sha, err := app.SealedTableSHA256(dataFS)
		if err != nil {
			fmt.Fprintf(os.Stderr, "%v: %v\n", build, err)
			continue
		}
		d, err := extract(dataFS, keys)
		if err != nil {
			fmt.Fprintf(os.Stderr, "%v: %v\n", build, err)
			continue
		}
		b, _ := json.Marshal(d)
		key := sha256.Sum256(b)
		g, ok := groups[key]
		if !ok {
			g = &group{data: d}
			groups[key] = g
			order = append(order, key)
		}
		g.builds = append(g.builds, build)
		g.shas = append(g.shas, sha)
		fmt.Printf("%v: %d kits, %d passives\n", build, len(d.Kits), len(d.Passives))
	}
	if err := os.MkdirAll(*out, 0o755); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	for _, key := range order {
		g := groups[key]
		g.data.Build = g.builds[0]
		if len(g.builds) > 1 {
			g.data.Build += " .. " + g.builds[len(g.builds)-1]
		}
		g.data.SealedSHA256 = g.shas
		name := "kits-" + g.builds[0] + ".json.gz"
		b, err := app.EncodeKitData(g.data)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		if err := os.WriteFile(filepath.Join(*out, name), b, 0o644); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		for _, s := range g.shas {
			idx[s] = name
		}
		fmt.Printf("%v: %v (%d builds, %d bytes)\n", name, g.data.Build, len(g.builds), len(b))
	}
	b, _ := json.MarshalIndent(idx, "", "\t")
	if err := os.WriteFile(idxPath, append(b, '\n'), 0o644); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
