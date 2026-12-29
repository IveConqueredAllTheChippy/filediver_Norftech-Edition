// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package previews

import (
	"encoding/binary"
	"errors"
	"testing"

	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/unit/material"
)

// A material's shaders are its own, a parent's or a library's; parents in a circle must end.
func TestFindShaders(t *testing.T) {
	mat := func(parent uint64, library uint32) []byte {
		b := make([]byte, 0x88)
		binary.LittleEndian.PutUint32(b[4:], material.KindMaterial)
		binary.LittleEndian.PutUint64(b[0x18:], parent)
		binary.LittleEndian.PutUint32(b[0x80:], library)
		return b
	}
	typ := stingray.Sum("material")
	id := func(n uint64) stingray.FileID { return stingray.NewFileID(stingray.Hash{Value: n}, typ) }
	lib := stingray.NewFileID(stingray.Sum("gui:diffuse_map"), stingray.Sum("shader_library"))
	name := func(h stingray.ThinHash) string {
		if h == stingray.Sum("gui:DIFFUSE_MAP").Thin() {
			return "gui:DIFFUSE_MAP"
		}
		return h.String()
	}
	type part struct {
		id  stingray.FileID
		typ stingray.DataType
	}
	files := map[part][]byte{
		{id(2), stingray.DataMain}: mat(3, 0),
		{id(3), stingray.DataMain}: mat(0, 0),
		{id(3), stingray.DataGPU}:  []byte("own"),
		{id(5), stingray.DataMain}: mat(5, 0),
		{lib, stingray.DataGPU}:    []byte("library"),
	}
	get := func(id stingray.FileID, typ stingray.DataType) ([]byte, bool, error) {
		b, ok := files[part{id, typ}]
		return b, ok, nil
	}
	from, gpu, err := findShaders(id(1), &material.Material{BaseMaterial: stingray.Hash{Value: 2}}, get, name)
	if err != nil || from != id(3) || string(gpu) != "own" {
		t.Fatalf("parent: %v %q %v", from, gpu, err)
	}
	from, gpu, err = findShaders(id(1), &material.Material{LibraryShader: stingray.Sum("gui:DIFFUSE_MAP").Thin()}, get, name)
	if err != nil || from != lib || string(gpu) != "library" {
		t.Fatalf("library: %v %q %v", from, gpu, err)
	}
	for _, parent := range []uint64{4, 5} { // missing, and its own parent
		if _, _, err = findShaders(id(1), &material.Material{BaseMaterial: stingray.Hash{Value: parent}}, get, name); !errors.Is(err, errNoShaders) {
			t.Fatalf("parent %d: %v", parent, err)
		}
	}
}
