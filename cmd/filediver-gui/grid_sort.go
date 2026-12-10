// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package main

// Model Grid sorting: order the tiles by name, folder, triangle count,
// model size or file size, with a second key for ties. The idea of sorting
// the grid by triangles, size and file size comes from mrbluehi's Filediver
// fork (evil-ai-filediver); this is our own implementation, no code was
// taken from it (see FORK.md).
//
// Triangle counts and sizes come from previews.MeasureUnit, which reads
// each unit's main data and the vertices of its shown meshes (so a size the
// unit file states wrongly is replaced by the real one). Units are measured a few milliseconds' worth
// per frame, so a large grid fills in its order while the GUI stays usable;
// units not measured yet sort last.

import (
	"cmp"
	"fmt"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/AllenDang/cimgui-go/imgui"
	fnt "github.com/xypwn/filediver/cmd/filediver-gui/fonts"
	"github.com/xypwn/filediver/cmd/filediver-gui/imutils"
	"github.com/xypwn/filediver/cmd/filediver-gui/widgets/previews"
	"github.com/xypwn/filediver/stingray"
)

type gridSortKey int

const (
	gridSortNone         gridSortKey = iota // the Browser's order
	gridSortName                            // last part of the path
	gridSortFolder                          // full path: groups by folder (faction, kind of asset)
	gridSortTriangles                       // triangles the tile shows
	gridSortAllTriangles                    // every mesh and LOD
	gridSortSize                            // largest side of the bounding box
	gridSortFileSize                        // main + GPU + stream bytes
	gridSortSizeMismatch                    // how much larger the file's stored size is than the real model
	gridSortCount
)

var gridSortNames = [gridSortCount]string{
	"Browser order", "Name", "Folder", "Triangles", "Triangles (all LODs)", "Model size", "File size", "Size mismatch",
}

var gridSortTips = [gridSortCount]string{
	"Same order as the Browser's result list",
	"By file name (the last part of the path)",
	"By full path, which groups units by folder: faction, vehicles, environment, weapons...",
	"Triangles the tile shows: the most detailed LOD of every visible mesh (no shadow, collision or cull meshes)",
	"Triangles of every mesh and every LOD, helper meshes included",
	"Largest side of the bounding box of the visible meshes, in game units (metres). " +
		"A * marks units whose file states another size; the real size from the vertices is used",
	"Size of the unit file on disk: main, GPU and stream data together",
	"How many times larger the size stored in the unit file is than the real model (its vertices). " +
		"Units whose file states a wrong size come first when sorted largest first; units without a mismatch sort last",
}

// needsSize is true for the keys that need the vertex-checked size, which
// costs a read of each unit's GPU data.
func (k gridSortKey) needsSize() bool {
	return k == gridSortSize || k == gridSortSizeMismatch
}

func (k gridSortKey) needsStats() bool {
	return k == gridSortTriangles || k == gridSortAllTriangles || k == gridSortSize || k == gridSortSizeMismatch
}

type gridStatsKey struct {
	dd *stingray.DataDir
	id stingray.Hash
}

type gridSort struct {
	key, then   gridSortKey
	descending  bool
	showFigures bool // show the sort figure in each tile's label

	stats   map[gridStatsKey]previews.UnitStats
	pending int // units in the current grid not measured yet
}

// gridSortDir is the data dir a grid unit's files are read from (the older
// build for units the build diff shows as removed).
func (a *guiApp) gridSortDir(id stingray.Hash) *stingray.DataDir {
	if k, ok := a.diffUnitKind(id); ok && k == diffRemoved && a.diff.oldDir != nil {
		return a.diff.oldDir
	}
	return a.gameData.DataDir
}

func (a *guiApp) gridUnitStats(id stingray.Hash) (previews.UnitStats, bool) {
	if a.cutGridShowing() {
		st, ok := a.cutG.stats[id] // measured while its build was open
		return st, ok
	}
	st, ok := a.gridSort.stats[gridStatsKey{a.gridSortDir(id), id}]
	return st, ok
}

func (a *guiApp) gridFileSize(id stingray.Hash) int64 {
	if a.cutGridShowing() {
		if r, ok := a.cutGridRow(id); ok && r.size > 0 {
			return r.size
		}
		return -1
	}
	infos := a.gridSortDir(id).Files[stingray.NewFileID(id, unitTypeHash)]
	if len(infos) == 0 {
		return -1
	}
	var n int64
	for _, l := range infos[0].Files {
		n += int64(l.Size)
	}
	return n
}

// measureGridUnits measures unmeasured units of ids for at most budget.
func (a *guiApp) measureGridUnits(ids []stingray.Hash, budget time.Duration) {
	s := &a.gridSort
	if s.stats == nil {
		s.stats = make(map[gridStatsKey]previews.UnitStats)
	}
	needSize := s.key.needsSize() || s.then.needsSize()
	start := time.Now()
	s.pending = 0
	if a.cutGridShowing() {
		// Cut units are measured as they are rendered (cut_grid.go).
		for _, id := range ids {
			if _, ok := a.cutG.stats[id]; !ok {
				s.pending++
			}
		}
		return
	}
	for _, id := range ids {
		dd := a.gridSortDir(id)
		k := gridStatsKey{dd, id}
		if st, ok := s.stats[k]; ok && (st.VertexChecked || !needSize) {
			continue
		}
		if time.Since(start) > budget {
			s.pending++
			continue
		}
		getResource := func(fid stingray.FileID, typ stingray.DataType) ([]byte, bool, error) {
			data, err := dd.Read(fid, typ)
			if err == stingray.ErrFileNotExist || err == stingray.ErrFileDataTypeNotExist {
				return nil, false, nil
			}
			if err != nil {
				return nil, false, err
			}
			return data, true, nil
		}
		s.stats[k] = previews.MeasureUnit(id, getResource, a.gameData.LookupThinHash, needSize)
	}
}

// sortGridIDs sorts ids in place by the chosen keys (stable, so equal
// units keep the Browser's order).
func (a *guiApp) sortGridIDs(ids []stingray.Hash) {
	s := &a.gridSort
	if s.key == gridSortNone {
		return
	}
	if s.key.needsStats() || s.then.needsStats() {
		a.measureGridUnits(ids, 8*time.Millisecond)
	}
	slices.SortStableFunc(ids, func(x, y stingray.Hash) int {
		if c := a.gridCompare(s.key, x, y, s.descending); c != 0 {
			return c
		}
		return a.gridCompare(s.then, x, y, false)
	})
}

// gridCompare compares two units by one key. Units without a figure (not
// measured yet, or failed) sort last in either direction.
func (a *guiApp) gridCompare(key gridSortKey, x, y stingray.Hash, desc bool) int {
	sign := 1
	if desc {
		sign = -1
	}
	num := func(f func(stingray.Hash) (float64, bool)) int {
		vx, okx := f(x)
		vy, oky := f(y)
		switch {
		case okx && oky:
			return sign * cmp.Compare(vx, vy)
		case okx:
			return -1
		case oky:
			return 1
		}
		return 0
	}
	switch key {
	case gridSortName:
		return sign * strings.Compare(a.gridSortName(x), a.gridSortName(y))
	case gridSortFolder:
		return sign * strings.Compare(a.gridSortPath(x), a.gridSortPath(y))
	case gridSortTriangles, gridSortAllTriangles, gridSortSize, gridSortSizeMismatch:
		return num(func(id stingray.Hash) (float64, bool) { return a.gridStatValue(key, id) })
	case gridSortFileSize:
		return num(func(id stingray.Hash) (float64, bool) {
			n := a.gridFileSize(id)
			return float64(n), n >= 0
		})
	}
	return 0
}

func (a *guiApp) gridStatValue(key gridSortKey, id stingray.Hash) (float64, bool) {
	st, ok := a.gridUnitStats(id)
	if !ok || st.Err != nil {
		return 0, false
	}
	switch key {
	case gridSortTriangles:
		return float64(st.Triangles), true
	case gridSortAllTriangles:
		return float64(st.AllTriangles), true
	case gridSortSize:
		return float64(st.Extent), st.Extent > 0
	case gridSortSizeMismatch:
		if !st.SizeMismatch || st.Extent <= 0 {
			return 0, false
		}
		return float64(st.HeaderExtent / st.Extent), true
	}
	return 0, false
}

// gridSortPath is the unit's path, lower case; unnamed units ("0x...")
// sort after named ones.
func (a *guiApp) gridSortPath(id stingray.Hash) string {
	name := a.gameData.LookupHash(id)
	if a.cutGridShowing() {
		name = a.cutGridName(id)
	}
	p := strings.ToLower(name)
	if strings.HasPrefix(p, "0x") {
		return "￿" + p
	}
	return p
}

func (a *guiApp) gridSortName(id stingray.Hash) string {
	p := a.gridSortPath(id)
	if strings.HasPrefix(p, "￿") {
		return p
	}
	return path.Base(p)
}

// gridFigures is a short line with a unit's figures (for the tooltip).
func (a *guiApp) gridFigures(id stingray.Hash) string {
	var parts []string
	if st, ok := a.gridUnitStats(id); ok {
		if st.Err != nil {
			parts = append(parts, "not measured: "+st.Err.Error())
		} else {
			parts = append(parts, fmt.Sprintf("%v triangles shown, %v in all LODs", st.Triangles, st.AllTriangles))
			if st.Extent > 0 && st.VertexChecked {
				parts = append(parts, fmt.Sprintf("size %.2f m", st.Extent))
			} else if st.Extent > 0 {
				parts = append(parts, fmt.Sprintf("size %.2f m (as the unit file states)", st.Extent))
			}
			if st.SizeMismatch {
				parts = append(parts, fmt.Sprintf("the unit file says %.1f m (size mismatch: measured from the vertices)", st.HeaderExtent))
			}
		}
	}
	if n := a.gridFileSize(id); n >= 0 {
		parts = append(parts, "file "+humanBytes(n))
	}
	return strings.Join(parts, " · ")
}

// gridLabelFigure is the figure of the main sort key, short, for a tile's
// label ("" when the key has no figure or it is not known yet).
func (a *guiApp) gridLabelFigure(id stingray.Hash) string {
	if !a.gridSort.showFigures {
		return ""
	}
	switch k := a.gridSort.key; k {
	case gridSortTriangles, gridSortAllTriangles:
		if v, ok := a.gridStatValue(k, id); ok {
			return shortCount(v)
		}
	case gridSortSize:
		if v, ok := a.gridStatValue(k, id); ok {
			if st, _ := a.gridUnitStats(id); st.SizeMismatch {
				return fmt.Sprintf("%.1fm*", v) // * = the file states another size (tooltip)
			}
			return fmt.Sprintf("%.1fm", v)
		}
	case gridSortSizeMismatch:
		if v, ok := a.gridStatValue(k, id); ok {
			st, _ := a.gridUnitStats(id)
			return fmt.Sprintf("x%.0f (%.0fm/%.1fm)", v, st.HeaderExtent, st.Extent)
		}
	case gridSortFileSize:
		if n := a.gridFileSize(id); n >= 0 {
			return humanBytes(n)
		}
	}
	return ""
}

func shortCount(v float64) string {
	switch {
	case v >= 1e6:
		return fmt.Sprintf("%.1fM", v/1e6)
	case v >= 1e3:
		return fmt.Sprintf("%.1fk", v/1e3)
	}
	return fmt.Sprintf("%.0f", v)
}

// humanBytes formats a byte count in B, KiB, MiB or GiB.
func humanBytes(n int64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.1f GiB", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MiB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.0f KiB", float64(n)/(1<<10))
	}
	return fmt.Sprintf("%d B", n)
}

// drawGridSortControls draws the "Sort by" row of the Model Grid window.
func (a *guiApp) drawGridSortControls() {
	s := &a.gridSort
	combo := func(label string, k *gridSortKey, skip gridSortKey) {
		imgui.AlignTextToFramePadding()
		imgui.TextUnformatted(label)
		imgui.SameLine()
		imgui.SetNextItemWidth(imutils.S(150))
		label = "##" + label
		if imgui.BeginCombo(label, gridSortNames[*k]) {
			for i := gridSortKey(0); i < gridSortCount; i++ {
				if i != gridSortNone && i == skip {
					continue
				}
				if imgui.SelectableBoolV(gridSortNames[i], *k == i, 0, imgui.NewVec2(0, 0)) {
					*k = i
				}
				imgui.SetItemTooltip(gridSortTips[i])
			}
			imgui.EndCombo()
		}
	}
	combo("Sort by", &s.key, gridSortNone)
	if s.key == gridSortNone {
		return
	}
	imgui.SameLine()
	icon := fnt.I.ArrowUpward
	if s.descending {
		icon = fnt.I.ArrowDownward
	}
	if imgui.Button(icon + "##sortdir") {
		s.descending = !s.descending
	}
	if s.descending {
		imgui.SetItemTooltip("Largest / Z first. Click for smallest / A first")
	} else {
		imgui.SetItemTooltip("Smallest / A first. Click for largest / Z first")
	}
	imgui.SameLine()
	combo("then by", &s.then, s.key)
	imgui.SetItemTooltip("Second key, for units the first key ranks equal")
	imgui.SameLine()
	imgui.Checkbox("Figures", &s.showFigures)
	imgui.SetItemTooltip("Show the sort figure (triangles, size, file size) in each tile's label")
	if s.pending > 0 {
		imgui.SameLine()
		imutils.Textf("measuring, %v to go", s.pending)
	}
}
