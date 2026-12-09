// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

// entitydata-export writes the plain entity data (app/entitydata: mounts, units and
// visibility masks) of game builds whose entity tables are sealed. It needs the table key
// (FILEDIVER_HD2_KEYFILE) and writes only the extracted components, never the tables or
// the key.
//
//	entitydata-export -out app/entitydata <build dir>...
//
// Each build dir holds data/game/{generated_entities.dl_bin, dl_library.dl_typelib}; its
// base name is used as the build name. Builds with the same entity data share one file.
// Plain (release) builds are skipped: filediver reads them directly. Existing entries
// of index.json are kept. -with-plain exports plain builds too, for comparing builds.
package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"github.com/xypwn/filediver/app"
	datalib "github.com/xypwn/filediver/datalibrary"
	"github.com/xypwn/filediver/tablekey"
)

func main() {
	out := flag.String("out", "app/entitydata", "output folder")
	withPlain := flag.Bool("with-plain", false, "also export plain (release) builds, e.g. to compare builds")
	flag.Parse()
	keys, err := tablekey.FromEnvOptional()
	if err != nil {
		fmt.Fprintln(os.Stderr, "key:", err)
		os.Exit(1)
	}
	idxPath := filepath.Join(*out, app.EntityDataIndexName)
	idx := map[string]string{}
	if b, err := os.ReadFile(idxPath); err == nil {
		if err := json.Unmarshal(b, &idx); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}
	type group struct {
		data   *datalib.BuildEntityData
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
		if plain, err := app.EntityTableIsPlain(dataFS); err != nil || (plain && !*withPlain) {
			if err != nil {
				fmt.Fprintf(os.Stderr, "%v: %v\n", build, err)
			}
			continue
		}
		sha, err := app.EntityTableSHA256(dataFS)
		if err != nil {
			fmt.Fprintf(os.Stderr, "%v: %v\n", build, err)
			continue
		}
		d, err := app.ExtractBuildEntityData(dataFS, keys)
		if err != nil {
			fmt.Fprintf(os.Stderr, "%v: %v\n", build, err)
			continue
		}
		var buf bytes.Buffer
		datalib.EncodeEntityData(&buf, d)
		key := sha256.Sum256(buf.Bytes())
		g, ok := groups[key]
		if !ok {
			g = &group{data: d}
			groups[key] = g
			order = append(order, key)
		}
		g.builds = append(g.builds, build)
		g.shas = append(g.shas, sha)
		fmt.Printf("%v: %d mounts, %d units, %d masks\n", build, len(d.Mounts), len(d.Units), len(d.Masks))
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
		name := "entities-" + g.builds[0] + ".bin.gz"
		var buf bytes.Buffer
		if err := app.EncodeEntityDataFile(&buf, g.data); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		if err := os.WriteFile(filepath.Join(*out, name), buf.Bytes(), 0o644); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		for _, s := range g.shas {
			idx[s] = name
		}
		fmt.Printf("%v: %v (%d builds, %d bytes)\n", name, g.data.Build, len(g.builds), buf.Len())
	}
	b, _ := json.MarshalIndent(idx, "", "\t")
	if err := os.WriteFile(idxPath, append(b, '\n'), 0o644); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

