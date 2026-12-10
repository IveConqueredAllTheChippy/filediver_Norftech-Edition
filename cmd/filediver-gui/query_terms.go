// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package main

import (
	"slices"
	"strings"

	"github.com/xypwn/filediver/cmd/filediver-gui/imutils"
)

// queryTerms is a parsed search box query: words that must all appear, and "-word"
// words that must not. Matching is by substring, case-insensitive.
type queryTerms struct{ include, exclude []string }

// parseQuery lower-cases q and splits it into words; "-x" excludes x, a lone "-" is ignored.
func parseQuery(q string) queryTerms {
	var t queryTerms
	for _, w := range strings.Fields(strings.ToLower(q)) {
		if rest, ok := strings.CutPrefix(w, "-"); ok {
			if rest != "" {
				t.exclude = append(t.exclude, rest)
			}
		} else {
			t.include = append(t.include, w)
		}
	}
	return t
}

// match tells whether lowerText (already lower-case) fits the query.
func (t queryTerms) match(lowerText string) bool {
	for _, w := range t.include {
		if !strings.Contains(lowerText, w) {
			return false
		}
	}
	for _, w := range t.exclude {
		if strings.Contains(lowerText, w) {
			return false
		}
	}
	return true
}

// matchFilter tells whether label fits the query filter.
func matchFilter(label, filter string) bool {
	return parseQuery(filter).match(strings.ToLower(label))
}

// typeChoices returns the type names of a type picker: "" (all types) first, then the
// names in seen, sorted.
func typeChoices(seen map[string]bool) []string {
	out := []string{""}
	for t := range seen {
		out = append(out, t)
	}
	slices.Sort(out[1:])
	return out
}

// drawTypeFilter draws the file type combo shared by the Build Diff and Cut Content windows;
// "" stands for all types. Returns true when the choice changed.
func drawTypeFilter(id string, typ *string, types []string) bool {
	return imutils.ComboChoiceAny(id, typ, types,
		func(x, y string) bool { return x == y },
		func(t string) string {
			if t == "" {
				return "All types"
			}
			return t
		})
}
