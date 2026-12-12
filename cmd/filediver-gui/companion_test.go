// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package main

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func TestCompanionBuildLabels(t *testing.T) {
	l := companionBuildLabels(embeddedCompanionBuilds)
	for _, want := range []string{"2024-02-08", "2026-12-10", "2025-12-02 prod_slim"} {
		if !slices.Contains(l, want) {
			t.Errorf("%v missing from the shipped build list", want)
		}
	}
	if !slices.IsSorted(l) {
		t.Error("labels not sorted")
	}
	// the shipped list holds manifest ids and titles only
	if strings.Contains(string(embeddedCompanionBuilds), "@") || strings.Contains(strings.ToLower(string(embeddedCompanionBuilds)), "password") {
		t.Error("unexpected content in companion-builds.json")
	}
}

func TestCompanionInBuild(t *testing.T) {
	r := cutRow{first: "2024-02-08", last: "2024-07-10"}
	for b, want := range map[string]bool{"2024-02-08": true, "2024-05-14": true, "2024-07-10": true, "2024-07-11": false, "2024-02-07": false, "2025-12-02 prod_slim": false} {
		if inBuild(r, b) != want {
			t.Errorf("inBuild %v = %v", b, !want)
		}
	}
	w := companionWindow{settings: companionSettings{BuildMode: "last"}}
	if w.buildOf(r) != "2024-07-10" {
		t.Error("last build")
	}
	w.settings.BuildMode = "pick"
	if w.buildOf(r) != "2024-02-08" {
		t.Error("pick without a build falls back to first")
	}
}

func TestCompanionRun(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell script")
	}
	dir := t.TempDir()
	exe := filepath.Join(dir, "ba")
	os.WriteFile(exe, []byte("#!/bin/sh\necho \"args: $*\"\necho oops >&2\n[ \"$1\" = ok ]\n"), 0o755)
	var got []string
	j := &companionJob{}
	if err := companionRun(j, exe, []string{"ok", "--store", "a b"}, func(s string) { got = append(got, s) }); err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0] != "args: ok --store a b" {
		t.Fatalf("output %q", got)
	}
	if err := companionRun(j, exe, []string{"fail"}, func(string) {}); err == nil {
		t.Fatal("failure not reported")
	}
	if steamAccountName.MatchString("a b") || steamAccountName.MatchString("x&y") || !steamAccountName.MatchString("user_01") {
		t.Error("account name check")
	}
}

func TestCompanionLooseLayout(t *testing.T) {
	dir := t.TempDir()
	for _, n := range []string{"9ba626afa44a3aa3", "9ba626afa44a3aa3.stream", "contents.txt"} {
		if err := os.WriteFile(filepath.Join(dir, n), []byte("x"), 0666); err != nil {
			t.Fatal(err)
		}
	}
	if err := companionLooseLayout(dir); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"data/9ba626afa44a3aa3", "data/9ba626afa44a3aa3.stream", "data/game"} {
		if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(n))); err != nil {
			t.Error(err)
		}
	}
	// already laid out: left alone
	if err := companionLooseLayout(dir); err != nil {
		t.Fatal(err)
	}
}
