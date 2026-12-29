// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"runtime"
	"strings"
	"time"

	"github.com/xypwn/filediver/app"
	"github.com/xypwn/filediver/buildarchive"
	"github.com/xypwn/filediver/stingray"
)

func splitList(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return r == ',' })
}

// makeIndex makes or updates the index saved in path and checks some builds of it.
func makeIndex(storeDir, path string, verify []string) error {
	store, err := buildarchive.Open(storeDir, 0)
	if err != nil {
		return err
	}
	prev, err := app.LoadBuildIndex(path)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	start := time.Now()
	last := start
	idx, uerr := app.UpdateBuildIndex(ctx, store, prev, max(2, runtime.NumCPU()/2), func(done, total int) {
		fmt.Printf("  %3d/%v %-22v %6.2f s\n", done, total, store.Builds[done-1].Label(), time.Since(last).Seconds())
		last = time.Now()
	})
	fmt.Printf("index made in %.1f s\n", time.Since(start).Seconds())
	if err := app.SaveBuildIndex(path, idx); err != nil {
		return err
	}
	if uerr != nil {
		return uerr
	}
	start = time.Now()
	if _, err := app.LoadBuildIndex(path); err != nil {
		return err
	}
	st, err := os.Stat(path)
	if err != nil {
		return err
	}
	fmt.Printf("saved in %v KB, loaded in %.2f s\n", st.Size()>>10, time.Since(start).Seconds())
	newest := len(idx.Builds) - 1
	var runs, gone, gaps, resized, one int
	for _, r := range idx.Files {
		p := app.Presence(r)
		runs += len(r)
		if p.Last < newest {
			gone++
		}
		if p.Gaps > 0 {
			gaps++
		}
		if p.SizeChanges > 0 {
			resized++
		}
		if p.Count == 1 {
			one++
		}
	}
	fmt.Printf("%v files, %v runs; %v gone from the newest build, %v came back after a gap, %v changed size, %v in one build only\n",
		len(idx.Files), runs, gone, gaps, resized, one)

	for _, label := range verify {
		b, err := store.Find(label)
		if err != nil {
			return err
		}
		dd, _, err := app.OpenArchivedDataDir(ctx, storeDir, b.Label(), nil)
		if err != nil {
			return err
		}
		i, bad, n := b.Index(), 0, 0
		for id, r := range idx.Files {
			run := app.In(r, i)
			infos := dd.Files[id]
			if (run != nil) != (len(infos) > 0) {
				bad++
			} else if run != nil {
				n++
				for t := range stingray.NumDataType {
					if run.Sizes[t] != infos[0].Files[t].Size {
						bad++
						break
					}
				}
			}
		}
		fmt.Printf("%v: %v files checked against %v in its file tables, %v wrong\n", b.Label(), n, len(dd.Files), bad)
		if bad > 0 || n != len(dd.Files) {
			return errors.New("the index does not match the build")
		}
	}
	return nil
}

func timeCaches(storeDir, cacheDir string, labels []string) error {
	if cacheDir == "" {
		return errors.New("-caches needs -cachedir")
	}
	for _, label := range labels {
		open := func(dir string) (float64, int, error) {
			start := time.Now()
			dd, _, err := app.OpenArchivedDataDirCached(context.Background(), storeDir, label, dir, nil)
			if err != nil {
				return 0, 0, err
			}
			return time.Since(start).Seconds(), len(dd.Files), nil
		}
		cold, n, err := open("")
		if err != nil {
			return err
		}
		write, _, err := open(cacheDir)
		if err != nil {
			return err
		}
		cached, m, err := open(cacheDir)
		if err != nil {
			return err
		}
		fmt.Printf("%-22v %v files: opened in %.2f s, opened again and cached in %.2f s, from the cache %.2f s\n", label, n, cold, write, cached)
		if n != m {
			return errors.New("the cached file tables differ")
		}
	}
	for _, k := range app.CacheKinds(cacheDir) {
		if k.Name == "Archived builds" {
			fmt.Printf("build caches: %v KB\n", k.Size()>>10)
		}
	}
	return nil
}
