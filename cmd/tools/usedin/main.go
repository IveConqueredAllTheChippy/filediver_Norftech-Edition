// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

// usedin lists the files that use a game file (the GUI's Tools > Used in, on a
// command line). Example:
//
//	usedin -g "C:\...\Helldivers 2" -n content/markers/vehicle_markers/colony_rover -t unit -depth 3 -scan
package main

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/hellflame/argparse"
	fdtools "github.com/xypwn/filediver/cmd/tools/fdtools-common"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/usedin"
)

func parseHash(s string) stingray.Hash {
	if strings.HasPrefix(s, "0x") {
		if v, err := strconv.ParseUint(s[2:], 16, 64); err == nil {
			return stingray.Hash{Value: v}
		}
	}
	if len(s) == 16 {
		if v, err := strconv.ParseUint(s, 16, 64); err == nil {
			return stingray.Hash{Value: v}
		}
	}
	return stingray.Sum(s)
}

func main() {
	argp := argparse.NewParser("usedin", "Lists the files that use a game file.", nil)
	name := argp.String("n", "name", &argparse.Option{Help: "File name (path) or 16-digit hex hash"})
	typ := argp.String("t", "type", &argparse.Option{Help: "File type (unit, material, texture, prefab...); empty: every type of that name"})
	depth := argp.Int("d", "depth", &argparse.Option{Default: "2", Help: "Levels of users of users to print"})
	scan := argp.Flag("s", "scan", &argparse.Option{Help: "Also search every file's data for the name hash"})
	cache := argp.String("c", "cache", &argparse.Option{Help: "Index file to load if it matches the build, else write"})
	stats := argp.Flag("", "stats", &argparse.Option{Help: "Print index statistics by kind"})
	prt, a := fdtools.Init(argp)
	dir := a.DataDir
	read := func(id stingray.FileID) ([]byte, error) { return dir.Read(id, stingray.DataMain) }

	fp := usedin.Fingerprint(dir)
	var idx *usedin.Index
	if *cache != "" {
		if f, err := os.Open(*cache); err == nil {
			if i, err := usedin.Load(f); err == nil && i.Fingerprint == fp {
				idx = i
				prt.Infof("Loaded index %v", *cache)
			}
			f.Close()
		}
	}
	if idx == nil {
		ids := make([]stingray.FileID, 0, len(dir.Files))
		for id := range dir.Files {
			ids = append(ids, id)
		}
		start := time.Now()
		var err error
		idx, err = usedin.Build(context.Background(), ids, read, func(d, t int) {
			if d%500 == 0 || d == t {
				prt.Statusf("Indexing %d / %d", d, t)
			}
		})
		prt.NoStatus()
		if err != nil {
			prt.Fatalf("%v", err)
		}
		idx.Fingerprint = fp
		prt.Infof("Index built in %.1fs: %d files read, %d failed, %d links, %d files used", time.Since(start).Seconds(), idx.Read, idx.Failed, idx.Edges(), len(idx.Users))
		if *cache != "" {
			if f, err := os.Create(*cache); err == nil {
				idx.Save(f)
				f.Close()
			}
		}
	}
	if *stats {
		var byKind [32]int
		for _, us := range idx.Users {
			for _, u := range us {
				byKind[u.Kind]++
			}
		}
		for k, n := range byKind {
			if n > 0 {
				fmt.Printf("%-30s %d\n", usedin.Kind(k).String(), n)
			}
		}
	}
	if *name == "" {
		return
	}
	h := parseHash(*name)
	var targets []stingray.FileID
	for id := range dir.Files {
		if id.Name == h && (*typ == "" || id.Type == stingray.Sum(*typ)) {
			targets = append(targets, id)
		}
	}
	if len(targets) == 0 && *typ != "" {
		targets = append(targets, stingray.FileID{Name: h, Type: stingray.Sum(*typ)})
	}
	label := func(id stingray.FileID) string { return a.LookupHash(id.Name) + "." + a.LookupHash(id.Type) }
	var walk func(id stingray.FileID, d int, path map[stingray.FileID]bool)
	walk = func(id stingray.FileID, d int, path map[stingray.FileID]bool) {
		for _, u := range idx.UsersOf(id) {
			extra := ""
			if u.Count > 1 {
				extra += fmt.Sprintf(" x%d", u.Count)
			}
			if u.Detail != 0 {
				extra += " (" + a.LookupHash(stingray.Hash{Value: u.Detail}) + ")"
			}
			fmt.Printf("%s%s %s%s\n", strings.Repeat("  ", d), u.Kind, label(u.By), extra)
			if d+1 < *depth && !path[u.By] {
				path[u.By] = true
				walk(u.By, d+1, path)
				delete(path, u.By)
			}
		}
	}
	for _, t := range targets {
		fmt.Printf("== %s (%v)\n", label(t), t.Name)
		walk(t, 1, map[stingray.FileID]bool{t: true})
		for _, l := range usedin.VideoLinksOf(t) {
			fmt.Printf("  video link: %s line=%d bank=%s events=%x\n", l.Video, l.Line, l.Bank, l.Events)
			if l.Line != 0 {
				fmt.Printf("    subtitles: %.120q\n", a.LookupString(l.Line))
			}
		}
		if infos := dir.Files[t]; len(infos) > 0 {
			fmt.Printf("  archive: %v\n", a.LookupHash(infos[0].ArchiveID))
		}
	}
	if *scan && len(targets) > 0 {
		t := targets[0]
		start := time.Now()
		ids := make([]stingray.FileID, 0, len(dir.Files))
		for id := range dir.Files {
			ids = append(ids, id)
		}
		size := func(id stingray.FileID) int { return int(dir.Files[id][0].Files[stingray.DataMain].Size) }
		hits, err := usedin.Scan(context.Background(), ids, read, size, 64<<20, t.Name.Value, t, func(d, n int) {
			if d%2000 == 0 || d == n {
				prt.Statusf("Scanning %d / %d", d, n)
			}
		})
		prt.NoStatus()
		if err != nil {
			prt.Fatalf("%v", err)
		}
		known := map[stingray.FileID]bool{}
		for _, u := range idx.UsersOf(t) {
			known[u.By] = true
		}
		fmt.Printf("== scan for %v: %d files in %.1fs\n", t.Name, len(hits), time.Since(start).Seconds())
		for _, h := range hits {
			mark := ""
			if !known[h.ID] {
				mark = "  NEW"
			}
			fmt.Printf("  %s x%d at %x%s\n", label(h.ID), h.Count, h.Offsets, mark)
		}
	}
}
