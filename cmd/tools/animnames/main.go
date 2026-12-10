// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

// Command animnames finds names for .animation files whose name hash is not
// yet known. It builds candidate paths "<folder>/<leaf>" from what the game
// data says about each clip and keeps only candidates whose 64-bit murmur
// hash exactly matches an unnamed clip.
//
// Folders come from known animation names, from the units whose state
// machine plays the clip (their folder plus animation/ and animations/,
// and the same one and two levels up), and from paths in script strings.
// Leaves come from known animation names, state names of state machines,
// and identifier-like script strings (lua resources).
//
//	animnames -store <archive> -build 2026-12-08 -out anim-names.tsv
//
// -store defaults to the FD_ARCHIVE environment variable.
package main

import (
	"bufio"
	"bytes"
	"context"
	"flag"
	"fmt"
	"os"
	"path"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"

	"github.com/xypwn/filediver/app"
	"github.com/xypwn/filediver/hashes"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/state_machine"
	"github.com/xypwn/filediver/stingray/unit"
)

var (
	typeAnim = stingray.Sum("animation")
	typeUnit = stingray.Sum("unit")
	typeSM   = stingray.Sum("state_machine")
	typeLua  = stingray.Sum("lua")
)

type found struct {
	name, how string
}

func main() {
	store := flag.String("store", os.Getenv("FD_ARCHIVE"), "game version archive, game folder or data folder (default $FD_ARCHIVE)")
	build := flag.String("build", "", "archived build (default newest)")
	out := flag.String("out", "anim-names.tsv", "output TSV")
	wide := flag.Bool("wide", false, "also try animation sub-folders, every known name's leaf and every thin-hash string (slower)")
	flag.Parse()
	if *store == "" {
		flag.Usage()
		os.Exit(2)
	}

	ctx := context.Background()
	dd, _, err := app.OpenDataSource(ctx, *store, *build)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	known := hashes.NameMap()
	// the clips without a name
	unknown := map[stingray.Hash]bool{}
	nAnim := 0
	for id := range dd.Files {
		if id.Type != typeAnim {
			continue
		}
		nAnim++
		if _, ok := known[id.Name]; !ok {
			unknown[id.Name] = true
		}
	}
	fmt.Fprintf(os.Stderr, "%d clips, %d without a name\n", nAnim, len(unknown))

	dirs := map[string]string{}   // folder -> where it came from
	leaves := map[string]string{} // leaf -> where it came from
	addDir := func(d, how string) {
		d = strings.Trim(d, "/")
		if d == "" || d == "." {
			return
		}
		if _, ok := dirs[d]; !ok {
			dirs[d] = how
		}
	}
	addLeaf := func(l, how string) {
		l = strings.Trim(l, "/ ")
		if l == "" || len(l) > 96 {
			return
		}
		for _, v := range []string{l, strings.ToLower(l), strings.ReplaceAll(strings.ToLower(l), " ", "_")} {
			if _, ok := leaves[v]; !ok {
				leaves[v] = how
			}
		}
	}
	animDirs := func(d, how string) {
		for i := 0; i < 3 && d != "." && d != ""; i++ {
			addDir(d, how)
			addDir(d+"/animation", how)
			addDir(d+"/animations", how)
			d = path.Dir(d)
		}
	}

	// known animation names
	for id := range dd.Files {
		if id.Type != typeAnim {
			continue
		}
		if n, ok := known[id.Name]; ok {
			addDir(path.Dir(n), "known clip folder")
			addLeaf(path.Base(n), "known clip leaf")
			// sub-folders of clip folders are common (e.g. .../animations/tasks/x)
			addDir(path.Dir(path.Dir(n)), "known clip folder")
		}
	}

	// units and their state machines
	clipUnits := map[stingray.Hash][]string{}
	smSeen := map[stingray.Hash]bool{}
	for id := range dd.Files {
		if id.Type != typeUnit {
			continue
		}
		b, err := dd.Read(id, stingray.DataMain)
		if err != nil {
			continue
		}
		ui, err := unit.LoadInfo(bytes.NewReader(b))
		if err != nil || ui.StateMachine.Value == 0 {
			continue
		}
		uname, uok := known[id.Name]
		if uok {
			animDirs(path.Dir(uname), "unit folder")
		}
		if n, ok := known[ui.StateMachine]; ok {
			animDirs(path.Dir(n), "state machine folder")
		}
		sb, err := dd.Read(stingray.NewFileID(ui.StateMachine, typeSM), stingray.DataMain)
		if err != nil {
			continue
		}
		sm, err := state_machine.LoadStateMachine(bytes.NewReader(sb))
		if err != nil {
			continue
		}
		for _, l := range sm.Layers {
			for _, s := range l.States {
				for _, h := range s.AnimationHashes {
					if unknown[h] && uok {
						clipUnits[h] = append(clipUnits[h], uname)
					}
				}
				if smSeen[ui.StateMachine] {
					continue
				}
				if n, ok := known[s.Name]; ok {
					addLeaf(n, "state name")
					addLeaf(path.Base(n), "state name")
				}
			}
		}
		smSeen[ui.StateMachine] = true
	}

	// script strings
	ident := regexp.MustCompile(`[A-Za-z0-9_/.\-]{3,120}`)
	nLua := 0
	var direct []found
	for id := range dd.Files {
		if id.Type != typeLua {
			continue
		}
		b, err := dd.Read(id, stingray.DataMain)
		if err != nil {
			continue
		}
		nLua++
		for _, m := range ident.FindAll(b, -1) {
			s := string(m)
			if strings.HasPrefix(s, "content/") {
				if h := stingray.Sum(s); unknown[h] {
					direct = append(direct, found{s, "script string"})
				}
				animDirs(path.Dir(s), "script path")
				animDirs(s, "script path")
				continue
			}
			if !strings.ContainsAny(s, "/.") {
				addLeaf(s, "script string")
			}
		}
	}
	if *wide {
		// sub-folders used under animation folders (tasks, cutscenes, upperbody/throw, ...)
		subs := map[string]bool{}
		for _, n := range known {
			for _, a := range []string{"/animation/", "/animations/"} {
				if i := strings.Index(n, a); i >= 0 {
					if rest := path.Dir(n[i+len(a):]); rest != "." {
						subs[rest] = true
					}
				}
			}
		}
		var base []string
		for d := range dirs {
			if strings.HasSuffix(d, "/animation") || strings.HasSuffix(d, "/animations") {
				base = append(base, d)
			}
		}
		for _, d := range base {
			for s := range subs {
				addDir(d+"/"+s, "animation sub-folder")
			}
		}
		// every known name's last part, and every known thin-hash string
		for _, n := range known {
			addLeaf(path.Base(n), "known name leaf")
		}
		for _, s := range hashes.ParseHashes(hashes.ThinHashes) {
			addLeaf(s, "thin hash string")
			addLeaf(path.Base(s), "thin hash string")
		}
	}
	fmt.Fprintf(os.Stderr, "%d folders, %d leaves, %d scripts\n", len(dirs), len(leaves), nLua)

	// try every folder with every leaf
	dl := make([]string, 0, len(dirs))
	for d := range dirs {
		dl = append(dl, d)
	}
	ll := make([]string, 0, len(leaves))
	for l := range leaves {
		ll = append(ll, l)
	}
	res := map[stingray.Hash]found{}
	for _, f := range direct {
		res[stingray.Sum(f.name)] = f
	}
	var mu sync.Mutex
	work := make(chan string)
	var wg sync.WaitGroup
	for range runtime.NumCPU() {
		wg.Add(1)
		go func() {
			defer wg.Done()
			buf := make([]byte, 0, 256)
			for d := range work {
				for _, l := range ll {
					buf = append(append(append(buf[:0], d...), '/'), l...)
					h := stingray.Sum(buf)
					if unknown[h] {
						mu.Lock()
						if _, ok := res[h]; !ok {
							res[h] = found{string(buf), dirs[d] + " + " + leaves[l]}
						}
						mu.Unlock()
					}
				}
			}
		}()
	}
	for _, d := range dl {
		work <- d
	}
	close(work)
	wg.Wait()

	type row struct {
		h stingray.Hash
		f found
	}
	var rows []row
	for h, f := range res {
		rows = append(rows, row{h, f})
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].f.name < rows[j].f.name })
	fh, err := os.Create(*out)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	w := bufio.NewWriter(fh)
	fmt.Fprintln(w, "# hash\tname\tfound from\tunits playing it")
	for _, r := range rows {
		us := clipUnits[r.h]
		sort.Strings(us)
		if len(us) > 3 {
			us = append(us[:3], fmt.Sprintf("+%d more", len(us)-3))
		}
		fmt.Fprintf(w, "%v\t%s\t%s\t%s\n", r.h, r.f.name, r.f.how, strings.Join(us, ", "))
	}
	w.Flush()
	fh.Close()
	fmt.Fprintf(os.Stderr, "named %d of %d unnamed clips (exact 64-bit matches) -> %s\n", len(rows), len(unknown), *out)
}
