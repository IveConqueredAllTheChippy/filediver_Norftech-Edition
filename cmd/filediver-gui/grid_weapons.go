// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package main

// The Model Grid's Weapons tab (FORK.md 193): every weapon and throwable a player can pick,
// drawn whole (its default optics, muzzle, magazine and underbarrel attached) from the side,
// under its name in the game's own text. The list comes from the stats history filediver
// bundles, the attachments from its entity tables (live game), names from the opened game.

import (
	"cmp"
	"fmt"
	"math"
	"path"
	"slices"
	"strings"
	"sync"

	"github.com/xypwn/filediver/cmd/filediver-gui/widgets/previews"
	"github.com/xypwn/filediver/cmd/internal/statsview"
	datalib "github.com/xypwn/filediver/datalibrary"
	"github.com/xypwn/filediver/gamestats"
	"github.com/xypwn/filediver/stingray"
)

// gridWeaponGroups are the item groups of the tab, in its order.
var gridWeaponGroups = []string{"Primaries", "Secondaries", "Support weapons", "Throwables"}

// Weapons point along one axis of their unit: this angle shows their side, muzzle to the right as on the game's icons.
const weaponTileYaw, weaponTilePitch = -math.Pi / 2, 0

type gridWeapon struct {
	Entity stingray.Hash
	Name   string // with its model number
	Group  string
	Sub    string
	About  string
	Parts  []previews.AssemblyPart
}

type gridWeapons struct {
	loaded chan []gridWeapon // set while the list is made
	list   []gridWeapon
	byID   map[stingray.Hash]int
	group  int // 0 all, else gridWeaponGroups[group-1]
}

// newestItems reads the newest bundled build's items (nil: unreadable).
var newestItems = sync.OnceValue(func() *gamestats.Catalogue {
	h, err := gamestats.EmbeddedHistory()
	if err != nil || len(h.Builds) == 0 {
		return nil
	}
	return h.Catalogue(len(h.Builds) - 1)
})

// ensure lists the weapons of the opened build, in the background (it takes about a second).
func (w *gridWeapons) ensure(gd *GameData) {
	if w.list != nil {
		return
	}
	if w.loaded == nil {
		w.loaded = make(chan []gridWeapon, 1)
		files, texts := gd.DataDir.Files, gd.LanguageMap // neither changes once loaded
		go func(out chan<- []gridWeapon) {
			cat := newestItems()
			if cat == nil {
				out <- []gridWeapon{}
				return
			}
			out <- listGridWeapons(cat, stingray.Hash.String, func(id uint32) string { return texts[id] }, func(u stingray.Hash) bool {
				_, ok := files[stingray.NewFileID(u, unitTypeHash)]
				return ok
			})
		}(w.loaded)
	}
	select {
	case w.list = <-w.loaded:
	default:
		return
	}
	w.byID = map[stingray.Hash]int{}
	for i, x := range w.list {
		w.byID[x.Entity] = i
		for k := range x.Parts { // names can be added while running: looked up here, not in the background
			p := &x.Parts[k]
			p.Label = strings.Replace(p.Label, p.Unit.String(), path.Base(gd.LookupHash(p.Unit)), 1)
		}
	}
}

func listGridWeapons(cat *gamestats.Catalogue, lookup func(stingray.Hash) string, text func(uint32) string, has func(stingray.Hash) bool) []gridWeapon {
	list := []gridWeapon{} // not nil: made
	units, err := datalib.ParseUnitComponents()
	if err != nil {
		return list
	}
	var items map[stingray.ThinHash]stingray.Hash
	// The archives and texts this can also look up are not needed here.
	if cs, err := datalib.ParseWeaponCustomizationSettings(func(stingray.FileID, stingray.DataType) ([]byte, bool, error) { return nil, false, nil }, map[uint32]string{}); err == nil {
		items = previews.WeaponItems(cs)
	}
	seen := map[string]bool{} // some weapons exist several times, for enemies or missions
	for _, it := range cat.Items {
		if !slices.Contains(gridWeaponGroups, it.Group) {
			continue
		}
		hex, ok := strings.CutPrefix(it.Key, "entity:")
		if !ok {
			continue
		}
		e, err := stingray.ParseHash(hex)
		if err != nil {
			continue
		}
		parts := previews.WeaponParts(e, units, items, lookup)
		if len(parts) == 0 || !has(parts[0].Unit) {
			continue // not in the opened build
		}
		name, about := statsview.ItemText(it, text)
		look := name + "\x00" + it.Group
		for _, p := range parts {
			look += p.Unit.String()
		}
		if seen[look] {
			continue
		}
		seen[look] = true
		list = append(list, gridWeapon{Entity: e, Name: name, Group: it.Group, Sub: it.Sub, About: about, Parts: parts})
	}
	slices.SortStableFunc(list, func(a, b gridWeapon) int {
		return cmp.Or(
			cmp.Compare(slices.Index(gridWeaponGroups, a.Group), slices.Index(gridWeaponGroups, b.Group)),
			strings.Compare(a.Sub, b.Sub),
			strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)))
	})
	return list
}

func (x *gridWeapon) details() string {
	s := x.Group
	if x.Sub != "" {
		s += ", " + x.Sub
	}
	s += fmt.Sprintf("\n%v parts:", len(x.Parts))
	for _, p := range x.Parts {
		s += "\n  " + p.Label
	}
	return s
}

// wrapText breaks s into lines of about width characters, for tooltips.
func wrapText(s string, width int) string {
	var b strings.Builder
	n := 0
	for i, word := range strings.Fields(s) {
		l := len([]rune(word))
		switch {
		case i == 0:
		case n+1+l > width:
			b.WriteByte('\n')
			n = 0
		default:
			b.WriteByte(' ')
			n++
		}
		b.WriteString(word)
		n += l
	}
	return b.String()
}
