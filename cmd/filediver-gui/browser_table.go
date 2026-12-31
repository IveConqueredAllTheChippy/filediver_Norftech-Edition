// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package main

// Browser list as an Excel-like table (fork item 53): more columns (sizes,
// archive, hash, ...), sort by any column, per-column filters. The column
// filters act on the Browser's results themselves (GameData.ColumnPass), so
// the folder tree, the Model Grid and "Select all for export" see the same
// files as the list.

import (
	"slices"
	"strconv"
	"strings"

	"github.com/AllenDang/cimgui-go/imgui"
	"github.com/xypwn/filediver/cmd/filediver-gui/imutils"
	"github.com/xypwn/filediver/stingray"
)

const (
	bcExport = iota
	bcName
	bcType
	bcSize
	bcExportSize
	bcArchive
	bcArchives
	bcHash
	bcArmor
	bcNamed
	bcMain
	bcStream
	bcGPU
)

var browserListCols = []listCol{
	bcExport:     {name: "##export", kind: colNone},
	bcName:       {name: "Name", kind: colText, width: 420, flags: imgui.TableColumnFlagsNoHide, tip: "File path (or name hash when no name is known)"},
	bcType:       {name: "Type", kind: colValues, width: 110},
	bcSize:       {name: "Size", kind: colBytes, width: 80, tip: "Game data size: main + stream + GPU parts"},
	bcExportSize: {name: "Export size", kind: colBytes, width: 90, tip: "Estimated size once exported with the current formats\n(~: this type has not been exported yet, so it is the game data size)"},
	bcArchive:    {name: "Archive", kind: colValues, width: 220, tip: "Archive the file is in (the first, when it is in several), with its armour set"},
	bcArchives:   {name: "Archives", kind: colNumber, width: 70, flags: imgui.TableColumnFlagsDefaultHide, tip: "Number of archives the file is in"},
	bcHash:       {name: "Hash", kind: colText, width: 150, flags: imgui.TableColumnFlagsDefaultHide, tip: "Name hash"},
	bcArmor:      {name: "Armour piece", kind: colValues, width: 200, flags: imgui.TableColumnFlagsDefaultHide, tip: "Kit and slot of armour piece units"},
	bcNamed:      {name: "Named", kind: colValues, width: 60, flags: imgui.TableColumnFlagsDefaultHide, tip: "Whether the file's name is known"},
	bcMain:       {name: "Main", kind: colBytes, width: 80, flags: imgui.TableColumnFlagsDefaultHide, tip: "Size of the main part"},
	bcStream:     {name: "Stream", kind: colBytes, width: 80, flags: imgui.TableColumnFlagsDefaultHide, tip: "Size of the stream part"},
	bcGPU:        {name: "GPU", kind: colBytes, width: 80, flags: imgui.TableColumnFlagsDefaultHide, tip: "Size of the GPU part"},
}

// browserTable is the Browser list's table state.
type browserTable struct {
	t      *listTable
	shown  []int  // indexes into GameData.SearchBase, in the list's order
	gen    uint64 // GameData.SearchGen shown was made for
	forGD  *GameData
	totals exportTotalsCache
	ident  []int // 0, 1, 2, ...: the filter popup's base rows
}

func (a *guiApp) browserTableState() *browserTable {
	if a.browserTab == nil {
		a.browserTab = &browserTable{t: newListTable("##Game Files", browserListCols)}
	}
	return a.browserTab
}

// archiveLabel is the archive's name (hash if unknown) with its armour set.
func (a *guiApp) archiveLabel(h stingray.Hash) string {
	name, ok := a.gameData.Hashes[h]
	if !ok {
		name = h.String()
	}
	if as, ok := a.gameData.ArmorSets[h]; ok {
		name += " (" + as.Name + " - " + as.Type.String() + ")"
	}
	return name
}

func (a *guiApp) browserCells() cellSource {
	gd := a.gameData
	idOf := func(row int) stingray.FileID { return gd.SearchBase[row] }
	return cellSource{
		text: func(row, col int) string {
			id := idOf(row)
			switch col {
			case bcName:
				return gd.LookupHash(id.Name)
			case bcType:
				return gd.LookupHash(id.Type)
			case bcArchive:
				if infos := gd.DataDir.Files[id]; len(infos) > 0 {
					return a.archiveLabel(infos[0].ArchiveID)
				}
				return ""
			case bcHash:
				return id.Name.String()
			case bcArmor:
				if id.Type == unitTypeHash {
					return gd.ArmorPartLabels[id.Name]
				}
				return ""
			case bcNamed:
				if _, ok := gd.Hashes[id.Name]; ok {
					return "yes"
				}
				return "no"
			case bcSize, bcExportSize, bcMain, bcStream, bcGPU, bcArchives:
				return strconv.FormatInt(a.browserNum(id, col), 10)
			}
			return ""
		},
		num: func(row, col int) int64 { return a.browserNum(idOf(row), col) },
	}
}

func (a *guiApp) browserNum(id stingray.FileID, col int) int64 {
	gd := a.gameData
	switch col {
	case bcArchives:
		return int64(len(gd.DataDir.Files[id]))
	case bcMain, bcStream, bcGPU:
		return int64(fileParts(gd.DataDir, id)[col-bcMain])
	case bcSize:
		return sumSizes(fileParts(gd.DataDir, id))
	case bcExportSize:
		est, _ := a.estimateExport(gd.LookupHash(id.Type), sumSizes(fileParts(gd.DataDir, id)))
		return est
	}
	return 0
}

// browserColumnsChanged applies changed column filters to the Browser's results.
func (a *guiApp) browserColumnsChanged() {
	bt := a.browserTableState()
	gd := a.gameData
	if bt.t.anyFilter() {
		src := a.browserCells()
		gd.ColumnPass = func(i int, _ stingray.FileID) bool { return bt.t.passes(i, src, -1) }
	} else {
		gd.ColumnPass = nil
	}
	gd.ReapplyColumns()
	a.allSelectedForExport = a.calcAllSelectedForExport()
	a.scrollToSelectedFile = true
}

// browserSyncColumns applies changed column filters (or the filters to newly
// loaded game data). Called every frame, in either Browser view.
func (a *guiApp) browserSyncColumns() {
	bt := a.browserTableState()
	if bt.forGD != a.gameData {
		bt.forGD = a.gameData
		bt.gen = 0
		if bt.t.anyFilter() {
			bt.t.changed = true // new game data: carry the filters over
		}
	}
	if bt.t.changed {
		bt.t.changed = false
		bt.t.baseGen++
		a.browserColumnsChanged() // bumps SearchGen
	}
}

// browserMakeShown makes the list's rows (filtered, sorted) when the results changed.
func (a *guiApp) browserMakeShown() {
	bt := a.browserTableState()
	gd := a.gameData
	a.browserSyncColumns()
	if bt.gen == gd.SearchGen && !bt.t.sortChanged {
		return
	}
	bt.t.sortChanged = false
	src := a.browserCells()
	bt.shown = bt.shown[:0]
	for i, id := range gd.SearchBase {
		if gd.ColumnPass == nil || gd.ColumnPass(i, id) {
			bt.shown = append(bt.shown, i)
		}
	}
	bt.t.sortRows(bt.shown, src)
	bt.gen = gd.SearchGen
	bt.t.baseGen++
}

// browserSelectionTotals sums the files selected for export (at most twice a second).
func (a *guiApp) browserSelectionTotals() exportTotals {
	bt := a.browserTableState()
	return bt.totals.get([2]int{len(a.filesSelectedForExport)}, func() exportTotals {
		var t exportTotals
		for id := range a.filesSelectedForExport {
			t.add(a, a.gameData.LookupHash(id.Type), sumSizes(fileParts(a.gameData.DataDir, id)))
		}
		return t
	})
}

// drawBrowserList is the flat list of every result, as a table.
func (a *guiApp) drawBrowserList(newActiveFileID *stingray.FileID) {
	bt := a.browserTableState()
	a.browserMakeShown()
	gd := a.gameData
	src := a.browserCells()

	size := imgui.ContentRegionAvail()
	size.Y -= imgui.TextLineHeightWithSpacing()
	base := func() []int {
		// every row of SearchBase: 0, 1, 2, ... (kept, the Browser can have 300k rows)
		for i := len(bt.ident); i < len(gd.SearchBase); i++ {
			bt.ident = append(bt.ident, i)
		}
		return bt.ident[:len(gd.SearchBase)]
	}
	if !bt.t.begin(imgui.NewVec2(0, size.Y), src, base) {
		return
	}
	scrollIdx := -1
	if a.scrollToSelectedFile {
		scrollIdx = slices.IndexFunc(bt.shown, func(i int) bool { return gd.SearchBase[i] == *newActiveFileID })
	}
	clipper := imgui.NewListClipper()
	defer clipper.Destroy()
	clipper.Begin(int32(len(bt.shown)))
	if scrollIdx >= 0 {
		clipper.IncludeItemByIndex(int32(scrollIdx))
	}
	for clipper.Step() {
		for row := clipper.DisplayStart(); row < clipper.DisplayEnd(); row++ {
			bi := bt.shown[row]
			id := gd.SearchBase[bi]
			active := id == *newActiveFileID
			picked := a.drawBrowserFileRow(row, id, gd.LookupHash(id.Name), 0, active, bcSize, bcExportSize)
			for c := bcArchive; c < len(browserListCols); c++ {
				if !imgui.TableSetColumnIndex(int32(c)) {
					continue
				}
				switch c {
				case bcMain, bcStream, bcGPU:
					imgui.TextUnformatted(humanBytes(a.browserNum(id, c)))
				case bcArchives:
					imgui.TextUnformatted(strconv.FormatInt(a.browserNum(id, c), 10))
				default:
					imgui.TextUnformatted(src.text(bi, c))
				}
			}
			if picked || (a.scrollToSelectedFile && active) {
				*newActiveFileID = id
				if a.scrollToSelectedFile && int(row) == scrollIdx {
					imgui.SetScrollHereY()
				}
			}
		}
	}
	imgui.EndTable()
}

// browserFilterNote tells, under the Browser's buttons, that column filters hide files.
func (a *guiApp) browserFilterNote() {
	bt := a.browserTableState()
	if !bt.t.anyFilter() {
		return
	}
	var names []string
	for i := range bt.t.filters {
		if bt.t.filters[i].active() {
			names = append(names, strings.TrimPrefix(bt.t.cols[i].name, "##"))
		}
	}
	imutils.TextDisabled("Column filters on: " + strings.Join(names, ", "))
	imgui.SameLine()
	if imgui.SmallButton("Clear column filters") {
		bt.t.clearFilters()
	}
}
