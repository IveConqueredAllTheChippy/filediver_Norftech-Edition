// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

// Command hd2stats is Game Stats on its own: the stats of Helldivers 2's stratagems,
// weapons, armour, enemies and videos for every archived build, with patch-to-patch
// changes, history of each stat and patch notes export. It is filediver's Game Stats
// window in a window of its own (both share cmd/internal/statsview).
//
// The stats of past builds are bundled as plain text (package gamestats), so nothing
// but this program is needed to browse them. A build newer than the bundle can be read
// from the game folder with the user's own table key file; the key is never copied,
// only its path is remembered.
package main

import (
	"os"

	"github.com/xypwn/filediver/cmd/hd2stats/statsapp"
)

// The .syso file (exe icon and version info) is made from winres/ and statsapp/icon/:
//go:generate go tool go-winres make --in winres/winres.json --arch amd64

// version is set at build time (-ldflags "-X main.version=v1.0.0").
var version string

func main() {
	statsapp.Run(statsapp.Info{
		Version:   version,
		SourceURL: "https://github.com/IveConqueredAllTheChippy/filediver_Norftech-Edition",
	}, os.Args[1:])
}
