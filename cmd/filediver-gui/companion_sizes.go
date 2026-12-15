// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package main

// FORK.md item 89: the lean download size table (lean-sizes.tsv.gz, written
// by "patch-exporter sizes" on a full game version archive, shipped next to
// Filediver with BuildArchiver) lets the cut content downloads window say
// about how much a download takes before it starts. Sizes, build labels and
// the cut list's hashes only; no game data.

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/xypwn/filediver/stingray"
)

const leanSizesFile = "lean-sizes.tsv.gz"

type leanBuildSize struct{ toc, tables int64 }

type leanFileKey struct {
	build string
	id    stingray.FileID
}

type leanSizeTable struct {
	builds map[string]leanBuildSize
	files  map[leanFileKey][2]int64 // full (with what it uses), own
}

func parseLeanSizes(r io.Reader) (*leanSizeTable, error) {
	br := bufio.NewReader(r)
	if b, err := br.Peek(2); err == nil && b[0] == 0x1f && b[1] == 0x8b {
		zr, err := gzip.NewReader(br)
		if err != nil {
			return nil, err
		}
		defer zr.Close()
		br = bufio.NewReader(zr)
	}
	t := &leanSizeTable{builds: map[string]leanBuildSize{}, files: map[leanFileKey][2]int64{}}
	num := func(s string) int64 { n, _ := strconv.ParseInt(s, 10, 64); return n }
	sc := bufio.NewScanner(br)
	sc.Buffer(make([]byte, 1<<16), 1<<20)
	for sc.Scan() {
		f := strings.Split(strings.TrimRight(sc.Text(), "\r"), "\t")
		switch {
		case f[0] == "build" && len(f) >= 7:
			t.builds[f[1]] = leanBuildSize{toc: num(f[2]), tables: num(f[3])}
		case f[0] == "file" && len(f) >= 6:
			name, err1 := stingray.ParseHash(f[2])
			typ, err2 := stingray.ParseHash(f[3])
			if err1 == nil && err2 == nil {
				t.files[leanFileKey{f[1], stingray.FileID{Name: name, Type: typ}}] = [2]int64{num(f[4]), num(f[5])}
			}
		}
	}
	return t, sc.Err()
}

// loadLeanSizes reads the table next to Filediver (nil if there is none).
func loadLeanSizes() *leanSizeTable {
	self, err := os.Executable()
	if err != nil {
		return nil
	}
	b, err := os.ReadFile(filepath.Join(filepath.Dir(self), leanSizesFile))
	if err != nil {
		return nil
	}
	t, err := parseLeanSizes(bytes.NewReader(b))
	if err != nil {
		return nil
	}
	return t
}

// estimate sums what the ticked rows take, by build: each build's tables of
// contents and viewing tables once, then each file (with what it uses unless
// deps is "none"). Files the table does not know count with their own size;
// shared parts are counted again, so it is an upper estimate.
func (t *leanSizeTable) estimate(order []string, by map[string][]cutRow, deps string) (total, toc int64, unknownBuilds int) {
	for _, b := range order {
		bs, ok := t.builds[b]
		if !ok {
			unknownBuilds++
		}
		toc += bs.toc + bs.tables
		for _, r := range by[b] {
			if s, ok := t.files[leanFileKey{b, r.id}]; ok {
				if deps == "none" {
					total += s[1]
				} else {
					total += s[0]
				}
			} else {
				total += r.size
			}
		}
	}
	return total + toc, toc, unknownBuilds
}

func companionSizeText(t *leanSizeTable, order []string, by map[string][]cutRow, deps string) string {
	if t == nil {
		return "No size table next to Filediver (" + leanSizesFile + "): the download size is not known before it starts."
	}
	if len(order) == 0 {
		return ""
	}
	total, toc, unknown := t.estimate(order, by, deps)
	s := fmt.Sprintf("About %.0f MiB to download from %v build(s) (%.0f MiB of it are the builds' tables of contents).",
		float64(total)/(1<<20), len(order), float64(toc)/(1<<20))
	if unknown > 0 {
		s += fmt.Sprintf(" %v build(s) are newer than the size table: their tables of contents (up to ~1.6 GiB each) are not counted.", unknown)
	}
	return s
}
