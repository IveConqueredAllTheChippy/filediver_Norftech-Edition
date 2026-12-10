// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package main

// Build diff list as an Excel-like table (fork item 53), with export
// checkboxes: added and changed files are in the browsed build, so they go
// into the normal export selection; removed files are only in the older
// build and cannot be ticked here.

import (
	"strconv"

	"github.com/AllenDang/cimgui-go/imgui"
)

const (
	dcExport = iota
	dcStatus
	dcName
	dcType
	dcSize
	dcExportSize
	dcOldSize
	dcChange
	dcHash
	dcArmor
	dcNamed
	dcFound
)

var diffListCols = []listCol{
	dcExport:     {name: "##export", kind: colNone},
	dcStatus:     {name: "Status", kind: colValues, width: 90},
	dcName:       {name: "Name", kind: colText, width: 400, flags: imgui.TableColumnFlagsNoHide},
	dcType:       {name: "Type", kind: colValues, width: 100},
	dcSize:       {name: "Size", kind: colBytes, width: 80, tip: "Game data size in the browsed build (removed files: in the older build)"},
	dcExportSize: {name: "Export size", kind: colBytes, width: 90, tip: "Estimated size once exported with the current formats\n(~: this type has not been exported yet, so it is the game data size)"},
	dcOldSize:    {name: "Old size", kind: colBytes, width: 80, flags: imgui.TableColumnFlagsDefaultHide, tip: "Game data size in the older build"},
	dcChange:     {name: "Size change", kind: colNumber, width: 90, tip: "New size minus old size, in bytes"},
	dcHash:       {name: "Hash", kind: colText, width: 150, flags: imgui.TableColumnFlagsDefaultHide},
	dcArmor:      {name: "Armour piece", kind: colValues, width: 200, flags: imgui.TableColumnFlagsDefaultHide},
	dcNamed:      {name: "Named", kind: colValues, width: 60, flags: imgui.TableColumnFlagsDefaultHide},
	dcFound:      {name: "Found by", kind: colValues, width: 90, flags: imgui.TableColumnFlagsDefaultHide, tip: "Changed files: by the version history (contents) or by part sizes"},
}

func (r *diffRow) rawSize() int64 {
	if r.kind == diffRemoved {
		return sumSizes(r.oldSizes)
	}
	return sumSizes(r.newSizes)
}

func (a *guiApp) diffCells() cellSource {
	d := &a.diff
	return cellSource{
		text: func(row, col int) string {
			r := &d.rows[row]
			switch col {
			case dcStatus:
				return r.kind.String()
			case dcName:
				if r.name == "" {
					return r.id.Name.String()
				}
				return r.name
			case dcType:
				return r.typeName
			case dcHash:
				return r.id.Name.String()
			case dcArmor:
				return r.armor
			case dcNamed:
				if r.name != "" {
					return "yes"
				}
				return "no"
			case dcFound:
				switch {
				case r.kind != diffChanged:
					return ""
				case r.bySize:
					return "size"
				default:
					return "contents"
				}
			default:
				return strconv.FormatInt(a.diffNum(r, col), 10)
			}
		},
		num: func(row, col int) int64 { return a.diffNum(&d.rows[row], col) },
	}
}

func (a *guiApp) diffNum(r *diffRow, col int) int64 {
	switch col {
	case dcSize:
		return r.rawSize()
	case dcExportSize:
		est, _ := a.estimateExport(r.typeName, r.rawSize())
		return est
	case dcOldSize:
		return sumSizes(r.oldSizes)
	case dcChange:
		return sumSizes(r.newSizes) - sumSizes(r.oldSizes)
	}
	return 0
}

// diffTable is the diff list's table (made on first use).
func (a *guiApp) diffTable() *listTable {
	if a.diff.tab == nil {
		a.diff.tab = newListTable("##BuildDiff", diffListCols)
	}
	return a.diff.tab
}

// diffExportTotals sums the diff rows selected for export.
func (a *guiApp) diffExportTotals() exportTotals {
	d := &a.diff
	return d.totals.get([2]int{len(a.filesSelectedForExport), len(d.rows)}, func() exportTotals {
		var t exportTotals
		for i := range d.rows {
			r := &d.rows[i]
			if r.kind == diffRemoved {
				continue
			}
			if _, ok := a.filesSelectedForExport[r.id]; ok {
				t.add(a, r.typeName, r.rawSize())
			}
		}
		return t
	})
}

func signedBytes(n int64) string {
	switch {
	case n > 0:
		return "+" + humanBytes(n)
	case n < 0:
		return "-" + humanBytes(-n)
	}
	return "0"
}
