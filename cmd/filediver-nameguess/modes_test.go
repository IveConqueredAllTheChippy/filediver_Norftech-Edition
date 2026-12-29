// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package main

import (
	"encoding/binary"
	"fmt"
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

// Wwise mode with the build's sound lookup: a name counts only when both of its hashes agree,
// ids that are in no bank (switches, states) are guessed too, and a known name that has an id
// by chance is not taken for its name.
func TestWwiseLookup(t *testing.T) {
	dir := t.TempDir()
	data := filepath.Join(dir, "data")
	os.MkdirAll(data, 0777)
	thin := func(s string) uint64 { return murmur([]byte(s)) >> 32 }
	bank := murmur([]byte("content/audio/wep_test"))
	write := func(name, text string) {
		if err := os.WriteFile(filepath.Join(data, name), []byte(text), 0666); err != nil {
			t.Fatal(err)
		}
	}
	write("known-names.txt", "content/audio/wep_test\n")
	write("files-by-archive.txt", "A 0000000000000001\n"+hex16(bank)+" "+hex16(murmur([]byte("wwise_bank")))+"\n")
	write("table-strings.txt", "#\n")
	write("thin-known.txt", "wep_rifle_fire\nwep_pistol_fire\nwep_pistol_reload\nimpostor\n")
	write("thin-refs.txt", "#\n")
	write("wwise-events.txt", fmt.Sprintf("%016x %d\n%016x %d\n%016x %d\n", bank, fnv1([]byte("wep_rifle_fire")),
		bank, fnv1([]byte("wep_rifle_reload")), bank, fnv1([]byte("wep_rifle_pistol"))))
	var lookup strings.Builder
	for _, s := range []string{"wep_rifle_fire", "wep_pistol_fire", "wep_pistol_reload", "wep_rifle_reload", "wep_pistol_rifle"} {
		fmt.Fprintf(&lookup, "%d %08x\n", fnv1([]byte(s)), thin(s))
	}
	// the lookup says these ids belong to other names
	fmt.Fprintf(&lookup, "%d %08x\n%d %08x\n", fnv1([]byte("wep_rifle_pistol")), thin("something_else"), fnv1([]byte("impostor")), thin("real_name"))
	write("wwise-lookup.txt", lookup.String())
	j := &nameguess.Job{Version: 1, Mode: nameguess.ModeWwise, Effort: nameguess.EffortQuick, Focus: nameguess.FocusAll, Duty: 100}
	nameguess.SaveJob(dir, j)
	os.WriteFile(filepath.Join(dir, "job-progress.json"), []byte(`{"Stage":0,"Prepared":true}`), 0666)
	if err := runJob(t.Context(), dir, &options{cpu: true, threads: 2}); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(dir, "found-thin.tsv"))
	for _, s := range []string{"wep_rifle_reload", "wep_pistol_rifle"} {
		if !strings.Contains(string(b), "A\t"+hex8(fnv1([]byte(s)))+"\t"+s+"\t") {
			t.Errorf("%s not found as tier A:\n%s", s, b)
		}
	}
	if strings.Contains(string(b), "wep_rifle_pistol") {
		t.Errorf("a name the lookup contradicts was listed:\n%s", b)
	}
	log, _ := os.ReadFile(filepath.Join(dir, "log.txt"))
	if len(log) > 0 && !strings.Contains(string(log), "3 of them known") {
		t.Errorf("impostor taken for a known name:\n%s", log)
	}
}

func TestParseSoundLookup(t *testing.T) {
	u := func(xs ...uint32) (b []byte) {
		for _, x := range xs {
			b = binary.LittleEndian.AppendUint32(b, x)
		}
		return b
	}
	// {key, id} slots, then {id, key} slots, with empty slots; 2023 has a third table after them
	good := u(3, 10, 100, 0, 0, 20, 200, 4, 0, 0, 200, 20, 100, 10, 0, 0, 1, 100, 5)
	m, err := parseSoundLookup(good)
	if err != nil || len(m) != 2 || m[100] != 10 || m[200] != 20 {
		t.Fatalf("%v, %v", m, err)
	}
	for _, bad := range [][]byte{nil, u(3, 10, 100), u(1, 10, 100, 1, 100, 11), u(0, 0), u(0xffffffff, 1, 2)} {
		if _, err := parseSoundLookup(bad); err == nil {
			t.Errorf("%x: no error", bad)
		}
	}
}
