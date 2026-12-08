// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package main

import (
	"strings"
	"testing"
)

func TestTypo2(t *testing.T) {
	k := &knowledge{names: []string{"content/x/fire_rocket_big"}, top: toList("top", []string{"zz"})}
	got := map[string]bool{}
	k.typo2(func(j *job) bool {
		for i := uint64(0); i < j.total(); i++ {
			got[j.name(i)] = true
		}
		return true
	})
	for _, w := range []string{"content/x/fier_zz_rocket_big", "content/x/fire_rokcet_zz", "content/x/zz_fire_rocket_bgi", "content/x/fire_rocket_bigg_zz", "content/x/fire_zz_rockett_big"} {
		if !got[w] {
			t.Errorf("missing %s", w)
		}
	}
	for w := range got {
		if strings.Count(w, "zz") != 1 || w == "content/x/zz_fire_rocket_big" {
			t.Errorf("bad candidate %s", w)
		}
	}
	t.Logf("%d candidates", len(got))
}

func TestTypoN(t *testing.T) {
	k := &knowledge{names: []string{"content/fac/vehicle/fire_rocket_big"}, typoCap: 1e9}
	got := map[string]bool{}
	k.typoN(func(j *job) bool {
		for i := uint64(0); i < j.total(); i++ {
			got[j.name(i)] = true
		}
		return true
	})
	for _, w := range []string{"content/fac/vehicle/fire_rocket_big", "content/fac/vehicel/fier_rokcet_bgi", "content/fac/vehicle/fire_rockett_big", "content/fac/wehicle/fire_rocket_big"} {
		if !got[w] {
			t.Errorf("missing %s", w)
		}
	}
	t.Logf("%d candidates", len(got))
}
