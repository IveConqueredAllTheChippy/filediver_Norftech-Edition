// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package videosound

import (
	"testing"
	"time"
)

func TestMatchAll(t *testing.T) {
	// The index already holds a non-video bank from an earlier search with all.
	ix := &Index{sources: []Source{
		{Bank: "content/audio/us/cutscenes", Object: 1, Duration: 10 * time.Second},
		{Bank: "content/audio/weapons", Object: 2, Duration: 10 * time.Second},
	}}
	if got := ix.match(10*time.Second, MatchTol, false); len(got) != 1 || got[0].Object != 1 {
		t.Fatalf("video banks only: %+v", got)
	}
	if got := ix.match(10*time.Second, MatchTol, true); len(got) != 2 || got[0].Object != 1 {
		t.Fatalf("all banks: %+v", got)
	}
}
