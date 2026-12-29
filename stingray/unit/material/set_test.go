// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package material

import (
	"bytes"
	"encoding/binary"
	"testing"

	"github.com/xypwn/filediver/stingray"
)

// setFile builds a material set: one entry with a texture and a library shader, one with a value.
func setFile() []byte {
	b := make([]byte, setEntriesOffset+2*setEntrySize)
	le := binary.LittleEndian
	le.PutUint32(b, 290)
	le.PutUint32(b[setCountOffset:], 2)
	entry := func(i int, name, textures, settings, values, shader uint32) {
		e := b[setEntriesOffset+i*setEntrySize:]
		le.PutUint32(e, name)
		le.PutUint64(e[0x08:], uint64(0x100+i))
		le.PutUint32(e[0x30:], textures)
		le.PutUint32(e[0x58:], settings)
		le.PutUint32(e[0x68:], values)
		le.PutUint32(e[0x70:], shader)
	}
	entry(0, 11, 1, 0, 0, 77)
	entry(1, 22, 0, 1, 8, 0)
	b = le.AppendUint32(b, 5)
	b = le.AppendUint64(b, 0xabc)
	for _, v := range []uint32{uint32(SettingTypeVector2), 0, 6, 0, 0} {
		b = le.AppendUint32(b, v)
	}
	b, _ = binary.Append(b, le, []float32{1, 2})
	return b
}

func TestMaterialSet(t *testing.T) {
	m, err := LoadMain(bytes.NewReader(setFile()))
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Set) != 2 || m.Version != 290 {
		t.Fatalf("%d materials, version %d", len(m.Set), m.Version)
	}
	a, b := m.Set[0], m.Set[1]
	if a.Name.Value != 11 || a.LibraryShader.Value != 77 || a.BaseMaterial.Value != 0x100 ||
		a.Textures[stingray.ThinHash{Value: 5}].Value != 0xabc {
		t.Fatalf("first: %+v", a)
	}
	if v := b.Settings[stingray.ThinHash{Value: 6}]; b.Name.Value != 22 || len(v) != 2 || v[1] != 2 {
		t.Fatalf("second: %+v", b)
	}
	if m.Textures[stingray.ThinHash{Value: 5}].Value != 0xabc {
		t.Fatal("the set shows its first material")
	}
}

func TestMaterialSetDamaged(t *testing.T) {
	good := setFile()
	for n := range good {
		if _, err := LoadMain(bytes.NewReader(good[:n])); err == nil {
			t.Fatalf("no error with only %d of %d bytes", n, len(good))
		}
	}
	bad := bytes.Clone(good)
	binary.LittleEndian.PutUint32(bad[setCountOffset:], 0xffffffff)
	if _, err := LoadMain(bytes.NewReader(bad)); err == nil {
		t.Fatal("no error with a huge count")
	}
}

func TestShaderLibraryGroup(t *testing.T) {
	b := make([]byte, groupListOffset)
	b[groupCountOffset] = 2
	b = binary.LittleEndian.AppendUint64(b, 7)
	b = binary.LittleEndian.AppendUint64(b, 9)
	l, err := ParseShaderLibraryGroup(b)
	if err != nil || len(l) != 2 || l[1].Value != 9 {
		t.Fatalf("%v, %v", l, err)
	}
	for n := range b {
		if _, err := ParseShaderLibraryGroup(b[:n]); err == nil {
			t.Fatalf("no error with only %d bytes", n)
		}
	}
}

func TestLibraryFile(t *testing.T) {
	names := func(h stingray.ThinHash) string {
		if h == stingray.Sum("gui:DIFFUSE_MAP").Thin() {
			return "gui:DIFFUSE_MAP"
		}
		return h.String()
	}
	if f, ok := LibraryFile(stingray.Sum("gui:DIFFUSE_MAP").Thin(), names); !ok || f != stingray.Sum("gui:diffuse_map") {
		t.Fatalf("named: %v %v", f, ok)
	}
	if f, ok := LibraryFile(stingray.ThinHash{Value: 0x5f8113d2}, names); !ok || f.Value != 0x2807be7ec0203571 {
		t.Fatalf("table: %v %v", f, ok)
	}
	if _, ok := LibraryFile(stingray.ThinHash{Value: 1}, names); ok {
		t.Fatal("unknown shader has a file")
	}
}
