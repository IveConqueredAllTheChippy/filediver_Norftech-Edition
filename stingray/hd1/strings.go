// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package hd1

import (
	"fmt"
	"strings"

	"github.com/xypwn/filediver/stingray"
)

// languages are the languages a file variant's property bits stand for. The
// codes are those of Helldivers 2, which has no Finnish, Norwegian, Danish and Swedish.
// Found by reading the texts: no variant name is stored in the game.
var languages = map[uint32]string{
	0:       "us",
	1 << 0:  "jp",
	1 << 1:  "tc",
	1 << 2:  "ko",
	1 << 8:  "fr",
	1 << 9:  "es",
	1 << 10: "ms",
	1 << 11: "bp",
	1 << 12: "ru",
	1 << 13: "it",
	1 << 14: "de",
	1 << 15: "fi",
	1 << 16: "pl",
	1 << 17: "no",
	1 << 18: "da",
	1 << 19: "pt",
	1 << 20: "gb",
	1 << 21: "nl",
	1 << 22: "sv",
	1 << 26: "sc",
}

// PropertiesName describes the property bits of a file variant: language codes
// where they are known, else the bits in hexadecimal.
func PropertiesName(props uint32) string {
	var res []string
	for i := range 32 {
		if bit := uint32(1) << i; props&bit != 0 {
			if lang, ok := languages[bit]; ok {
				res = append(res, lang)
			} else {
				res = append(res, fmt.Sprintf("%x", bit))
			}
		}
	}
	return strings.Join(res, "+")
}

// convertStrings changes the table of (ID, offset) pairs into one of
// IDs and one of offsets, and adds the language.
func convertStrings(raw []byte, props uint32) ([]byte, error) {
	r := &reader{b: raw}
	magic := r.u32()
	n := r.count(8)
	ids, offsets := make([]uint32, n), make([]uint32, n)
	for i := range n {
		ids[i], offsets[i] = r.u32(), r.u32()
	}
	if r.err != nil {
		return nil, r.err
	}
	text := r.b[r.pos:]

	var w writer
	w.u32(magic, 0, uint32(n), stingray.Sum(languages[props]).Thin().Value)
	w.u32(ids...)
	w.b = append(w.b, make([]byte, 0, 4*n+len(text))...)
	start := w.len() + 4*uint32(n)
	for _, o := range offsets {
		if o < uint32(r.pos) || o >= uint32(len(raw)) {
			return nil, fmt.Errorf("text offset %#x out of range", o)
		}
		w.u32(o - uint32(r.pos) + start)
	}
	w.b = append(w.b, text...)
	return w.b, nil
}
