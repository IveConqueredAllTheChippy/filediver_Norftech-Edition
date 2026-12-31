// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package main

// Model Grid tabs. The units the Browser (or the build diff) shows are split
// into tabs, and only the open tab renders anything:
//
//   - Units: everything not below.
//   - Levels: terrain stamps. The unit file carries terrain data (a heightmap,
//     no meshes), the marker the hub found for "levels listed as units".
//   - Buildings & large: a /buildings/ path, or shown meshes at least
//     "Large from" metres across (default 20 m: buildings, rocks, vistas,
//     space ships). The costly tiles.
//   - Armour, Capes: armour, helmet and cape kits, each drawn as the whole kit
//     on a body (Kit Assembler renderer), bigger tiles. "Single pieces" shows
//     the piece units instead.
//   - Vehicles: vehicles with their mounted parts (Kit Assembler assemblies,
//     default skin), bigger tiles. "Single units" shows the units instead.
//   - Decals, Everything else and the Levels tab's .level files are not
//     units: grid_files.go.
//   - No view: units whose tile cannot show anything, with the reason: no
//     meshes (markers, triggers, lights, sounds), only collision/shadow
//     meshes, meshes without positions/normals/UVs (terrain projectors),
//     meshes in the dev geometry group the game does not ship, and every
//     tile that failed to render (its error).
//
// Which tab a unit belongs to comes from previews.ProbeUnit: a background
// read of each unit's main data, once per build, in the Browser's order, so
// the first screen sorts first. Nothing is rendered for it.

import (
	"cmp"
	"context"
	"fmt"
	"image"
	"path"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/AllenDang/cimgui-go/imgui"
	fnt "github.com/xypwn/filediver/cmd/filediver-gui/fonts"
	"github.com/xypwn/filediver/cmd/filediver-gui/imutils"
	"github.com/xypwn/filediver/cmd/filediver-gui/widgets/previews"
	datalib "github.com/xypwn/filediver/datalibrary"
	"github.com/xypwn/filediver/stingray"
)

type gridTab int

const (
	gridTabUnits gridTab = iota
	gridTabLevels
	gridTabBuildings
	gridTabArmour
	gridTabCapes
	gridTabVehicles
	gridTabWeapons // grid_weapons.go
	gridTabDecals
	gridTabOther
	gridTabNoView
	numGridTabs
	gridTabPending gridTab = -1 // not sorted yet
)

var gridTabNames = [numGridTabs]string{"Units", "Levels", "Buildings & large", "Armour", "Capes", "Vehicles", "Weapons", "Decals", "Everything else", "No view"}

var gridTabTips = [numGridTabs]string{
	"Every unit not in another tab",
	"Level files (.level: whole levels and large prefab sets, drawn with every unit placed)\nand terrain stamps (level pieces: a unit file with terrain data, a heightmap with no meshes)",
	"Units with a /buildings/ path, or whose shown meshes are at least \"Large from\" metres across\n(buildings, big rocks, vistas, space ships). The costly tiles.",
	"Armour and helmet kits, each drawn as the whole kit (Kit Assembler renderer)",
	"Cape kits: the shared cape mesh with each kit's own colours",
	"Vehicles with their mounted parts (Kit Assembler assemblies, default skin)",
	"Weapons and throwables players can pick, whole (default optics, muzzle, magazine and\nunderbarrel attached), from the side, under their in-game names",
	"Decal sheets: every texture a material uses in a decal slot (found by hash, names not needed),\nwith the models that use each",
	"Everything else the viewport can show that no other tab has: prefabs and SpeedTree plants",
	"Units whose tile cannot show anything, grouped by why",
}

// assembled reports whether the tab shows kits / assemblies instead of unit tiles.
func (t gridTab) assembled(st *gridTabsState) bool {
	return (t == gridTabArmour || t == gridTabCapes || t == gridTabVehicles || t == gridTabWeapons) && !st.pieces[t]
}

type gridTabsState struct {
	cur        gridTab
	switchTo   gridTab // set by Follow selected; the tab bar catches up next frame
	switching  bool
	largeMin   float32
	pieces     [numGridTabs]bool // armour/capes/vehicles: single unit tiles
	armourKind int               // 0 armour + helmets, 1 armour, 2 helmets
	capes      kitTileCapes      // armour kits drawn with their capes (FORK.md 266)
	noViewWhy  string            // No view tab: one reason only ("" all)
	sizes      [numGridTabs]float32
	counts     [numGridTabs]int
	lastActive stingray.FileID // Preview file last followed across tabs

	scans []*gridProbeScan // browsed build, diff's older build

	// tab of each unit, rebuilt when the inputs change
	tabOf      map[stingray.Hash]gridTab
	tabOfFor   *GameData
	tabOfLarge float32
	src        []stingray.Hash // the grid's units before the split
	srcGen     uint64          // bumped when src is made again
	split      gridSplitCache

	// gridAssembledIDs: set of src (for srcGen) and the parsed tile filter
	inSrc    map[stingray.Hash]bool
	inSrcGen uint64
	terms    queryTerms
	termsFor string
	termsOK  bool

	// assembled tabs: one renderer for kits and vehicles, made when first opened
	asm       *previews.UnitThumbnails
	asmErr    error
	asmFor    *GameData
	kits      []datalib.ArmorSet // armour, helmet and cape kits, by name
	kitByID   map[uint32]datalib.ArmorSet
	kitOfUnit map[stingray.Hash][]uint32 // piece unit -> kits
	mounted   mountAssemblies
	weapons   gridWeapons
	vehicles  []int                 // indices into mounted.list
	vehByID   map[stingray.Hash]int // entity -> index into mounted.list
	vehOfUnit map[stingray.Hash][]stingray.Hash
	asmIDs    []stingray.Hash
	asmScroll stingray.Hash // tile to scroll to once drawn
	asmActive stingray.Hash

	nArmourKits, nCapeKits int // armour + helmet kits, cape kits (of kits)

	files gridFilesState // level files, decals, everything else (grid_files.go)
}

func (st *gridTabsState) init() {
	if st.largeMin == 0 {
		st.largeMin = 20
		for i := range st.sizes {
			st.sizes[i] = 140
		}
		st.sizes[gridTabArmour], st.sizes[gridTabCapes], st.sizes[gridTabVehicles] = 220, 220, 260
		st.sizes[gridTabWeapons] = 260
	}
}

// ---- probe scan

type gridProbeScan struct {
	dd       *stingray.DataDir
	cancel   context.CancelFunc
	mu       sync.Mutex
	done     bool
	progress int
	total    int
	probes   map[stingray.Hash]previews.UnitProbe
}

const maxGridProbeScans = 2

func (s *gridProbeScan) lookup(id stingray.Hash) (previews.UnitProbe, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.probes[id]
	return p, ok
}

// gridProbeScanOf is the probe scan of dd, started on first use. first lists
// units to probe before the rest (the Browser's order).
func (a *guiApp) gridProbeScanOf(dd *stingray.DataDir, first []stingray.Hash) *gridProbeScan {
	st := &a.gridTabs
	for _, s := range st.scans {
		if s.dd == dd {
			return s
		}
	}
	s := &gridProbeScan{dd: dd, probes: map[stingray.Hash]previews.UnitProbe{}}
	ctx, cancel := context.WithCancel(a.ctx)
	s.cancel = cancel
	seen := make(map[stingray.Hash]bool, len(first))
	list := make([]stingray.Hash, 0, len(first))
	for _, id := range first {
		if _, ok := dd.Files[stingray.NewFileID(id, unitTypeHash)]; ok && !seen[id] {
			seen[id] = true
			list = append(list, id)
		}
	}
	for id := range dd.Files {
		if id.Type == unitTypeHash && !seen[id.Name] {
			list = append(list, id.Name)
		}
	}
	s.total = len(list)
	lookupThin := a.gameData.LookupThinHash
	go func() {
		pr := previews.UnitProber{
			GetResource:    ddReader(dd),
			LookupThinHash: lookupThin,
		}
		batch := make(map[stingray.Hash]previews.UnitProbe, 64)
		flush := func(n int) {
			s.mu.Lock()
			for k, v := range batch {
				s.probes[k] = v
			}
			s.progress = n
			s.mu.Unlock()
			clear(batch)
		}
		for i, id := range list {
			if ctx.Err() != nil {
				return
			}
			batch[id] = pr.Probe(id)
			if len(batch) >= 64 {
				flush(i + 1)
			}
		}
		flush(len(list))
		s.mu.Lock()
		s.done = true
		s.mu.Unlock()
	}()
	st.scans = append(st.scans, s)
	if len(st.scans) > maxGridProbeScans {
		st.scans[0].cancel()
		st.scans = st.scans[1:]
	}
	return s
}

// gridProbe is the probe of a grid unit (a removed diff unit from the older build).
func (a *guiApp) gridProbe(id stingray.Hash, first []stingray.Hash) (previews.UnitProbe, bool) {
	if k, ok := a.diffUnitKind(id); ok && k == diffRemoved && a.diff.oldDir != nil {
		return a.gridProbeScanOf(a.diff.oldDir, nil).lookup(id)
	}
	return a.gridProbeScanOf(a.gameData.DataDir, first).lookup(id)
}

// ---- sorting units into tabs

// gridUnitTab is the tab of one unit, from its path and probe.
func gridUnitTab(name string, p previews.UnitProbe, armourPiece, vehiclePart bool, largeMin float32) gridTab {
	n := strings.ToLower(name)
	switch {
	case p.NoView != "":
		return gridTabNoView
	case p.Terrain:
		return gridTabLevels
	case strings.Contains(n, "/capes/"):
		return gridTabCapes
	case armourPiece || strings.Contains(n, "fac_helldivers/armor/") || strings.Contains(n, "/helmets/"):
		return gridTabArmour
	case vehiclePart || strings.Contains(n, "/vehicles/"):
		return gridTabVehicles
	case strings.Contains(n, "/buildings/") || (largeMin > 0 && p.Extent >= largeMin):
		return gridTabBuildings
	}
	return gridTabUnits
}

// gridTabOfUnit returns the tab of a grid unit; failed tiles go to No view.
func (a *guiApp) gridTabOfUnit(id stingray.Hash, first []stingray.Hash) gridTab {
	st := &a.gridTabs
	if _, failed := a.modelGrid.State(id); failed {
		return gridTabNoView
	}
	if st.tabOf == nil || st.tabOfFor != a.gameData || st.tabOfLarge != st.largeMin {
		st.tabOf, st.tabOfFor, st.tabOfLarge = map[stingray.Hash]gridTab{}, a.gameData, st.largeMin
	}
	if t, ok := st.tabOf[id]; ok {
		return t
	}
	p, ok := a.gridProbe(id, first)
	if !ok {
		return gridTabPending
	}
	_, armour := a.gameData.ArmorPartLabels[id]
	_, veh := st.vehOfUnit[id]
	t := gridUnitTab(a.gameData.LookupHash(id), p, armour, veh, st.largeMin)
	st.tabOf[id] = t
	return t
}

// splitGridTabs counts every tab and returns the units of the open tab
// (written over the front of ids). pending is the number not sorted yet.
func (a *guiApp) splitGridTabs(ids []stingray.Hash) (out []stingray.Hash, pending int) {
	st := &a.gridTabs
	a.gridProbeScanOf(a.gameData.DataDir, ids) // started in the Browser's order
	a.gridTabsEnsureAssembled()                // vehicle parts sort by the vehicle list
	st.weapons.ensure(a.gameData)
	st.counts = [numGridTabs]int{}
	out = ids[:0]
	for _, id := range ids {
		t := a.gridTabOfUnit(id, nil)
		if t == gridTabPending {
			pending++
			continue
		}
		st.counts[t]++
		if t == st.cur && (st.noViewWhy == "" || t != gridTabNoView || a.gridNoViewWhy(id) == st.noViewWhy) {
			out = append(out, id)
		}
	}
	// assembled tabs count their kits / vehicles in the build
	if !st.pieces[gridTabArmour] {
		st.counts[gridTabArmour] = st.nArmourKits
	}
	if !st.pieces[gridTabCapes] {
		st.counts[gridTabCapes] = st.nCapeKits
	}
	if !st.pieces[gridTabVehicles] {
		st.counts[gridTabVehicles] = len(st.vehicles)
	}
	st.counts[gridTabWeapons] = len(st.weapons.list)
	return out, pending
}

// gridNoViewWhy is why a No view tile shows nothing.
func (a *guiApp) gridNoViewWhy(id stingray.Hash) string {
	if p, ok := a.gridProbe(id, nil); ok && p.NoView != "" {
		return p.NoView
	}
	if _, failed := a.modelGrid.State(id); failed {
		if r, _ := a.modelGrid.NoView(id); r != "" {
			return r
		}
		return previews.NoViewRenderFailed
	}
	return ""
}

// gridNoViewCaption is the tooltip line of a No view tile.
func (a *guiApp) gridNoViewCaption(id stingray.Hash) string {
	p, ok := a.gridProbe(id, nil)
	if !ok || p.NoView == "" {
		return ""
	}
	s := "No view: " + p.NoView
	if p.Detail != "" {
		s += " (" + p.Detail + ")"
	}
	return s
}

// ---- tab bar

// drawGridTabBar draws the tabs and the open tab's own controls. It follows
// the selected file to the tab that holds it.
func (a *guiApp) drawGridTabBar(sourceIDs []stingray.Hash) {
	st := &a.gridTabs
	st.init()
	a.gridTabsFollow(sourceIDs)
	if imgui.BeginTabBarV("##GridTabs", imgui.TabBarFlagsFittingPolicyScroll) {
		for t := gridTab(0); t < numGridTabs; t++ {
			flags := imgui.TabItemFlags(0)
			if st.switching && st.switchTo == t {
				flags |= imgui.TabItemFlagsSetSelected
			}
			n := st.counts[t]
			switch t {
			case gridTabLevels, gridTabOther, gridTabDecals:
				fc := a.gridFileCount(t)
				if t == gridTabLevels && fc > 0 {
					n += fc
				} else if t != gridTabLevels {
					n = fc
				}
			}
			label := fmt.Sprintf("%v (%v)###gridtab%d", gridTabNames[t], n, t)
			if n < 0 {
				label = fmt.Sprintf("%v (?)###gridtab%d", gridTabNames[t], t)
			}
			if imgui.BeginTabItemV(label, nil, flags) {
				if st.switching {
					if t == st.switchTo {
						st.switching = false
					}
				} else if st.cur != t {
					a.gridSetTab(t)
				}
				imgui.EndTabItem()
			}
			imutils.SetItemTooltip(gridTabTips[t])
		}
		imgui.EndTabBar()
	}
	switch st.cur {
	case gridTabLevels:
		f := &st.files
		showFiles := a.gridFileTab() // false also when the build has no level files
		if imgui.RadioButtonBool(fmt.Sprintf("Level files (%v)", len(f.levels)), showFiles) {
			f.levelUnits = false
		}
		imgui.SetItemTooltip(".level files: whole levels and large prefab sets, drawn with everything they place")
		imgui.SameLine()
		if imgui.RadioButtonBool(fmt.Sprintf("Terrain stamps (%v)", st.counts[gridTabLevels]), !showFiles) {
			f.levelUnits = true
		}
		imgui.SetItemTooltip("Terrain stamp units (level pieces: a heightmap, no meshes)")
	case gridTabBuildings:
		imgui.SetNextItemWidth(imutils.S(120))
		if imgui.SliderFloatV("Large from", &st.largeMin, 5, 200, "%.0f m", imgui.SliderFlagsLogarithmic) {
			st.tabOf = nil
		}
		imgui.SetItemTooltip("Units whose shown meshes are at least this many metres across go to this tab (as the unit file states their size)")
	case gridTabArmour, gridTabCapes, gridTabVehicles:
		label := "Single pieces"
		if st.cur == gridTabVehicles {
			label = "Single units"
		}
		imgui.Checkbox(label+"##gridpieces", &st.pieces[st.cur])
		imgui.SetItemTooltip("Show the units one by one instead of the assembled kits / vehicles")
		if st.cur == gridTabArmour && !st.pieces[st.cur] {
			imgui.SameLine()
			imgui.SetNextItemWidth(imutils.S(140))
			kinds := []string{"Armour + helmets", "Armour only", "Helmets only"}
			if imgui.BeginCombo("##armourkind", kinds[st.armourKind]) {
				for i, k := range kinds {
					if imgui.SelectableBoolV(k, st.armourKind == i, 0, imgui.NewVec2(0, 0)) {
						st.armourKind = i
					}
				}
				imgui.EndCombo()
			}
			a.drawKitTileCapes()
		}
	case gridTabWeapons:
		label := "Everything"
		if g := st.weapons.group; g > 0 {
			label = gridWeaponGroups[g-1]
		}
		imgui.SetNextItemWidth(imutils.S(180))
		if imgui.BeginCombo("##weapongroup", label) {
			for i, n := range append([]string{"Everything"}, gridWeaponGroups...) {
				if imgui.SelectableBoolV(n, st.weapons.group == i, 0, imgui.NewVec2(0, 0)) {
					st.weapons.group = i
				}
			}
			imgui.EndCombo()
		}
	case gridTabNoView:
		a.drawNoViewReasons()
	}
}

// gridSetTab opens tab t, keeping each tab's tile size.
func (a *guiApp) gridSetTab(t gridTab) {
	st := &a.gridTabs
	if g := a.modelGrid; g != nil && !st.cur.assembled(st) {
		st.sizes[st.cur] = g.TileSize
	}
	if st.asm != nil && st.cur.assembled(st) {
		st.sizes[st.cur] = st.asm.TileSize
	}
	st.cur = t
	if g := a.modelGrid; g != nil && !t.assembled(st) {
		g.TileSize = st.sizes[t]
	}
	if st.asm != nil && t.assembled(st) {
		st.asm.TileSize = st.sizes[t]
	}
}

func (a *guiApp) drawNoViewReasons() {
	st := &a.gridTabs
	label := st.noViewWhy
	if label == "" {
		label = "Every reason"
	}
	imgui.SetNextItemWidth(imutils.S(360))
	if imgui.BeginCombo("##noviewwhy", label) {
		reasons := append([]string{""}, previews.NoViewReasons...)
		for _, r := range reasons {
			l := r
			if l == "" {
				l = "Every reason"
			}
			if imgui.SelectableBoolV(l, st.noViewWhy == r, 0, imgui.NewVec2(0, 0)) {
				st.noViewWhy = r
			}
		}
		imgui.EndCombo()
	}
	imgui.SetItemTooltip("Why these tiles show nothing. Hover a tile for its own reason.\n" +
		"\"failed to render\": the data looked drawable but the renderer gave up (the tile's tooltip has the error).")
}

// gridTabsFollow switches to the tab of the file selected in Preview (Follow selected).
func (a *guiApp) gridTabsFollow(sourceIDs []stingray.Hash) {
	st := &a.gridTabs
	f := &a.gridFol
	if a.preview == nil {
		return
	}
	active := a.preview.ActiveID()
	if active == st.lastActive && !f.force {
		return
	}
	if !f.on && !f.force {
		st.lastActive = active
		return
	}
	if a.gridTabsFollowFile(active) {
		st.lastActive = active
		return
	}
	sel, _ := a.gridSelected(sourceIDs)
	if sel == (stingray.Hash{}) {
		st.lastActive = active
		return
	}
	t := a.gridTabOfUnit(sel, nil)
	if t == gridTabPending {
		// not known yet: try again next frame (lastActive stays old)
		return
	}
	st.lastActive = active
	if t == gridTabLevels {
		st.files.levelUnits = true // the selected file is a terrain stamp unit
	}
	if t.assembled(st) {
		a.gridTabsEnsureAssembled()
		var target stingray.Hash
		switch t {
		case gridTabArmour, gridTabCapes:
			if ks := st.kitOfUnit[sel]; len(ks) > 0 {
				target = previews.KitTileID(ks[0])
			}
		case gridTabVehicles:
			if vs := st.vehOfUnit[sel]; len(vs) > 0 {
				target = vs[0]
			}
		}
		if target == (stingray.Hash{}) {
			// a piece of no kit / a vehicle unit with no assembly: show it as a single tile
			st.pieces[t] = true
		} else {
			st.asmScroll, st.asmActive = target, target
			// the unit grid's own follow step does not run in an assembled tab
			f.force, f.last, f.note, f.hidden = false, active, "", false
		}
	}
	if t != st.cur {
		a.gridSetTab(t)
		st.switchTo, st.switching = t, true
	}
}

// gridTabsFollowFile follows a selected level file, prefab, SpeedTree plant or
// decal sheet to its tile in a non-unit tab. It reports whether it did.
func (a *guiApp) gridTabsFollowFile(active stingray.FileID) bool {
	st := &a.gridTabs
	f := &st.files
	var t gridTab
	switch active.Type {
	case levelTypeHash:
		t = gridTabLevels
	case prefabTypeHash, speedtreeTypeHash:
		t = gridTabOther
	case textureTypeHash:
		t = gridTabDecals
	default:
		return false
	}
	a.gridFilesSource()
	tile := gridFileTile(active)
	if t == gridTabDecals {
		if f.decalFor == nil {
			return false // decal sheets not found yet (or the tab never opened)
		}
		a.gridDecalTiles(f.decalFor)
		if f.decalOf[tile] == nil {
			return false // a texture that is no decal sheet
		}
	} else if _, ok := f.file[tile]; !ok {
		return false
	}
	if t == gridTabLevels {
		f.levelUnits = false
	}
	f.active, f.scroll = tile, tile
	// the unit grid's own follow step (which ends a "Find selected") does not run in a file tab
	fol := &a.gridFol
	fol.force, fol.last, fol.note, fol.hidden = false, active, "", false
	if t != st.cur {
		a.gridSetTab(t)
		st.switchTo, st.switching = t, true
	}
	return true
}

// ---- assembled tabs

// mediumCapeUnit is the unit of cape kits (a kit lists it as the zero hash).
var mediumCapeUnit = stingray.Sum("content/fac_helldivers/capes/medium_cape")

// gridTabsEnsureAssembled builds the kit and vehicle lists of the browsed build.
func (a *guiApp) gridTabsEnsureAssembled() {
	st := &a.gridTabs
	gd := a.gameData
	if st.asmFor == gd && st.kitByID != nil {
		return
	}
	st.asmFor = gd
	st.kits = st.kits[:0]
	st.kitByID = map[uint32]datalib.ArmorSet{}
	st.kitOfUnit = map[stingray.Hash][]uint32{}
	st.nArmourKits, st.nCapeKits = 0, 0
	for _, k := range gd.ArmorSets {
		switch k.Type {
		case datalib.KitArmor, datalib.KitHelmet, datalib.KitCape:
		default:
			continue
		}
		present := false
		for u := range k.UnitMetadata {
			if u == (stingray.Hash{}) {
				u = mediumCapeUnit
			}
			_, ok := gd.DataDir.Files[stingray.NewFileID(u, unitTypeHash)]
			present = present || ok
		}
		if !present {
			continue // none of its pieces is in this build
		}
		st.kits = append(st.kits, k)
		if k.Type == datalib.KitCape {
			st.nCapeKits++
		} else {
			st.nArmourKits++
		}
		st.kitByID[k.Id.Value] = k
		for u := range k.UnitMetadata {
			if u == (stingray.Hash{}) {
				u = mediumCapeUnit
			}
			st.kitOfUnit[u] = append(st.kitOfUnit[u], k.Id.Value)
		}
	}
	slices.SortFunc(st.kits, func(x, y datalib.ArmorSet) int {
		return cmp.Or(strings.Compare(strings.ToLower(x.Name), strings.ToLower(y.Name)), cmp.Compare(x.Id.Value, y.Id.Value))
	})
	for u := range st.kitOfUnit {
		slices.Sort(st.kitOfUnit[u])
	}
	st.mounted = mountAssemblies{}
	st.mounted.build(gd)
	st.vehicles = st.vehicles[:0]
	st.vehByID = map[stingray.Hash]int{}
	st.vehOfUnit = map[stingray.Hash][]stingray.Hash{}
	for i, asm := range st.mounted.list {
		if len(asm.Parts) == 0 {
			continue
		}
		base := strings.ToLower(gd.LookupHash(asm.Parts[0].Unit))
		if !strings.Contains(base, "/vehicles/") && !strings.Contains(strings.ToLower(asm.Name), "vehicles/") && !isHD1Vehicle(gd, asm) {
			continue
		}
		if _, ok := gd.DataDir.Files[stingray.NewFileID(asm.Parts[0].Unit, unitTypeHash)]; !ok {
			continue
		}
		st.vehicles = append(st.vehicles, i)
		st.vehByID[asm.Entity] = i
		for _, p := range asm.Parts {
			st.vehOfUnit[p.Unit] = append(st.vehOfUnit[p.Unit], asm.Entity)
		}
	}
	st.weapons = gridWeapons{group: st.weapons.group}
	st.tabOf = nil
	if st.asm != nil {
		// made with the old build's kit table: make it again when next needed
		st.asm.Delete()
		st.asm, st.asmErr = nil, nil
	}
}

// gridAsmThumbs makes the assembled tabs' renderer (bigger tiles than the unit grid).
func (a *guiApp) gridAsmThumbs() *previews.UnitThumbnails {
	st := &a.gridTabs
	if st.asm != nil || st.asmErr != nil {
		return st.asm
	}
	g, err := a.newGridThumbnails()
	if err != nil {
		st.asmErr = err
		return nil
	}
	g.SetRenderSize(320)
	g.PerFrame = 1
	g.TileSize = st.sizes[st.cur]
	g.TileImage = func(id stingray.Hash) (img *image.NRGBA, err error) {
		k, ok := st.kitByID[uint32(id.Value)]
		if !ok || id.Value>>32 != 0 {
			return nil, nil // a vehicle
		}
		if k.Type == datalib.KitArmor && st.capes.shown && !a.isHD1() {
			return g.CapedKitTile(id, st.capes.kit, st.capes.behind)
		}
		return g.KitTile(id, k.Type)
	}
	g.TileLoad = func(id stingray.Hash) func(pv *previews.UnitPreviewState) error {
		g.Yaw, g.Pitch = 0.7, -0.35 // the unit grid's angle
		if i, ok := st.weapons.byID[id]; ok && st.cur == gridTabWeapons {
			x := st.weapons.list[i]
			g.Yaw, g.Pitch = weaponTileYaw, weaponTilePitch
			return previews.AssemblyTile(x.Entity, x.Name, x.Parts, nil)
		}
		i, ok := st.vehByID[id]
		if !ok {
			return nil
		}
		asm := st.mounted.list[i]
		var skin *datalib.UnitSkinOverride
		if skins := skinsFor(a.gameData, asm); len(skins) > 0 {
			skin = &skins[0]
		}
		return previews.AssemblyTile(asm.Entity, asm.Name, asm.Parts, skin)
	}
	g.Caption = func(id stingray.Hash) (string, string) {
		if k, ok := st.kitByID[uint32(id.Value)]; ok && id.Value>>32 == 0 {
			return k.Name, fmt.Sprintf("%v kit %v, %v pieces", k.Type, k.Id.Value, len(k.UnitMetadata))
		}
		if i, ok := st.weapons.byID[id]; ok {
			return st.weapons.list[i].Name, st.weapons.list[i].details()
		}
		if i, ok := st.vehByID[id]; ok {
			asm := st.mounted.list[i]
			label := path.Base(asm.Name)
			if strings.HasPrefix(label, "0x") && len(asm.Parts) > 0 {
				label = path.Base(a.gameData.LookupHash(asm.Parts[0].Unit)) // unnamed entity: its unit's name
			}
			return label, fmt.Sprintf("%v parts (Kit Assembler: Mounted parts)", len(asm.Parts))
		}
		return "", ""
	}
	g.TooltipTitle = func(id stingray.Hash) string {
		if k, ok := st.kitByID[uint32(id.Value)]; ok && id.Value>>32 == 0 {
			return k.Name + "\nkit id " + strconv.FormatUint(uint64(k.Id.Value), 10)
		}
		if i, ok := st.weapons.byID[id]; ok {
			x := st.weapons.list[i]
			tip := x.Name
			if x.About != "" {
				tip += "\n" + wrapText(x.About, 60)
			}
			return tip + "\nentity " + id.String()
		}
		if i, ok := st.vehByID[id]; ok {
			return st.mounted.list[i].Name + "\nentity " + id.String()
		}
		return id.String()
	}
	st.asm = g
	return g
}

// gridAssembledIDs lists the tiles of an assembled tab: the kits / vehicles
// with a piece among the grid's units (every one when the Browser shows
// every unit), narrowed by the tile text filter.
func (a *guiApp) gridAssembledIDs(t gridTab, units []stingray.Hash, all bool) []stingray.Hash {
	st := &a.gridTabs
	if st.inSrc == nil || st.inSrcGen != st.srcGen {
		st.inSrc = make(map[stingray.Hash]bool, len(units))
		for _, u := range units {
			st.inSrc[u] = true
		}
		st.inSrcGen = st.srcGen
	}
	inSrc := st.inSrc
	if !st.termsOK || st.termsFor != a.gridFilter.text {
		st.terms, st.termsFor, st.termsOK = parseQuery(a.gridFilter.text), a.gridFilter.text, true
	}
	terms := st.terms
	hasText := len(terms.include)+len(terms.exclude) > 0
	out := st.asmIDs[:0]
	switch t {
	case gridTabArmour, gridTabCapes:
		for _, k := range st.kits {
			switch {
			case t == gridTabCapes && k.Type != datalib.KitCape,
				t == gridTabArmour && k.Type == datalib.KitCape,
				t == gridTabArmour && st.armourKind == 1 && k.Type != datalib.KitArmor,
				t == gridTabArmour && st.armourKind == 2 && k.Type != datalib.KitHelmet:
				continue
			}
			hit := all
			for u := range k.UnitMetadata {
				if u == (stingray.Hash{}) {
					u = mediumCapeUnit
				}
				hit = hit || inSrc[u]
			}
			if _, sel := a.selectedArchives[k.Archive]; sel {
				hit = true
			}
			if !hit {
				continue
			}
			if hasText && !terms.match(strings.ToLower(fmt.Sprintf("%v %v %v %v", k.Name, k.Description, k.Id.Value, a.gameData.LookupHash(k.Archive)))) {
				continue
			}
			out = append(out, previews.KitTileID(k.Id.Value))
		}
	case gridTabVehicles:
		for _, i := range st.vehicles {
			asm := st.mounted.list[i]
			hit := all
			for _, p := range asm.Parts {
				hit = hit || inSrc[p.Unit]
			}
			if !hit {
				continue
			}
			if hasText {
				s := asm.Name
				for _, p := range asm.Parts {
					s += " " + a.gameData.LookupHash(p.Unit)
				}
				if !terms.match(strings.ToLower(s)) {
					continue
				}
			}
			out = append(out, asm.Entity)
		}
	case gridTabWeapons:
		for _, x := range st.weapons.list {
			if g := st.weapons.group; g > 0 && x.Group != gridWeaponGroups[g-1] {
				continue
			}
			hit := all
			for _, p := range x.Parts {
				hit = hit || inSrc[p.Unit]
			}
			if !hit || (hasText && !terms.match(strings.ToLower(x.Name+" "+x.Group+" "+x.Sub+" "+x.details()))) {
				continue
			}
			out = append(out, x.Entity)
		}
	}
	st.asmIDs = out
	return out
}

// drawAssembledGrid draws the Armour, Capes or Vehicles tab as whole kits / vehicles.
func (a *guiApp) drawAssembledGrid(t gridTab, units []stingray.Hash, all bool) {
	st := &a.gridTabs
	a.gridTabsEnsureAssembled()
	g := a.gridAsmThumbs()
	if g == nil {
		imutils.TextError(st.asmErr)
		return
	}
	ids := a.gridAssembledIDs(t, units, all)
	imgui.SetNextItemWidth(imutils.S(140))
	imgui.SliderFloatV("Size##asm", &g.TileSize, 96, 480, "%.0f px", 0)
	imgui.SameLine()
	imgui.Checkbox("Names##asm", &g.ShowLabels)
	imgui.SameLine()
	if imgui.Button(fnt.I.Refresh + " Re-render##asm") {
		g.ClearCache()
	}
	imgui.SetItemTooltip("Throw away these tiles and render them again")
	imgui.SameLine()
	click := "Click: open in the Kit Assembler"
	if t == gridTabWeapons {
		click = "Click: show in the Preview"
	}
	imutils.TextDisabled(fmt.Sprintf("%v tiles (%v rendered). %v", len(ids), g.NumCached(), click))
	if len(ids) == 0 {
		imgui.TextUnformatted("Nothing here for the Browser's current results and the tile filter.")
		g.Update()
		return
	}
	if st.asmScroll != (stingray.Hash{}) && slices.Contains(ids, st.asmScroll) {
		g.ScrollTo(st.asmScroll, true)
		st.asmScroll = stingray.Hash{}
	}
	if id, double, ok := g.Draw(ids, st.asmActive, imutils.GlobalScale); ok {
		st.asmActive = id
		a.gridOpenAssembled(id)
		if double {
			imgui.SetWindowFocusStr(kitAssemblerWindowName)
		}
	}
	g.Update()
}

// gridOpenAssembled shows a kit or vehicle tile in the Kit Assembler.
func (a *guiApp) gridOpenAssembled(id stingray.Hash) {
	st := &a.gridTabs
	if i, ok := st.weapons.byID[id]; ok && st.cur == gridTabWeapons {
		x := st.weapons.list[i]
		if a.preview != nil {
			// Read from the opened game, whatever build the preview was on (as showAssembly).
			a.versions.fileID = stingray.NewFileID(x.Entity, previews.AssemblyTypeHash)
			a.versions.selected, a.versions.wantedLabel = -1, ""
			a.versions.previewDir.Store(nil)
			a.preview.ShowAssembly(x.Entity, x.Name, x.Parts, nil)
			a.preview.LookFrom(weaponTileYaw, weaponTilePitch)
			// Many weapons are named like their unit: do not follow to the unit's own tile.
			st.lastActive, a.gridFol.last = a.preview.ActiveID(), a.preview.ActiveID()
			st.asmActive = id
		}
		return
	}
	w := &a.kitAssembler
	q := ""
	sharedSets := false
	if k, ok := st.kitByID[uint32(id.Value)]; ok && id.Value>>32 == 0 {
		q = strconv.FormatUint(uint64(k.Id.Value), 10)
		sharedSets = true // list the sets sharing its pieces too: the set dropdown, as for a piece
	} else if i, ok := st.vehByID[id]; ok {
		q = st.mounted.list[i].Name
	}
	if q == "" {
		return
	}
	a.isKitAssemblerOpen = true
	w.query = q
	w.followPreview = false
	w.sharedSets = sharedSets
	if !w.built || w.builtFor != a.gameData || !w.mounted.built {
		w.searchPending = true // the window builds its indexes on its next draw, then searches
		return
	}
	w.search(a.gameData)
}
