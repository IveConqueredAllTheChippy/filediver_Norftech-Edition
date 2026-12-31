// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package main

// Model Grid tiles that are not units (FORK.md item 76):
//
//   - Levels tab, "Level files": the .level files among the Browser's
//     results, each drawn whole (every unit, SpeedTree and prefab it places),
//     next to the terrain stamps the tab already had.
//   - Everything else: what the viewport can show and no other tab has
//     (prefabs and SpeedTree plants).
//   - Decals: the decal sheets of the build (package decals: textures in a
//     material's decal slot, or of a decal shader material; found by hash),
//     drawn as pictures, with the models that use each.
//
// They have their own tile renderer, like the assembled tabs. A tile's id is
// the file's name hash mixed with its type hash (gridFileTile), so a level,
// a prefab and a texture of the same name never share a tile.

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/draw"
	"io"
	"path"
	"slices"
	"strings"
	"sync"

	"github.com/AllenDang/cimgui-go/imgui"
	fnt "github.com/xypwn/filediver/cmd/filediver-gui/fonts"
	"github.com/xypwn/filediver/cmd/filediver-gui/imutils"
	"github.com/xypwn/filediver/cmd/filediver-gui/widgets"
	"github.com/xypwn/filediver/cmd/filediver-gui/widgets/previews"
	"github.com/xypwn/filediver/dds"
	"github.com/xypwn/filediver/decals"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/unit/texture"
)

var (
	levelTypeHash     = stingray.Sum("level")
	prefabTypeHash    = stingray.Sum("prefab")
	speedtreeTypeHash = stingray.Sum("speedtree")
	textureTypeHash   = stingray.Sum("texture")
)

// gridFileTile is the tile id of a non-unit file.
func gridFileTile(id stingray.FileID) stingray.Hash {
	return stingray.Hash{Value: id.Name.Value ^ id.Type.Value}
}

// decalTileSize is the largest side of a decal tile's picture.
const decalTileSize = 256

type gridFilesState struct {
	g      *previews.UnitThumbnails
	gErr   error
	file   map[stingray.Hash]stingray.FileID // tile -> file
	active stingray.Hash
	scroll stingray.Hash

	levelUnits bool // Levels tab shows the terrain stamp units instead of the level files

	// fork (FORK.md 96): a level tile loads every unit the level places, on the
	// GUI thread, so level tiles are drawn only once clicked unless levelAuto.
	levelAuto   bool
	levelClick  map[stingray.Hash]bool // level tiles asked for by a click
	buildLevels int                    // level files in the whole build (not only the Browser's results)

	// Browser results of the non-unit tabs, made again when the results change
	srcFor  *GameData
	srcGen  uint64
	levels  []stingray.Hash                 // tiles
	others  []stingray.Hash                 // tiles
	inRes   map[stingray.Hash]bool          // file names in the Browser's results (nil: every file)
	decalOf map[stingray.Hash]*decals.Sheet // tile -> sheet
	// decal tiles for the results, made again when the results or the index change
	decalIDs []stingray.Hash
	decalFor *decals.Index
	decalGen uint64

	decal *decalScan

	imgMu   sync.Mutex
	imgs    map[stingray.Hash]*image.NRGBA // decal pictures decoded, until made into a tile
	imgErrs map[stingray.Hash]error
	queued  map[stingray.Hash]bool
	imgGen  uint64 // bumped on a new build or Re-render: older decodes are dropped
	work    chan func()

	usedOpen bool
}

// decalScan is the background decal index of one build.
type decalScan struct {
	gd       *GameData
	cancel   context.CancelFunc
	mu       sync.Mutex
	idx      *decals.Index
	err      error
	done     int
	total    int
	finished bool
}

func (s *decalScan) state() (idx *decals.Index, done, total int, finished bool, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.idx, s.done, s.total, s.finished, s.err
}

// gridFileTab reports whether the open tab shows non-unit tiles.
func (a *guiApp) gridFileTab() bool {
	st := &a.gridTabs
	switch st.cur {
	case gridTabDecals, gridTabOther:
		return true
	case gridTabLevels:
		if st.files.levelUnits {
			return false
		}
		if a.gameData != nil {
			a.gridFilesSource()
			if st.files.buildLevels == 0 {
				return false // a build with no level files: show the terrain stamps
			}
		}
		return true
	}
	return false
}

// gridFilesSource sorts the Browser's results into the non-unit tabs.
func (a *guiApp) gridFilesSource() {
	f := &a.gridTabs.files
	gd := a.gameData
	if f.srcFor == gd && f.srcGen == gd.SearchGen && f.file != nil {
		return
	}
	if f.srcFor != gd {
		// another build: drop its pictures and decal index
		if f.decal != nil {
			f.decal.cancel()
			f.decal = nil
		}
		f.dropDecalPictures()
		if f.g != nil {
			f.g.ClearCache()
		}
		f.decalOf = nil
		f.buildLevels = 0
		for id := range gd.DataDir.Files {
			if id.Type == levelTypeHash {
				f.buildLevels++
			}
		}
	}
	f.srcFor, f.srcGen = gd, gd.SearchGen
	f.file = map[stingray.Hash]stingray.FileID{}
	f.levels, f.others = f.levels[:0], f.others[:0]
	all := len(gd.SortedSearchResultFileIDs) >= len(gd.DataDir.Files)
	f.inRes = nil
	if !all {
		f.inRes = make(map[stingray.Hash]bool, len(gd.SortedSearchResultFileIDs))
	}
	for _, id := range gd.SortedSearchResultFileIDs {
		if f.inRes != nil {
			f.inRes[id.Name] = true
		}
		switch id.Type {
		case levelTypeHash:
			t := gridFileTile(id)
			f.file[t] = id
			f.levels = append(f.levels, t)
		case prefabTypeHash, speedtreeTypeHash:
			t := gridFileTile(id)
			f.file[t] = id
			f.others = append(f.others, t)
		}
	}
	f.decalFor = nil // decal tiles are made again from the new results
}

// dropDecalPictures forgets decoded and queued decal pictures; decodes still
// running for them are thrown away when they finish.
func (f *gridFilesState) dropDecalPictures() {
	f.imgMu.Lock()
	f.imgs, f.imgErrs, f.queued = nil, nil, nil
	f.imgGen++
	f.imgMu.Unlock()
}

// gridDecalScan starts (once per build) and returns the decal index scan.
func (a *guiApp) gridDecalScan() *decalScan {
	f := &a.gridTabs.files
	gd := a.gameData
	if f.decal != nil && f.decal.gd == gd {
		return f.decal
	}
	if f.decal != nil {
		f.decal.cancel()
	}
	ctx, cancel := context.WithCancel(a.ctx)
	s := &decalScan{gd: gd, cancel: cancel}
	f.decal = s
	read := ddReader(gd.DataDir)
	files := gd.DataDir.Files
	lookup, lookupThin := gd.LookupHash, gd.LookupThinHash
	go func() {
		idx, err := decals.Scan(ctx, files, read, decals.Options{
			LookupHash:     lookup,
			LookupThinHash: lookupThin,
			Progress: func(done, total int) {
				s.mu.Lock()
				s.done, s.total = done, total
				s.mu.Unlock()
			},
		})
		s.mu.Lock()
		s.idx, s.err, s.finished = idx, err, true
		s.mu.Unlock()
	}()
	return s
}

// gridDecalTiles lists the decal tiles for the Browser's results: every
// sheet when the Browser shows every file, else the sheets that are in the
// results or used by a material or unit in them.
func (a *guiApp) gridDecalTiles(idx *decals.Index) []stingray.Hash {
	f := &a.gridTabs.files
	if f.decalFor == idx && f.decalGen == f.srcGen && f.decalOf != nil {
		return f.decalIDs
	}
	f.decalFor, f.decalGen = idx, f.srcGen
	f.decalOf = map[stingray.Hash]*decals.Sheet{}
	out := f.decalIDs[:0]
	for _, s := range idx.Sheets {
		if f.inRes != nil && !f.inRes[s.Texture] &&
			!slices.ContainsFunc(s.Units, func(h stingray.Hash) bool { return f.inRes[h] }) &&
			!slices.ContainsFunc(s.Materials, func(h stingray.Hash) bool { return f.inRes[h] }) {
			continue
		}
		id := stingray.NewFileID(s.Texture, textureTypeHash)
		t := gridFileTile(id)
		f.file[t] = id
		f.decalOf[t] = s
		out = append(out, t)
	}
	f.decalIDs = out
	return out
}

// gridFileCount is a non-unit tab's tile count for the tab bar (-1: not known yet).
func (a *guiApp) gridFileCount(t gridTab) int {
	f := &a.gridTabs.files
	if a.gameData == nil {
		return 0
	}
	a.gridFilesSource()
	switch t {
	case gridTabLevels:
		return len(f.levels)
	case gridTabOther:
		return len(f.others)
	case gridTabDecals:
		if f.decal == nil || f.decal.gd != a.gameData {
			return -1 // scanned when the tab is first opened
		}
		idx, _, _, done, _ := f.decal.state()
		if !done || idx == nil {
			return -1
		}
		return len(a.gridDecalTiles(idx))
	}
	return 0
}

// gridFilesThumbs makes the non-unit tabs' tile renderer.
func (a *guiApp) gridFilesThumbs() *previews.UnitThumbnails {
	f := &a.gridTabs.files
	if f.g != nil || f.gErr != nil {
		return f.g
	}
	g, err := a.newGridThumbnails()
	if err != nil {
		f.gErr = err
		return nil
	}
	g.SetRenderSize(320)
	g.PerFrame = 1
	g.TileSize = 160
	g.ShowLabels = true
	g.CanRender = func(tile stingray.Hash) bool {
		id, ok := f.file[tile]
		if !ok {
			return true
		}
		switch id.Type {
		case textureTypeHash:
			return a.gridDecalPictureReady(tile, id)
		case levelTypeHash:
			return f.levelAuto || f.levelClick[tile]
		}
		return true
	}
	g.WaitLabel = func(tile stingray.Hash) string {
		if id, ok := f.file[tile]; ok && id.Type == levelTypeHash && !f.levelAuto && !f.levelClick[tile] {
			return "Level\n(click to draw)"
		}
		return ""
	}
	g.TileImage = func(tile stingray.Hash) (*image.NRGBA, error) {
		id, ok := f.file[tile]
		if !ok || id.Type != textureTypeHash {
			return nil, nil
		}
		f.imgMu.Lock()
		defer f.imgMu.Unlock()
		if err := f.imgErrs[tile]; err != nil {
			return nil, err
		}
		img := f.imgs[tile]
		// the tile keeps it as a texture from now on; an evicted tile decodes again
		delete(f.imgs, tile)
		delete(f.queued, tile)
		return img, nil
	}
	g.TileLoad = func(tile stingray.Hash) func(pv *previews.UnitPreviewState) error {
		id, ok := f.file[tile]
		if !ok || id.Type == textureTypeHash {
			return nil
		}
		dd := a.gameData.DataDir
		thin := a.gameData.ThinHashes
		return func(pv *previews.UnitPreviewState) error {
			main, ok, err := readFrom(dd, id, stingray.DataMain)
			if err != nil {
				return err
			}
			if !ok {
				return fmt.Errorf("%v has no main data", a.gameData.LookupHash(id.Name))
			}
			switch id.Type {
			case levelTypeHash:
				return pv.LoadLevel(id.Name, main, nil)
			case prefabTypeHash:
				return pv.LoadPrefab(id.Name, main, nil)
			case speedtreeTypeHash:
				gpu, _, err := readFrom(dd, id, stingray.DataGPU)
				if err != nil {
					return err
				}
				return pv.LoadSpeedtree(id.Name, main, gpu, thin, nil)
			}
			return fmt.Errorf("no tile for this file type")
		}
	}
	g.Caption = func(tile stingray.Hash) (string, string) {
		id, ok := f.file[tile]
		if !ok {
			return "", ""
		}
		name := a.gameData.LookupHash(id.Name)
		label := path.Base(name)
		switch id.Type {
		case textureTypeHash:
			s := f.decalOf[tile]
			if s == nil {
				return label, ""
			}
			return label, fmt.Sprintf("Decal sheet, slot %v\nUsed by %v materials, %v models%v",
				strings.Join(s.Slots, ", "), len(s.Materials), len(s.Units), a.decalUnitsLine(s, 6))
		case levelTypeHash:
			return label, "Level file: every unit, plant and prefab it places"
		case prefabTypeHash:
			return label, "Prefab"
		case speedtreeTypeHash:
			return label, "SpeedTree plant"
		}
		return label, ""
	}
	g.TooltipTitle = func(tile stingray.Hash) string {
		id, ok := f.file[tile]
		if !ok {
			return tile.String()
		}
		return a.gameData.LookupHash(id.Name) + "." + a.gameData.LookupHash(id.Type) + "\nhash=" + id.Name.String()
	}
	f.g = g
	return g
}

// decalUnitsLine names the first n models using a sheet.
func (a *guiApp) decalUnitsLine(s *decals.Sheet, n int) string {
	if len(s.Units) == 0 {
		return ""
	}
	var b strings.Builder
	for i, u := range s.Units {
		if i == n {
			fmt.Fprintf(&b, "\n  ... and %v more (click the tile for the list)", len(s.Units)-n)
			break
		}
		b.WriteString("\n  " + path.Base(a.gameData.LookupHash(u)))
	}
	return b.String()
}

// gridDecalPictureReady reports whether a decal tile's picture is decoded,
// queueing it on the decoding worker when not (DDS decoding is too slow for
// the frame).
func (a *guiApp) gridDecalPictureReady(tile stingray.Hash, id stingray.FileID) bool {
	f := &a.gridTabs.files
	f.imgMu.Lock()
	defer f.imgMu.Unlock()
	if _, ok := f.imgs[tile]; ok {
		return true
	}
	if _, ok := f.imgErrs[tile]; ok {
		return true
	}
	if f.queued[tile] {
		return false
	}
	if f.imgs == nil {
		f.imgs, f.imgErrs, f.queued = map[stingray.Hash]*image.NRGBA{}, map[stingray.Hash]error{}, map[stingray.Hash]bool{}
	}
	if f.work == nil {
		f.work = make(chan func(), 4096)
		go func() {
			for job := range f.work {
				job()
			}
		}()
	}
	f.queued[tile] = true
	dd := a.gameData.DataDir
	gen := f.imgGen
	select {
	case f.work <- func() {
		f.imgMu.Lock()
		stale := gen != f.imgGen
		f.imgMu.Unlock()
		if stale {
			return // another build, or Re-render: not wanted any more
		}
		img, err := decodeTextureThumb(dd, id, decalTileSize)
		f.imgMu.Lock()
		defer f.imgMu.Unlock()
		if gen != f.imgGen {
			return
		}
		if err != nil {
			f.imgErrs[tile] = err
		} else {
			f.imgs[tile] = img
		}
	}:
	default:
		delete(f.queued, tile) // worker busy: try again in a later frame
	}
	return false
}

// decodeTextureThumb decodes a texture (first image, first mip) and scales it
// to at most size pixels on its longer side.
func decodeTextureThumb(dd *stingray.DataDir, id stingray.FileID, size int) (*image.NRGBA, error) {
	var parts [3][]byte
	for i, typ := range []stingray.DataType{stingray.DataMain, stingray.DataStream, stingray.DataGPU} {
		b, _, err := readFrom(dd, id, typ)
		if err != nil {
			return nil, err
		}
		parts[i] = b
	}
	r := io.MultiReader(bytes.NewReader(parts[0]), bytes.NewReader(parts[1]), bytes.NewReader(parts[2]))
	if _, err := texture.DecodeInfo(r); err != nil {
		return nil, fmt.Errorf("texture info: %w", err)
	}
	img, err := dds.Decode(r, false)
	if err != nil {
		return nil, fmt.Errorf("decoding: %w", err)
	}
	return scaleNRGBA(img.Image, size), nil
}

// scaleNRGBA shrinks src (box filter) so its longer side is at most size.
func scaleNRGBA(src image.Image, size int) *image.NRGBA {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w == 0 || h == 0 {
		return image.NewNRGBA(image.Rect(0, 0, 0, 0))
	}
	full := image.NewNRGBA(image.Rect(0, 0, w, h))
	draw.Draw(full, full.Rect, src, b.Min, draw.Src)
	step := max((max(w, h)+size-1)/size, 1)
	if step == 1 {
		return full
	}
	ow, oh := max(w/step, 1), max(h/step, 1)
	out := image.NewNRGBA(image.Rect(0, 0, ow, oh))
	for y := range oh {
		for x := range ow {
			var sum [4]int
			n := 0
			for yy := y * step; yy < min((y+1)*step, h); yy++ {
				p := full.Pix[full.PixOffset(x*step, yy):]
				for xx := 0; xx < step && x*step+xx < w; xx++ {
					for c := range 4 {
						sum[c] += int(p[xx*4+c])
					}
					n++
				}
			}
			o := out.Pix[out.PixOffset(x, y):]
			for c := range 4 {
				o[c] = byte(sum[c] / n)
			}
		}
	}
	return out
}

// drawFileGrid draws the open non-unit tab.
func (a *guiApp) drawFileGrid() {
	st := &a.gridTabs
	f := &st.files
	a.gridFilesSource()
	g := a.gridFilesThumbs()
	if g == nil {
		imutils.TextError(f.gErr)
		return
	}
	var ids []stingray.Hash
	what := ""
	switch st.cur {
	case gridTabLevels:
		ids, what = f.levels, "level files"
	case gridTabOther:
		ids, what = f.others, "prefabs and SpeedTree plants"
	case gridTabDecals:
		s := a.gridDecalScan()
		idx, done, total, finished, err := s.state()
		switch {
		case err != nil:
			imutils.TextError(err)
			g.Update()
			return
		case !finished:
			imgui.TextUnformatted(fmt.Sprintf("%v Finding decal sheets: reading materials and units, %v of %v", fnt.I.HourglassEmpty, done, total))
			g.Update()
			return
		}
		ids, what = a.gridDecalTiles(idx), "decal sheets"
	}
	ids = a.gridFilesTextFilter(ids)
	imgui.SetNextItemWidth(imutils.S(140))
	imgui.SliderFloatV("Size##files", &g.TileSize, 64, 480, "%.0f px", 0)
	imgui.SameLine()
	imgui.Checkbox("Names##files", &g.ShowLabels)
	imgui.SameLine()
	if imgui.Button(fnt.I.Refresh + " Re-render##files") {
		f.dropDecalPictures()
		g.ClearCache()
	}
	imgui.SetItemTooltip("Throw away these tiles and render them again")
	imgui.SameLine()
	imutils.TextDisabled(fmt.Sprintf("%v %v (%v drawn). Click: show in the Browser and Preview", len(ids), what, g.NumCached()))
	if st.cur == gridTabLevels && !f.levelUnits {
		imgui.Checkbox("Draw all level tiles##files", &f.levelAuto)
		imgui.SetItemTooltip("Off: a level tile is drawn only when you click it, because a level\nloads every unit it places and the window stalls while it draws.\nOn: draw every visible level tile, one per frame.")
		imgui.SameLine()
		imgui.TextDisabled("Big levels take a while to draw: every unit they place is loaded.")
	} else if st.cur == gridTabLevels || st.cur == gridTabOther {
		imgui.TextDisabled("Big levels take a while to draw: every unit they place is loaded.")
	}
	if st.cur == gridTabDecals {
		a.drawDecalUsers()
	}
	if len(ids) == 0 {
		imgui.TextUnformatted("Nothing here for the Browser's current results and the tile filter.")
		g.Update()
		return
	}
	if f.scroll != (stingray.Hash{}) {
		if slices.Contains(ids, f.scroll) {
			g.ScrollTo(f.scroll, true)
		}
		f.scroll = stingray.Hash{} // hidden by the tile filter: don't jump there later
	}
	if tile, double, ok := g.Draw(ids, f.active, imutils.GlobalScale); ok {
		f.active = tile
		if f.levelClick == nil {
			f.levelClick = make(map[stingray.Hash]bool)
		}
		f.levelClick[tile] = true
		if id, ok := f.file[tile]; ok {
			widgets.JumpToGamefile(id)
		}
		if double {
			imgui.SetWindowFocusStr(fnt.I.Preview + " Preview")
		}
	}
	g.Update()
}

// gridFilesTextFilter narrows tiles by the grid's tile text filter.
func (a *guiApp) gridFilesTextFilter(ids []stingray.Hash) []stingray.Hash {
	f := &a.gridTabs.files
	terms := parseQuery(a.gridFilter.text)
	if len(terms.include)+len(terms.exclude) == 0 {
		return ids
	}
	out := make([]stingray.Hash, 0, len(ids))
	for _, t := range ids {
		id := f.file[t]
		if terms.match(strings.ToLower(a.gameData.LookupHash(id.Name) + " " + id.Name.String())) {
			out = append(out, t)
		}
	}
	return out
}

// drawDecalUsers lists the models and materials of the selected decal sheet.
func (a *guiApp) drawDecalUsers() {
	f := &a.gridTabs.files
	s := f.decalOf[f.active]
	label := "Used by: click a decal tile"
	if s != nil {
		label = fmt.Sprintf("Used by %v: %v models, %v materials", path.Base(a.gameData.LookupHash(s.Texture)), len(s.Units), len(s.Materials))
	}
	imgui.SetNextItemOpenV(f.usedOpen, imgui.CondAlways)
	f.usedOpen = imgui.CollapsingHeaderTreeNodeFlagsV(label+"###decalusers", 0)
	if !f.usedOpen || s == nil {
		return
	}
	if imgui.BeginChildStrV("##decalusers", imgui.NewVec2(0, imutils.S(160)), imgui.ChildFlagsBorders|imgui.ChildFlagsResizeY, 0) {
		row := func(id stingray.FileID, kind string) {
			name := a.gameData.LookupHash(id.Name)
			if imgui.SelectableBool(fmt.Sprintf("%v  %v##%v", kind, name, id.Name.String())) {
				widgets.JumpToGamefile(id)
			}
			imgui.SetItemTooltip("Show in the Browser and Preview")
		}
		for _, u := range s.Units {
			row(stingray.NewFileID(u, unitTypeHash), "model   ")
		}
		for _, m := range s.Materials {
			row(stingray.NewFileID(m, stingray.Sum("material")), "material")
		}
		if len(s.Units) == 0 {
			imgui.TextDisabled("No unit names one of these materials directly (levels, particles or armour kits may set them).")
		}
	}
	imgui.EndChild()
}
