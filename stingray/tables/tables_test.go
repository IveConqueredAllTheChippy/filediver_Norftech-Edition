// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package tables

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xypwn/filediver/stingray"
)

var plain = Names{
	Hash: func(h stingray.Hash) string { return fmt.Sprintf("%x", h.Value) },
	Thin: func(h stingray.ThinHash) string { return fmt.Sprintf("%x", h.Value) },
}

func u32s(vs ...uint32) (b []byte) {
	for _, v := range vs {
		b = binary.LittleEndian.AppendUint32(b, v)
	}
	return b
}

func tsv(t *testing.T, typ string, main []byte) string {
	t.Helper()
	ts, err := Read(typ, main, plain)
	if err != nil {
		t.Fatal(typ, err)
	}
	var b bytes.Buffer
	for _, x := range ts {
		fmt.Fprintln(&b, "#", x.Name)
		if err := x.WriteTSV(&b); err != nil {
			t.Fatal(err)
		}
	}
	return b.String()
}

func fixtures() map[string][]byte {
	errs := append(u32s(12), "Access\tno.\x00\x00"...)
	errs = append(errs[:4], append([]byte("Bad\tkey\x00Two\x00"), u32s(2, 0x80070005, 0, 7, 8)...)...)
	level := u32s(7, 2)
	for i := range uint32(2) {
		level = append(level, u32s(i, 0, 0x11, 0x22, 5, 0x33, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0)...)
	}
	slot := func(n int, name, first, count, pf, pc uint32) []byte {
		w := make([]uint32, n)
		w[8], w[10], w[11] = name, first, count
		if n == 16 {
			w[14], w[15] = pf, pc
		}
		return u32s(w...)
	}
	level = append(level, u32s(2)...)
	level = append(level, make([]byte, 64)...)
	level = append(level, slot(16, 0xaa, 0, 1, 0, 1)...)
	level = append(level, u32s(1)...)
	level = append(level, slot(14, 0xbb, 1, 1, 0, 0)...)
	level = append(level, u32s(1, 0, 0, 0, 0, 0, 1, 0xbb, 0)...)
	wp := u32s(1, 42, 0x3f800000, 0, 0x811c9dc5, 1, 43)
	for range 11 {
		wp = append(wp, u32s(0xffffffff)...)
	}
	return map[string][]byte{"errors": errs, "geleta": level, "wwise_properties": append(wp, 0, 0, 0, 0),
		"sounds": u32s(2, 1, 2, 0, 0, 1, 2, 1), "animations": u32s(2, 9, 0, 8, 1, 2, 9, 8)}
}

func TestTables(t *testing.T) {
	f := fixtures()
	for _, c := range []struct{ typ, key, want string }{
		{"hash_lookup", "errors", "0x80070005\t-2147024891\tBad key"},
		{"hash_lookup", "sounds", "name\twwise id\twwise id (hex)\n1\t2\t00000002\n"},
		{"hash_lookup", "animations", "0\t9\n1\t8\n"},
		{"geleta", "geleta", "bb\tprefab\t1\t0x0\t11\t22\t5\t33"},
		{"geleta", "geleta", "aa\tbb\n"},
		{"wwise_properties", "wwise_properties", "42\t0000002a\t1\t0\t\t0x1\t43"},
	} {
		if got := tsv(t, c.typ, f[c.key]); !strings.Contains(got, c.want) {
			t.Errorf("%v: missing %q in\n%v", c.key, c.want, got)
		}
	}
}

// Broken files must give an error or a table, never a panic.
func TestBroken(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	for _, b := range fixtures() {
		for range 3000 {
			c := append([]byte(nil), b[:rng.Intn(len(b)+1)]...)
			for range rng.Intn(4) {
				if len(c) > 0 {
					c[rng.Intn(len(c))] = byte(rng.Intn(256))
				}
			}
			for _, typ := range Types() {
				ts, err := Read(typ, c, plain)
				if err != nil {
					continue
				}
				for _, x := range ts {
					for i := range x.N {
						if len(x.Row(i)) != len(x.Columns) {
							t.Fatal(typ, "row width")
						}
					}
				}
			}
		}
	}
}

// TestGameFiles reads TABLES_TEST_DIR/<type name>/* (own files, never in the repository).
func TestGameFiles(t *testing.T) {
	dir := os.Getenv("TABLES_TEST_DIR")
	if dir == "" {
		t.Skip("TABLES_TEST_DIR not set")
	}
	names, thin := map[stingray.Hash]string{}, map[stingray.ThinHash]string{}
	for _, n := range []string{"hashes.txt", "cracked.txt", "thinhashes.txt"} {
		f, err := os.Open("../../hashes/" + n)
		if err != nil {
			t.Fatal(err)
		}
		for s := bufio.NewScanner(f); s.Scan(); {
			h := stingray.Sum(s.Text())
			names[h], thin[h.Thin()] = s.Text(), s.Text()
		}
		f.Close()
	}
	n := Names{func(h stingray.Hash) string {
		if s, ok := names[h]; ok {
			return s
		}
		return h.String()
	}, func(h stingray.ThinHash) string {
		if s, ok := thin[h]; ok {
			return s
		}
		return h.String()
	}, func(h stingray.Hash) bool { return names[h] != "" }}
	for _, typ := range Types() {
		files, _ := filepath.Glob(filepath.Join(dir, typ, "*"))
		for _, f := range files {
			b, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			ts, err := Read(typ, b, n)
			if err != nil {
				t.Error(typ, filepath.Base(f), err)
				continue
			}
			for _, x := range ts {
				var out bytes.Buffer
				if err := x.WriteTSV(&out); err != nil {
					t.Error(err)
				}
				lines := strings.Split(out.String(), "\n")
				t.Logf("%v %v %v: %v rows, %v bytes\n%v", typ, filepath.Base(f), x.Name, x.N, out.Len(), strings.Join(lines[:min(4, len(lines))], "\n"))
			}
		}
	}
}
