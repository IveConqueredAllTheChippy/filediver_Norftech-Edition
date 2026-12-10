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
	namedOnly     bool
	hideNoPreview bool
	armor         int
	text          string // tile text filter (grid_follow.go)

	textFor   *GameData                // game data textCache belongs to
	textCache map[stingray.Hash]string // unit -> lower-case searched text

	scans []*gridAnimScan // most recent last; at most maxGridAnimScans

	shown, total int // tiles after / before these filters, last frame
	scanning     string
}

// maxGridAnimScans: the browsed build and the diff's older build.
const maxGridAnimScans = 2

type gridAnimScan struct {
	dd       *stingray.DataDir
	cancel   context.CancelFunc
	mu       sync.Mutex
	done     bool
	progress int
	total    int
	animated map[stingray.Hash]bool
}

func (f *gridFilters) active() bool {
	return f.animatedOnly || f.namedOnly || f.hideNoPreview || f.armor != gridArmorAll || strings.TrimSpace(f.text) != ""
}

// gridAnimScanOf is the animation scan of dd's units, started on first use.
// units lists the units to scan (nil: every unit of dd).
func (a *guiApp) gridAnimScanOf(dd *stingray.DataDir, units func() []stingray.Hash) *gridAnimScan {
	f := &a.gridFilter
	for _, s := range f.scans {
		if s.dd == dd {
			return s
		}
	}
	s := &gridAnimScan{dd: dd}
	// Reuse the Animations window's scan of the same build.
	u := &a.animations.users
	u.mu.Lock()
	if u.dd == dd && u.done {
		s.done, s.animated = true, u.animated
	}
	u.mu.Unlock()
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
			found := animatedUnits(ctx, dd, list, func(n int) {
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
	f.scans = append(f.scans, s)
	if len(f.scans) > maxGridAnimScans {
		if old := f.scans[0]; old.cancel != nil {
			old.cancel()
		}
		f.scans = f.scans[1:]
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
		return a.gridAnimScanOf(a.diff.oldDir, func() []stingray.Hash {
			var out []stingray.Hash
			for u, k := range a.diff.unitKind {
				if k == diffRemoved {
					out = append(out, u)
				}
			}
			return out
		}).lookup(id)
	}
	return a.gridAnimScanOf(a.gameData.DataDir, nil).lookup(id)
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
	unknown := 0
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
		out = append(out, id)
	}
	if unknown > 0 {
		if cut {
			f.scanning = fmt.Sprintf("%v units not checked for animations yet (their build has not been opened)", unknown)
		} else {
			f.scanning = fmt.Sprintf("Looking for animated units: %v units to check...", unknown)
			for _, s := range f.scans {
				s.mu.Lock()
				if !s.done && s.total > 0 {
					f.scanning = fmt.Sprintf("Looking for animated units (reading state machines): %v / %v", s.progress, s.total)
				}
				s.mu.Unlock()
			}
		}
	}
	f.shown = len(out)
	return out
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
			imgui.SetItemTooltip(fmt.Sprintf("Show %v units (%v in the diff; same switch as in the diff list)", k, d.counts[k]))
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
			imgui.TextDisabled(f.scanning)
		}
	}
}
