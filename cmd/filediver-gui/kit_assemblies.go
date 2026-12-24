// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package main

// Mounted-part assemblies for the Kit Assembler window: an entity whose unit carries other
// entities on named nodes (MountComponent), e.g. a vehicle and its gun, a combat walker and
// its two arms, the GATER and its turret. Read from the entity tables filediver embeds
// (live game), and matched against the opened build's units.

import (
	"slices"
	"strings"

	"github.com/xypwn/filediver/cmd/filediver-gui/widgets/previews"
	datalib "github.com/xypwn/filediver/datalibrary"
	"github.com/xypwn/filediver/stingray"
)

type mountAssemblies struct {
	built  bool
	err    error
	list   []previews.MountAssembly
	byUnit map[stingray.Hash][]int // unit -> assemblies using it (any part)
}

func (m *mountAssemblies) build(gd *GameData) {
	m.buildFrom(gd, nil, nil)
}

// buildFrom builds the list from another build's entity data d (nil: the opened build's);
// has tells whether a file is in that build (nil: every file).
func (m *mountAssemblies) buildFrom(gd *GameData, d *datalib.BuildEntityData, has func(stingray.FileID) bool) {
	m.built = true
	m.byUnit = map[stingray.Hash][]int{}
	if d == nil && has != nil {
		m.list, m.err = nil, nil // another build without mount data: single units only
		return
	}
	if gd.DataDir.IsHD1 {
		m.list, m.err = previews.HD1Assemblies(gd.HD1Assemblies), nil // FORK.md 128
	} else {
		m.list, m.err = previews.MountAssembliesOf(d, has, gd.LookupHash, gd.LookupThinHash)
	}
	for i, asm := range m.list {
		seen := map[stingray.Hash]bool{}
		for _, p := range asm.Parts {
			if !seen[p.Unit] {
				seen[p.Unit] = true
				m.byUnit[p.Unit] = append(m.byUnit[p.Unit], i)
			}
		}
	}
}

// search finds assemblies by entity or unit path fragment, or by a 16-digit hash.
func (m *mountAssemblies) search(gd *GameData, q string) []int {
	ql := strings.ToLower(strings.TrimSpace(q))
	if ql == "" {
		return nil
	}
	hq := strings.TrimPrefix(ql, "0x")
	if h, err := stingray.ParseHash(hq); err == nil && len(hq) == 16 {
		out := slices.Clone(m.byUnit[h])
		for i, asm := range m.list {
			if asm.Entity == h {
				out = append(out, i)
			}
		}
		return out
	}
	var out []int
	for i, asm := range m.list {
		hit := strings.Contains(strings.ToLower(asm.Name), ql)
		for _, p := range asm.Parts {
			hit = hit || strings.Contains(strings.ToLower(gd.LookupHash(p.Unit)), ql)
		}
		if hit {
			out = append(out, i)
		}
	}
	return out
}
