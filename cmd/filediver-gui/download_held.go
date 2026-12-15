// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package main

// FORK.md item 89: a lean download (BuildArchiver, or Tools > Cut content
// downloads) holds every table of contents of its build but only the chunks
// of the files it fetched, so the browser lists the whole build. For such a
// build Filediver finds the files whose every part is in the download folder
// and, by default, lists only those ("Only what this download holds").

import (
	"fmt"

	"github.com/AllenDang/cimgui-go/imgui"
	"github.com/xypwn/filediver/buildarchive"
	fnt "github.com/xypwn/filediver/cmd/filediver-gui/fonts"
	"github.com/xypwn/filediver/stingray"
)

// heldFiles lists the files of a lean build whose every part is in the
// store, or nil when the build is not a lean download.
func heldFiles(dd *stingray.DataDir, b *buildarchive.Build) map[stingray.FileID]bool {
	if dd == nil || b == nil || !b.IsLean() {
		return nil
	}
	have, err := b.Store().StoredChunks()
	if err != nil {
		return nil
	}
	held := map[stingray.FileID]bool{}
	for id, infos := range dd.Files {
		if len(infos) == 0 {
			continue
		}
		ok := true
		for t := stingray.DataMain; ok && t < stingray.NumDataType; t++ {
			ranges, err := dd.RawRanges(infos[0], t)
			if err != nil {
				ok = false
				break
			}
			for _, r := range ranges {
				if !b.Holds(have, "data/"+r.File, r.Offset, r.Size) {
					ok = false
					break
				}
			}
		}
		if ok {
			held[id] = true
		}
	}
	return held
}

// drawHeldToggle draws the browser's "Only what this download holds" box
// when the opened build is a lean download.
func (a *guiApp) drawHeldToggle() {
	gd := a.gameData
	if gd == nil || gd.Held == nil {
		return
	}
	label := fmt.Sprintf("%v Only what this download holds (%v of %v files)##held", fnt.I.Download, len(gd.Held), len(gd.DataDir.Files))
	if imgui.Checkbox(label, &gd.OnlyHeld) {
		gd.UpdateSearchQuery(a.gameFileSearchQuery, a.selectedGameFileTypes, a.selectedArchives)
		a.allSelectedForExport = a.calcAllSelectedForExport()
		a.scrollToSelectedFile = true
	}
	imgui.SetItemTooltip("This build is a lean download: the folder holds every table of contents of the build,\n" +
		"but only the files that were downloaded (and what they use). Untick to list the whole build;\n" +
		"files that were not downloaded can't be opened.")
}
