// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package previews

import (
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"

	"github.com/AllenDang/cimgui-go/imgui"
	"github.com/go-gl/mathgl/mgl32"

	fnt "github.com/xypwn/filediver/cmd/filediver-gui/fonts"
	"github.com/xypwn/filediver/cmd/filediver-gui/imutils"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/level"
)

// Levels of the first Helldivers game (FORK.md 251) hold several variations of themselves,
// of which the game draws one for the time of day and one for the enemy (or another one).
// levelVariations is what the preview shows of them, and of the level's invisible parts.
type levelVariations struct {
	extra         *level.Extra
	times, others []level.ObjectSet
	time, other   int // indices into times and others, -1: none
	all           bool
	groups        map[stingray.Hash][]string // nodes and the sets whose units they hold

	helpers []stingray.Hash // nodes of units players never see

	showHelpers, showBoxes, showAreas, showRoutes, showSounds bool
}

func newLevelVariations(extra *level.Extra) *levelVariations {
	if extra == nil {
		return nil
	}
	lv := &levelVariations{extra: extra, time: -1, other: -1, groups: make(map[stingray.Hash][]string)}
	lv.times, lv.others = extra.ObjectSetChoices()
	time, other := extra.Default()
	lv.time = slices.IndexFunc(lv.times, func(set level.ObjectSet) bool { return set.Name == time })
	lv.other = slices.IndexFunc(lv.others, func(set level.ObjectSet) bool { return set.Name == other })
	return lv
}

// shows says whether units that are in the given sets are drawn.
func (lv *levelVariations) shows(sets []string) bool {
	return lv.all || (lv.time >= 0 && slices.Contains(sets, lv.times[lv.time].Name)) ||
		(lv.other >= 0 && slices.Contains(sets, lv.others[lv.other].Name))
}

// applyLevelVariations shows and hides the sets' nodes.
func (pv *UnitPreviewState) applyLevelVariations() {
	if pv.levelVariations == nil {
		return
	}
	for id, sets := range pv.levelVariations.groups {
		node := pv.nodes[id]
		node.shown = pv.levelVariations.shows(sets)
		pv.nodes[id] = node
	}
	for _, id := range pv.levelVariations.helpers {
		node := pv.nodes[id]
		node.shown = pv.levelVariations.showHelpers
		pv.nodes[id] = node
	}
}

// centerLevel looks at the middle of a level: those of the first game begin at a corner.
func (pv *UnitPreviewState) centerLevel() {
	if pv.levelVariations == nil {
		return
	}
	low, high := mgl32.Vec3{math.MaxFloat32, math.MaxFloat32}, mgl32.Vec3{-math.MaxFloat32, -math.MaxFloat32}
	for _, node := range pv.nodes {
		if !node.shown || len(node.children) != 1 || len(pv.objects[node.children[0]]) == 0 || pv.skyUnitSkipped(node.children[0]) {
			continue
		}
		for i := range 2 {
			low[i], high[i] = min(low[i], node.matrix.Col(3)[i]), max(high[i], node.matrix.Col(3)[i])
		}
	}
	if low[0] <= high[0] {
		pv.modelPos = low.Add(high).Mul(-0.5).Vec4(1)
	}
}

// levelUnit returns the object to draw for a unit placed in a level: the unit itself, or,
// if the level gives this copy other materials, one of its own that is made with them.
func (pv *UnitPreviewState) levelUnit(unitID stingray.FileID, overrides map[stingray.ThinHash]stingray.Hash) stingray.FileID {
	if len(overrides) == 0 {
		return unitID
	}
	var name strings.Builder
	fmt.Fprintf(&name, "%v with", unitID.Name)
	for _, slot := range slices.SortedFunc(maps.Keys(overrides), func(a, b stingray.ThinHash) int { return int(int64(a.Value) - int64(b.Value)) }) {
		fmt.Fprintf(&name, " %v=%v", slot, overrides[slot])
	}
	own := stingray.NewFileID(stingray.Sum(name.String()), UNIT)
	if pv.riderAlias == nil {
		pv.riderAlias = make(map[stingray.FileID]stingray.FileID)
	}
	pv.riderAlias[own] = unitID
	if pv.materialSwaps == nil {
		pv.materialSwaps = make(map[stingray.FileID]map[stingray.ThinHash]stingray.Hash)
	}
	pv.materialSwaps[own] = overrides
	return own
}

func levelSetCombo(label, none string, sets []level.ObjectSet, selected *int) (changed bool) {
	name := func(i int) string {
		if i < 0 {
			return none
		}
		return fmt.Sprintf("%v (%v units)", sets[i].Name, len(sets[i].Units))
	}
	imgui.SetNextItemWidth(imutils.S(260))
	if imgui.BeginCombo(label, name(*selected)) {
		for i := -1; i < len(sets); i++ {
			imgui.PushIDInt(int32(i))
			if imgui.SelectableBoolV(name(i), i == *selected, 0, imgui.NewVec2(0, 0)) {
				*selected, changed = i, true
			}
			imgui.PopID()
		}
		imgui.EndCombo()
	}
	return changed
}

// drawLevelVariationsButton draws the toolbar button of levels that have variations.
func (pv *UnitPreviewState) drawLevelVariationsButton() {
	lv := pv.levelVariations
	if lv == nil {
		return
	}
	imgui.SameLine()
	if imgui.Button(fnt.I.Map) {
		imgui.OpenPopupStr("Level variations")
	}
	imgui.SetItemTooltip("Level variations, areas and sounds...")
	if !imgui.BeginPopup("Level variations") {
		return
	}
	defer imgui.EndPopup()
	changed := false
	if len(lv.times)+len(lv.others) == 0 {
		imgui.TextDisabled("This level has no variations.")
	} else {
		imgui.TextUnformatted("The game draws one of each:")
		imgui.BeginDisabledV(lv.all)
		if len(lv.times) > 0 {
			changed = levelSetCombo("Time of day", "None", lv.times, &lv.time) || changed
		}
		if len(lv.others) > 0 {
			changed = levelSetCombo("Variation", "None", lv.others, &lv.other) || changed
			imgui.SetItemTooltip("One of the enemy's sets; if it has none here, one of the others")
		}
		imgui.EndDisabled()
		changed = imgui.Checkbox("All at once", &lv.all) || changed
	}
	imgui.Separator()
	check := func(label, tooltip string, n int, on *bool) {
		imgui.BeginDisabledV(n == 0)
		changed = imgui.Checkbox(fmt.Sprintf("%v (%v)", label, n), on) || changed
		imgui.EndDisabled()
		imutils.SetItemTooltip(tooltip)
	}
	check("Helper units", "Units that players never see: trigger boxes, markers, lights", len(lv.helpers), &lv.showHelpers)
	check("Triggers", "Invisible boxes that notice who enters them", len(lv.extra.Boxes), &lv.showBoxes)
	check("Areas", "Ground on which the game picks random places", len(lv.extra.Areas), &lv.showAreas)
	check("Routes", "Lines through the level, like a convoy's", len(lv.extra.Routes), &lv.showRoutes)
	check("Sounds", "Sounds that play at a place, with the size of the sound's source", len(lv.extra.Sounds), &lv.showSounds)
	if changed {
		pv.applyLevelVariations()
	}
}

// drawLevelOverlay draws the level's invisible parts over the picture. transform goes from
// the level to the screen (clip space).
func (pv *UnitPreviewState) drawLevelOverlay(dl *imgui.DrawList, pos, size imgui.Vec2, transform mgl32.Mat4) {
	lv := pv.levelVariations
	if lv == nil {
		return
	}
	o := overlay{dl, pos, size, transform}
	outline, text, color := o.outline, o.text, overlayColor

	if lv.showBoxes {
		c := color(1, 0.6, 0.2)
		for _, b := range lv.extra.Boxes {
			outline(b.Outline(), c)
			text(b.Matrix.Col(3).Vec3(), c, pv.lookupThinHash(b.Name))
		}
	}
	if lv.showAreas {
		for _, a := range lv.extra.Areas {
			outline(a.Outline(), color(0.4, 1, 0.4))
		}
	}
	if lv.showRoutes {
		c := color(1, 0.3, 0.3)
		for _, r := range lv.extra.Routes {
			outline([][]mgl32.Vec3{r.Points}, c)
			if len(r.Points) > 0 {
				text(r.Points[0], c, "start")
			}
		}
	}
	if lv.showSounds {
		c := color(0.4, 0.8, 1)
		for _, s := range lv.extra.Sounds {
			outline(s.Outline(), c)
			text(s.Matrix.Col(3).Vec3(), c, pv.lookupThinHash(s.Event))
		}
	}
}

// overlay draws lines and text of the level over its picture. transform goes from the level
// to clip space.
type overlay struct {
	dl        *imgui.DrawList
	pos, size imgui.Vec2
	transform mgl32.Mat4
}

const overlayNear = 0.01 // what is behind the camera has a W below 0

func overlayColor(r, g, b float32) uint32 { return imgui.ColorU32Vec4(imgui.NewVec4(r, g, b, 0.9)) }

func (o overlay) toScreen(v mgl32.Vec4) imgui.Vec2 {
	return o.pos.Add(imgui.NewVec2((v[0]/v[3]+1)*o.size.X/2, (1-v[1]/v[3])*o.size.Y/2))
}

func (o overlay) line(a, b mgl32.Vec3, color uint32) {
	p, q := o.transform.Mul4x1(a.Vec4(1)), o.transform.Mul4x1(b.Vec4(1))
	if p[3] < overlayNear && q[3] < overlayNear {
		return
	}
	if p[3] < overlayNear {
		p, q = q, p
	}
	if q[3] < overlayNear {
		q = p.Add(q.Sub(p).Mul((p[3] - overlayNear) / (p[3] - q[3])))
	}
	o.dl.AddLineArgs(o.toScreen(p), o.toScreen(q), color, imutils.S(1.5))
}

func (o overlay) text(at mgl32.Vec3, color uint32, s string) {
	if p := o.transform.Mul4x1(at.Vec4(1)); p[3] >= overlayNear {
		o.dl.AddTextVec2(o.toScreen(p), color, s)
	}
}

func (o overlay) outline(lines [][]mgl32.Vec3, color uint32) {
	for _, l := range lines {
		for i := range len(l) - 1 {
			o.line(l[i], l[i+1], color)
		}
	}
}
