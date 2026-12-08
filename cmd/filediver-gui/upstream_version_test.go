// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package main

import "testing"

func TestUpstreamVersion(t *testing.T) {
	for in, want := range map[string]string{
		"v0.7.74-hd2tools.2-test5": "v0.7.74",
		"v0.7.74-hd2tools.1":       "v0.7.74",
		"v0.7.74":                  "v0.7.74",
		"v0.7.67-evilai.3":         "v0.7.67",
		"dev":                      "dev",
	} {
		if got := upstreamVersion(in); got != want {
			t.Errorf("upstreamVersion(%q) = %q, want %q", in, got, want)
		}
	}
}
