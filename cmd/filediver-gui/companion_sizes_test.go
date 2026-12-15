// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package main

import (
	"strings"
	"testing"

	"github.com/xypwn/filediver/stingray"
)

func TestLeanSizesEstimate(t *testing.T) {
	tab, err := parseLeanSizes(strings.NewReader("# x\nagainst\t2026-12-08\t100\n" +
		"build\t2024-02-08\t1000\t50\t2\t300\t99999\n" +
		"file\t2024-02-08\t7b4ef100dd15330e\te0a48d0be9a7453f\t400\t10\n" +
		"all\t2\t1\t2\t3\n"))
	if err != nil {
		t.Fatal(err)
	}
	known := cutRow{id: stingray.FileID{Name: stingray.Hash{Value: 0x7b4ef100dd15330e}, Type: stingray.Hash{Value: 0xe0a48d0be9a7453f}}, size: 7}
	other := cutRow{id: stingray.FileID{Name: stingray.Hash{Value: 1}, Type: stingray.Hash{Value: 2}}, size: 5}
	by := map[string][]cutRow{"2024-02-08": {known, other}, "2030-01-01": {other}}
	total, toc, unknown := tab.estimate([]string{"2024-02-08"}, by, "full")
	if toc != 1050 || total != 1050+400+5 || unknown != 0 {
		t.Fatal(total, toc, unknown)
	}
	if total, _, _ := tab.estimate([]string{"2024-02-08"}, by, "none"); total != 1050+10+5 {
		t.Fatal(total)
	}
	if _, _, unknown := tab.estimate([]string{"2024-02-08", "2030-01-01"}, by, "full"); unknown != 1 {
		t.Fatal(unknown)
	}
	if s := companionSizeText(nil, nil, nil, "full"); !strings.Contains(s, "No size table") {
		t.Fatal(s)
	}
}
