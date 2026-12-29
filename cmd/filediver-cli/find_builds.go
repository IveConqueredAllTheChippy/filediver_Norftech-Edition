// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package main

import (
	"bufio"
	"cmp"
	"context"
	"fmt"
	"os"
	"os/signal"
	"runtime"
	"slices"
	"strings"
	"syscall"

	"github.com/gobwas/glob"
	"github.com/xypwn/filediver/app"
	"github.com/xypwn/filediver/stingray"
)

// findBuilds is --find-builds (FORK.md 202): it prints a tab separated line for each file of
// any archived build whose name or hash fits pattern. The index is shared with the GUI's All
// builds window and brought up to date first.
func findBuilds(prt app.Printer, storeDir, pattern string, types []string, knownNames []string) error {
	store, err := app.OpenArchiveStore(storeDir)
	if err != nil {
		return err
	}
	match := func(name string) bool { return strings.Contains(name, strings.ToLower(pattern)) }
	if strings.ContainsAny(pattern, "*?[{") {
		g, err := glob.Compile(strings.ToLower(pattern))
		if err != nil {
			return err
		}
		match = g.Match
	}
	path, err := app.BuildIndexPath(storeDir)
	if err != nil {
		return err
	}
	idx, err := app.LoadBuildIndex(path)
	if err != nil {
		prt.Warnf("%v; making it again", err)
	}
	if !idx.Covers(store) {
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		next, uerr := app.UpdateBuildIndex(ctx, store, idx, max(2, runtime.NumCPU()/2), func(done, total int) {
			if done%10 == 0 || done == total {
				prt.Statusf("Reading file lists: %v of %v builds", done, total)
			}
		})
		prt.NoStatus()
		if len(next.Builds) > 0 && (idx == nil || len(next.Builds) >= len(idx.Builds)) {
			if err := app.SaveBuildIndex(path, next); err != nil {
				prt.Warnf("saving the index: %v", err)
			}
		}
		if uerr != nil {
			return uerr
		}
		idx = next
	}

	names := make(map[stingray.Hash]string, len(knownNames))
	for _, n := range knownNames {
		names[stingray.Sum(n)] = n
	}
	lookup := func(h stingray.Hash) string { return cmp.Or(names[h], h.String()) }
	type hit struct {
		id   stingray.FileID
		name string
	}
	var hits []hit
	for id := range idx.Files {
		if len(types) > 0 && !slices.Contains(types, lookup(id.Type)) {
			continue
		}
		name := lookup(id.Name) + "." + lookup(id.Type)
		if match(strings.ToLower(name)) || match(strings.ToLower(lookup(id.Name))) || match(id.Name.String()) {
			hits = append(hits, hit{id, name})
		}
	}
	slices.SortFunc(hits, func(a, b hit) int { return cmp.Or(strings.Compare(a.name, b.name), a.id.Cmp(b.id)) })
	out := bufio.NewWriter(os.Stdout)
	fmt.Fprintln(out, "name\thash\tbuilds\tfirst\tlast\tin")
	for _, h := range hits {
		runs := idx.Files[h.id]
		p := idx.Presence(runs)
		var in []string
		for i := 0; i < len(runs); {
			j := i
			for j+1 < len(runs) && runs[j+1].First == runs[j].Last+1 {
				j++
			}
			first, last := idx.Builds[runs[i].First].Label, idx.Builds[runs[j].Last].Label
			if first == last {
				in = append(in, first)
			} else {
				in = append(in, first+" to "+last)
			}
			i = j + 1
		}
		fmt.Fprintf(out, "%v\t%v\t%v\t%v\t%v\t%v\n", h.name, h.id.Name, p.Count, idx.Builds[p.First].Label, idx.Builds[p.Last].Label, strings.Join(in, ", "))
	}
	prt.Infof("%v files in %v builds", len(hits), len(idx.Builds))
	return out.Flush()
}
