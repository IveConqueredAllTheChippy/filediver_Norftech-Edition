// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package havok

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func sect(tag string, leaf bool, body ...[]byte) []byte {
	b := append(make([]byte, 4), tag...)
	for _, x := range body {
		b = append(b, x...)
	}
	for len(b)%4 != 0 {
		b = append(b, 0)
	}
	h := uint32(len(b))
	if leaf {
		h |= 1 << 30
	}
	binary.BigEndian.PutUint32(b, h)
	return b
}

// testFile is a tagfile with one record {count int, values array of float, next pointer}.
func testFile() []byte {
	data := make([]byte, 48)
	le := binary.LittleEndian
	le.PutUint32(data, 0xfffffffe) // count = -2
	le.PutUint32(data[8:], 2)      // values -> item 2
	le.PutUint32(data[24:], 1)     // next -> itself
	le.PutUint32(data[32:], 0x3f800000)
	le.PutUint32(data[36:], 0x40200000)
	item := make([]byte, 36)
	le.PutUint32(item[12:], 3|0x10<<24)
	le.PutUint32(item[20:], 1)
	le.PutUint32(item[24:], 2|0x20<<24)
	le.PutUint32(item[28:], 32)
	le.PutUint32(item[32:], 2)
	pi := func(v uint32) []byte { // 3-byte form is enough here
		return []byte{0xc0 | byte(v>>16), byte(v >> 8), byte(v)}
	}
	j := func(parts ...[]byte) []byte { return bytes.Join(parts, nil) }
	tb := j(
		[]byte{1, 0, 0x09}, pi(0x8204), []byte{4, 4},
		[]byte{2, 0, 0x09}, pi(0x174605), []byte{4, 4},
		[]byte{3, 0, 0x29, 7, 32, 8, 3, 0, 0, 0, 1, 1, 0, 8, 4, 2, 0, 24, 5},
		[]byte{4, 0, 0x0b, 8, 2, 16, 8},
		[]byte{5, 0, 0x0b, 6, 3, 8, 8},
	)
	types := sect("TYPE", false,
		sect("TST1", true, []byte("int\x00float\x00Rec\x00Arr\x00Ptr\x00")),
		sect("TNA1", true, []byte{6, 0, 0, 1, 0, 2, 0, 3, 0, 4, 0}),
		sect("FST1", true, []byte("count\x00values\x00next\x00")),
		sect("TBDY", true, tb))
	return sect("TAG0", false, sect("SDKV", true, []byte("20190100")), sect("DATA", true, data), types,
		sect("INDX", false, sect("ITEM", true, item)))
}

func TestTagfile(t *testing.T) {
	b := append([]byte("pad!"), testFile()...)
	f, err := Open(b, 4)
	if err != nil {
		t.Fatal(err)
	}
	root, ok := f.Root()
	if !ok || f.SDK != "20190100" || f.TypeName(root.Type) != "Rec" {
		t.Fatalf("root %v sdk %q", root, f.SDK)
	}
	a, err := root.ArrayField("values")
	if err != nil || a.Count != 2 {
		t.Fatalf("values %+v %v", a, err)
	}
	if v, err := a.At(1).Floats(1); err != nil || v[0] != 2.5 {
		t.Fatalf("value %v %v", v, err)
	}
	var out bytes.Buffer
	if err := f.WriteJSON(&out); err != nil {
		t.Fatal(err)
	}
	var got struct {
		Objects map[string]struct {
			Class string
			Data  map[string]any
		}
	}
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatalf("%v in %s", err, out.Bytes())
	}
	d := got.Objects["#1"].Data
	if d["count"] != -2.0 || d["next"] != "#1" || len(d["values"].([]any)) != 2 {
		t.Fatalf("data %v", d)
	}
}

// Cutting or changing the file anywhere must give an error or a result, never a crash.
func TestBrokenTagfile(t *testing.T) {
	b := testFile()
	for i := range b {
		Open(b[:i], 0)
		for _, x := range []byte{0, 0x7f, 0xff} {
			c := bytes.Clone(b)
			c[i] = x
			if f, err := Open(c, 0); err == nil {
				f.WriteJSON(&bytes.Buffer{})
			}
		}
	}
}

// HAVOK_TEST_DIR names a folder of loose game files (ragdoll_profile, ik_skeleton, cloth...):
// every tagfile in them must read and give valid JSON without unreadable values.
func TestGameFiles(t *testing.T) {
	dir := os.Getenv("HAVOK_TEST_DIR")
	if dir == "" {
		t.Skip("HAVOK_TEST_DIR not set")
	}
	files, tags := 0, 0
	filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		files++
		for _, off := range Find(b) {
			f, err := Open(b, off)
			if err != nil {
				t.Errorf("%v @0x%x: %v", p, off, err)
				continue
			}
			var out bytes.Buffer
			if err := f.WriteJSON(&out); err != nil || !json.Valid(out.Bytes()) {
				t.Errorf("%v @0x%x: json %v", p, off, err)
			}
			if i := bytes.Index(out.Bytes(), []byte("unreadable: ")); i >= 0 {
				t.Errorf("%v @0x%x: %s", p, off, out.Bytes()[i:min(i+80, out.Len())])
			}
			tags++
		}
		return nil
	})
	t.Logf("%v files, %v tagfiles", files, tags)
}
