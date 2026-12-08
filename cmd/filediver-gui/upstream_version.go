// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package main

import "regexp"

var reUpstreamVersion = regexp.MustCompile(`^v\d+\.\d+\.\d+`)

// upstreamVersion is the upstream Filediver release a fork version is based
// on: "v0.7.74-hd2tools.2" -> "v0.7.74". The ScriptsDist extension is
// downloaded from that upstream release (the fork does not change
// scripts_dist and does not publish it), so asking for the fork's own
// version number found no such release, and the GUI called the installed
// scripts out of date forever. A version that does not start with vX.Y.Z is
// returned as it is.
func upstreamVersion(version string) string {
	if m := reUpstreamVersion.FindString(version); m != "" {
		return m
	}
	return version
}
