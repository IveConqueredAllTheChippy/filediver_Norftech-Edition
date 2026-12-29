// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package level

import (
	"encoding/binary"
	"fmt"
	"io"

	"github.com/xypwn/filediver/stingray"
)

// Layer is one row of a level's layer table (fork, FORK.md 150). The engine spawns only the
// layer "Default" when it loads a level; the map generator then adds the layers whose tags
// fit the planet's biome, the enemy and the difficulty. The names key the level's
// HashIndexRange lists, which say which units, prefabs, plants and particles a layer holds.
type Layer struct {
	Name      stingray.ThinHash
	UnitCount uint32
	UnitStart uint32
	Flags     uint32 // 0xC0000000 on "Background", else 0
	Tags      []stingray.ThinHash
}

// maxLayerTags is how many tags a layer has room for.
const maxLayerTags = 32

// maxLayers is a sanity limit, as for the HashIndexRange lists.
const maxLayers = 512

var (
	// LayerDefault is the layer the engine spawns when it loads a level.
	LayerDefault = stingray.Sum("Default").Thin()
	// LayerBackground holds the level's background units.
	LayerBackground = stingray.Sum("Background").Thin()
)

// HasTag says whether the layer has the tag.
func (l *Layer) HasTag(tag stingray.ThinHash) bool {
	for _, t := range l.Tags {
		if t == tag {
			return true
		}
	}
	return false
}

// readLayers reads the layer table at offset (0: none): the count, then a column each of
// names, unit counts, first units and flags, then 32 tags per layer, zero padded.
func readLayers(r io.ReadSeeker, offset uint32) ([]Layer, error) {
	if offset == 0 {
		return nil, nil
	}
	if _, err := r.Seek(int64(offset), io.SeekStart); err != nil {
		return nil, fmt.Errorf("seek layer table: %v", err)
	}
	var count uint32
	if err := binary.Read(r, binary.LittleEndian, &count); err != nil {
		return nil, fmt.Errorf("read layer count: %v", err)
	}
	if count > maxLayers {
		return nil, fmt.Errorf("layer count too big: %v", count)
	}
	columns := make([]uint32, 4*count)
	if err := binary.Read(r, binary.LittleEndian, columns); err != nil {
		return nil, fmt.Errorf("read layers: %v", err)
	}
	tags := make([]stingray.ThinHash, maxLayerTags*count)
	if err := binary.Read(r, binary.LittleEndian, tags); err != nil {
		return nil, fmt.Errorf("read layer tags: %v", err)
	}
	layers := make([]Layer, count)
	for i := range layers {
		n := int(count)
		layers[i] = Layer{
			Name:      stingray.ThinHash{Value: columns[i]},
			UnitCount: columns[n+i],
			UnitStart: columns[2*n+i],
			Flags:     columns[3*n+i],
		}
		for _, t := range tags[maxLayerTags*i : maxLayerTags*(i+1)] {
			if t.Value != 0 {
				layers[i].Tags = append(layers[i].Tags, t)
			}
		}
	}
	return layers, nil
}
