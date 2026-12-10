//go:build gridharness

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

// Command mkfake writes a fake game data folder for GUI checks without game
// files: archives with real names from hashes.txt, random part sizes and no
// file contents (previews fail, lists and filters work).
//
//	mkfake -out <dir>/data [-n 6000]
package main

import (
	"flag"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"strings"

	"github.com/xypwn/filediver/hashes"
	"github.com/xypwn/filediver/stingray"
)

func main() {
	out := flag.String("out", "", "data folder to write")
	n := flag.Int("n", 6000, "number of named files")
	flag.Parse()
	if *out == "" {
		fmt.Fprintln(os.Stderr, "-out needed")
		os.Exit(2)
	}
	if err := os.MkdirAll(*out, 0o755); err != nil {
		panic(err)
	}
	rng := rand.New(rand.NewSource(1))
	ids := fakeIDs(rng, *n)
	for name, b := range makeArchives(rng, ids) {
		if err := os.WriteFile(filepath.Join(*out, name), b, 0o644); err != nil {
			panic(err)
		}
	}
	fmt.Printf("wrote %v files to %v\n", len(ids), *out)
}

var fakeArchives = []string{"9ba626afa44a3aa3", "e75f556a740e00c9", "2e24ba9dd702da5c", "a6bd8b6e52d2b1b8", "1e5d2b6d8c7f0a11"}

// makeArchives spreads ids over five archives with random part sizes (no contents).
func makeArchives(rng *rand.Rand, ids []stingray.FileID) map[string][]byte {
	per := map[string][]stingray.FileID{}
	for i, id := range ids {
		a := fakeArchives[i%len(fakeArchives)]
		per[a] = append(per[a], id)
	}
	out := map[string][]byte{}
	for _, name := range fakeArchives { // in a fixed order: the random sizes are drawn in it
		files := per[name]
		if len(files) == 0 {
			continue
		}
		var ar stingray.Archive
		typeIdx := map[stingray.Hash]int{}
		for _, id := range files {
			if _, ok := typeIdx[id.Type]; !ok {
				typeIdx[id.Type] = len(ar.Types)
				ar.Types = append(ar.Types, stingray.TypeData{Name: id.Type, MainAlignment: 16, GPUAlignment: 64})
			}
			ar.Types[typeIdx[id.Type]].Count++
			fd := stingray.FileData{ID: id, MainAlignment: 16, GPUAlignment: 64}
			fd.Sizes[stingray.DataMain] = uint32(200 + rng.Intn(40000))
			if id.Type == stingray.Sum("texture") || id.Type == stingray.Sum("unit") {
				fd.Sizes[stingray.DataGPU] = uint32(rng.Intn(4 << 20))
			}
			if rng.Intn(5) == 0 {
				fd.Sizes[stingray.DataStream] = uint32(rng.Intn(2 << 20))
			}
			ar.Files = append(ar.Files, fd)
		}
		b, err := ar.MarshalBinary()
		if err != nil {
			panic(err)
		}
		out[name] = b
	}
	return out
}

// fakeIDs are n real content names with guessed types, plus 800 unnamed files.
func fakeIDs(rng *rand.Rand, n int) []stingray.FileID {
	// folder -> type, in a fixed order (the last folder that matches wins)
	types := [][2]string{{"units", "unit"}, {"textures", "texture"}, {"materials", "material"}, {"animations", "animation"}, {"sounds", "wwise_stream"}}
	var ids []stingray.FileID
	for _, h := range hashes.ParseHashes(hashes.Hashes) {
		if len(ids) >= n || !strings.HasPrefix(h, "content/") {
			continue
		}
		typ := "unit"
		for _, kv := range types {
			if strings.Contains(h, "/"+kv[0]+"/") {
				typ = kv[1]
			}
		}
		if rng.Intn(4) == 0 {
			typ = []string{"texture", "material", "bones", "animation"}[rng.Intn(4)]
		}
		ids = append(ids, stingray.NewFileID(stingray.Sum(h), stingray.Sum(typ)))
	}
	for range 800 { // unnamed files
		ids = append(ids, stingray.NewFileID(stingray.Hash{Value: rng.Uint64()}, stingray.Sum([]string{"unit", "texture", "material"}[rng.Intn(3)])))
	}
	return ids
}
