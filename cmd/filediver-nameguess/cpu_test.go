// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package main

import (
	"math/rand"
	"slices"
	"testing"
)

// The CPU backend, which rebuilds only the changed end of each candidate, finds exactly the
// candidates a plain loop over job.name finds, for any slice of the job and thread count.
func TestCPUBackendMatchesNames(t *testing.T) {
	rng := rand.New(rand.NewSource(3))
	word := func() []byte {
		b := make([]byte, rng.Intn(6)) // empty items too
		for i := range b {
			b[i] = byte('a' + rng.Intn(26))
		}
		return b
	}
	mk := func(n int) *list {
		l := &list{name: "t"}
		for i := 0; i < n; i++ {
			l.items = append(l.items, word())
		}
		return l
	}
	j := &job{parts: []*list{lit("a/"), mk(7), mk(13), lit("_"), mk(5), mk(11)}}
	total := j.total()
	for _, mode := range []int{modeMurmur, modeThin, modeFNV} {
		var ts []uint64
		for i := 0; i < 300; i++ {
			ts = append(ts, hashOf(mode, []byte(j.name(uint64(rng.Int63n(int64(total)))))))
		}
		set := newTargetSet(ts)
		for _, threads := range []int{1, 4} {
			c := &cpuBackend{t: set, threads: threads, mode: mode}
			for _, r := range [][2]uint64{{0, total}, {1, 70000}, {total - 3, 10}, {12345, 999}} {
				got, _ := c.run(j, r[0], r[1])
				var want []uint64
				for i := r[0]; i < min(total, r[0]+r[1]); i++ {
					if set.has(hashOf(mode, []byte(j.name(i)))) {
						want = append(want, i)
					}
				}
				if !slices.Equal(got, want) {
					t.Fatalf("mode %d threads %d range %v: %d hits, want %d", mode, threads, r, len(got), len(want))
				}
			}
		}
	}
}

// The self test passes on the CPU backend for every hash mode.
func TestSelfTestCPU(t *testing.T) {
	mk := func(ts []uint64, mode int) (backend, error) {
		return &cpuBackend{t: newTargetSet(ts), threads: 4, mode: mode}, nil
	}
	if _, name, err := selfTest(mk, t.Logf); err != nil || name != "CPU" {
		t.Fatal(name, err)
	}
}
