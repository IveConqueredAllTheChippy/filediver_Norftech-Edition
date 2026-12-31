// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package main

// Cut content list as an Excel-like table (fork item 53), with its own
// export selection and export: each ticked file is exported from the first
// build that had it (the builds are opened one after another, as for the
// previews), into the normal export folder with the current formats.

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/AllenDang/cimgui-go/imgui"
	"github.com/skratchdot/open-golang/open"
	fnt "github.com/xypwn/filediver/cmd/filediver-gui/fonts"
	"github.com/xypwn/filediver/cmd/filediver-gui/imutils"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/deps"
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
	c.shown = c.tab.apply(c.shown, &c.base, c.cells)
}

func (a *guiApp) cutExportTotals() exportTotals {
	c := &a.cut
	return c.totals.get([2]int{len(c.exportSel), len(c.rows)}, func() exportTotals {
		var t exportTotals
		for i := range c.rows {
			r := &c.rows[i]
			if c.exportSel[r.id] {
				t.add(a, r.typeName, r.size)
			}
		}
		return t
	})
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
	// set when a run ends: what was written where, for the line under the buttons
	lastDone, lastTotal, lastErrs int
	lastDir                       string
	lastDeps                      int
	paths                         *cutPaths

	noDeps    bool // export only the ticked files, not what they use
	expanding chan cutExpandResult
	deps      int // dependencies of the groups exported so far
	curDeps   int // dependencies in the group being exported
}

type cutExpandResult struct {
	ids   []stingray.FileID
	nDeps int
}

// cutWithDeps adds the files ids use (materials, textures, bones, state
// machine, animations, same-name physics...) from dd, all the way down
// (package deps, the Patch Exporter's closure). Every reference found in the
// build goes in, cut or not: an exported cut unit needs them.
func cutWithDeps(dd *stingray.DataDir, ids []stingray.FileID, name func(stingray.Hash) string) cutExpandResult {
	byName := map[stingray.Hash][]stingray.FileID{}
	for id := range dd.Files {
		if id.Type == deps.TypeUnit {
			continue
		}
		byName[id.Name] = append(byName[id.Name], id)
	}
	ds, _ := deps.Closure(ids, deps.Options{
		Read: func(id stingray.FileID) ([]byte, error) { return dd.Read(id, stingray.DataMain) },
		Has: func(id stingray.FileID) bool {
			_, ok := dd.Files[id]
			return ok
		},
		ByName: func(h stingray.Hash) []stingray.FileID { return byName[h] },
		Name:   name,
	})
	out := slices.Clone(ids)
	for _, d := range ds {
		out = append(out, d.ID)
	}
	return cutExpandResult{out, len(ds)}
}

// cutPaths keeps the folders a cut export wrote to (filled from the export goroutine).
type cutPaths struct {
	mu    sync.Mutex
	dirs  map[string]int
	files int
}

func (p *cutPaths) add(outDir string, outPaths []string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, op := range outPaths {
		p.files++
		d := filepath.Dir(op)
		if r, err := filepath.Rel(outDir, d); err == nil {
			d = r
		}
		p.dirs[d]++
	}
}

// top returns the folders written to, most files first (at most n), and the file count.
func (p *cutPaths) top(n int) ([]string, int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	var ds []string
	for d := range p.dirs {
		ds = append(ds, d)
	}
	slices.SortFunc(ds, func(a, b string) int {
		if c := p.dirs[b] - p.dirs[a]; c != 0 {
			return c
		}
		return strings.Compare(a, b)
	})
	if len(ds) > n {
		ds = ds[:n]
	}
	return ds, p.files
}

type cutExportGroup struct {
	build string
	ids   []stingray.FileID
	// with dependencies: the files the ticked ones use, from the same build
	// (worked out in the background once the build is open)
	expanded bool
	nDeps    int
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
	*e = cutExport{running: true, paths: &cutPaths{dirs: map[string]int{}}, noDeps: e.noDeps}
	for _, b := range order {
		e.queue = append(e.queue, cutExportGroup{build: b, ids: byBuild[b]})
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
		if !canceled {
			e.deps += e.curDeps
		}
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
		e.lastDone, e.lastTotal, e.lastErrs = e.done, e.total, a.logger.NumErrs()+len(e.errs)
		e.lastDir = a.preferences.ExportOutputDir
		e.lastDeps = e.deps
		return
	}
	g := &e.queue[0]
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
	if !e.noDeps && !g.expanded {
		if e.expanding == nil {
			src := dd
			if src == nil {
				src = a.gameData.DataDir
			}
			ch := make(chan cutExpandResult, 1)
			e.expanding = ch
			ids, name := g.ids, a.gameData.LookupHash
			go func() { ch <- cutWithDeps(src, ids, name) }()
		}
		select {
		case r := <-e.expanding:
			e.expanding = nil
			g.ids, g.nDeps, g.expanded = r.ids, r.nDeps, true
			e.total += r.nDeps
		default:
			e.curFrom = g.build + " (finding what the files use)"
			return
		}
	}
	// Always a copy: the export hook set below must not replace the live
	// GameData's hook, which Browser exports use at the same time.
	cp := *a.gameData
	gd := &cp
	if dd != nil {
		// the same app, reading this build's files
		app := *a.gameData.App
		app.DataDir = dd
		gd.App = &app
	}
	outDir, paths := a.preferences.ExportOutputDir, e.paths
	gd.OnFileExported = func(typ, format string, raw int64, outPaths []string) {
		a.exportSizes.record(typ, format, raw, outPaths)
		paths.add(outDir, outPaths)
	}
	e.curDeps = g.nDeps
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
		if imgui.Button(fnt.I.Cancel + " Cancel") {
			if e.cur != nil {
				e.cur.Cancel()
			} else {
				// opening a build or finding what the files use: stop before the next group
				// (the closure goroutine's channel is buffered, so it ends on its own)
				e.queue, e.expanding = nil, nil
			}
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
	imutils.SetItemTooltip("Export each ticked file from the first build that had it, into the export folder\n" +
		"(" + a.preferences.ExportOutputDir + ") with the formats set in the extractor options.\n" +
		"Opens those builds one after another.")
	imgui.SameLine()
	withDeps := !e.noDeps
	if imgui.Checkbox("With what they use", &withDeps) {
		e.noDeps = !withDeps
	}
	imgui.SetItemTooltip("Also export the files the ticked ones use, from the same build, cut or not:\n" +
		"a unit's materials, textures, bones, state machine, animations, geometry group\n" +
		"and its same-name files (physics, ragdoll...), all the way down.")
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
	if e.lastDir != "" && e.paths != nil {
		dirs, nFiles := e.paths.top(5)
		imgui.TextUnformatted(fmt.Sprintf("Last cut export: %v of %v files exported (with %v files the ticked ones use), %v output files written to %v",
			max(0, e.lastDone-e.lastErrs), e.lastTotal, e.lastDeps, nFiles, e.lastDir))
		if e.lastErrs > 0 {
			imgui.TextUnformatted(fmt.Sprintf("%v %v errors: see Open extractor logs.", fnt.I.Error, e.lastErrs))
		}
		for _, d := range dirs {
			imgui.TextUnformatted("  " + d)
		}
		if imgui.Button(fnt.I.FolderOpen + " Open output folder##cut") {
			_ = os.MkdirAll(e.lastDir, os.ModePerm)
			open.Start(e.lastDir)
		}
		imgui.SameLine()
		if imgui.Button("Hide##cutlast") {
			e.lastDir = ""
		}
	}
	if len(e.errs) > 0 {
		for _, s := range e.errs {
			imgui.TextUnformatted(s)
		}
	}
}
