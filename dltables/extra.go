// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package dltables

import (
	"bufio"
	_ "embed"
	"strconv"
	"strings"
)

// extra-names.tsv: names for fields no typelib names, by layout (type hash and size, member
// offset and size). They come from what other tools know a field does, e.g. SHODAN's stat
// editor, which reads those fields by offset; only the field's meaning is taken over.
//
//go:embed data/extra-names.tsv
var extraNames string

type extraName struct {
	typ, size, off, msize uint32
	name, comment         string
}

func parseExtraNames(s string) []extraName {
	var out []extraName
	sc := bufio.NewScanner(strings.NewReader(s))
	for sc.Scan() {
		f := strings.Split(sc.Text(), "\t")
		if len(f) < 7 || f[0] != "S" {
			continue
		}
		var n [4]uint64
		ok := true
		for i, base := range []int{16, 10, 10, 10} {
			v, err := strconv.ParseUint(f[1+i], base, 32)
			n[i], ok = v, ok && err == nil
		}
		if ok {
			out = append(out, extraName{uint32(n[0]), uint32(n[1]), uint32(n[2]), uint32(n[3]), f[5], f[6]})
		}
	}
	return out
}

// applyExtraNames names unnamed members from the extra list where the type's layout matches,
// marking them guessed. It returns how many it named.
func applyExtraNames(tl *Typelib, guessed map[uint32]map[int]bool) int {
	n := 0
	for _, e := range parseExtraNames(extraNames) {
		t := tl.Types[e.typ]
		if t == nil || t.Size != e.size {
			continue
		}
		for i := range t.Members {
			m := &t.Members[i]
			if m.Offset == e.off && m.Size == e.msize && m.Name == "" {
				m.Name, m.Comment = e.name, e.comment
				if guessed[e.typ] == nil {
					guessed[e.typ] = map[int]bool{}
				}
				guessed[e.typ][i] = true
				n++
			}
		}
	}
	return n
}
