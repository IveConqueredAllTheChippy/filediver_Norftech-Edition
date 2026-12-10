// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package hashes

import "github.com/xypwn/filediver/stingray"

// NameMap returns the known 64-bit names (hashes.txt) by their hash. Each call builds a new
// map the caller may change.
func NameMap() map[stingray.Hash]string {
	ss := ParseHashes(Hashes)
	m := make(map[stingray.Hash]string, len(ss))
	for _, s := range ss {
		m[stingray.Sum(s)] = s
	}
	return m
}

// ThinNameMap returns the known thin (32-bit) names (thinhashes.txt) by their thin hash. Each
// call builds a new map the caller may change.
func ThinNameMap() map[stingray.ThinHash]string {
	ss := ParseHashes(ThinHashes)
	m := make(map[stingray.ThinHash]string, len(ss))
	for _, s := range ss {
		m[stingray.Sum(s).Thin()] = s
	}
	return m
}
