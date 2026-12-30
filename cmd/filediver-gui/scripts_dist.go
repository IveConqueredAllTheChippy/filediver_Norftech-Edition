// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package main

import (
	"runtime"

	"github.com/xypwn/filediver/cmd/filediver-gui/github"
)

// scriptsDistVersion is the fork's release with the newest Blender exporter (ScriptsDist).
// Raise it only when something under scripts/ changed that .blend exports need: it is a
// download of some 400 MB. Upstream's own can't read levels, FORK.md 261.
const scriptsDistVersion = "v0.7.74-hd2tools.43"

func scriptsDistAsset() github.ReleaseAsset {
	asset := github.ReleaseAsset{
		Repository: github.Repository{User: "IveConqueredAllTheChippy", Repo: "filediver_Norftech-Edition"},
		Filename:   "scripts-dist-windows.zip",
	}
	if runtime.GOOS != "windows" {
		asset.Filename = "scripts-dist-linux.tar.xz"
	}
	return asset
}
