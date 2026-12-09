// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package main

import (
	"bufio"
	"os"
	"strconv"
	"strings"

	"github.com/xypwn/filediver/hashes"
	"github.com/xypwn/filediver/stingray"
)

// hashNames maps 64-bit resource hashes and 32-bit thin hashes of the known names.
func hashNames() (map[uint64]string, map[uint32]string) {
	h64 := map[uint64]string{}
	h32 := map[uint32]string{}
	for _, list := range []string{hashes.Hashes, hashes.ThinHashes} {
		sc := bufio.NewScanner(strings.NewReader(list))
		for sc.Scan() {
			s := strings.TrimSpace(sc.Text())
			if s == "" || strings.HasPrefix(s, "//") {
				continue
			}
			h := stingray.Sum(s)
			h64[h.Value] = s
			h32[h.Thin().Value] = s
		}
	}
	return h64, h32
}

// loadStringsTSV reads "id<TAB>text" lines (a developer pack's strings-en.tsv).
func loadStringsTSV(path string) map[uint32]string {
	m := map[uint32]string{}
	f, err := os.Open(path)
	if err != nil {
		return m
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		id, t, ok := strings.Cut(sc.Text(), "\t")
		if !ok {
			continue
		}
		v, err := strconv.ParseUint(id, 10, 32)
		if err == nil {
			m[uint32(v)] = t
		}
	}
	return m
}
