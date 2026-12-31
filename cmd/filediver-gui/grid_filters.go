// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package main

// Model Grid filter checkboxes, on top of the Browser's (or the build
// diff's, or the cut list's) filter: animated units only, named only,
// armour pieces only or none, and hiding tiles that have no preview. While
// the grid follows the build diff, its added / removed / changed boxes are
// here too (the same switches as in the diff list).
//
// "Animated" means the unit's state machine plays at least one clip. It is
// found by a background scan of the units' state machines, once per build
// (the Animations window's scan is reused when it has run on the same
// build).

import (
	"context"
	"fmt"
	"strings"
	"sync"

	"github.com/AllenDang/cimgui-go/imgui"
	"github.com/xypwn/filediver/cmd/filediver-gui/imutils"
	"github.com/xypwn/filediver/decals"
	"github.com/xypwn/filediver/stingray"
)

const (
	gridArmorAll = iota
	gridArmorOnly
	gridArmorNone
)

var gridArmorNames = []string{"Armour: all", "Armour pieces only", "No armour pieces"}

type gridFilters struct {
	animatedOnly  bool
	decalsOnly    bool
	namedOnly     bool
	hideNoPreview bool
	armor         int
	text          string // tile text filter (grid_follow.go)

	textFor   *GameData                // game data textCache belongs to
	textCache map[stingray.Hash]string // unit -> lower-case searched text

	scans      []*gridAnimScan // animated units; most recent last, at most maxGridAnimScans
	decalScans []*gridAnimScan // units with decals; the same

	kitDecals    map[stingray.Hash]bool // units a kit gives a decal sheet
	kitDecalsFor *GameData

	shown, total int // tiles after / before these filters, last frame
	scanning     string
}

// maxGridAnimScans: the browsed build and the diff's older build.
const maxGridAnimScans = 2

// gridAnimScan is a background check of one build's units (animated, or with
// decals: see gridFilters).
type gridAnimScan struct {
	dd       *stingray.DataDir
	cancel   context.CancelFunc
	mu       sync.Mutex
	done     bool
	progress int
	total    int
	animated map[stingray.Hash]bool // units that pass the check
}

func (f *gridFilters) active() bool {
	return f.animatedOnly || f.decalsOnly || f.namedOnly || f.hideNoPreview || f.armor != gridArmorAll || strings.TrimSpace(f.text) != ""
}

// gridAnimScanOf is the animation scan of dd's units, started on first use.
// units lists the units to scan (nil: every unit of dd).
func (a *guiApp) gridAnimScanOf(dd *stingray.DataDir, units func() []stingray.Hash) *gridAnimScan {
	return a.gridUnitScanOf(&a.gridFilter.scans, dd, units, animatedUnits, a.animatedScanDone)
}

// animatedScanDone fills s from the Animations window's scan of the same
// build, if that is done.
func (a *guiApp) animatedScanDone(s *gridAnimScan) {
	// Reuse the Animations window's scan of the same build.
	u := &a.animations.users
	u.mu.Lock()
	if u.dd == s.dd && u.done {
		s.done, s.animated = true, u.animated
	}
	u.mu.Unlock()
}

// gridDecalUnitsOf is the scan of dd's units for decal sheets, started on first use.
func (a *guiApp) gridDecalUnitsOf(dd *stingray.DataDir, units func() []stingray.Hash) *gridAnimScan {
	return a.gridUnitScanOf(&a.gridFilter.decalScans, dd, units, a.decalUnits(), nil)
}

// decalUnits is the check for units with decals.
func (a *guiApp) decalUnits() gridUnitCheck {
	lookup, lookupThin := a.gameData.LookupHash, a.gameData.LookupThinHash
	return func(ctx context.Context, dd *stingray.DataDir, units []stingray.Hash, progress func(int)) map[stingray.Hash]bool {
		opt := decals.Options{LookupHash: lookup, LookupThinHash: lookupThin}
		if progress != nil {
			opt.Progress = func(done, _ int) { progress(done) }
		}
		return decals.UnitsWithDecals(ctx, dd.Files, ddReader(dd), units, opt)
	}
}

// gridUnitCheck finds the units, of the ones listed, that pass a check.
type gridUnitCheck func(ctx context.Context, dd *stingray.DataDir, units []stingray.Hash, progress func(done int)) map[stingray.Hash]bool

// gridUnitScanOf is the scan of dd in scans, started on first use. reuse, if
// set, may fill a new scan from work done elsewhere.
func (a *guiApp) gridUnitScanOf(scans *[]*gridAnimScan, dd *stingray.DataDir, units func() []stingray.Hash, check gridUnitCheck, reuse func(*gridAnimScan)) *gridAnimScan {
	for _, s := range *scans {
		if s.dd == dd {
			return s
		}
	}
	s := &gridAnimScan{dd: dd}
	if reuse != nil {
		reuse(s)
	}
	if !s.done {
		ctx, cancel := context.WithCancel(a.ctx)
		s.cancel = cancel
		var list []stingray.Hash
		if units != nil {
			list = units()
		} else {
			for id := range dd.Files {
				if id.Type == unitTypeHash {
					list = append(list, id.Name)
				}
			}
		}
		s.total = len(list)
		go func() {
			found := check(ctx, dd, list, func(n int) {
				s.mu.Lock()
				s.progress = n
				s.mu.Unlock()
			})
			if ctx.Err() != nil {
				return
			}
			s.mu.Lock()
			s.animated, s.done = found, true
			s.mu.Unlock()
		}()
	}
	*scans = append(*scans, s)
	if len(*scans) > maxGridAnimScans {
		if old := (*scans)[0]; old.cancel != nil {
			old.cancel()
		}
		*scans = (*scans)[1:]
	}
	return s
}

func (s *gridAnimScan) lookup(id stingray.Hash) (animated, known bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.animated[id], s.done
}

// gridAnimated reports whether a grid unit plays animations, and whether
// that is known yet (scans run in the background).
func (a *guiApp) gridAnimated(id stingray.Hash, cut bool) (animated, known bool) {
	if cut {
		return a.cutGridAnimated(id)
	}
	if k, ok := a.diffUnitKind(id); ok && k == diffRemoved && a.diff.oldDir != nil {
		return a.gridAnimScanOf(a.diff.oldDir, a.diffRemovedUnits).lookup(id)
	}
	return a.gridAnimScanOf(a.gameData.DataDir, nil).lookup(id)
}

// gridHasDecals reports whether a grid unit has decals (a material with a
// decal sheet, or a kit that gives it one), and whether that is known yet.
func (a *guiApp) gridHasDecals(id stingray.Hash, cut bool) (has, known bool) {
	if a.kitDecalUnits()[id] {
		return true, true
	}
	if cut {
		return a.cutGridHasDecals(id)
	}
	if k, ok := a.diffUnitKind(id); ok && k == diffRemoved && a.diff.oldDir != nil {
		return a.gridDecalUnitsOf(a.diff.oldDir, a.diffRemovedUnits).lookup(id)
	}
	return a.gridDecalUnitsOf(a.gameData.DataDir, nil).lookup(id)
}

// kitDecalUnits lists the armour pieces and capes some kit puts a decal
// sheet on: their materials only hold a placeholder.
func (a *guiApp) kitDecalUnits() map[stingray.Hash]bool {
	f := &a.gridFilter
	if f.kitDecals != nil && f.kitDecalsFor == a.gameData {
		return f.kitDecals
	}
	f.kitDecals, f.kitDecalsFor = map[stingray.Hash]bool{}, a.gameData
	for _, k := range a.gameData.ArmorSets {
		for u, m := range k.UnitMetadata {
			if m.DecalSheet.Value != 0 && !decals.IsDummy(a.gameData.LookupHash(m.DecalSheet)) {
				if u.Value == 0 {
					u = mediumCapeUnit
				}
				f.kitDecals[u] = true
			}
		}
	}
	return f.kitDecals
}

// diffRemovedUnits lists the units only the diff's older build has.
func (a *guiApp) diffRemovedUnits() []stingray.Hash {
	var out []stingray.Hash
	for u, k := range a.diff.unitKind {
		if k == diffRemoved {
			out = append(out, u)
		}
	}
	return out
}

// filterGridIDs drops the units the grid filters hide, in place. failed
// reports whether a unit's tile was rendered without a preview.
func (a *guiApp) filterGridIDs(ids []stingray.Hash, cut bool, failed func(stingray.Hash) bool) []stingray.Hash {
	f := &a.gridFilter
	f.total, f.scanning = len(ids), ""
	if !f.active() {
		f.shown = len(ids)
		return ids
	}
	unknown, noDecalInfo := 0, 0
	terms := parseQuery(f.text)
	hasText := len(terms.include)+len(terms.exclude) > 0
	out := ids[:0]
	for _, id := range ids {
		if hasText && !terms.match(a.gridTextOf(id, cut)) {
			continue
		}
		if f.namedOnly && !a.gridNamed(id, cut) {
			continue
		}
		if f.armor != gridArmorAll {
			_, armour := a.gameData.ArmorPartLabels[id]
			if armour != (f.armor == gridArmorOnly) {
				continue
			}
		}
		if f.hideNoPreview && failed(id) {
			continue
		}
		if f.animatedOnly {
			anim, known := a.gridAnimated(id, cut)
			if !known {
				unknown++
				continue
			}
			if !anim {
				continue
			}
		}
		if f.decalsOnly {
			has, known := a.gridHasDecals(id, cut)
			if !known {
				noDecalInfo++
				continue
			}
			if !has {
				continue
			}
		}
		out = append(out, id)
	}
	if noDecalInfo > 0 {
		f.scanning = scanStatus("decals", "materials", noDecalInfo, cut, f.decalScans)
	}
	if unknown > 0 {
		f.scanning = scanStatus("animations", "state machines", unknown, cut, f.scans)
	}
	f.shown = len(out)
	return out
}

// scanStatus says how far the background check for what (read from reads) is.
func scanStatus(what, reads string, unknown int, cut bool, scans []*gridAnimScan) string {
	if cut {
		return fmt.Sprintf("%v units not checked for %v yet (their build has not been opened)", unknown, what)
	}
	for _, s := range scans {
		s.mu.Lock()
		done, n, total := s.done, s.progress, s.total
		s.mu.Unlock()
		if !done && total > 0 {
			return fmt.Sprintf("Looking for %v (reading %v): %v / %v units", what, reads, n, total)
		}
	}
	return fmt.Sprintf("Looking for %v: %v units to check...", what, unknown)
}

func (a *guiApp) gridNamed(id stingray.Hash, cut bool) bool {
	if cut {
		if r, ok := a.cutGridRow(id); ok && r.name != "" {
			return true
		}
	}
	_, ok := a.gameData.Hashes[id]
	return ok
}

// drawGridFilterControls draws the filter checkboxes (and, in diff mode,
// the diff status boxes).
func (a *guiApp) drawGridFilterControls(inDiff bool) {
	f := &a.gridFilter
	if inDiff {
		d := &a.diff
		box := func(k diffKind, hide *bool) {
			show := !*hide
			imgui.PushStyleColorVec4(imgui.ColText, k.color())
			if imgui.Checkbox(fmt.Sprintf("%v##grid%v", k, k), &show) {
				*hide = !show
				d.dirty = true
			}
			imgui.PopStyleColor()
			imutils.SetItemTooltip(fmt.Sprintf("Show %v units (%v in the diff; same switch as in the diff list)", k, d.counts[k]))
			imgui.SameLine()
		}
		box(diffAdded, &d.hideAdded)
		box(diffRemoved, &d.hideRemoved)
		box(diffChanged, &d.hideC)
		imgui.TextDisabled("|")
		imgui.SameLine()
	}
	imgui.Checkbox("Animated only", &f.animatedOnly)
	imgui.SetItemTooltip("Only units whose state machine plays at least one animation clip.\n" +
		"Found by reading the units' state machines once per build, in the background.")
	imgui.SameLine()
	imgui.Checkbox("Has decals##grid", &f.decalsOnly)
	imgui.SetItemTooltip("Only units with a decal sheet: in one of their materials, or put on by an armour or cape kit.\n" +
		"Found by reading the units' materials once per build, in the background.")
	imgui.SameLine()
	imgui.Checkbox("Named only##grid", &f.namedOnly)
	imgui.SetItemTooltip("Only units whose path is known")
	imgui.SameLine()
	imgui.SetNextItemWidth(imutils.S(150))
	if imgui.BeginCombo("##GridArmor", gridArmorNames[f.armor]) {
		for i, n := range gridArmorNames {
			if imgui.SelectableBoolV(n, f.armor == i, 0, imgui.NewVec2(0, 0)) {
				f.armor = i
			}
		}
		imgui.EndCombo()
	}
	imgui.SetItemTooltip("Show or hide the units that are pieces of armour kits")
	imgui.SameLine()
	imgui.Checkbox("Hide \"no preview\"", &f.hideNoPreview)
	imgui.SetItemTooltip("Hide tiles that were rendered without a picture (markers, triggers, units that fail to load).\n" +
		"Tiles drop out as they are rendered.")
}

// drawGridFilterStatus draws how many tiles the filters keep, and any scan in progress.
func (a *guiApp) drawGridFilterStatus() {
	f := &a.gridFilter
	if f.active() {
		imutils.Textf("Filters show %v of %v", f.shown, f.total)
		if f.scanning != "" {
			imgui.SameLine()
			imutils.TextDisabled(f.scanning)
		}
	}
}
