// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package main

// "All builds" window (FORK.md 202): a search over the files of every build in the game
// version archive at once. Each row says in which builds a file is; the bar under the list
// shows them one by one, and a click on it previews the file from that build. It also works
// while the live game is open: the archive looked at last is remembered.
//
// The index behind it (app.BuildIndex) is made once from the builds' file tables and saved;
// later only new builds are read.

import (
	"context"
	"fmt"
	"maps"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/AllenDang/cimgui-go/imgui"
	"github.com/xypwn/filediver/app"
	"github.com/xypwn/filediver/buildarchive"
	fnt "github.com/xypwn/filediver/cmd/filediver-gui/fonts"
	"github.com/xypwn/filediver/cmd/filediver-gui/imutils"
	"github.com/xypwn/filediver/cmd/filediver-gui/textutils"
	"github.com/xypwn/filediver/stingray"
)

const allBuildsWindowName = "All builds"

var allBuildsWindowTitle = fnt.I.History + " " + allBuildsWindowName

// allBuildsWhich is the "which files" choice.
type allBuildsWhich int

const (
	abAll allBuildsWhich = iota
	abNotHere
	abGone
	abNew
	abCameBack
	abResized
	abOneBuild
	numAllBuildsWhich
)

func (w allBuildsWhich) String() string {
	return [...]string{
		"All files",
		"Not in the Browser's build",
		"Gone from the newest build",
		"New in the newest build",
		"Went missing and came back",
		"Changed size",
		"In one build only",
	}[w]
}

// passes says whether a file belongs to the choice. newest is the newest build's index.
func (w allBuildsWhich) passes(p app.BuildPresence, newest int, here func() bool) bool {
	switch w {
	case abNotHere:
		return !here()
	case abGone:
		return p.Last < newest
	case abNew:
		return p.First == newest
	case abCameBack:
		return p.Gaps > 0
	case abResized:
		return p.SizeChanges > 0
	case abOneBuild:
		return p.Count == 1
	}
	return true
}

// allBuildsList is the index made ready for searching; it is made in the background.
type allBuildsList struct {
	idx    *app.BuildIndex
	forGD  *GameData
	names  int // len(forGD.Hashes) it was made with
	search *fileSearchIndex
	pres   []app.BuildPresence // by position in search
	named  []bool
	types  []string
	newest int
}

func newAllBuildsList(idx *app.BuildIndex, gd *GameData, known map[stingray.Hash]string, newest int) *allBuildsList {
	l := &allBuildsList{idx: idx, forGD: gd, names: len(known), newest: newest}
	lookup := func(h stingray.Hash) string {
		if s, ok := known[h]; ok {
			return s
		}
		return h.String()
	}
	l.search = newFileSearchIndex(slices.Collect(maps.Keys(idx.Files)), func(id stingray.FileID) (texts [3]string) {
		texts[0] = strings.ToLower(lookup(id.Name) + "." + lookup(id.Type))
		texts[1] = id.Name.String() + "." + id.Type.String()
		if id.Type == unitTypeHash {
			if label, ok := gd.ArmorPartLabels[id.Name]; ok {
				texts[2] = texts[0] + " " + strings.ToLower(label)
			}
		}
		return texts
	})
	l.pres = make([]app.BuildPresence, len(l.search.entries))
	l.named = make([]bool, len(l.search.entries))
	parallelChunks(len(l.pres), func(_, from, to int) {
		for i := from; i < to; i++ {
			id := l.search.entries[i].id
			l.pres[i] = idx.Presence(idx.Files[id])
			_, l.named[i] = known[id.Name]
		}
	})
	seen := map[string]bool{}
	for id := range idx.Files {
		seen[lookup(id.Type)] = true
	}
	l.types = typeChoices(seen)
	return l
}

// find returns the positions of the files that fit.
func (l *allBuildsList) find(query, typ string, which allBuildsWhich, namedOnly bool, here func(stingray.FileID) bool) []int {
	filter := fileSearchFilter{}
	if typ != "" {
		t := stingray.Sum(typ)
		if h, err := stingray.ParseHash(typ); len(typ) == 16 && err == nil {
			t = h // a type without a known name
		}
		filter.types = map[stingray.Hash]struct{}{t: {}}
	}
	if which != abAll || namedOnly {
		filter.only = make([]bool, len(l.pres))
		for i, p := range l.pres {
			filter.only[i] = (!namedOnly || l.named[i]) &&
				which.passes(p, l.newest, func() bool { return here(l.search.entries[i].id) })
		}
	}
	pos, _ := l.search.positions(textutils.NewQuery(query), filter)
	out := make([]int, len(pos))
	for i, p := range pos {
		out[i] = int(p)
	}
	return out
}

type allBuildsWindow struct {
	store    *buildarchive.Store
	storeErr error
	storeDir string // folder store (or storeErr) is for

	idx     atomic.Pointer[app.BuildIndex]
	seq     int // counts the stores looked at, so late results are dropped
	loading bool
	loaded  chan allBuildsLoaded

	scanning bool
	scanned  chan allBuildsLoaded
	done     atomic.Int64
	cancel   context.CancelFunc
	err      error

	list     *allBuildsList
	making   bool
	made     chan *allBuildsList
	makingOf *app.BuildIndex

	query     string
	typ       string
	which     allBuildsWhich
	namedOnly bool
	dirty     bool
	hereFor   *GameData
	shown     []int
	base      []int
	tab       *listTable
	cells     cellSource

	picked stingray.FileID // the file whose builds are shown
	status string

	pending      int // build to preview picked from (-1: none)
	pendingFor   stingray.FileID
	other        otherBuild // a build opened for previews while no archive is browsed
	previewBuild int        // build picked was last previewed from (-1: none)
}

type allBuildsLoaded struct {
	seq int
	idx *app.BuildIndex
	err error
}

// otherBuild is a build opened in the background.
type otherBuild struct {
	mu    sync.Mutex
	label string
	dd    *stingray.DataDir
	err   error
}

const (
	abName = iota
	abType
	abFirst
	abLast
	abBuilds
	abGaps
	abSizes
	abSize
	abHash
	abNamed
)

var allBuildsCols = []listCol{
	abName:   {name: "Name", kind: colText, width: 400, flags: imgui.TableColumnFlagsNoHide},
	abType:   {name: "Type", kind: colValues, width: 100},
	abFirst:  {name: "First build", kind: colValues, width: 95},
	abLast:   {name: "Last build", kind: colValues, width: 95},
	abBuilds: {name: "Builds", kind: colNumber, width: 60, tip: "Number of builds that have the file"},
	abGaps:   {name: "Gaps", kind: colNumber, width: 50, tip: "How often it went missing and came back.\nMissing only in test branch builds (prod_slim) does not count."},
	abSizes:  {name: "Resized", kind: colNumber, width: 60, tip: "How often its size changed.\nChanges that keep the size are not counted here; Find versions in all builds finds those."},
	abSize:   {name: "Size", kind: colBytes, width: 80, tip: "Game data size in its last build"},
	abHash:   {name: "Hash", kind: colText, width: 150, flags: imgui.TableColumnFlagsDefaultHide},
	abNamed:  {name: "Named", kind: colValues, width: 60, flags: imgui.TableColumnFlagsDefaultHide},
}

func (a *guiApp) allBuildsCells(l *allBuildsList) cellSource {
	num := func(row, col int) int64 {
		p := l.pres[row]
		switch col {
		case abBuilds:
			return int64(p.Count)
		case abGaps:
			return int64(p.Gaps)
		case abSizes:
			return int64(p.SizeChanges)
		case abSize:
			runs := l.idx.Files[l.search.entries[row].id]
			return runs[len(runs)-1].Size()
		}
		return 0
	}
	return cellSource{num: num, text: func(row, col int) string {
		id := l.search.entries[row].id
		switch col {
		case abName:
			return a.gameData.LookupHash(id.Name)
		case abType:
			return a.gameData.LookupHash(id.Type)
		case abFirst:
			return l.idx.Builds[l.pres[row].First].Label
		case abLast:
			return l.idx.Builds[l.pres[row].Last].Label
		case abHash:
			return id.Name.String()
		case abNamed:
			if l.named[row] {
				return "yes"
			}
			return "no"
		}
		return strconv.FormatInt(num(row, col), 10)
	}}
}

// allBuildsSyncStore follows the archive: the browsed one, else the one used last.
func (a *guiApp) allBuildsSyncStore() {
	w := &a.allBuilds
	dir := a.preferences.LastArchiveDir
	if s := a.versions.store; s != nil {
		dir = s.Dir
		if a.preferences.LastArchiveDir != dir {
			a.preferences.LastArchiveDir = dir
			if err := a.preferences.Save(a.preferencesPath); err != nil {
				a.logger.Errorf("%v", err)
			}
		}
	}
	if dir == w.storeDir {
		return
	}
	a.allBuildsStop()
	w.storeDir = dir
	w.store, w.storeErr, w.err = nil, nil, nil
	w.idx.Store(nil)
	w.seq++
	w.loading, w.scanning, w.making = false, false, false
	w.list, w.makingOf, w.shown = nil, nil, nil
	w.pending, w.previewBuild = -1, -1
	if dir == "" {
		return
	}
	if w.store = a.versions.store; w.store == nil {
		if w.store, w.storeErr = app.OpenArchiveStore(dir); w.storeErr != nil {
			w.store = nil
			return
		}
	}
	path, err := app.BuildIndexPath(dir)
	if err != nil {
		w.err = err
		return
	}
	w.loading = true
	ch := make(chan allBuildsLoaded, 1)
	w.loaded = ch
	seq := w.seq
	go func() {
		idx, err := app.LoadBuildIndex(path)
		ch <- allBuildsLoaded{seq, idx, err}
	}()
}

// allBuildsScan reads the builds the index does not cover yet, in the background.
func (a *guiApp) allBuildsScan() {
	w := &a.allBuilds
	if w.scanning || w.store == nil {
		return
	}
	path, err := app.BuildIndexPath(w.store.Dir)
	if err != nil {
		w.err = err
		return
	}
	ctx, cancel := context.WithCancel(a.ctx)
	w.scanning, w.cancel, w.err = true, cancel, nil
	w.done.Store(0)
	ch := make(chan allBuildsLoaded, 1)
	w.scanned = ch
	store, prev, seq := w.store, w.idx.Load(), w.seq
	go func() {
		defer cancel()
		idx, err := app.UpdateBuildIndex(ctx, store, prev, max(2, runtime.NumCPU()/2), func(done, _ int) {
			w.done.Store(int64(done))
		})
		if err != nil && prev != nil && len(idx.Builds) < len(prev.Builds) {
			idx = prev // stopped early: the old index says more
		} else if len(idx.Builds) > 0 {
			if serr := app.SaveBuildIndex(path, idx); serr != nil {
				a.logger.Errorf("Saving the all builds index: %v", serr)
			}
		}
		if ctx.Err() != nil {
			err = nil // stopped by the user
		}
		ch <- allBuildsLoaded{seq, idx, err}
	}()
}

func (a *guiApp) allBuildsStop() {
	if w := &a.allBuilds; w.cancel != nil {
		w.cancel()
	}
}

// allBuildsPoll takes in finished background work.
func (a *guiApp) allBuildsPoll() {
	w := &a.allBuilds
	if w.loading {
		select {
		case r := <-w.loaded:
			if r.seq == w.seq {
				w.loading, w.err = false, r.err
				w.idx.Store(r.idx)
				if r.idx != nil && !r.idx.Covers(w.store) {
					a.allBuildsScan() // made before: read new builds without asking
				}
			}
		default:
		}
	}
	if w.scanning {
		select {
		case r := <-w.scanned:
			if r.seq == w.seq {
				w.scanning, w.err = false, r.err
				if len(r.idx.Builds) > 0 {
					w.idx.Store(r.idx)
				}
			}
		default:
		}
	}
	if w.making {
		select {
		case l := <-w.made:
			w.making, w.list, w.dirty = false, l, true
			w.shown = nil
		default:
		}
	}
	idx, gd := w.idx.Load(), a.gameData
	if idx != nil && !w.making && (w.list == nil || w.list.idx != idx || w.list.forGD != gd || w.list.names != len(gd.Hashes)) {
		newest := 0
		if b, err := w.store.Find(""); err == nil {
			newest = min(b.Index(), len(idx.Builds)-1)
		}
		known := maps.Clone(gd.Hashes) // names can be added while the list is made
		ch := make(chan *allBuildsList, 1)
		w.making, w.made = true, ch
		go func() { ch <- newAllBuildsList(idx, gd, known, newest) }()
	}
}

// drawAllBuildsButton is a small button (Metadata window) that shows the previewed file's builds.
func (a *guiApp) drawAllBuildsButton() {
	if a.versions.store == nil && a.preferences.LastArchiveDir == "" {
		return
	}
	imgui.SameLine()
	if imgui.SmallButton(fnt.I.History + " Builds") {
		a.isAllBuildsOpen = true
		a.allBuilds.pick(a.preview.ActiveID())
		imgui.SetWindowFocusStr(allBuildsWindowTitle)
	}
	imgui.SetItemTooltip("Show which archived builds have this file")
}

func (w *allBuildsWindow) pick(id stingray.FileID) {
	w.picked, w.status = id, ""
	w.pending, w.previewBuild = -1, -1
}

func (a *guiApp) drawAllBuildsWindow() {
	if !a.isAllBuildsOpen {
		return
	}
	imgui.SetNextWindowSizeV(imutils.SVec2(760, 620), imgui.CondFirstUseEver)
	defer imgui.End()
	if !imgui.BeginV(allBuildsWindowTitle, &a.isAllBuildsOpen, 0) {
		return
	}
	w := &a.allBuilds
	if a.gameData == nil || a.gameData.DataDir == nil {
		imgui.TextUnformatted("Loading game data...")
		return
	}
	a.allBuildsSyncStore()
	if w.storeDir == "" {
		imgui.TextWrapped("This searches every build of a game version archive at once. No archive was opened yet: " +
			"pick its folder here, or open it as the game directory.")
	}
	if w.storeErr != nil {
		imutils.TextError(w.storeErr)
	}
	if w.store == nil {
		dir := w.storeDir
		if imutils.FilePicker("Game version archive", &dir, true) && dir != w.storeDir {
			a.preferences.LastArchiveDir = dir
			if err := a.preferences.Save(a.preferencesPath); err != nil {
				a.showErrorPopup(err)
			}
		}
		return
	}
	a.allBuildsPoll()
	a.allBuildsDrawStatus()
	l := w.list
	if l == nil {
		return
	}
	a.allBuildsStepPreview()

	if w.hereFor != a.gameData {
		w.hereFor, w.dirty = a.gameData, true
	}
	imgui.SetNextItemWidth(imgui.ContentRegionAvail().X * 0.45)
	if imgui.InputTextWithHint("##AllBuildsSearch", fnt.I.Search+" Search every build by name or hash...", &w.query, 0, nil) {
		w.dirty = true
	}
	imgui.SetItemTooltip("Shows files matching all words; -word to exclude")
	imgui.SameLine()
	imgui.SetNextItemWidth(imgui.ContentRegionAvail().X * 0.3)
	if drawTypeFilter("##AllBuildsType", &w.typ, l.types) {
		w.dirty = true
	}
	imgui.SameLine()
	imgui.SetNextItemWidth(imgui.ContentRegionAvail().X - imgui.CalcTextSize("Named only").X - imgui.FrameHeight() - 3*imgui.CurrentStyle().ItemSpacing().X)
	choices := make([]allBuildsWhich, numAllBuildsWhich)
	for i := range choices {
		choices[i] = allBuildsWhich(i)
	}
	if imutils.ComboChoiceAny("##AllBuildsWhich", &w.which, choices,
		func(x, y allBuildsWhich) bool { return x == y }, allBuildsWhich.String) {
		w.dirty = true
	}
	imgui.SameLine()
	if imgui.Checkbox("Named only", &w.namedOnly) {
		w.dirty = true
	}

	if w.tab == nil {
		w.tab = newListTable("##AllBuilds", allBuildsCols)
	}
	w.cells = a.allBuildsCells(l)
	if w.dirty || w.tab.changed || w.tab.sortChanged {
		w.dirty = false
		w.shown = l.find(w.query, w.typ, w.which, w.namedOnly, func(id stingray.FileID) bool {
			_, ok := a.gameData.DataDir.Files[id]
			return ok
		})
		w.shown = w.tab.apply(w.shown, &w.base, w.cells)
	}
	if w.tab.anyFilter() {
		if imgui.SmallButton("Clear column filters") {
			w.tab.clearFilters()
		}
	}

	size := imgui.ContentRegionAvail()
	size.Y -= imgui.TextLineHeightWithSpacing()
	if w.picked != (stingray.FileID{}) {
		size.Y = max(size.Y*0.6, imutils.S(80))
	}
	a.allBuildsDrawTable(l, size)
	imutils.Textf("Showing %v/%v files of %v builds", len(w.shown), len(l.pres), len(l.idx.Builds))
	if w.picked != (stingray.FileID{}) {
		a.allBuildsDrawPicked(l)
	}
}

// allBuildsDrawStatus draws the index's state and progress.
func (a *guiApp) allBuildsDrawStatus() {
	w := &a.allBuilds
	idx := w.idx.Load()
	total := len(w.store.Builds)
	switch {
	case w.scanning:
		n := int(w.done.Load())
		if idx != nil {
			n = max(n, len(idx.Builds))
		}
		imgui.ProgressBarV(float32(n)/float32(max(1, total)), imgui.NewVec2(imutils.S(320), 0), fmt.Sprintf("Reading file lists: %v of %v builds", n, total))
		imgui.SameLine()
		if imgui.Button(fnt.I.Cancel + " Stop") {
			a.allBuildsStop()
		}
		imgui.SetItemTooltip("What is done is kept; it goes on from there next time")
	case w.loading:
		imgui.TextUnformatted("Loading the index...")
	case idx == nil || !idx.Covers(w.store):
		if idx == nil {
			imgui.TextWrapped("To search every build at once, Filediver reads the file list of each build in the archive once. " +
				"The result is saved (a few MB); later only new builds are read.")
		} else {
			imutils.Textf("%v of %v builds read.", len(idx.Builds), total)
			imgui.SameLine()
		}
		if imgui.Button(fnt.I.History + " Read all builds") {
			a.allBuildsScan()
		}
	case w.making && w.list == nil:
		imgui.TextUnformatted("Preparing the list...")
	}
	if w.err != nil {
		imutils.TextError(w.err)
	}
}

func (a *guiApp) allBuildsDrawTable(l *allBuildsList, size imgui.Vec2) {
	w := &a.allBuilds
	if !w.tab.begin(size, w.cells, func() []int { return w.base }) {
		return
	}
	defer imgui.EndTable()
	clipper := imgui.NewListClipper()
	defer clipper.Destroy()
	clipper.Begin(int32(len(w.shown)))
	for clipper.Step() {
		for i := clipper.DisplayStart(); i < clipper.DisplayEnd(); i++ {
			row := w.shown[i]
			id := l.search.entries[row].id
			p := l.pres[row]
			imgui.PushIDInt(int32(row))
			imgui.TableNextRow()
			imgui.TableSetColumnIndex(abName)
			label := w.cells.text(row, abName)
			if id.Type == unitTypeHash {
				if s := a.gameData.ArmorPartLabels[id.Name]; s != "" {
					label += "  (" + s + ")"
				}
			}
			if imgui.SelectableBoolV(label, id == w.picked, imgui.SelectableFlagsSpanAllColumns, imgui.NewVec2(0, 0)) {
				w.pick(id)
				w.pendingFor, w.pending = id, a.allBuildsBest(l.idx.Files[id])
			}
			if imgui.IsItemClickedV(imgui.MouseButtonRight) {
				imgui.SetClipboardText(id.Name.String())
			}
			if imgui.IsItemHovered() {
				imutils.SetTooltip(fmt.Sprintf("%v\nHash: %v\nIn %v of %v builds, %v to %v\n%v Left-click to preview\n%v Right-click to copy the name hash",
					w.cells.text(row, abName)+"."+w.cells.text(row, abType), id.Name, p.Count, len(l.idx.Builds),
					l.idx.Builds[p.First].Label, l.idx.Builds[p.Last].Label, fnt.I.Preview, fnt.I.ContentCopy))
			}
			for col := abType; col < len(allBuildsCols); col++ {
				if !imgui.TableSetColumnIndex(int32(col)) {
					continue
				}
				if col == abSize {
					imgui.TextUnformatted(humanBytes(w.cells.num(row, col)))
				} else {
					imgui.TextUnformatted(w.cells.text(row, col))
				}
			}
			imgui.PopID()
		}
	}
}

// allBuildsBrowsed is the browsed build's place in the index (-1: not an archived build).
func (a *guiApp) allBuildsBrowsed() int {
	if b := a.versions.build; b != nil && a.versions.store == a.allBuilds.store {
		return b.Index()
	}
	return -1
}

// allBuildsBest is the build to preview a file from: the browsed one if it has the file,
// else the last that has it.
func (a *guiApp) allBuildsBest(runs []app.BuildRun) int {
	if b := a.allBuildsBrowsed(); b >= 0 && app.In(runs, b) != nil {
		return b
	}
	return int(runs[len(runs)-1].Last)
}

// allBuildsStepPreview previews the picked file once its build is open.
func (a *guiApp) allBuildsStepPreview() {
	w := &a.allBuilds
	if w.pending < 0 || a.preview == nil {
		return
	}
	idx := w.idx.Load()
	if idx == nil || w.pending >= len(idx.Builds) {
		w.pending = -1
		return
	}
	label := idx.Builds[w.pending].Label
	id := w.pendingFor
	finish := func(status string) {
		w.status = status
		w.previewBuild, w.pending = w.pending, -1
	}
	if a.versions.store == w.store {
		b, dd, wait, fail := a.buildDirFor(label)
		switch {
		case fail != "":
			w.status, w.pending = fail, -1
		case wait:
			w.status = fmt.Sprintf("%v Opening %v...", fnt.I.HourglassTop, label)
		default:
			a.previewFromBuild(id, b, dd)
			finish(fmt.Sprintf("%v Previewing from %v", fnt.I.Preview, label))
		}
		return
	}
	// The live game (or another folder) is open: read the build beside it.
	o := &w.other
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.label != label {
		o.label, o.dd, o.err = label, nil, nil
		dir, cacheDir := w.store.Dir, a.cacheDir
		go func() {
			dd, _, err := app.OpenArchivedDataDirCached(a.ctx, dir, label, cacheDir, nil)
			o.mu.Lock()
			defer o.mu.Unlock()
			if o.label == label { // still wanted
				o.dd, o.err = dd, err
			}
		}()
	}
	switch {
	case o.err != nil:
		w.status, w.pending = fmt.Sprintf("%v Opening %v: %v", fnt.I.Error, label, o.err), -1
		o.label = "" // try again on the next click
	case o.dd == nil:
		w.status = fmt.Sprintf("%v Opening %v...", fnt.I.HourglassTop, label)
	default:
		a.versions.fileID = id // as a diff against a folder does, see drawVersionsBar
		a.versions.previewDir.Store(o.dd)
		a.preview.LoadFile(a.ctx, id, a.preferences.PreviewVideoVerticalResolution, a.gameData.ColorGrading, a.gameData.EntityVarMapping)
		finish(fmt.Sprintf("%v Previewing from %v", fnt.I.Preview, label))
	}
}

// allBuildsDrawPicked draws the builds of the picked file: a bar with one cell per build,
// and the list of stretches of builds with the same size.
func (a *guiApp) allBuildsDrawPicked(l *allBuildsList) {
	w := &a.allBuilds
	id := w.picked
	imgui.Separator()
	imgui.PushTextWrapPos()
	imgui.TextUnformatted(a.usedInFileLabel(id))
	imgui.PopTextWrapPos()
	runs := l.idx.Files[id]
	if len(runs) == 0 {
		imutils.Textf("Not in any of the %v builds read.", len(l.idx.Builds))
		return
	}
	if w.status != "" {
		imutils.Textf("%v", w.status)
	}

	n := len(l.idx.Builds)
	browsed := a.allBuildsBrowsed()
	origin := imgui.CursorScreenPos()
	barSize := imgui.NewVec2(max(imgui.ContentRegionAvail().X, 10), imgui.FrameHeight())
	clicked := imgui.InvisibleButton("##AllBuildsBar", barSize)
	cell := barSize.X / float32(n)
	dl := imgui.WindowDrawList()
	rect := func(from, to int, color imgui.Vec4) {
		x1 := origin.X + cell*float32(to+1)
		if cell >= 4 {
			x1-- // a line between the cells
		}
		dl.AddRectFilled(imgui.NewVec2(origin.X+cell*float32(from), origin.Y), imgui.NewVec2(x1, origin.Y+barSize.Y), imgui.ColorU32Vec4(color))
	}
	shades := []imgui.Vec4{imgui.NewVec4(0.30, 0.65, 0.40, 1), imgui.NewVec4(0.25, 0.50, 0.75, 1)}
	shade := 0
	runAt := make([]int, n)
	for i := range runAt {
		runAt[i] = -1
	}
	for i, r := range runs {
		if i > 0 && r.Sizes != runs[i-1].Sizes {
			shade = 1 - shade
		}
		for b := int(r.First); b <= int(r.Last); b++ {
			runAt[b] = i
			rect(b, b, shades[shade])
		}
	}
	for b, r := range runAt {
		if r < 0 {
			rect(b, b, imgui.NewVec4(0.5, 0.5, 0.5, 0.25))
		}
	}
	mark := func(b int, color imgui.Vec4) {
		if b >= 0 && b < n {
			x := origin.X + cell*float32(b)
			dl.AddRect(imgui.NewVec2(x, origin.Y), imgui.NewVec2(x+max(cell, 3), origin.Y+barSize.Y), imgui.ColorU32Vec4(color))
		}
	}
	mark(browsed, imgui.NewVec4(1, 1, 1, 0.9))
	mark(w.previewBuild, imgui.NewVec4(1, 0.8, 0.2, 1))
	if imgui.IsItemHovered() {
		b := min(max(int((imgui.MousePos().X-origin.X)/cell), 0), n-1)
		tip := l.idx.Builds[b].Label
		if t := a.allBuildsTitle(b); t != "" {
			tip += "  " + t
		}
		if r := runAt[b]; r >= 0 {
			tip += fmt.Sprintf("\n%v\n%v Click to preview from this build", humanBytes(runs[r].Size()), fnt.I.Preview)
			if clicked {
				w.pendingFor, w.pending = id, b
			}
		} else {
			tip += "\nNot in this build"
		}
		imutils.SetTooltip(tip)
	}

	if imgui.BeginChildStrV("##AllBuildsRuns", imgui.NewVec2(0, 0), 0, 0) {
		for i, r := range runs {
			imgui.PushIDInt(int32(i))
			from, to := l.idx.Builds[r.First].Label, l.idx.Builds[r.Last].Label
			if imgui.SmallButton(fnt.I.Preview + " Preview") {
				w.pendingFor, w.pending = id, int(r.Last)
			}
			imutils.SetItemTooltip("Preview from " + to)
			if a.versions.store == w.store {
				imgui.SameLine()
				imgui.BeginDisabledV(browsed == int(r.Last))
				if imgui.SmallButton(fnt.I.ViewList + " Browse") {
					a.switchBuild(w.store.Builds[r.Last])
				}
				imgui.EndDisabled()
				imutils.SetItemTooltip("Show " + to + " in the Browser")
			}
			imgui.SameLine()
			text := from
			if r.Last != r.First {
				text = fmt.Sprintf("%v to %v (%v builds)", from, to, r.Last-r.First+1)
			}
			text += ", " + humanBytes(r.Size())
			if i > 0 && l.idx.Presence(runs[i-1:i+1]).Gaps > 0 {
				text += ", came back"
			}
			if i > 0 && r.Sizes != runs[i-1].Sizes {
				text += ", other size"
			}
			imgui.TextUnformatted(text)
			imgui.PopID()
		}
	}
	imgui.EndChild()
}

// allBuildsTitle is the patch title of build b of the index.
func (a *guiApp) allBuildsTitle(b int) string {
	if s := a.allBuilds.store; s != nil && b < len(s.Builds) {
		return s.Builds[b].Title()
	}
	return ""
}
