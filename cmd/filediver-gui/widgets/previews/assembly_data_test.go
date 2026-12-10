// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package previews

import (
	"strings"
	"testing"

	datalib "github.com/xypwn/filediver/datalibrary"
	"github.com/xypwn/filediver/hashes"
	"github.com/xypwn/filediver/stingray"
)

func TestMountAssemblies(t *testing.T) {
	names := map[stingray.Hash]string{}
	thin := map[stingray.ThinHash]string{}
	for _, s := range append(hashes.ParseHashes(hashes.Hashes), hashes.ParseHashes(hashes.ThinHashes)...) {
		names[stingray.Sum(s)] = s
		thin[stingray.Sum(s).Thin()] = s
	}
	list, err := MountAssemblies(func(h stingray.Hash) string {
		if s, ok := names[h]; ok {
			return s
		}
		return h.String()
	}, func(h stingray.ThinHash) string {
		if s, ok := thin[h]; ok {
			return s
		}
		return h.String()
	})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{ // assembly -> a mounted unit it must have
		"content/fac_helldivers/vehicles/frv/frv":        "frv_mg",
		"content/fac_helldivers/vehicles/oilrig/oil_rig": "turret_autocannon",
	}
	walkers := 0
	related, armOptions, swapped := false, 0, 0
	for _, asm := range list {
		if asm.Name == "content/fac_helldivers/vehicles/oilrig/oil_rig" {
			for _, r := range asm.Related {
				related = related || strings.HasSuffix(names[r.Part.Unit], "oilrig_tank")
			}
		}
		if asm.Name == "content/fac_helldivers/vehicles/combat_walker/combat_walker" {
			for _, o := range asm.Options {
				armOptions = max(armOptions, len(o))
			}
		}
		if strings.Contains(asm.Name, "combat_walker_") && len(asm.Parts[0].MaterialSwaps) > 0 {
			swapped++
		}
		if strings.Contains(asm.Name, "combat_walker") && len(asm.Parts) >= 3 {
			walkers++
		}
		for i, p := range asm.Parts {
			if (i == 0) != (p.Parent < 0) || p.Parent >= i {
				t.Fatalf("%v part %d has parent %d", asm.Name, i, p.Parent)
			}
		}
		if sub, ok := want[asm.Name]; ok {
			for _, p := range asm.Parts[1:] {
				if strings.HasSuffix(names[p.Unit], sub) {
					delete(want, asm.Name)
				}
			}
		}
	}
	if len(want) > 0 {
		t.Errorf("missing: %v", want)
	}
	if walkers == 0 {
		t.Error("no combat walker with two arms")
	}
	if !related {
		t.Error("oil_rig has no related oilrig_tank")
	}
	if armOptions < 4 {
		t.Errorf("combat walker arm options: %d", armOptions)
	}
	if swapped < 3 {
		t.Errorf("walker variants with a body material swap: %d", swapped)
	}
	t.Logf("arm options %d, swapped walker bodies %d", armOptions, swapped)
	t.Logf("%d assemblies, %d combat walkers with both arms", len(list), walkers)
}

// TestMountAssembliesOf builds the assemblies of "another build" (the live data given
// explicitly) and checks that has() drops swaps to missing materials and related parts
// whose unit the build lacks, while the parts stay.
func TestMountAssembliesOf(t *testing.T) {
	look := func(h stingray.Hash) string { return h.String() }
	thin := func(h stingray.ThinHash) string { return h.String() }
	all, err := MountAssemblies(look, thin)
	if err != nil {
		t.Fatal(err)
	}
	mounts, err := datalib.ParseMountComponents()
	if err != nil {
		t.Fatal(err)
	}
	units, err := datalib.ParseUnitComponents()
	if err != nil {
		t.Fatal(err)
	}
	d := &datalib.BuildEntityData{Mounts: mounts, Units: units}
	same, err := MountAssembliesOf(d, nil, look, thin)
	if err != nil || len(same) != len(all) {
		t.Fatalf("explicit data: %d assemblies, want %d (%v)", len(same), len(all), err)
	}
	none, err := MountAssembliesOf(d, func(stingray.FileID) bool { return false }, look, thin)
	if err != nil || len(none) != len(all) {
		t.Fatalf("empty build: %d assemblies, want %d (%v)", len(none), len(all), err)
	}
	for _, asm := range none {
		if len(asm.Related) > 0 {
			t.Fatalf("%v: related parts kept although the build has none of their units", asm.Name)
		}
		for _, p := range asm.Parts {
			if len(p.MaterialSwaps) > 0 {
				t.Fatalf("%v: material swap kept although the build lacks the material", asm.Name)
			}
		}
	}
}
