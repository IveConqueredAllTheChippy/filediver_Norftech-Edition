// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package material

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/xypwn/filediver/stingray"
)

// Where a material set keeps its entries: a count, then one entry per material. An entry is
// the material's name and the part of Header from BaseMaterial on. The textures and settings
// of all entries follow in the same order.
const (
	setCountOffset   = 0x28
	setEntriesOffset = 0x30
	setEntrySize     = 0x80
	setMaxEntries    = 1 << 16
)

// AllTextures lists the material's textures once each, for a set those of all its materials.
func (m *Material) AllTextures() []stingray.Hash {
	var l []stingray.Hash
	add := func(textures map[stingray.ThinHash]stingray.Hash) {
		for _, t := range textures {
			if t.Value != 0 && !slices.Contains(l, t) {
				l = append(l, t)
			}
		}
	}
	add(m.Textures)
	for i := range m.Set {
		add(m.Set[i].Textures)
	}
	slices.SortFunc(l, stingray.Hash.Cmp)
	return l
}

func loadSet(r io.ReadSeeker) (*Material, error) {
	size, err := r.Seek(0, io.SeekEnd)
	if err != nil {
		return nil, err
	}
	var version, count uint32
	for _, f := range []struct {
		at int64
		to *uint32
	}{{0, &version}, {setCountOffset, &count}} {
		if _, err := r.Seek(f.at, io.SeekStart); err != nil {
			return nil, err
		}
		if err := binary.Read(r, binary.LittleEndian, f.to); err != nil {
			return nil, err
		}
	}
	if count == 0 {
		return nil, errors.New("material set without materials")
	}
	if count > setMaxEntries || setEntriesOffset+int64(count)*setEntrySize > size {
		return nil, fmt.Errorf("material set: %d materials do not fit in %d bytes", count, size)
	}
	type entry struct {
		Name stingray.ThinHash
		_    uint32
		Body struct {
			BaseMaterial  stingray.Hash
			_             [32]uint8
			NumTextures   uint32
			_             [36]uint8
			NumSettings   uint32
			_             [12]uint8
			ValuesSize    uint32
			_             [4]uint8
			LibraryShader stingray.ThinHash
			_             [4]uint8
		}
		_ [8]uint8
	}
	if _, err := r.Seek(setEntriesOffset, io.SeekStart); err != nil {
		return nil, err
	}
	entries := make([]entry, count)
	if err := binary.Read(r, binary.LittleEndian, entries); err != nil {
		return nil, err
	}
	at := setEntriesOffset + int64(count)*setEntrySize
	set := make([]NamedMaterial, 0, count)
	for i, e := range entries {
		length := int64(e.Body.NumTextures)*12 + int64(e.Body.NumSettings)*0x14 + int64(e.Body.ValuesSize)
		if at+length > size {
			return nil, fmt.Errorf("material set: material %d ends past the file", i)
		}
		if _, err := r.Seek(at, io.SeekStart); err != nil {
			return nil, err
		}
		hdr := Header{
			Version:       version,
			BaseMaterial:  e.Body.BaseMaterial,
			NumTextures:   e.Body.NumTextures,
			NumSettings:   e.Body.NumSettings,
			LibraryShader: e.Body.LibraryShader,
		}
		m, err := hdr.loadBody(r)
		if err != nil {
			return nil, fmt.Errorf("material set: material %d: %w", i, err)
		}
		set = append(set, NamedMaterial{Name: e.Name, Material: *m})
		at += length
	}
	first := set[0].Material
	first.Set = set
	return &first, nil
}

const (
	groupCountOffset = 0x10
	groupListOffset  = 0x18
)

// ParseShaderLibraryGroup reads a shader_library_group: the names of its shader libraries.
func ParseShaderLibraryGroup(data []byte) ([]stingray.Hash, error) {
	if len(data) < groupListOffset {
		return nil, fmt.Errorf("shader library group: file too short (%d bytes)", len(data))
	}
	n := int64(binary.LittleEndian.Uint32(data[groupCountOffset:]))
	if groupListOffset+n*8 != int64(len(data)) {
		return nil, fmt.Errorf("shader library group: %d names do not match %d bytes", n, len(data))
	}
	names := make([]stingray.Hash, n)
	for i := range names {
		names[i].Value = binary.LittleEndian.Uint64(data[groupListOffset+i*8:])
	}
	return names, nil
}

// LibraryFile is the shader_library file that holds a library shader: the hash of the shader's
// name in lower case. The name is needed for that (materials store only its thin hash, in its
// own case); the libraries nobody has a name for yet are in a table. ok is false if both fail.
func LibraryFile(shader stingray.ThinHash, lookup func(stingray.ThinHash) string) (file stingray.Hash, ok bool) {
	if name := lookup(shader); stingray.Sum(name).Thin() == shader {
		return stingray.Sum(strings.ToLower(name)), true
	}
	v, ok := unnamedLibraries[shader.Value]
	return stingray.Hash{Value: v}, ok
}

// unnamedLibraries pairs shaders that materials use with their file, read from the libraries of
// the build of 2026-12-10.
var unnamedLibraries = map[uint32]uint64{
	0x5f8113d2: 0x2807be7ec0203571, 0x461b31ee: 0xfaaa3b4998e4407e, 0xc98621af: 0x78ec8af6fd315753,
	0x3d0236af: 0x4ba14a1f452655ec, 0x7b208e17: 0x1cdea7b9e4b6d6e7, 0x2f8c9177: 0x207ae5fd7318a4cd,
	0xdb8a0237: 0x52b006fba2a4b833, 0xc3189d77: 0x23b76bf8a5b2cd6b, 0xb9503bd3: 0xe30a8b00d9db831d,
	0x8f325626: 0xc09eff0b6be25e4d, 0x89598a26: 0x5e7cf494fb212e63, 0x74514f97: 0xcb32074b93c26027,
	0x5ab62e59: 0xe607840f65b977db, 0x265988f9: 0x7698ab39f8d94dcc, 0x1cae5cee: 0x741d0ef180c9f611,
}
