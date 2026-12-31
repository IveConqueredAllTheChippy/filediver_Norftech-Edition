// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package main

// Cut content in the Model Grid. While the Browser shows the cut-content
// list, the grid can show a tile for every cut unit in it, each rendered
// from the first build that had it (the build the list's preview uses).
//
// Opening a build takes a while (tens of seconds on a full archive), so
// nothing happens until the user presses the start button. The grid then
// opens the builds one after another, oldest first among those the list's
// filter needs, renders every cut unit of the open build (also the ones
// scrolled out of view), and moves on. The next build opens in the
// background while one renders. Units of builds not open yet stay "..."
// tiles.
//
// Cut tiles have their own renderer and cache: they never mix with the
// build's own tiles (a cut unit's hash can name another version of a file
// in the browsed build). Preview only, nothing here exports.

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"

	"github.com/AllenDang/cimgui-go/imgui"
	fnt "github.com/xypwn/filediver/cmd/filediver-gui/fonts"
	"github.com/xypwn/filediver/cmd/filediver-gui/imutils"
	"github.com/xypwn/filediver/cmd/filediver-gui/widgets/previews"
	"github.com/xypwn/filediver/cmd/filediver-gui/widgets/previews/common"
	"github.com/xypwn/filediver/stingray"
)

// cutColor tints cut tiles' labels.
var cutColor = imgui.NewVec4(0.75, 0.60, 1.00, 1)

type cutBuildState uint8

const (
	cutBuildWaiting cutBuildState = iota
	cutBuildRendering
	cutBuildDone
	cutBuildFailed
)

type cutGrid struct {
	started bool // the user asked for the tiles (and has not paused)

	thumbs    *previews.UnitThumbnails // own renderer and cache, see above
	thumbsErr error

	rowsOf  []cutRow                   // the list the indexes below were made for
	rowOf   map[stingray.Hash]int      // cut unit -> row in the cut list
	byBuild map[string][]stingray.Hash // first build -> its cut units

	state   map[string]cutBuildState
	failMsg map[string]string
	cur     string            // build being rendered ("" none)
	curDir  *stingray.DataDir // its data
	stats   map[stingray.Hash]previews.UnitStats

	tab    gridTab // open tab; gridTabAll shows every cut unit
	counts [numGridTabs]int

	// Animated units, units with decals and what each unit is (for the
	// tabs), filled per build in the background.
	// animCtx is the fill's: resetFill cancels it, so a scan of an old fill
	// never writes into the new one's maps.
	animMu     sync.Mutex
	animated   map[stingray.Hash]bool
	decals     map[stingray.Hash]bool
	probes     map[stingray.Hash]previews.UnitProbe
	animDone   map[string]bool
	animCtx    context.Context
	animCancel context.CancelFunc
}

// cutGridShowing reports whether the Model Grid shows cut content now.
func (a *guiApp) cutGridShowing() bool {
	return a.cut.active && a.versions.store != nil && a.cut.rows != nil
}

// cutGridIndex (re)builds the unit indexes when the cut list changed.
func (a *guiApp) cutGridIndex() {
	g := &a.cutG
	c := &a.cut
	if g.rowOf != nil && len(g.rowsOf) == len(c.rows) && (len(c.rows) == 0 || &g.rowsOf[0] == &c.rows[0]) {
		return
	}
	if g.rowOf == nil {
		g.tab = gridTabAll
	}
	g.rowsOf = c.rows
	g.rowOf = map[stingray.Hash]int{}
	g.byBuild = map[string][]stingray.Hash{}
	for i, r := range c.rows {
		if r.id.Type != unitTypeHash || r.first == "" {
			continue
		}
		if _, dup := g.rowOf[r.id.Name]; dup {
			continue
		}
		g.rowOf[r.id.Name] = i
		g.byBuild[r.first] = append(g.byBuild[r.first], r.id.Name)
	}
	g.resetFill()
}

// resetFill forgets every rendered tile and which builds are done.
func (g *cutGrid) resetFill() {
	if g.thumbs != nil {
		g.thumbs.ClearCache()
		g.thumbs.Prefetch = nil
	}
	g.state = map[string]cutBuildState{}
	g.failMsg = map[string]string{}
	g.cur, g.curDir = "", nil
	g.stats = map[stingray.Hash]previews.UnitStats{}
	if g.animCancel != nil {
		g.animCancel()
	}
	g.animCtx, g.animCancel = nil, nil
	g.animMu.Lock()
	g.animated, g.animDone = map[stingray.Hash]bool{}, map[string]bool{}
	g.decals, g.probes = map[stingray.Hash]bool{}, map[stingray.Hash]previews.UnitProbe{}
	g.animMu.Unlock()
}

// cutGridRow is the cut list row of a cut unit.
func (a *guiApp) cutGridRow(id stingray.Hash) (*cutRow, bool) {
	i, ok := a.cutG.rowOf[id]
	if !ok || i >= len(a.cut.rows) {
		return nil, false
	}
	return &a.cut.rows[i], true
}

// cutGridIDs appends the cut units among the rows the cut list shows, in its order.
func (a *guiApp) cutGridIDs(out []stingray.Hash) []stingray.Hash {
	c := &a.cut
	c.cells = a.cutCells()
	if c.dirty {
		c.filter()
	}
	for _, i := range c.shown {
		if r := &c.rows[i]; r.id.Type == unitTypeHash {
			if j, ok := a.cutG.rowOf[r.id.Name]; ok && j == i {
				out = append(out, r.id.Name)
			}
		}
	}
	return out
}

// cutGridBuilds lists the first builds of ids, in archive order.
func (a *guiApp) cutGridBuilds(ids []stingray.Hash) []string {
	seen := map[string]bool{}
	for _, id := range ids {
		if r, ok := a.cutGridRow(id); ok {
			seen[r.first] = true
		}
	}
	builds := slices.Collect(maps.Keys(seen))
	order := make(map[string]int, len(builds))
	for _, label := range builds {
		order[label] = 1 << 30
		if b, err := a.versions.store.Find(label); err == nil && b.Label() == label {
			order[label] = b.Index()
		}
	}
	slices.SortFunc(builds, func(x, y string) int {
		if c := order[x] - order[y]; c != 0 {
			return c
		}
		return strings.Compare(x, y)
	})
	return builds
}

// ensureCutThumbs makes the cut tiles' renderer (on the GL thread).
func (a *guiApp) ensureCutThumbs() bool {
	g := &a.cutG
	if g.thumbs != nil || g.thumbsErr != nil {
		return g.thumbs != nil
	}
	cfg := a.modelGrid // copy the live grid's look
	g.thumbs, g.thumbsErr = previews.NewUnitThumbnails(
		func(id stingray.FileID, typ stingray.DataType) ([]byte, bool, error) {
			dd := g.curDir
			if dd == nil {
				return nil, false, nil
			}
			return readFrom(dd, id, typ)
		},
		func(id stingray.FileID) stingray.FileID { return id }, // no asset overrides for old builds
		common.ExtractorArmorParameters{
			ArmorSets:        a.gameData.ArmorSets,
			SelectedArchives: func() []stingray.Hash { return nil },
		},
		func(h stingray.Hash) string { return a.cutGridName(h) },
		func(h stingray.ThinHash) string { return a.gameData.LookupThinHash(h) },
		&a.extractorConfig,
	)
	if g.thumbs == nil {
		return false
	}
	t := g.thumbs
	t.CanRender = func(id stingray.Hash) bool {
		r, ok := a.cutGridRow(id)
		return ok && g.curDir != nil && r.first == g.cur
	}
	t.BeforeRender = func(id stingray.Hash) {
		if _, ok := g.stats[id]; !ok && g.curDir != nil {
			g.stats[id] = previews.MeasureUnit(id, ddReader(g.curDir), a.gameData.LookupThinHash, true) // size measured now: the build may not stay open
		}
	}
	t.Caption = a.cutGridCaption
	t.LabelColor = func(stingray.Hash) (imgui.Vec4, bool) { return cutColor, true }
	if cfg != nil {
		t.TileSize, t.ShowLabels, t.PerFrame, t.Yaw = cfg.TileSize, cfg.ShowLabels, cfg.PerFrame, cfg.Yaw
	}
	return true
}

// cutGridName is a cut unit's path (the list's name if filediver has none).
func (a *guiApp) cutGridName(id stingray.Hash) string {
	if r, ok := a.cutGridRow(id); ok && r.name != "" {
		return r.name
	}
	return a.gameData.LookupHash(id)
}

func (a *guiApp) cutGridCaption(id stingray.Hash) (label, tip string) {
	r, ok := a.cutGridRow(id)
	if !ok {
		return "", ""
	}
	g := &a.cutG
	var t []string
	t = append(t, fmt.Sprintf("Cut: in %v builds, %v to %v (shown from %v). Preview only", r.builds, r.first, r.last, r.first))
	switch g.state[r.first] {
	case cutBuildWaiting:
		if g.started {
			t = append(t, "Waits for "+r.first+" to open")
		} else {
			t = append(t, "Not rendered: press \"Render cut units\"")
		}
	case cutBuildFailed:
		t = append(t, "Could not open "+r.first+": "+g.failMsg[r.first])
	}
	if l := a.cut.armorLabel(*r); l != "" {
		label = a.gameData.ArmorPartShort[id]
		t = append(t, "Armor piece: "+l)
	}
	if f := a.gridFigures(id); f != "" {
		t = append(t, f)
	}
	if f := a.gridLabelFigure(id); f != "" {
		if label == "" {
			label = baseName(a.cutGridName(id))
		}
		label = f + " " + label
	}
	return label, strings.Join(t, "\n")
}

func baseName(p string) string {
	if i := strings.LastIndexAny(p, "/\\"); i >= 0 {
		return p[i+1:]
	}
	return p
}

// cutGridStep moves the fill on by one step per frame: opens the next
// build the shown units need, queues its units for rendering, and closes
// it once they are all rendered.
// builds is cutGridBuilds of the shown units.
func (a *guiApp) cutGridStep(builds []string) {
	g := &a.cutG
	t := g.thumbs
	if !g.started || t == nil {
		return
	}
	if g.cur != "" && g.curDir != nil {
		// Done when every unit of the build is rendered.
		left := 0
		for _, id := range g.byBuild[g.cur] {
			if done, _ := t.State(id); !done {
				left++
			}
		}
		if left > 0 {
			a.cutGridPrefetchNext(builds)
			return
		}
		g.state[g.cur] = cutBuildDone
		g.cur, g.curDir = "", nil
		t.Prefetch = t.Prefetch[:0]
	}
	if g.cur == "" {
		for _, b := range builds {
			if g.state[b] == cutBuildWaiting {
				g.cur = b
				break
			}
		}
		if g.cur == "" {
			return // all builds the list shows are done
		}
	}
	bd, dd, wait, fail := a.buildDirFor(g.cur)
	switch {
	case fail != "":
		g.state[g.cur] = cutBuildFailed
		g.failMsg[g.cur] = fail
		g.cur = ""
		return
	case wait:
		return
	case dd == nil && bd != nil:
		dd = a.gameData.DataDir // the browsed build itself
	}
	g.curDir = dd
	g.state[g.cur] = cutBuildRendering
	t.Prefetch = append(t.Prefetch[:0], g.byBuild[g.cur]...)
	a.cutGridScanUnits(g.cur, dd)
	a.cutGridPrefetchNext(builds)
}

// cutGridPrefetchNext starts opening the build after the current one, so
// it is ready when the current one is rendered.
func (a *guiApp) cutGridPrefetchNext(builds []string) {
	g := &a.cutG
	for _, b := range builds {
		if b != g.cur && g.state[b] == cutBuildWaiting {
			a.buildDirFor(b)
			return
		}
	}
}

// cutGridScanUnits finds, in the background, which cut units of build label
// play animations or have decals, and what each one is.
func (a *guiApp) cutGridScanUnits(label string, dd *stingray.DataDir) {
	g := &a.cutG
	g.animMu.Lock()
	done := g.animDone[label]
	g.animMu.Unlock()
	if done {
		return
	}
	units := slices.Clone(g.byBuild[label])
	if g.animCtx == nil {
		g.animCtx, g.animCancel = context.WithCancel(a.ctx)
	}
	ctx := g.animCtx
	withDecals, lookupThin := a.decalUnits(), a.gameData.LookupThinHash
	go func() {
		// what each unit is first: the tabs wait for it
		pr := previews.UnitProber{GetResource: ddReader(dd), LookupThinHash: lookupThin}
		probes := make(map[stingray.Hash]previews.UnitProbe, len(units))
		for _, id := range units {
			if ctx.Err() != nil {
				return
			}
			probes[id] = pr.Probe(id)
		}
		g.animMu.Lock()
		if ctx.Err() == nil {
			maps.Copy(g.probes, probes)
		}
		g.animMu.Unlock()
		found := animatedUnits(ctx, dd, units, nil)
		decalled := withDecals(ctx, dd, units, nil)
		if ctx.Err() != nil {
			return
		}
		g.animMu.Lock()
		defer g.animMu.Unlock()
		if ctx.Err() != nil {
			return // the fill was reset meanwhile: these maps are the new fill's
		}
		for id := range found {
			g.animated[id] = true
		}
		maps.Copy(g.decals, decalled)
		g.animDone[label] = true
	}()
}

// cutGridAnimated reports whether a cut unit plays animations, and whether
// that is known yet.
func (a *guiApp) cutGridAnimated(id stingray.Hash) (animated, known bool) {
	g := &a.cutG
	r, ok := a.cutGridRow(id)
	if !ok {
		return false, false
	}
	g.animMu.Lock()
	defer g.animMu.Unlock()
	return g.animated[id], g.animDone[r.first]
}

// cutGridHasDecals reports whether a cut unit has decals, and whether that
// is known yet.
func (a *guiApp) cutGridHasDecals(id stingray.Hash) (has, known bool) {
	g := &a.cutG
	r, ok := a.cutGridRow(id)
	if !ok {
		return false, false
	}
	g.animMu.Lock()
	defer g.animMu.Unlock()
	return g.decals[id], g.animDone[r.first]
}

// gridTabAll is the cut grid's first tab: every cut unit, sorted or not.
const gridTabAll gridTab = -2

// cutGridTabs are the tabs a cut unit can be in. The live grid's other tabs
// hold assembled kits and files, which the cut list does not have.
var cutGridTabs = []gridTab{gridTabAll, gridTabUnits, gridTabLevels, gridTabBuildings, gridTabArmour, gridTabCapes, gridTabVehicles, gridTabNoView}

// cutGridTabOf is the tab of a cut unit (gridTabPending until its build was read).
func (a *guiApp) cutGridTabOf(id stingray.Hash) gridTab {
	g := &a.cutG
	if g.thumbs != nil {
		if _, failed := g.thumbs.State(id); failed {
			return gridTabNoView
		}
	}
	g.animMu.Lock()
	p, ok := g.probes[id]
	g.animMu.Unlock()
	if !ok {
		return gridTabPending
	}
	a.gridTabs.init()
	_, armour := a.gameData.ArmorPartLabels[id]
	if r, ok := a.cutGridRow(id); ok && a.cut.armorLabel(*r) != "" {
		armour = true
	}
	_, veh := a.gridTabs.vehOfUnit[id]
	return gridUnitTab(a.cutGridName(id), p, armour, veh, a.gridTabs.largeMin)
}

// splitCutGridTabs counts the tabs and keeps the open tab's units, in place.
// pending is the number of units whose build was not read yet.
func (a *guiApp) splitCutGridTabs(ids []stingray.Hash) (out []stingray.Hash, pending int) {
	g := &a.cutG
	g.counts = [numGridTabs]int{}
	out = ids[:0]
	for _, id := range ids {
		t := a.cutGridTabOf(id)
		if t == gridTabPending {
			pending++
		} else {
			g.counts[t]++
		}
		if g.tab == gridTabAll || g.tab == t {
			out = append(out, id)
		}
	}
	return out, pending
}

// drawCutGridTabs draws the cut grid's tab bar (total: every cut unit shown).
func (a *guiApp) drawCutGridTabs(total int) {
	g := &a.cutG
	if !imgui.BeginTabBarV("##CutGridTabs", imgui.TabBarFlagsFittingPolicyScroll) {
		return
	}
	for _, t := range cutGridTabs {
		label, tip := fmt.Sprintf("All (%v)###cuttab%d", total, t), "Every cut unit the cut list shows"
		if t != gridTabAll {
			label = fmt.Sprintf("%v (%v)###cuttab%d", gridTabNames[t], g.counts[t], t)
			switch t {
			case gridTabLevels:
				tip = "Terrain stamps: a unit file with terrain data, a heightmap with no meshes"
			case gridTabArmour, gridTabCapes, gridTabVehicles:
				tip = "Single units. Old kits and mounted parts are not put together here"
			default:
				tip = gridTabTips[t]
			}
		}
		if imgui.BeginTabItemV(label, nil, 0) {
			g.tab = t
			imgui.EndTabItem()
		}
		imutils.SetItemTooltip(tip)
	}
	imgui.EndTabBar()
}

// drawCutGridControls draws the start/pause button and the fill status
// (builds: cutGridBuilds of ids).
func (a *guiApp) drawCutGridControls(ids []stingray.Hash, builds []string) {
	g := &a.cutG
	done, failed := 0, 0
	for _, b := range builds {
		switch g.state[b] {
		case cutBuildDone:
			done++
		case cutBuildFailed:
			failed++
		}
	}
	left := len(builds) - done - failed
	switch {
	case !g.started:
		label := fmt.Sprintf("%v Render cut units (%v builds to open)", fnt.I.PlayArrow, left)
		if left == 0 && len(builds) > 0 {
			label = fnt.I.PlayArrow + " Render cut units"
		}
		if imgui.Button(label) && a.ensureCutThumbs() {
			g.started = true
		}
		imgui.SetItemTooltip("Renders a tile for every cut unit the cut list shows, each from the first build\n" +
			"that had it. Opens one build at a time (each takes a while on a full archive);\n" +
			"tiles fill in build by build. Narrow the cut list first to open fewer builds.\n" +
			"Preview only: cut tiles never mix with the build's own tiles.")
	case left > 0:
		if imgui.Button(fnt.I.Pause + " Pause") {
			g.started = false
		}
		imgui.SetItemTooltip("Stop opening builds. Rendered tiles stay; press the button again to go on.")
	default:
		imgui.TextUnformatted(fnt.I.Check)
		imgui.SetItemTooltip("Every build the cut list shows is rendered. Widening the list renders the rest by itself.")
	}
	if g.thumbsErr != nil {
		imutils.TextError(g.thumbsErr)
	}
	imgui.SameLine()
	status := fmt.Sprintf("%v cut units from %v builds: %v done", len(ids), len(builds), done)
	if failed > 0 {
		status += fmt.Sprintf(", %v failed", failed)
	}
	if g.started && g.cur != "" {
		if g.curDir == nil {
			status += fmt.Sprintf(" · %v opening %v...", fnt.I.HourglassTop, g.cur)
		} else {
			left := 0
			if g.thumbs != nil {
				left = len(g.thumbs.Prefetch)
			}
			status += fmt.Sprintf(" · rendering %v (%v to go)", g.cur, left)
		}
	}
	imgui.AlignTextToFramePadding()
	imgui.TextUnformatted(status)
}
