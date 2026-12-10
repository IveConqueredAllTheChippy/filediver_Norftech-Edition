// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

// Command inspect prints what can be read from game files, the same report as
// the GUI's readable view, for any type. Offline: reads a game folder or a
// version archive, never the running game.
//
//	inspect -g <game dir or archive> [-build X] -T physics [-i 'content/vehicles/*'] [-n 5] [-out dir]
//	inspect -g <dir> -summary [-T lua,physics] [-n 200]
//
// -summary checks every type's reader on many files and lists how often it
// stopped early, with examples: the quick way to check a reader's layout
// against a new build.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/gobwas/glob"
	"github.com/xypwn/filediver/app"
	"github.com/xypwn/filediver/buildarchive"
	"github.com/xypwn/filediver/hashes"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/inspect"
)

func main() {
	gameDir := flag.String("g", "", "game folder (with data/) or version archive")
	build := flag.String("build", "", "archived build (start of its label; default newest)")
	types := flag.String("T", "", "comma-separated types (default: all)")
	include := flag.String("i", "", "name glob, e.g. 'content/vehicles/*'")
	n := flag.Int("n", 0, "at most this many files per type (0 = all)")
	out := flag.String("out", "", "write one <name>.<type>.txt per file here instead of printing")
	summary := flag.Bool("summary", false, "only count, per type, how the readers did")
	flag.Parse()
	if *gameDir == "" {
		flag.Usage()
		os.Exit(2)
	}

	var dd *stingray.DataDir
	var err error
	if buildarchive.IsStore(*gameDir) {
		dd, _, err = app.OpenArchivedDataDir(context.Background(), *gameDir, *build, nil)
	} else {
		dir := *gameDir
		if _, e := os.Stat(filepath.Join(dir, "data")); e == nil {
			dir = filepath.Join(dir, "data")
		}
		dd, err = stingray.OpenDataDir(context.Background(), dir, nil)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	names := map[stingray.Hash]string{}
	thin := map[stingray.ThinHash]string{}
	for _, h := range hashes.ParseHashes(hashes.Hashes) {
		names[stingray.Sum(h)] = h
	}
	for _, h := range hashes.ParseHashes(hashes.ThinHashes) {
		thin[stingray.Sum(h).Thin()] = h
	}
	lk := inspect.Lookup{
		Hash: func(h stingray.Hash) (string, bool) { s, ok := names[h]; return s, ok },
		Thin: func(h stingray.ThinHash) (string, bool) { s, ok := thin[h]; return s, ok },
	}

	wantType := map[stingray.Hash]bool{}
	for _, t := range strings.Split(*types, ",") {
		if t = strings.TrimSpace(t); t != "" {
			wantType[stingray.Sum(t)] = true
		}
	}
	var g glob.Glob
	if *include != "" {
		if g, err = glob.Compile(*include, '/'); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
	}

	byType := map[stingray.Hash][]stingray.FileID{}
	for id := range dd.Files {
		if len(wantType) > 0 && !wantType[id.Type] {
			continue
		}
		if g != nil {
			if name, ok := names[id.Name]; !ok || !g.Match(name) {
				continue
			}
		}
		byType[id.Type] = append(byType[id.Type], id)
	}
	typeName := func(h stingray.Hash) string { return lk.HashName(h) }
	typeList := make([]stingray.Hash, 0, len(byType))
	for t := range byType {
		typeList = append(typeList, t)
	}
	slices.SortFunc(typeList, func(a, b stingray.Hash) int { return strings.Compare(typeName(a), typeName(b)) })

	read := func(id stingray.FileID) [3][]byte {
		var data [3][]byte
		for _, p := range []stingray.DataType{stingray.DataMain, stingray.DataStream, stingray.DataGPU} {
			if b, err := dd.Read(id, p); err == nil {
				data[p] = b
			}
		}
		return data
	}

	for _, t := range typeList {
		ids := byType[t]
		slices.SortFunc(ids, func(a, b stingray.FileID) int { return a.Name.Cmp(b.Name) })
		if *n > 0 && len(ids) > *n {
			ids = ids[:*n]
		}
		tn := typeName(t)
		if *summary {
			stopped, withNames, withText := 0, 0, 0
			var examples []string
			for _, id := range ids {
				r := inspect.Inspect(id, tn, read(id), lk)
				if len(r.Names) > 0 {
					withNames++
				}
				if len(r.Strings) > 0 {
					withText++
				}
				for _, note := range r.Notes {
					if strings.Contains(note, "stopped early") {
						stopped++
						if len(examples) < 3 {
							examples = append(examples, fmt.Sprintf("%v: %v", lk.HashName(id.Name), note))
						}
						break
					}
				}
			}
			reader := "generic only"
			if inspect.HasDecoder(t) {
				reader = fmt.Sprintf("own reader stopped early in %v", stopped)
			}
			fmt.Printf("%-28v %6v files  %v; names found in %v, text in %v\n", tn, len(ids), reader, withNames, withText)
			for _, e := range examples {
				fmt.Printf("    %v\n", e)
			}
			continue
		}
		for _, id := range ids {
			r := inspect.Inspect(id, tn, read(id), lk)
			if *out == "" {
				r.WriteText(os.Stdout)
				fmt.Println()
				continue
			}
			p := filepath.Join(*out, filepath.FromSlash(r.Name)+"."+tn+".txt")
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}
			f, err := os.Create(p)
			if err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}
			r.WriteText(f)
			f.Close()
		}
	}
}
