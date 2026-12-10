// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xypwn/filediver/nameguess"
)

// A unit whose bones are named except foot_r: the thin mode finds it from foot_l in the same file.
func TestThinContext(t *testing.T) {
	dir := t.TempDir()
	data := filepath.Join(dir, "data")
	os.MkdirAll(data, 0777)
	thin := func(s string) uint64 { return murmur([]byte(s)) >> 32 }
	unit := murmur([]byte("content/fac_test/robot/robot"))
	os.WriteFile(filepath.Join(data, "known-names.txt"), []byte("content/fac_test/robot/robot\n"), 0666)
	os.WriteFile(filepath.Join(data, "files-by-archive.txt"), []byte("A 0000000000000001\n"+hex16(unit)+" "+hex16(murmur([]byte("unit")))+"\n"), 0666)
	os.WriteFile(filepath.Join(data, "table-strings.txt"), []byte("#\n"), 0666)
	os.WriteFile(filepath.Join(data, "thin-known.txt"), []byte("hand_l\nhand_r\nfoot_l\nroot\n"), 0666)
	var refs strings.Builder
	for _, b := range []string{"hand_l", "hand_r", "foot_l", "root", "foot_r"} {
		refs.WriteString(hex16(unit) + " bone " + hex8(thin(b)) + "\n")
	}
	os.WriteFile(filepath.Join(data, "thin-refs.txt"), []byte(refs.String()), 0666)
	j := &nameguess.Job{Version: 1, Mode: nameguess.ModeThin, Effort: nameguess.EffortQuick, Focus: nameguess.FocusAll, Duty: 100}
	nameguess.SaveJob(dir, j)
	os.WriteFile(filepath.Join(dir, "job-progress.json"), []byte(`{"Stage":0,"Prepared":true}`), 0666)
	if err := runJob(t.Context(), dir, &options{cpu: true, threads: 2}); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(dir, "found-thin.tsv"))
	if !strings.Contains(string(b), "B\t"+hex8(thin("foot_r"))+"\tfoot_r\t") {
		t.Fatalf("foot_r not found as tier B:\n%s", b)
	}
	if n := nameguess.ReadLines(filepath.Join(dir, "found-thin-names.txt")); len(n) != 1 || n[0] != "foot_r" {
		t.Fatalf("found-thin-names.txt: %q", n)
	}
}

func hex16(h uint64) string { return itoaHex(h, 16) }
func hex8(h uint64) string  { return itoaHex(h, 8) }
func itoaHex(h uint64, n int) string {
	const d = "0123456789abcdef"
	b := make([]byte, n)
	for i := n - 1; i >= 0; i-- {
		b[i] = d[h&15]
		h >>= 4
	}
	return string(b)
}
