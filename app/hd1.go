// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package app

// Support for the first Helldivers game: finding its folder and opening its data.
// The files themselves are read by package stingray (hd1_edition.go) and
// turned into Helldivers 2's layouts by package stingray/hd1.

import (
	"cmp"
	"os"
	"path/filepath"
	"slices"

	"github.com/xypwn/filediver/hashes"
	"github.com/xypwn/filediver/steampath"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/hd1" // also converts the files DataDir reads
	stingray_strings "github.com/xypwn/filediver/stingray/strings"
	"github.com/xypwn/filediver/stingray/timpani"
)

// hd1DataFolder is what the first game calls its data folder.
const hd1DataFolder = "contents"

// DetectHD1GameDir returns the folder of the first Helldivers game (app ID 394510), or
// an error that says where it was looked for. otherGameDir may be the folder of another
// Steam game: the folder next to it is tried first.
func DetectHD1GameDir(otherGameDir string) (string, error) {
	var common []string
	if filepath.IsAbs(otherGameDir) {
		common = append(common, filepath.Dir(filepath.Clean(otherGameDir)))
	}
	return steampath.FindApp("394510", "Helldivers", verifyHD1GameDir, common...)
}

func verifyHD1GameDir(dir string) error {
	if gameDataFolderName(dir) != hd1DataFolder {
		return os.ErrNotExist
	}
	return VerifyGameDir(dir)
}

// gameDataFolderName is the name of the data folder in a game folder:
// "data", or "contents" for the first Helldivers game.
func gameDataFolderName(gameDir string) string {
	if _, err := os.Stat(filepath.Join(gameDir, "data")); err == nil {
		return "data"
	}
	if info, err := os.Stat(filepath.Join(gameDir, hd1DataFolder)); err == nil && info.IsDir() {
		return hd1DataFolder
	}
	return "data"
}

// openHD1GameData is the part of openGameData for the first game, which has
// none of Helldivers 2's tables (planets, entities and so on).
func openHD1GameData(dataDir *stingray.DataDir, hashStrings, thinhashes []string, language stingray.ThinHash, cache CacheData) *App {
	a := &App{
		Hashes:          make(map[stingray.Hash]string),
		ThinHashes:      make(map[stingray.ThinHash]string),
		ArmorSetsSource: "none (Helldivers 1)",
		EntitySource:    "none (Helldivers 1)",
		AssetOverrides:  new(map[stingray.FileID]stingray.FileID),
		DataDir:         dataDir,
		Language:        language,
		LanguageMap:     stingray_strings.LoadLanguageMap(dataDir, language),
	}
	for _, list := range [][]string{hashStrings, hashes.ParseHashes(hashes.HD1Names)} {
		for _, s := range list {
			a.Hashes[stingray.Sum(s)] = s
		}
	}
	for _, list := range [][]string{thinhashes, hashes.ParseHashes(hashes.HD1ThinNames)} {
		for _, s := range list {
			a.ThinHashes[stingray.Sum(s).Thin()] = s
		}
	}
	nameHD1Parts(dataDir, a.Hashes, a.ThinHashes)
	nameHD1Sounds(dataDir, a.Hashes, a.ThinHashes)
	a.loadHD1Kits()
	switch {
	case cache.Valid:
		a.Metadata = cache.Metadata
	case !Load.Quick:
		a.Metadata = getFileMetadata(dataDir)
	}
	return a
}

// nameHD1Parts names the files Filediver makes up for parts of a game file:
// the materials for each slot of a unit, and variants (languages and others).
func nameHD1Parts(dataDir *stingray.DataDir, names map[stingray.Hash]string, thinNames map[stingray.ThinHash]string) {
	for id, part := range dataDir.HD1Parts {
		name, ok := names[part.File]
		if !ok {
			name = part.File.String()
		}
		if part.Index > 0 {
			slot, ok := thinNames[part.Slot]
			if !ok {
				slot = part.Slot.String()
			}
			name += "#" + slot
		}
		if part.Properties != 0 {
			name += "#" + hd1.PropertiesName(part.Properties)
		}
		names[id.Name] = name
	}
}

// nameHD1Sounds labels the sounds in the sound banks after an event that plays
// them, as the names of the sounds themselves aren't known.
func nameHD1Sounds(dataDir *stingray.DataDir, names map[stingray.Hash]string, thinNames map[stingray.ThinHash]string) {
	for id := range dataDir.Files {
		if id.Type != stingray.Sum("timpani_master") {
			continue
		}
		b, err := dataDir.Read(id, stingray.DataMain)
		if err != nil {
			continue
		}
		events, err := timpani.LoadEvents(b)
		if err != nil {
			continue
		}
		// The event with the fewest sounds describes a sound best.
		slices.SortStableFunc(events, func(a, b timpani.Event) int {
			return cmp.Compare(len(a.Sounds), len(b.Sounds))
		})
		for _, event := range events {
			eventName, ok := thinNames[event.Name]
			if !ok {
				continue
			}
			for _, sound := range event.Sounds {
				if _, ok := names[sound]; !ok {
					names[sound] = eventName + "#" + sound.String()
				}
			}
		}
	}
}
