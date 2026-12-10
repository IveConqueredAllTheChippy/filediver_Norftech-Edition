// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package main

import "testing"

func TestHashModes(t *testing.T) {
	if murmur([]byte("hello, world!")) != 0xd18abe154a2a9637 {
		t.Fatal("murmur")
	}
	if hashOf(modeThin, []byte("hello, world!")) != 0xd18abe15 {
		t.Fatal("thin")
	}
	// FNV-1 32-bit reference values
	for s, want := range map[string]uint64{"": 0x811c9dc5, "a": 0x050c5d7e, "foobar": 0x31f0b262} {
		if got := hashOf(modeFNV, []byte(s)); got != want {
			t.Fatalf("fnv1(%q) = %08x, want %08x", s, got, want)
		}
	}
}
