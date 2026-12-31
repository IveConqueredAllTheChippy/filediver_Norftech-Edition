// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package app

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/xypwn/filediver/stingray"
)

type testLayer map[stingray.FileID][stingray.NumDataType][]byte

func (l testLayer) LayerFiles() map[stingray.FileID][stingray.NumDataType]uint32 {
	out := map[stingray.FileID][stingray.NumDataType]uint32{}
	for id, parts := range l {
		var n [stingray.NumDataType]uint32
		for i, p := range parts {
			n[i] = uint32(len(p))
		}
		out[id] = n
	}
	return out
}

func (l testLayer) ReadLayer(id stingray.FileID, typ stingray.DataType) ([]byte, error) {
	return l[id][typ], nil
}

func TestWithLayer(t *testing.T) {
	r := require.New(t)
	typ := stingray.Sum("unit")
	game, both, fresh := stingray.NewFileID(stingray.Sum("a"), typ), stingray.NewFileID(stingray.Sum("b"), typ), stingray.NewFileID(stingray.Sum("c"), typ)
	ar, as := stingray.Sum("archive"), stingray.Sum("mod")
	info := stingray.FileInfo{ArchiveID: ar}
	info.Files[stingray.DataMain].Size = 5
	info.Files[stingray.DataStream].Size = 5
	d := &stingray.DataDir{
		Files:    map[stingray.FileID][]stingray.FileInfo{game: {info}, both: {info}},
		Archives: map[stingray.Hash][]stingray.FileID{ar: {game, both}},
	}
	l := d.WithLayer(testLayer{both: {[]byte("mod")}, fresh: {[]byte("new one")}}, as)

	b, err := l.Read(both, stingray.DataMain)
	r.NoError(err)
	r.Equal("mod", string(b))
	b, err = l.ReadAtMost(fresh, stingray.DataMain, 3)
	r.NoError(err)
	r.Equal("new", string(b))
	// the game's stream part must not show through: the mod's file has none
	_, err = l.Read(both, stingray.DataStream)
	r.ErrorIs(err, stingray.ErrFileDataTypeNotExist)

	r.True(l.InLayer(both))
	r.False(l.InLayer(game))
	r.False(d.InLayer(both))
	r.Len(l.Files[both], 2)
	r.Len(l.Archives[as], 2)
	r.Len(d.Files, 2, "the game's own list must stay as it was")
	r.Len(d.Files[both], 1)
	r.Len(d.Archives, 1)
}
