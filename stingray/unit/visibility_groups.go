// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package unit

import (
	"encoding/binary"
	"fmt"
	"github.com/xypwn/filediver/stingray/damaged"
	"io"

	"github.com/xypwn/filediver/stingray"
)

// VisibilityGroup is a named set of a unit's meshes that the game shows and hides together,
// such as "whole" and "destroyed" on things that break (fork, FORK.md 151).
type VisibilityGroup struct {
	Name   stingray.ThinHash
	Meshes []uint32 // indexes into Info.MeshInfos
}

// maxVisibilityGroups is a sanity limit.
const maxVisibilityGroups = 4096

// readVisibilityGroups reads the unit's visibility groups: a count, the names, an
// {offset, count} pair per group, and the lists of mesh indexes the pairs point at. The
// offsets count from the start of the block.
func readVisibilityGroups(r io.ReadSeeker, offset uint32, numMeshes int) ([]VisibilityGroup, error) {
	if offset == 0 {
		return nil, nil
	}
	if _, err := r.Seek(int64(offset), io.SeekStart); err != nil {
		return nil, fmt.Errorf("seek visibility groups: %w", err)
	}
	var count uint32
	if err := binary.Read(r, binary.LittleEndian, &count); err != nil {
		return nil, fmt.Errorf("read visibility group count: %w", err)
	}
	if count > maxVisibilityGroups {
		return nil, fmt.Errorf("visibility group count too big: %v", count)
	}
	names := damaged.Make[stingray.ThinHash](r, count)
	if err := binary.Read(r, binary.LittleEndian, names); err != nil {
		return nil, fmt.Errorf("read visibility group names: %w", err)
	}
	ranges := damaged.Make[struct{ Offset, Count uint32 }](r, count)
	if err := binary.Read(r, binary.LittleEndian, ranges); err != nil {
		return nil, fmt.Errorf("read visibility groups: %w", err)
	}
	groups := damaged.Make[VisibilityGroup](r, count)
	for i, rg := range ranges {
		if int(rg.Count) > numMeshes {
			return nil, fmt.Errorf("visibility group %v lists %v meshes, the unit has %v", names[i], rg.Count, numMeshes)
		}
		groups[i] = VisibilityGroup{Name: names[i], Meshes: damaged.Make[uint32](r, rg.Count)}
		if _, err := r.Seek(int64(offset)+int64(rg.Offset), io.SeekStart); err != nil {
			return nil, fmt.Errorf("seek visibility group %v: %w", names[i], err)
		}
		if err := binary.Read(r, binary.LittleEndian, groups[i].Meshes); err != nil {
			return nil, fmt.Errorf("read visibility group %v: %w", names[i], err)
		}
		for _, m := range groups[i].Meshes {
			if int(m) >= numMeshes {
				return nil, fmt.Errorf("visibility group %v lists mesh %v, the unit has %v", names[i], m, numMeshes)
			}
		}
	}
	return groups, nil
}

// readHiddenAtSpawn reads the bits that follow the mesh count: one per mesh, lowest first,
// set for the meshes that are hidden when the unit spawns. It returns nil if none is set.
func readHiddenAtSpawn(r io.Reader, count int) ([]bool, error) {
	words := make([]uint32, (count+31)/32)
	if err := binary.Read(r, binary.LittleEndian, words); err != nil {
		return nil, fmt.Errorf("read hidden meshes: %w", err)
	}
	var hidden []bool
	for i := range count {
		if words[i/32]>>(i%32)&1 != 0 {
			if hidden == nil {
				hidden = damaged.Make[bool](r, count)
			}
			hidden[i] = true
		}
	}
	return hidden, nil
}
