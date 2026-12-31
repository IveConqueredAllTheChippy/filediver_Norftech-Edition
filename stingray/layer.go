// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package stingray

import (
	"maps"
	"slices"
)

// Layer holds files that lie over those of a [DataDir]: a mod (FORK.md 290).
type Layer interface {
	// LayerFiles gives the files and the sizes of their parts.
	LayerFiles() map[FileID][NumDataType]uint32
	// ReadLayer reads one part of a file. It may be called from many
	// goroutines at once.
	ReadLayer(id FileID, typ DataType) ([]byte, error)
}

// WithLayer returns a copy of d in which the files of l replace those of the
// game, and new ones are added. d itself is not changed. as is the archive the
// files are listed under; it has to be another one for every other layer,
// because indexes that are kept on disk tell game data apart by it.
func (d *DataDir) WithLayer(l Layer, as Hash) *DataDir {
	c := *d
	c.layer, c.layerID = l, as
	c.Files, c.Archives = maps.Clone(d.Files), maps.Clone(d.Archives)
	files := l.LayerFiles()
	ids := make([]FileID, 0, len(files))
	for id, sizes := range files {
		info := FileInfo{ArchiveID: as}
		for typ, n := range sizes {
			info.Files[typ].Size = n
		}
		c.Files[id] = slices.Insert(slices.Clone(d.Files[id]), 0, info)
		ids = append(ids, id)
	}
	slices.SortFunc(ids, FileID.Cmp)
	c.Archives[as] = ids
	return &c
}

// InLayer reports whether a file comes from the layer.
func (d *DataDir) InLayer(id FileID) bool {
	infos := d.Files[id]
	return d.layer != nil && len(infos) > 0 && infos[0].ArchiveID == d.layerID
}
