// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package main

import (
	"testing"

	"github.com/xypwn/filediver/app"
	"github.com/xypwn/filediver/stingray"
)

func TestDiffBuilds(t *testing.T) {
	id := func(n string) stingray.FileID {
		return stingray.FileID{Name: stingray.Sum(n), Type: stingray.Sum("unit")}
	}
	info := func(main, gpu uint32) []stingray.FileInfo {
		var fi stingray.FileInfo
		fi.Files[stingray.DataMain].Size = main
		fi.Files[stingray.DataGPU].Size = gpu
		return []stingray.FileInfo{fi}
	}
	oldFiles := map[stingray.FileID][]stingray.FileInfo{
		id("same"):    info(10, 0),
		id("gone"):    info(20, 5),
		id("resized"): info(30, 0),
		id("edited"):  info(40, 0), // same sizes, other bytes
	}
	newFiles := map[stingray.FileID][]stingray.FileInfo{
		id("same"):    info(10, 0),
		id("resized"): info(31, 0),
		id("edited"):  info(40, 0),
		id("new"):     info(50, 7),
	}
	kinds := func(es []diffEntry) map[stingray.FileID]diffKind {
		m := map[stingray.FileID]diffKind{}
		for _, e := range es {
			if _, dup := m[e.id]; dup {
				t.Fatalf("%v listed twice", e.id)
			}
			m[e.id] = e.kind
		}
		return m
	}

	// Without a version history: changes by size only.
	got := kinds(diffBuilds(oldFiles, newFiles, nil, 0, 1))
	want := map[stingray.FileID]diffKind{id("gone"): diffRemoved, id("resized"): diffChanged, id("new"): diffAdded}
	if len(got) != len(want) {
		t.Fatalf("no history: got %v entries, want %v: %v", len(got), len(want), got)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("no history: %v is %v, want %v", k, got[k], v)
		}
	}

	// With a history: contents decide, so the same-size edit shows too.
	h := &app.VersionHistory{
		Builds: make([]app.VersionHistoryBuild, 2),
		Files: map[stingray.FileID][]app.VersionRun{
			id("same"):    {{First: 0, Last: 1, ContentID: 1}},
			id("gone"):    {{First: 0, Last: 0, ContentID: 2}},
			id("resized"): {{First: 0, Last: 0, ContentID: 3}, {First: 1, Last: 1, ContentID: 4}},
			id("edited"):  {{First: 0, Last: 0, ContentID: 5}, {First: 1, Last: 1, ContentID: 6}},
			id("new"):     {{First: 1, Last: 1, ContentID: 7}},
		},
	}
	got = kinds(diffBuilds(oldFiles, newFiles, h, 0, 1))
	want[id("edited")] = diffChanged
	if len(got) != len(want) {
		t.Fatalf("history: got %v entries, want %v: %v", len(got), len(want), got)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("history: %v is %v, want %v", k, got[k], v)
		}
	}
}
