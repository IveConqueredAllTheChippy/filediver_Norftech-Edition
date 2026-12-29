// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package main

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/xypwn/filediver/app"
	"github.com/xypwn/filediver/cmd/filediver-gui/textutils"
	"github.com/xypwn/filediver/hashes"
	"github.com/xypwn/filediver/stingray"
)

// searchTestFiles makes n files from the known names, every third one unnamed.
func searchTestFiles(n int) ([]stingray.FileID, map[stingray.FileID][3]string) {
	names := hashes.ParseHashes(hashes.Hashes)
	types := []string{"unit", "texture", "material", "wwise_stream", "animation"}
	ids := make([]stingray.FileID, 0, n)
	texts := make(map[stingray.FileID][3]string, n)
	for i := 0; len(ids) < n; i++ {
		name := names[(i*7)%len(names)]
		if i >= len(names) {
			name = fmt.Sprintf("%v_%v", name, i)
		}
		typ := types[i%len(types)]
		id := stingray.NewFileID(stingray.Sum(name), stingray.Sum(typ))
		if _, dup := texts[id]; dup {
			continue
		}
		var t [3]string
		t[1] = id.Name.String() + "." + id.Type.String()
		switch {
		case i%3 == 0:
			t[0] = id.Name.String() + "." + typ
		case i%101 == 0:
			t[0] = strings.ToLower(name + "_é." + typ)
		default:
			t[0] = strings.ToLower(name + "." + typ)
		}
		if typ == "unit" && i%10 == 0 {
			t[2] = t[0] + " sa-25 steel trooper [armor] / left shoulder"
		}
		ids = append(ids, id)
		texts[id] = t
	}
	return ids, texts
}

// slowSearch is the search as it was before the index: ask every file, then sort.
func slowSearch(ids []stingray.FileID, texts map[stingray.FileID][3]string, query string, types map[stingray.Hash]struct{}) []stingray.FileID {
	q := textutils.NewQuery(query)
	var out []stingray.FileID
	for _, id := range ids {
		if _, ok := types[id.Type]; len(types) > 0 && !ok {
			continue
		}
		t := texts[id]
		if q.MatchesAny(t[:]...) {
			out = append(out, id)
		}
	}
	slices.SortFunc(out, func(a, b stingray.FileID) int {
		if c := strings.Compare(texts[a][0], texts[b][0]); c != 0 {
			return c
		}
		return a.Cmp(b)
	})
	return out
}

func TestFileSearch(t *testing.T) {
	for _, n := range []int{0, 1, 3, 5000, 20011} {
		ids, texts := searchTestFiles(n)
		x := newFileSearchIndex(ids, func(id stingray.FileID) [3]string { return texts[id] })
		units := map[stingray.Hash]struct{}{stingray.Sum("unit"): {}}
		for _, query := range []string{"", "helldivers", "HELLdivers -texture", "steel shoulder", "steel content/", "a b c", "-a", "é", "e -é", "zzzznothing", "0f .unit", `\-`} {
			for _, types := range []map[stingray.Hash]struct{}{nil, units} {
				got, err := x.search(nil, textutils.NewQuery(query), fileSearchFilter{types: types})
				if err != nil {
					t.Fatal(err)
				}
				if want := slowSearch(ids, texts, query, types); !slices.Equal(got, want) {
					t.Errorf("%v files, query %q, types %v: %v results, want %v", n, query, len(types), len(got), len(want))
				}
			}
		}
		for i := range x.entries {
			if x.position(x.entries[i].id) != i {
				t.Fatalf("position of file %v is wrong", i)
			}
		}
	}
}

func TestFileSearchFilters(t *testing.T) {
	ids, texts := searchTestFiles(9000)
	x := newFileSearchIndex(ids, func(id stingray.FileID) [3]string { return texts[id] })
	only := make([]bool, len(ids))
	held := map[stingray.FileID]bool{}
	var want []stingray.FileID
	for i := range x.entries {
		only[i] = i%2 == 0
		held[x.entries[i].id] = i%3 == 0
		if i%6 == 0 {
			want = append(want, x.entries[i].id)
		}
	}
	got, err := x.search(nil, textutils.NewQuery(""), fileSearchFilter{only: only, held: held})
	if err != nil || !slices.Equal(got, want) {
		t.Errorf("only + held: %v results, want %v (%v)", len(got), len(want), err)
	}
	bad := x.entries[7000].id
	fail := errors.New("bad expression")
	got, err = x.search(nil, textutils.NewQuery(""), fileSearchFilter{matches: func(id stingray.FileID) (bool, error) {
		if id == bad {
			return false, fail
		}
		return true, nil
	}})
	if err != fail || len(got) != 7000 {
		t.Errorf("failing filter: %v results, %v", len(got), err)
	}
}

func TestAllBuildsList(t *testing.T) {
	unit := stingray.Sum("unit")
	id := func(name string) stingray.FileID { return stingray.NewFileID(stingray.Sum(name), unit) }
	size := func(n uint32) [stingray.NumDataType]uint32 { return [stingray.NumDataType]uint32{n} }
	idx := &app.BuildIndex{
		Builds: []app.VersionHistoryBuild{{Label: "1"}, {Label: "2"}, {Label: "3"}},
		Files: map[stingray.FileID][]app.BuildRun{
			id("walker/always"):  {{First: 0, Last: 2, Sizes: size(1)}},
			id("walker/cut"):     {{First: 0, Last: 1, Sizes: size(1)}},
			id("walker/new"):     {{First: 2, Last: 2, Sizes: size(1)}},
			id("walker/back"):    {{First: 0, Last: 0, Sizes: size(1)}, {First: 2, Last: 2, Sizes: size(1)}},
			id("walker/resized"): {{First: 0, Last: 0, Sizes: size(1)}, {First: 1, Last: 2, Sizes: size(2)}},
			id("walker/unknown"): {{First: 1, Last: 1, Sizes: size(1)}},
		},
	}
	known := map[stingray.Hash]string{unit: "unit"}
	for _, n := range []string{"always", "cut", "new", "back", "resized"} {
		known[stingray.Sum("walker/"+n)] = "walker/" + n
	}
	l := newAllBuildsList(idx, &GameData{}, known, 2)
	here := func(f stingray.FileID) bool { return f == id("walker/always") }
	for _, c := range []struct {
		query string
		which allBuildsWhich
		named bool
		want  string
	}{
		{"walker", abAll, false, "always back cut new resized"},
		{"", abAll, true, "always back cut new resized"},
		{"-walker", abAll, false, "?"},
		{"", abNotHere, true, "back cut new resized"},
		{"", abGone, false, "? cut"},
		{"", abNew, false, "new"},
		{"", abCameBack, false, "back"},
		{"", abResized, false, "resized"},
		{"", abOneBuild, false, "? new"},
		{stingray.Sum("walker/unknown").String(), abAll, false, "?"},
	} {
		var got []string
		for _, p := range l.find(c.query, "unit", c.which, c.named, here) {
			name, ok := strings.CutPrefix(known[l.search.entries[p].id.Name], "walker/")
			if !ok {
				name = "?"
			}
			got = append(got, name)
		}
		slices.Sort(got)
		if s := strings.Join(got, " "); s != c.want {
			t.Errorf("%q, %v, named %v: %q, want %q", c.query, c.which, c.named, s, c.want)
		}
	}
	if n := len(l.find("", "texture", abAll, false, here)); n != 0 {
		t.Errorf("%v textures", n)
	}
}

func BenchmarkFileSearch(b *testing.B) {
	ids, texts := searchTestFiles(300000)
	x := newFileSearchIndex(ids, func(id stingray.FileID) [3]string { return texts[id] })
	b.Run("index", func(b *testing.B) {
		for b.Loop() {
			newFileSearchIndex(ids, func(id stingray.FileID) [3]string { return texts[id] })
		}
	})
	for _, query := range []string{"", "helldivers", "helldivers armor -texture", "nothing_has_this"} {
		b.Run("new/"+query, func(b *testing.B) {
			var out []stingray.FileID
			for b.Loop() {
				out, _ = x.search(out[:0], textutils.NewQuery(query), fileSearchFilter{})
			}
		})
		b.Run("old/"+query, func(b *testing.B) {
			for b.Loop() {
				slowSearch(ids, texts, query, nil)
			}
		})
	}
}
