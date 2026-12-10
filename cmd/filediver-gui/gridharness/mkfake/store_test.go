//go:build gridharness

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package main

import (
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xypwn/filediver/buildarchive/buildarchivetest"
	"github.com/xypwn/filediver/stingray"
)

// TestWriteFakeStore writes a two-build version archive to $MKFAKE_STORE (skipped
// without it): build 2 drops 400 files of build 1, adds 500 and resizes the rest
// randomly, and a cut-content.tsv lists the dropped ones. For GUI checks of the
// build diff and cut lists:
//
//	MKFAKE_STORE=/tmp/fakestore go test -tags gridharness -run TestWriteFakeStore ./cmd/filediver-gui/gridharness/mkfake
func TestWriteFakeStore(t *testing.T) {
	dst := os.Getenv("MKFAKE_STORE")
	if dst == "" {
		t.Skip("MKFAKE_STORE not set")
	}
	rng := rand.New(rand.NewSource(2))
	ids := fakeIDs(rng, 5000)
	old := ids[:len(ids)-500]
	removed := old[:400]
	newIDs := append(append([]stingray.FileID{}, old[400:]...), ids[len(ids)-500:]...)
	builds := map[string]map[string][]byte{"2026-11-01": {}, "2026-12-01": {}}
	for name, b := range makeArchives(rng, old) {
		builds["2026-11-01"]["data/"+name] = b
	}
	for name, b := range makeArchives(rng, newIDs) {
		builds["2026-12-01"]["data/"+name] = b
	}
	dir := buildarchivetest.WriteStore(t, builds, 1<<16)
	if err := os.CopyFS(dst, os.DirFS(dir)); err != nil {
		t.Fatal(err)
	}
	var tsv strings.Builder
	tsv.WriteString("hash\ttype\tfirst build\tlast build\tbuilds\tnote\tarchive (first build)\tsize (first build)\tname\n")
	types := map[stingray.Hash]string{}
	for _, s := range []string{"unit", "texture", "material", "bones", "animation", "wwise_stream"} {
		types[stingray.Sum(s)] = s
	}
	for _, id := range removed {
		fmt.Fprintf(&tsv, "%v\t%v\t2026-11-01\t2026-11-01\t1\t\t%v\t%v\t\n", id.Name, types[id.Type], fakeArchives[0], 1000+rng.Intn(5<<20))
	}
	if err := os.WriteFile(filepath.Join(dst, "cut-content.tsv"), []byte(tsv.String()), 0o644); err != nil {
		t.Fatal(err)
	}
}
