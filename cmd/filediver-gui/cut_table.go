// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package main

// Cut content list as an Excel-like table (fork item 51), with its own
// export selection and export: each ticked file is exported from the first
// build that had it (the builds are opened one after another, as for the
// previews), into the normal export folder with the current formats.

import (
	"fmt"
	"slices"
	"strconv"

	"github.com/AllenDang/cimgui-go/imgui"
	fnt "github.com/xypwn/filediver/cmd/filediver-gui/fonts"
	"github.com/xypwn/filediver/cmd/filediver-gui/imutils"
	"github.com/xypwn/filediver/stingray"
)

const (
	ccExport = iota
	ccName
	ccType
	ccFirst
	ccLast
	ccBuilds
	ccSize
	ccExportSize
	ccArchive
	ccHash
	ccArmor
	ccNamed
	ccNote
)

var cutListCols = []listCol{
	ccExport:     {name: "##export", kind: colNone},
	ccName:       {name: "Name", kind: colText, width: 400, flags: imgui.TableColumnFlagsNoHide},
	ccType:       {name: "Type", kind: colValues, width: 100},
	ccFirst:      {name: "First build", kind: colValues, width: 95},
	ccLast:       {name: "Last build", kind: colValues, width: 95},
	ccBuilds:     {name: "Builds", kind: colNumber, width: 60, tip: "Number of builds that had the file"},
	ccSize:       {name: "Size", kind: colBytes, width: 80, tip: "Game data size in its first build"},
	ccExportSize: {name: "Export size", kind: colBytes, width: 90, tip: "Estimated size once exported with the current formats\n(~: this type has not been exported yet, so it is the game data size)"},
	ccArchive:    {name: "Archive", kind: colValues, width: 150, flags: imgui.TableColumnFlagsDefaultHide, tip: "Archive in its first build"},
	ccHash:       {name: "Hash", kind: colText, width: 150, flags: imgui.TableColumnFlagsDefaultHide},
	ccArmor:      {name: "Armour piece", kind: colValues, width: 200, flags: imgui.TableColumnFlagsDefaultHide},
	ccNamed:      {name: "Named", kind: colValues, width: 60, flags: imgui.TableColumnFlagsDefaultHide},
	ccNote:       {name: "Note", kind: colText, width: 200, flags: imgui.TableColumnFlagsDefaultHide},
}

func (a *guiApp) cutCells() cellSource {
	c := &a.cut
	return cellSource{
		text: func(row, col int) string {
			r := &c.rows[row]
			switch col {
			case ccName:
				if r.name == "" {
					return r.id.Name.String()
				}
				return r.name
			case ccType:
				return r.typeName
			case ccFirst:
				return r.first
			case ccLast:
				return r.last
			case ccArchive:
				return r.archive
			case ccHash:
				return r.id.Name.String()
			case ccArmor:
				return c.armorLabel(*r)
			case ccNamed:
				if r.name != "" {
					return "yes"
				}
				return "no"
			case ccNote:
				return r.note
			default:
				return strconv.FormatInt(a.cutNum(r, col), 10)
			}
		},
		num: func(row, col int) int64 { return a.cutNum(&c.rows[row], col) },
	}
}

func (a *guiApp) cutNum(r *cutRow, col int) int64 {
	switch col {
	case ccBuilds:
		return int64(r.builds)
	case ccSize:
		return r.size
	case ccExportSize:
		est, _ := a.estimateExport(r.typeName, r.size)
		return est
	}
	return 0
}

func (a *guiApp) cutTable() *listTable {
	if a.cut.tab == nil {
		a.cut.tab = newListTable("##CutContent", cutListCols)
	}
	return a.cut.tab
}

// applyTable applies the table's column filters and sort to shown.
func (c *cutContent) applyTable() {
	c.base = append(c.base[:0], c.shown...)
	if c.tab == nil || c.cells.text == nil {
		return
	}
	c.tab.changed, c.tab.sortChanged = false, false
	c.tab.baseGen++
	n := 0
	for _, i := range c.shown {
		if c.tab.passes(i, c.cells, -1) {
			c.shown[n] = i
			n++
		}
	}
	c.shown = c.shown[:n]
	c.tab.sortRows(c.shown, c.cells)
}

func (a *guiApp) cutExportTotals() exportTotals {
	var t exportTotals
	for i := range a.cut.rows {
		r := &a.cut.rows[i]
		if a.cut.exportSel[r.id] {
			t.add(a, r.typeName, r.size)
		}
	}
	return t
}

// cutExport exports the ticked cut files, one build after another.
type cutExport struct {
	queue   []cutExportGroup
	cur     *GameDataExport
	curFrom string
	done    int // files done in finished groups
	total   int
	errs    []string
	running bool
}

type cutExportGroup struct {
	build string
	ids   []stingray.FileID
}

// startCutExport queues the ticked rows by first build (oldest first, so each build opens once).
func (a *guiApp) startCutExport() {
	c := &a.cut
	byBuild := map[string][]stingray.FileID{}
	for i := range c.rows {
		r := &c.rows[i]
		if c.exportSel[r.id] {
			byBuild[r.first] = append(byBuild[r.first], r.id)
		}
	}
	var order []string
	for b := range byBuild {
		order = append(order, b)
	}
	slices.Sort(order) // labels are dates
	e := &a.cutExp
	*e = cutExport{running: true}
	for _, b := range order {
		e.queue = append(e.queue, cutExportGroup{b, byBuild[b]})
		e.total += len(byBuild[b])
	}
	a.logger.Reset()
}

// cutExportStep runs the cut export (every frame).
func (a *guiApp) cutExportStep() {
	e := &a.cutExp
	if !e.running || a.gameData == nil {
		return
	}
	if e.cur != nil {
		e.cur.Lock()
		done, canceled := e.cur.Done, e.cur.Canceled
		e.cur.Unlock()
		if !done {
			return
		}
		e.done += e.cur.NumFiles
		e.cur = nil
		if err := a.exportSizes.saveIfDirty(); err != nil {
			a.logger.Errorf("Saving export sizes: %v", err)
		}
		if canceled {
			e.queue = nil
		}
	}
	if len(e.queue) == 0 {
		e.running = false
		return
	}
	g := e.queue[0]
	_, dd, wait, fail := a.buildDirFor(g.build)
	if fail != "" {
		e.errs = append(e.errs, fail)
		e.done += len(g.ids)
		e.queue = e.queue[1:]
		return
	}
	if wait {
		e.curFrom = g.build + " (opening)"
		return
	}
	gd := a.gameData
	if dd != nil {
		// the same app, reading this build's files
		app := *a.gameData.App
		app.DataDir = dd
		cp := *a.gameData
		cp.App = &app
		gd = &cp
	}
	gd.OnFileExported = a.exportSizes.record
	e.queue = e.queue[1:]
	e.curFrom = g.build
	e.cur = gd.GoExport(a.ctx, g.ids, a.preferences.ExportOutputDir, a.extractorConfig, a.runner, nil, a.logger, a.preferences.AllowVideoMP4Export)
}

// drawCutExportBar draws the cut list's export buttons and progress.
func (a *guiApp) drawCutExportBar() {
	c := &a.cut
	e := &a.cutExp
	if e.running {
		cur := 0
		if e.cur != nil {
			e.cur.Lock()
			cur = e.cur.CurrentFileIndex
			e.cur.Unlock()
		}
		n := e.done + cur
		imgui.ProgressBarV(float32(n)/float32(max(1, e.total)), imgui.NewVec2(imutils.S(260), 0),
			fmt.Sprintf("Exporting cut files %v/%v from %v", n, e.total, e.curFrom))
		imgui.SameLine()
		if imgui.Button(fnt.I.Cancel+" Cancel") && e.cur != nil {
			e.cur.Cancel()
		}
		return
	}
	nSel := 0
	for _, on := range c.exportSel {
		if on {
			nSel++
		}
	}
	imgui.BeginDisabledV(nSel == 0)
	if imgui.Button(fmt.Sprintf("%v Export ticked cut files (%v)", fnt.I.FileExport, nSel)) {
		a.startCutExport()
	}
	imgui.EndDisabled()
	imgui.SetItemTooltip("Export each ticked file from the first build that had it, into the export folder\n" +
		"(" + a.preferences.ExportOutputDir + ") with the formats set in the extractor options.\n" +
		"Opens those builds one after another.")
	imgui.SameLine()
	if imgui.Button("Tick shown") {
		if c.exportSel == nil {
			c.exportSel = map[stingray.FileID]bool{}
		}
		for _, i := range c.shown {
			c.exportSel[c.rows[i].id] = true
		}
	}
	imgui.SameLine()
	if imgui.Button("Untick shown") {
		for _, i := range c.shown {
			delete(c.exportSel, c.rows[i].id)
		}
	}
	if len(e.errs) > 0 {
		for _, s := range e.errs {
			imgui.TextUnformatted(s)
		}
	}
}
