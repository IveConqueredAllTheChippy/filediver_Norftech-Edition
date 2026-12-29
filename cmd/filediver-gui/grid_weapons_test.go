// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package main

import (
	"strings"
	"testing"

	"github.com/xypwn/filediver/gamestats"
	"github.com/xypwn/filediver/stingray"
)

func TestListGridWeapons(t *testing.T) {
	h, err := gamestats.EmbeddedHistory()
	if err != nil {
		t.Fatal(err)
	}
	cat := h.Catalogue(len(h.Builds) - 1)
	name := func(h stingray.Hash) string { return h.String() }
	all := func(stingray.Hash) bool { return true }
	list := listGridWeapons(cat, name, nil, all)
	groups, assembled := map[string]int{}, 0
	for _, x := range list {
		groups[x.Group]++
		if len(x.Parts) > 1 {
			assembled++
		}
		if x.Name == "" || x.Parts[0].Parent != -1 {
			t.Errorf("%v: name %q, base parent %d", x.Entity, x.Name, x.Parts[0].Parent)
		}
	}
	for _, g := range gridWeaponGroups {
		if groups[g] < 20 {
			t.Errorf("%v: only %d", g, groups[g])
		}
	}
	if assembled < 40 {
		t.Errorf("only %d weapons with attachments", assembled)
	}
	if n := len(listGridWeapons(cat, name, nil, func(stingray.Hash) bool { return false })); n != 0 {
		t.Errorf("%d weapons whose unit the build lacks", n)
	}
}

func TestWrapText(t *testing.T) {
	got := wrapText("one two  three four", 9)
	if got != "one two\nthree\nfour" && got != "one two\nthree four" {
		t.Errorf("%q", got)
	}
	for _, l := range strings.Split(wrapText(strings.Repeat("word ", 40), 20), "\n") {
		if len(l) > 20 {
			t.Errorf("line of %d", len(l))
		}
	}
}
