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
// offset and size). They come from what community stat tools know a field does; such tools
// read those fields by offset. Only the field's meaning is taken over, no code.
//
//go:embed data/extra-names.tsv
var extraNames string

type extraName struct {
	typ, size, off, msize uint32
	name, comment         string
	nameLen               int // of the stripped name; 0: not recorded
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
			e := extraName{uint32(n[0]), uint32(n[1]), uint32(n[2]), uint32(n[3]), f[5], f[6], 0}
			if len(f) > 7 {
				e.nameLen, _ = strconv.Atoi(f[7])
			}
			out = append(out, e)
		}
	}
	return out
}

// applyExtraNames names unnamed members from the extra list, marking them guessed: at the
// listed offset where the type has the listed size, else (when the list gives the stripped
// name's length) the one unnamed member with that size and name length. It returns how many
// it named.
func applyExtraNames(tl *Typelib, guessed map[uint32]map[int]bool) int {
	n := 0
	for _, e := range parseExtraNames(extraNames) {
		t := tl.Types[e.typ]
		if t == nil {
			continue
		}
		at, found := -1, 0
		for i := range t.Members {
			m := &t.Members[i]
			if m.Name == e.name {
				found = 0
				break // the type has it already
			}
			if m.Name != "" || m.Size != e.msize {
				continue
			}
			if t.Size == e.size && m.Offset == e.off ||
				t.Size != e.size && e.nameLen > 0 && m.NameLen == e.nameLen {
				at = i
				found++
			}
		}
		if found != 1 {
			continue
		}
		t.Members[at].Name, t.Members[at].Comment = e.name, e.comment
		if guessed[e.typ] == nil {
			guessed[e.typ] = map[int]bool{}
		}
		guessed[e.typ][at] = true
		n++
	}
	return n
}
