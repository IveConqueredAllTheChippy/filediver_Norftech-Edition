// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package config

import (
	"encoding/binary"
	"testing"
)

// build writes a small tree: {"a": 1, "b": [1.5, 2.5], "c": {"d": "x", "e": true}}
func build() []byte {
	b := make([]byte, 160)
	str := func(off int, s string) { copy(b[off:], s) }
	put := func(off int, v ...uint32) {
		for i, x := range v {
			binary.LittleEndian.PutUint32(b[off+4*i:], x)
		}
	}
	put(0, TypeObject, 8)
	put(8, 3, 100, TypeInt, 1, 104, TypeArray, 48, 108, TypeObject, 64)
	put(48, TypeFloat, 2, 0x3fc00000, 0x40200000)
	put(64, 2, 112, TypeString, 116, 120, TypeBool, 1)
	str(100, "a")
	str(104, "b")
	str(108, "c")
	str(112, "d")
	str(116, "x")
	str(120, "e")
	return b
}

func TestDecode(t *testing.T) {
	v, err := Decode(build())
	if err != nil {
		t.Fatal(err)
	}
	got, err := Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"a":1,"b":[1.5,2.5],"c":{"d":"x","e":true}}`
	if string(got) != want {
		t.Fatalf("got %s want %s", got, want)
	}
}

func TestDecodeBad(t *testing.T) {
	b := build()
	binary.LittleEndian.PutUint32(b[8+4:], 5000) // key offset past the end
	if _, err := Decode(b); err == nil {
		t.Fatal("no error for a bad key offset")
	}
	loop := make([]byte, 16)
	binary.LittleEndian.PutUint32(loop, TypeArray)
	binary.LittleEndian.PutUint32(loop[4:], 8)
	binary.LittleEndian.PutUint32(loop[8:], TypeArray) // element type array
	binary.LittleEndian.PutUint32(loop[12:], 0)
	if _, err := Decode(loop); err != nil {
		t.Fatal(err)
	}
	if _, err := Decode([]byte{1, 2}); err == nil {
		t.Fatal("no error for 2 bytes")
	}
}
