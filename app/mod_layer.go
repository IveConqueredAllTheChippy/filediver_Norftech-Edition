// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package app

// FORK.md 290: somebody's mod laid over the game's files, so its models and
// textures can be looked at and exported like the game's own.

import (
	"fmt"
	"maps"
	"os"

	"github.com/xypwn/filediver/modkit"
	"github.com/xypwn/filediver/stingray"
)

type modLayer struct{ v *modkit.View }

func (l modLayer) LayerFiles() map[stingray.FileID][stingray.NumDataType]uint32 {
	out := map[stingray.FileID][stingray.NumDataType]uint32{}
	for _, id := range l.v.IDs() {
		e, _ := l.v.Entry(id)
		out[id] = e.Sizes
	}
	return out
}

func (l modLayer) ReadLayer(id stingray.FileID, typ stingray.DataType) ([]byte, error) {
	return l.v.ReadPart(id, typ)
}

// LayMod lays a mod, with its options chosen, over the game's files. The
// files are listed under an archive of their own, which is returned. Nothing
// of the mod gets into the caches of the build: call it after the game data
// was opened.
func (a *App) LayMod(v *modkit.View) (stingray.Hash, error) {
	if a.DataDir.IsHD1 {
		return stingray.Hash{}, fmt.Errorf("mods can only be shown in the files of Helldivers 2")
	}
	key := fmt.Sprintf("mod|%v|%v", v.Mod.Path, v.Picks)
	if fi, err := os.Stat(v.Mod.Path); err == nil {
		key += fmt.Sprintf("|%d|%d", fi.Size(), fi.ModTime().UnixNano())
	}
	as := stingray.Sum(key)
	a.DataDir = a.DataDir.WithLayer(modLayer{v}, as)
	a.Hashes = maps.Clone(a.Hashes)
	a.Hashes[as] = "mod: " + v.Mod.Name

	// what the filters and the metadata window know of the changed files
	changed := *a.DataDir
	changed.Files = map[stingray.FileID][]stingray.FileInfo{}
	for _, id := range a.DataDir.Archives[as] {
		changed.Files[id] = a.DataDir.Files[id]
	}
	a.Metadata = maps.Clone(a.Metadata)
	if a.Metadata == nil {
		a.Metadata = map[stingray.FileID]FileMetadata{}
	}
	for id := range changed.Files {
		delete(a.Metadata, id)
	}
	maps.Copy(a.Metadata, getFileMetadata(&changed))
	return as, nil
}
