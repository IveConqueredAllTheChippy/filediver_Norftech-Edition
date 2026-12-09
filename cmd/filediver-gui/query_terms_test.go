// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package main

import (
	"slices"
	"testing"
)

func TestQueryTerms(t *testing.T) {
	for _, c := range []struct {
		query, text string
		want        bool
	}{
		{"", "anything", true},
		{"Armor", "light armor kit", true},
		{"armor kit", "light armor kit", true},
		{"armor cape", "light armor kit", false},
		{"armor -light", "light armor kit", false},
		{"armor -heavy", "light armor kit", true},
		{"-", "light armor kit", true},
		{"- kit", "light armor kit", true},
	} {
		if got := matchFilter(c.text, c.query); got != c.want {
			t.Errorf("matchFilter(%q, %q) = %v", c.text, c.query, got)
		}
	}
	if got := typeChoices(map[string]bool{"unit": true, "bones": true}); !slices.Equal(got, []string{"", "bones", "unit"}) {
		t.Errorf("typeChoices: %q", got)
	}
}
