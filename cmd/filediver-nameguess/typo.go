// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package main

import "strings"

// typoVariants: likely misspellings of a word: general slips plus slips common for
// Swedish writers of English (s/z, v/w, c/k, c/s, single/double consonant, j/y, th, ph/f, er/re, ie/ei)
// and neighbouring keys on a Swedish keyboard. The word itself is not included.
var kbd = map[byte]string{
	'q': "wa", 'w': "qes", 'e': "wrd", 'r': "etf", 't': "ryg", 'y': "tuh", 'u': "yij", 'i': "uok", 'o': "ipl", 'p': "o",
	'a': "qsz", 's': "adwz", 'd': "sfe", 'f': "dgr", 'g': "fht", 'h': "gjy", 'j': "hku", 'k': "jli", 'l': "ko",
	'z': "xas", 'x': "zcs", 'c': "xvd", 'v': "cbf", 'b': "vng", 'n': "bmh", 'm': "nj",
}
var swaps = [][2]string{{"s", "z"}, {"v", "w"}, {"c", "k"}, {"c", "s"}, {"j", "y"}, {"th", "t"}, {"th", "d"},
	{"ph", "f"}, {"er", "re"}, {"ie", "ei"}, {"ck", "k"}, {"x", "ks"}, {"sh", "sj"}, {"tion", "sion"},
	{"our", "or"}, {"ise", "ize"}, {"isation", "ization"}}

func isCons(b byte) bool { return b >= 'a' && b <= 'z' && !strings.ContainsRune("aeiou", rune(b)) }

func typoVariants(w string, keyboard bool) []string {
	set := map[string]bool{}
	add := func(s string) {
		if s != w && len(s) >= 2 {
			set[s] = true
		}
	}
	n := len(w)
	for i := 0; i < n; i++ {
		add(w[:i] + w[i+1:]) // dropped letter
		if i+1 < n && w[i] != w[i+1] {
			add(w[:i] + string(w[i+1]) + string(w[i]) + w[i+2:]) // swapped neighbours
		}
		if isCons(w[i]) {
			if i+1 < n && w[i+1] == w[i] {
				// already doubled: dropping one is covered above
			} else {
				add(w[:i+1] + w[i:]) // doubled consonant
			}
		}
		if strings.IndexByte("aeiou", w[i]) >= 0 {
			for _, c := range "aeiouy" {
				add(w[:i] + string(c) + w[i+1:]) // wrong vowel
			}
		}
		if keyboard {
			for _, c := range kbd[w[i]] {
				add(w[:i] + string(c) + w[i+1:])
			}
		}
	}
	for _, p := range swaps {
		for _, d := range [][2]string{p, {p[1], p[0]}} {
			for i := strings.Index(w, d[0]); i >= 0; {
				add(w[:i] + d[1] + w[i+len(d[0]):])
				j := strings.Index(w[i+1:], d[0])
				if j < 0 {
					break
				}
				i += 1 + j
			}
		}
	}
	if strings.HasSuffix(w, "s") {
		add(w[:n-1])
	} else {
		add(w + "s")
	}
	out := make([]string, 0, len(set))
	for s := range set {
		out = append(out, s)
	}
	return out
}
