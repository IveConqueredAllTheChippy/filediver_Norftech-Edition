// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

// Command archive-check checks that builds in a game version archive (a
// deduplicating chunk store, see package buildarchive) read back correctly.
//
// It reads files through the same code Filediver uses and compares each
// whole file against the SHA-1 recorded in the build index. With -open it
// also opens the build's data directory like Filediver does and reads a
// sample of game files from it.
package main

import (
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"math/rand"
	"os"
	"path"
	"slices"
	"time"

	"github.com/xypwn/filediver/app"
	"github.com/xypwn/filediver/buildarchive"
	"github.com/xypwn/filediver/stingray"
)

func main() {
	storeDir := flag.String("store", "", "game version archive folder (holds index and chunks)")
	build := flag.String("build", "", "build to check, e.g. 2024-02-28 (default: newest)")
	glob := flag.String("files", "", "only check files whose name matches this pattern (path.Match syntax, e.g. 'data/bundles.*')")
	maxBytes := flag.Int64("max-bytes", 0, "stop hashing after this many bytes in total (0: no limit)")
	open := flag.Bool("open", false, "open the build's data directory like Filediver and read sample game files")
	sample := flag.Int("sample", 200, "with -open: number of random game files to read")
	list := flag.Bool("list", false, "list the archive's builds and exit")
	compare := flag.String("compare", "", "with -build: compare it with this other build; reads a sample of the files whose content ID differs and reports how many really changed")
	history := flag.Int("history", 0, "scan the version history of the first N builds (as the Filediver GUI does) and print statistics, then exit")
	index := flag.String("index", "", "make the index of which builds hold a file (FORK.md 202), save it to this file, check it against the file tables of -verify builds and print statistics, then exit")
	verify := flag.String("verify", "", "with -index: comma separated builds to check")
	caches := flag.String("caches", "", "open the comma separated builds with and without their caches (FORK.md 201), kept in the folder given with -cachedir, and print the times, then exit")
	cacheDir := flag.String("cachedir", "", "folder for -caches")
	flag.Parse()
	if *storeDir != "" && (*index != "" || *caches != "") {
		var err error
		if *index != "" {
			err = makeIndex(*storeDir, *index, splitList(*verify))
		}
		if err == nil && *caches != "" {
			err = timeCaches(*storeDir, *cacheDir, splitList(*caches))
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
		return
	}
	if *storeDir == "" {
		flag.Usage()
		os.Exit(2)
	}
	if *compare != "" {
		if err := compareBuilds(*storeDir, *build, *compare, *sample); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
		return
	}
	if *history > 0 {
		if err := scanHistory(*storeDir, *history); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
		return
	}
	if err := run(*storeDir, *build, *glob, *maxBytes, *open, *sample, *list); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func run(storeDir, want, glob string, maxBytes int64, open bool, sample int, list bool) error {
	store, err := buildarchive.Open(storeDir, 0)
	if err != nil {
		return err
	}
	if list {
		for _, b := range store.Builds {
			fmt.Printf("%-24v %v\n", b.Label(), b.Title())
		}
		return nil
	}
	b, err := store.Find(want)
	if err != nil {
		return err
	}
	fmt.Printf("Build %v (%v)\n", b.Label(), b.Title())
	if !open || glob != "" {
		if err := hashFiles(b, glob, maxBytes); err != nil {
			return err
		}
	}
	if open {
		return openAndSample(b, sample)
	}
	return nil
}

func hashFiles(b *buildarchive.Build, glob string, maxBytes int64) error {
	files, err := b.Files()
	if err != nil {
		return err
	}
	root, err := b.SubFS(".")
	if err != nil {
		return err
	}
	var checked, bad, skipped int
	var total int64
	start := time.Now()
	for _, f := range files {
		if glob != "" {
			if ok, err := path.Match(glob, f.Name); err != nil {
				return err
			} else if !ok {
				continue
			}
		}
		if maxBytes > 0 && total+f.Size > maxBytes {
			skipped++
			continue
		}
		if f.SHA == "" {
			skipped++
			continue
		}
		got, n, err := hashFile(root, f.Name)
		total += n
		checked++
		switch {
		case err != nil:
			bad++
			fmt.Printf("BAD  %v: %v\n", f.Name, err)
		case n != f.Size:
			bad++
			fmt.Printf("BAD  %v: read %v bytes, index says %v\n", f.Name, n, f.Size)
		case got != f.SHA:
			bad++
			fmt.Printf("BAD  %v: SHA-1 %v, index says %v\n", f.Name, got, f.SHA)
		}
	}
	secs := time.Since(start).Seconds()
	fmt.Printf("Hashed %v files (%.1f MiB in %.0f s), %v bad, %v skipped\n", checked, float64(total)/(1<<20), secs, bad, skipped)
	if bad > 0 {
		return fmt.Errorf("%v files did not match", bad)
	}
	return nil
}

// hashFile reads name with reads of varying size, so reads start and end
// at many different places inside chunks.
func hashFile(fsys fs.FS, name string) (string, int64, error) {
	f, err := fsys.Open(name)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha1.New()
	buf := make([]byte, 1<<20)
	sizes := []int{1, 4095, 65536, 1 << 20, 333333}
	var n int64
	for i := 0; ; i++ {
		m, err := f.Read(buf[:sizes[i%len(sizes)]])
		h.Write(buf[:m])
		n += int64(m)
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", n, err
		}
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}

func openAndSample(b *buildarchive.Build, sample int) error {
	fsys, err := b.DataFS()
	if err != nil {
		return err
	}
	start := time.Now()
	dd, err := stingray.OpenDataDirFS(context.Background(), fsys, b.Label(), nil)
	if err != nil {
		return err
	}
	edition := "loose files"
	if dd.IsSlimEdition {
		edition = "slim (bundles)"
	}
	fmt.Printf("Opened data directory (%v) in %.0f s: %v archives, %v game files\n",
		edition, time.Since(start).Seconds(), len(dd.Archives), len(dd.Files))

	ids := make([]stingray.FileID, 0, len(dd.Files))
	for id := range dd.Files {
		ids = append(ids, id)
	}
	slices.SortFunc(ids, func(x, y stingray.FileID) int {
		if c := x.Name.Cmp(y.Name); c != 0 {
			return c
		}
		return x.Type.Cmp(y.Type)
	})
	rng := rand.New(rand.NewSource(1))
	rng.Shuffle(len(ids), func(i, j int) { ids[i], ids[j] = ids[j], ids[i] })
	var read, failed int
	var bytes int64
	start = time.Now()
	for _, id := range ids[:min(sample, len(ids))] {
		for typ := range stingray.NumDataType {
			data, err := dd.Read(id, typ)
			if err == stingray.ErrFileDataTypeNotExist {
				continue
			}
			read++
			bytes += int64(len(data))
			if err != nil {
				failed++
				fmt.Printf("FAIL %016x.%016x %v: %v\n", id.Name.Value, id.Type.Value, typ, err)
			} else if want := dd.Files[id][0].Files[typ].Size; uint32(len(data)) != want {
				failed++
				fmt.Printf("FAIL %016x.%016x %v: read %v bytes, want %v\n", id.Name.Value, id.Type.Value, typ, len(data), want)
			}
		}
	}
	fmt.Printf("Read %v parts of %v game files (%.1f MiB in %.0f s), %v failed\n",
		read, min(sample, len(ids)), float64(bytes)/(1<<20), time.Since(start).Seconds(), failed)
	if failed > 0 {
		return fmt.Errorf("%v reads failed", failed)
	}
	return nil
}

func scanHistory(storeDir string, n int) error {
	store, err := buildarchive.Open(storeDir, 0)
	if err != nil {
		return err
	}
	store.Builds = store.Builds[:min(n, len(store.Builds))]
	start := time.Now()
	h, err := app.ScanVersionHistory(context.Background(), store, nil, 0, 4, func(done, total int) {
		fmt.Printf("  %v/%v builds after %.0f s\n", done, total, time.Since(start).Seconds())
	})
	if err != nil {
		return err
	}
	runs, changed := 0, 0
	for _, r := range h.Files {
		runs += len(r)
		for i := 1; i < len(r); i++ {
			if r[i].First == r[i-1].Last+1 {
				changed++
			}
		}
	}
	fmt.Printf("%v game files, %v runs, %v changes between consecutive builds\n", len(h.Files), runs, changed)
	for i := 1; i < len(h.Builds); i++ {
		var kept, chg, added int
		for _, r := range h.Files {
			j := app.RunIndex(r, i)
			switch {
			case j < 0:
			case r[j].First < i:
				kept++
			case j > 0 && r[j-1].Last == i-1:
				chg++
			default:
				added++
			}
		}
		fmt.Printf("  %v: %v same as before, %v changed or moved, %v added\n", h.Builds[i].Label, kept, chg, added)
	}
	return nil
}

func compareBuilds(storeDir, wantA, wantB string, sample int) error {
	store, err := buildarchive.Open(storeDir, 0)
	if err != nil {
		return err
	}
	var builds [2]*buildarchive.Build
	var dirs [2]*stingray.DataDir
	for i, want := range []string{wantA, wantB} {
		if builds[i], err = store.Find(want); err != nil {
			return err
		}
		fsys, err := builds[i].DataFS()
		if err != nil {
			return err
		}
		if dirs[i], err = stingray.OpenDataDirFS(context.Background(), fsys, builds[i].Label(), nil); err != nil {
			return err
		}
	}
	hist, err := app.ScanVersionHistory(context.Background(), storeOf(store, builds[:]), nil, 0, 4, nil)
	if err != nil {
		return err
	}
	var differ []stingray.FileID
	for id, runs := range hist.Files {
		if len(runs) == 2 && runs[0].Last == 0 && runs[1].First == 1 {
			differ = append(differ, id)
		}
	}
	slices.SortFunc(differ, stingray.FileID.Cmp)
	var partBytes [stingray.NumDataType]int64
	var partMoved [stingray.NumDataType]int
	var movedBytes [stingray.NumDataType]int64
	for _, id := range differ {
		fa, fb := dirs[0].Files[id][0], dirs[1].Files[id][0]
		for typ := range stingray.NumDataType {
			partBytes[typ] += int64(fb.Files[typ].Size)
			ra, _ := dirs[0].RawRanges(fa, typ)
			rb, _ := dirs[1].RawRanges(fb, typ)
			if len(ra) == 1 && len(rb) == 1 {
				ia, _ := builds[0].RangeID("data/"+ra[0].File, ra[0].Offset, ra[0].Size)
				ib, _ := builds[1].RangeID("data/"+rb[0].File, rb[0].Offset, rb[0].Size)
				if ia != ib {
					partMoved[typ]++
					movedBytes[typ] += rb[0].Size
				}
			}
		}
	}
	for typ := range stingray.NumDataType {
		fmt.Printf("  %v: %.1f MiB in differing files, %v parts (%.1f MiB) with a different range ID\n", typ, float64(partBytes[typ])/(1<<20), partMoved[typ], float64(movedBytes[typ])/(1<<20))
	}
	rng := rand.New(rand.NewSource(1))
	rng.Shuffle(len(differ), func(i, j int) { differ[i], differ[j] = differ[j], differ[i] })
	same, changed := 0, 0
	for _, id := range differ[:min(sample, len(differ))] {
		eq := true
		for typ := range stingray.NumDataType {
			a, errA := dirs[0].Read(id, typ)
			b, errB := dirs[1].Read(id, typ)
			if (errA == nil) != (errB == nil) || !bytes.Equal(a, b) {
				eq = false
			}
		}
		if eq {
			same++
		} else {
			changed++
		}
	}
	fmt.Printf("%v files have different content IDs; of %v read: %v identical (moved), %v really changed\n", len(differ), same+changed, same, changed)
	return nil
}

// storeOf returns a copy of store that holds only builds, in that order.
func storeOf(store *buildarchive.Store, builds []*buildarchive.Build) *buildarchive.Store {
	s := *store
	s.Builds = builds
	return &s
}
