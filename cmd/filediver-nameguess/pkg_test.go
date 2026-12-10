// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package main

import (
	"fmt"
	"strings"
	"testing"
)

// pkgTestWorld is a few packages whose named files match each other in several equally good
// ways, so the learned model depends on the order the neighbours are looked at.
func pkgTestWorld() *world {
	w := &world{knownName: map[uint64]string{}, archives: map[uint64][]uint64{}, archTypes: map[uint64][]uint64{}}
	const unit, mat, tex = 1, 2, 3
	for a := uint64(1); a <= 6; a++ {
		base := fmt.Sprintf("content/fac_test/thing%d", a)
		names := []struct {
			n string
			t uint64
		}{
			{base + "/thing_big", unit},
			{base + "/thing_small", unit},
			{base + "/materials/m_thing_big", mat},
			{base + "/materials/m_thing_small", mat},
			{base + "/textures/thing_big_albedo", tex},
			{base + "/textures/thing_small_nar", tex},
			{base + "/textures/thing_albedo", tex},
			{base + "/thing_big_lod", unit},
		}
		for _, x := range names {
			h := murmur([]byte(x.n))
			w.knownName[h] = x.n
			w.archives[a] = append(w.archives[a], h)
			w.archTypes[a] = append(w.archTypes[a], x.t)
		}
		// an unnamed texture to make it a target package
		w.archives[a] = append(w.archives[a], 1000+a)
		w.archTypes[a] = append(w.archTypes[a], tex)
		w.archOrder = append(w.archOrder, a)
	}
	return w
}

func pkgJobsText(w *world) string {
	isTarget := func(h uint64) bool { _, ok := w.knownName[h]; return !ok }
	k := &knowledge{pkgModel: learnPkgModel(w), pkgs: pkgContexts(w, isTarget)}
	var b strings.Builder
	b.WriteString(k.pkgModel.describe(func(t uint64) string { return fmt.Sprint(t) }))
	k.pkg(func(j *job) bool {
		fmt.Fprintf(&b, "%s|%s|%d", j.phase, j.label, j.total())
		for _, p := range j.parts {
			for _, it := range p.items {
				b.WriteString("|" + string(it))
			}
			b.WriteString(";")
		}
		b.WriteString("\n")
		return true
	})
	return b.String()
}

// Two runs over the same names must give the same model and the same job lists in the same
// order: a resume skips jobs by position.
func TestPkgDeterministic(t *testing.T) {
	want := pkgJobsText(pkgTestWorld())
	if !strings.Contains(want, "pkg|") {
		t.Fatalf("no pkg jobs:\n%s", want)
	}
	for i := 0; i < 20; i++ {
		if got := pkgJobsText(pkgTestWorld()); got != want {
			t.Fatalf("run %d differs from the first", i+2)
		}
	}
}
