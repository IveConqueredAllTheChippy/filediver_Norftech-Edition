// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package videosound

import (
	"fmt"
	"strings"
	"testing"

	"github.com/xypwn/filediver/stingray"
)

func TestPairsTable(t *testing.T) {
	ps := Pairs()
	if len(ps) < 20 {
		t.Fatalf("only %v pairs", len(ps))
	}
	for _, p := range ps {
		if strings.HasPrefix(p.Video, "0x") {
			if p.Video != fmt.Sprintf("0x%08x", p.Thin) {
				t.Errorf("%v: thin %08x", p.Video, p.Thin)
			}
			continue
		}
		// The table's video id is the thin hash of the base name.
		if got := VideoThin(p.Video); got != p.Thin {
			t.Errorf("%v: thin %08x, name hashes to %08x", p.Video, p.Thin, got)
		}
	}
}

func TestPairsFor(t *testing.T) {
	got := PairsFor(stingray.Sum("content/videos/ship/ad_fl_hardwork_a"), "content/videos/ship/ad_fl_hardwork_a")
	if len(got) != 1 || got[0].Start != 0x860adc17 || got[0].Line != 1155808605 || got[0].How != HowVoiceLine {
		t.Fatalf("hardwork: %+v", got)
	}
	if got := PairsFor(stingray.Sum("content/videos/ship/ad_fl_cover_a"), "content/videos/ship/ad_fl_cover_a"); len(got) != 0 {
		t.Fatalf("cover has no event yet: %+v", got)
	}
	if got := PairsFor(stingray.Sum("content/videos/ship/propagandacallout_superearth_a"), "content/videos/ship/propagandacallout_superearth_a"); len(got) != 2 || got[0].How != HowSegment {
		t.Fatalf("propaganda: %+v", got)
	}
	if got := PairsFor(stingray.Hash{Value: 0xbf7bb605640bb621}, ""); len(got) != 1 || got[0].Thin != 0x0ee8e3d3 {
		t.Fatalf("unnamed video by file hash: %+v", got)
	}
	if l, ok := EventLabel(0x45416b13); !ok || !strings.Contains(l, "0x0ee8e3d3: stop") {
		t.Fatalf("stop label: %q", l)
	}
	if l, ok := SourceLabel(1020482606); !ok || !strings.Contains(l, "ad_fl_hardwork_a") {
		t.Fatalf("source label: %q", l)
	}
}
