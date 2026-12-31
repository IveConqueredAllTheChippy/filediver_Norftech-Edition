// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package main

// Animations window: one place for every animation of the unit open in Preview.
//   - its own clips (from its state machine, with the state that plays each), its blend states
//     (clips mixed by weights, with sliders), and clips in its animations folder that the
//     state machine does not link; click a clip to play it on the model in Preview
//   - the diver clips the avatar plays for it (events named after the unit, e.g.
//     frv_enter_front_left), with the seat each most likely belongs to
//   - one export: the unit with the ticked clips, plus a diver dummy on each seat that has
//     ticked diver clips (glTF/glb)
// When an animation file is open in Preview instead, it lists the units that play it and
// plays it on one of them.
// Playback is upstream Filediver's animation player (state machine preview, keyframes); the
// clip finding and the scene export are the fork's (vehanims); the ideas of playing blend states, of
// unlinked folder clips and of playing a browsed clip on its unit come from mrbluehi's fork
// evil-ai-filediver (no code copied).

import (
	"fmt"
	"maps"
	"math"
	"os"
	"path"
	"slices"
	"strings"
	"sync"

	"github.com/AllenDang/cimgui-go/imgui"
	"github.com/skratchdot/open-golang/open"
	fnt "github.com/xypwn/filediver/cmd/filediver-gui/fonts"
	"github.com/xypwn/filediver/cmd/filediver-gui/imutils"
	"github.com/xypwn/filediver/cmd/filediver-gui/widgets"
	"github.com/xypwn/filediver/cmd/filediver-gui/widgets/previews"
	vs "github.com/xypwn/filediver/extractor/vehicle_scene"
	"github.com/xypwn/filediver/stingray"
)

var animationsWindowName = fnt.I.Animation + " Animations"

var animationTypeHash = stingray.Sum("animation")

// a clip to play once its unit is open in Preview
type pendingPlay struct {
	unit   stingray.FileID
	clips  []stingray.Hash
	w      []float32
	frames int
}

type animationsWin struct {
	mu        sync.Mutex
	unit      stingray.Hash
	loading   bool
	info      *vs.Info
	err       error
	sel       map[stingray.Hash]bool // own and folder clips ticked for export
	diverSel  map[[2]int]bool        // (diver clip, seat)
	filter    string
	divFilter string
	generic   bool
	weights   map[int][]float32 // blend index -> weights
	vars      []float32         // animation variable values the blend formulas read
	manual    map[int]bool      // blend index -> weights set by hand although it has a formula
	playing   int               // blend index playing, -1 none
	noSeating bool              // diver clips play on a diver alone instead of seated

	pending *pendingPlay
	playErr error

	exporting bool
	exportMsg string
	exportErr error

	users animUsers

	// Kit Assembler scene in Preview: the part whose clips are listed (its unit)
	asmScene stingray.FileID
	asmPart  stingray.Hash
	apart    bool                       // mounted parts do not play along
	parts    map[stingray.Hash]*vs.Info // the scene's units' own clips (nil value: being read, or unreadable)
	partsDD  *stingray.DataDir          // the build parts are from
}

// player is the animation player of the unit the window lists (an assembly part has its own).
func (w *animationsWin) player(upv *previews.UnitPreviewState) *previews.AnimationPreview {
	if upv == nil {
		return nil
	}
	if w.asmScene.Name.Value != 0 {
		return upv.PartAnimation(w.unit)
	}
	if !upv.AnimationReady() {
		return nil
	}
	return upv.Animation()
}

// isBase tells whether the unit listed is the scene's base (or a unit alone): divers sit on it.
func (w *animationsWin) isBase(upv *previews.UnitPreviewState) bool {
	return w.asmScene.Name.Value == 0 || upv == nil || upv.PartIsBase(w.unit)
}

func (w *animationsWin) load(a *guiApp, h stingray.Hash) {
	w.unit, w.loading, w.info, w.err = h, true, nil, nil
	w.sel, w.diverSel, w.weights, w.playing = map[stingray.Hash]bool{}, map[[2]int]bool{}, map[int][]float32{}, -1
	w.vars, w.manual = nil, map[int]bool{}
	gd, dd := a.gameData, a.previewDataDir()
	go func() {
		info, err := vs.Inspect(dd.Read, gd.LookupHash, gd.LookupThinHash, h)
		if info != nil {
			var anims []stingray.Hash
			for id := range dd.Files {
				if id.Type == animationTypeHash {
					anims = append(anims, id.Name)
				}
			}
			vs.FindLooseClips(dd.Read, gd.LookupHash, info, anims)
		}
		w.mu.Lock()
		defer w.mu.Unlock()
		if w.unit != h {
			return
		}
		w.loading, w.info, w.err = false, info, err
		if info != nil {
			for _, v := range info.Vars {
				w.vars = append(w.vars, v.Default)
			}
			for i, b := range info.Blends {
				w.weights[i] = slices.Clone(b.Weights)
				if b.Own != nil {
					if ws, _, err := b.Own.Eval(w.vars); err == nil {
						w.weights[i] = ws
					}
				}
			}
			for ci, c := range info.DiverClips {
				if c.Group == "generic" {
					continue
				}
				for _, s := range c.Seats {
					w.diverSel[[2]int{ci, s}] = true
				}
			}
		}
	}()
}

func shortSeat(n string) string {
	return strings.TrimPrefix(strings.TrimPrefix(n, "attach_"), "seat_")
}

// playOn opens unit in Preview (through the browser) and plays clips there once it is loaded.
func (a *guiApp) playOn(w *animationsWin, unit stingray.Hash, clips []stingray.Hash, weights []float32) {
	id := stingray.NewFileID(unit, unitTypeHash)
	w.pending = &pendingPlay{unit: id, clips: clips, w: weights}
	w.playErr = nil
	if a.preview.ActiveID() != id {
		widgets.JumpToGamefile(id)
	}
}

func (a *guiApp) servePendingPlay(w *animationsWin) {
	p := w.pending
	if p == nil {
		return
	}
	upv := a.preview.Unit()
	if a.preview.ActiveID() != p.unit || upv == nil {
		p.frames++
		if p.frames > 600 {
			w.pending, w.playErr = nil, fmt.Errorf("could not open %v in Preview", a.gameData.LookupHash(p.unit.Name))
		}
		return
	}
	if !upv.AnimationReady() {
		p.frames++
		if p.frames > 600 {
			w.pending, w.playErr = nil, fmt.Errorf("%v has no skeleton to play the clip on", a.gameData.LookupHash(p.unit.Name))
		}
		return
	}
	if len(p.clips) == 1 {
		w.playErr = upv.PlayAnimation(p.clips[0])
	} else {
		w.playErr = upv.PlayBlend(p.clips, p.w)
	}
	w.pending = nil
}

func (a *guiApp) drawAnimationsWindow() {
	if !a.isAnimationsOpen {
		return
	}
	defer imgui.End()
	if !imgui.BeginV(animationsWindowName, &a.isAnimationsOpen, 0) {
		return
	}
	if a.gameData == nil || a.preview == nil {
		imgui.TextUnformatted("Loading game data...")
		return
	}
	w := &a.animations
	w.mu.Lock()
	defer w.mu.Unlock()
	a.servePendingPlay(w)
	active := a.preview.ActiveID()

	if active.Type == animationTypeHash {
		a.drawClipUsers(w, active.Name)
		return
	}
	listed := stingray.Hash{}
	switch active.Type {
	case unitTypeHash:
		w.asmScene = stingray.FileID{}
		listed = active.Name
	case previews.AssemblyTypeHash:
		listed = a.drawAssemblyPartPicker(w, active)
	default:
		w.asmScene = stingray.FileID{}
	}
	if listed.Value != 0 && listed != w.unit && !w.exporting {
		w.load(a, listed)
	}
	if w.unit.Value == 0 || listed.Value == 0 {
		imgui.PushTextWrapPos()
		imgui.TextUnformatted("Open a unit in Preview (a vehicle, an exosuit, an enemy, ...) to list and play its animations, " +
			"or open an animation file to find the units that play it.")
		imgui.PopTextWrapPos()
		return
	}
	if w.asmScene.Name.Value == 0 {
		imgui.TextUnformatted("Unit: " + a.gameData.LookupHash(w.unit))
	}
	if w.loading {
		imgui.TextUnformatted("Reading state machines...")
		return
	}
	if w.err != nil {
		imutils.TextError(w.err)
		return
	}
	info := w.info
	a.drawTransport(w)
	imgui.Separator()
	a.drawAnimExport(w, info)
	imgui.Separator()

	imgui.SetNextItemWidth(imutils.S(240))
	imgui.InputTextWithHint("##animfilter", fnt.I.Search+" Filter clips (-word excludes)...", &w.filter, 0, nil)

	if imgui.CollapsingHeaderTreeNodeFlagsV(fmt.Sprintf("Clips of this unit (%d)###ownclips", len(info.VehicleClips)), imgui.TreeNodeFlagsDefaultOpen) {
		if len(info.VehicleClips) == 0 {
			imgui.TextUnformatted("Its state machine links no clips (or it has none).")
		} else {
			a.drawClipTable(w, "own", info.VehicleClips, true)
		}
	}
	if len(info.Blends) > 0 && imgui.CollapsingHeaderTreeNodeFlagsV(fmt.Sprintf("Blend states (%d)###blends", len(info.Blends)), 0) {
		a.drawBlends(w, info)
	}
	if imgui.CollapsingHeaderTreeNodeFlagsV(fmt.Sprintf("In its animations folder, not linked (%d)###loose", len(info.LooseClips)), 0) {
		imgui.PushTextWrapPos()
		imgui.TextDisabled("Clips stored next to this unit that its state machine does not play: often cut or unused, sometimes played by code.")
		imgui.PopTextWrapPos()
		if len(info.LooseClips) > 0 {
			a.drawClipTable(w, "loose", info.LooseClips, false)
		}
	}
	if !vs.IsAvatar(w.unit) && w.isBase(a.preview.Unit()) {
		a.drawDiverClips(w, info)
	}
}

func (a *guiApp) drawTransport(w *animationsWin) {
	upv := a.preview.Unit()
	an := w.player(upv)
	if an == nil {
		imgui.TextDisabled("This unit has no skeleton: its clips can be exported, not played here.")
		return
	}
	if an.Playing() {
		if imgui.Button(fnt.I.Pause + "##animpause") {
			an.SetPlaying(false)
		}
	} else if imgui.Button(fnt.I.PlayArrow + "##animplay") {
		an.SetPlaying(true)
	}
	imgui.SetItemTooltip("Play / pause")
	imgui.SameLine()
	if imgui.Button(fnt.I.Replay + "##animrestart") {
		an.SetTime(0)
		an.SetPlaying(true)
	}
	imgui.SetItemTooltip("From the start")
	imgui.SameLine()
	t := an.Time()
	imgui.SetNextItemWidth(imutils.S(220))
	if imgui.SliderFloatV("##animtime", &t, 0, max(an.Duration(), 0.001), fmt.Sprintf("%.2f / %.2f s", t, an.Duration()), 0) {
		an.SetPlaying(false)
		an.SetTime(t)
	}
	imgui.SameLine()
	sp := an.Speed()
	imgui.SetNextItemWidth(imutils.S(90))
	if imgui.SliderFloatV("##animspeed", &sp, 0.1, 3, "speed %.2fx", 0) {
		an.SetSpeed(sp)
	}
	imgui.SameLine()
	loop := an.Loop()
	if imgui.Checkbox("Loop", &loop) {
		an.SetLoop(loop)
	}
	imgui.SameLine()
	rm := an.RootMotion()
	if imgui.Checkbox("Root motion", &rm) {
		an.SetRootMotion(rm)
	}
	imgui.SetItemTooltip("Let the clip move the whole model. Off keeps walk cycles in place.")
	name := "(none: click a clip below)"
	if an.Loaded() {
		name = a.gameData.LookupHash(an.ClipName())
		if an.Blending() && w.playing >= 0 && w.info != nil && w.playing < len(w.info.Blends) {
			name = "blend " + w.info.Blends[w.playing].State
		}
	}
	imgui.TextUnformatted("Playing: " + name)
	if w.info != nil && w.isBase(upv) {
		for _, st := range w.info.Seats {
			if h := upv.RiderClip(st.Node); h.Value != 0 {
				imgui.TextUnformatted(fmt.Sprintf("Diver on %v: %v", shortSeat(st.Name), a.gameData.LookupHash(h)))
			}
		}
	}
	if w.playErr != nil {
		imutils.TextError(w.playErr)
	}
	if w.pending != nil {
		imgui.TextDisabled("Opening the unit...")
	}
}

func (a *guiApp) drawClipTable(w *animationsWin, id string, clips []vs.Clip, withState bool) {
	imgui.PushIDStr(id)
	defer imgui.PopID()
	if imgui.SmallButton("Tick shown") {
		for _, c := range clips {
			if matchFilter(c.Label+" "+c.State, w.filter) {
				w.sel[c.Anim] = true
			}
		}
	}
	imgui.SameLine()
	if imgui.SmallButton("Untick all") {
		for _, c := range clips {
			delete(w.sel, c.Anim)
		}
	}
	imgui.SameLine()
	imgui.TextDisabled("(ticked clips go into the export)")
	cols := int32(4)
	if withState {
		cols = 5
	}
	flags := imgui.TableFlagsBorders | imgui.TableFlagsRowBg | imgui.TableFlagsScrollY | imgui.TableFlagsResizable
	if imgui.BeginTableV("##clips", cols, flags, imgui.NewVec2(0, imutils.S(220)), 0) {
		imgui.TableSetupColumnV("##x", imgui.TableColumnFlagsWidthFixed, imutils.S(22), 0)
		imgui.TableSetupColumnV("Clip (click to play)", imgui.TableColumnFlagsWidthStretch, 3, 0)
		imgui.TableSetupColumnV("Len", imgui.TableColumnFlagsWidthFixed, imutils.S(44), 0)
		if withState {
			imgui.TableSetupColumnV("State", imgui.TableColumnFlagsWidthStretch, 2, 0)
		}
		imgui.TableSetupColumnV("##go", imgui.TableColumnFlagsWidthFixed, imutils.S(22), 0)
		imgui.TableSetupScrollFreeze(0, 1)
		imgui.TableHeadersRow()
		playing := stingray.Hash{}
		if an := w.player(a.preview.Unit()); an != nil && an.Loaded() && !an.Blending() {
			playing = an.ClipName()
		}
		for i, c := range clips {
			if !matchFilter(c.Label+" "+c.State, w.filter) {
				continue
			}
			imgui.TableNextRow()
			imgui.TableNextColumn()
			sel := w.sel[c.Anim]
			if imgui.Checkbox(fmt.Sprintf("##s%d", i), &sel) {
				if sel {
					w.sel[c.Anim] = true
				} else {
					delete(w.sel, c.Anim)
				}
			}
			imgui.TableNextColumn()
			label := c.Label
			if c.Additive {
				label += "  [additive]"
			}
			if imgui.SelectableBoolV(fmt.Sprintf("%v##p%d", label, i), c.Anim == playing, imgui.SelectableFlagsNone, imgui.NewVec2(0, 0)) {
				if upv := a.preview.Unit(); upv != nil {
					w.playErr = upv.PlayAnimationOn(w.unit, c.Anim)
					w.playing = -1
					if w.playErr == nil {
						a.playMounted(w, upv, c)
					}
				}
			}
			if imgui.IsItemHovered() {
				imgui.SetTooltip(strings.ReplaceAll(a.gameData.LookupHash(c.Anim), "%", "%%"))
			}
			imgui.TableNextColumn()
			imgui.TextUnformatted(fmt.Sprintf("%.2fs", c.Length))
			if withState {
				imgui.TableNextColumn()
				st := c.State
				if c.Loop {
					st += " (loops)"
				}
				imgui.TextUnformatted(st)
			}
			imgui.TableNextColumn()
			if imgui.SmallButton(fnt.I.Search + fmt.Sprintf("##g%d", i)) {
				widgets.JumpToGamefile(stingray.NewFileID(c.Anim, animationTypeHash))
			}
			imgui.SetItemTooltip("Show this animation file in the Browser (its keyframes, and the units that play it)")
		}
		imgui.EndTable()
	}
}

func (a *guiApp) drawBlends(w *animationsWin, info *vs.Info) {
	imgui.PushTextWrapPos()
	imgui.TextDisabled("A blend state mixes several clips (walk forward + walk left, idle low + idle high...). The game sets the weights from animation variables while it runs: " +
		"where the state's own formula is understood, set the variables and the weights follow it (match / match_range as in Stingray's documentation); otherwise set the weights by hand. The clips play in step (same phase).")
	imgui.PopTextWrapPos()
	upv := a.preview.Unit()
	for bi, b := range info.Blends {
		names := make([]string, len(b.Clips))
		for k, ci := range b.Clips {
			names[k] = info.VehicleClips[ci].Label
		}
		if !matchFilter(b.State+" "+strings.Join(names, " "), w.filter) {
			continue
		}
		imgui.PushIDInt(int32(bi))
		title := fmt.Sprintf("%v (%d clips)", b.State, len(b.Clips))
		if b.Own != nil {
			title += "  [formula]"
		}
		if imgui.TreeNodeExStrV(title, 0) {
			ws := w.weights[bi]
			useOwn := b.Own != nil && !w.manual[bi]
			changed := false
			speed := float32(1)
			if useOwn {
				changed = a.drawBlendVars(w, info, b)
				if nw, sp, err := b.Own.Eval(w.vars); err == nil {
					copy(ws, nw)
					speed = sp
				} else {
					imutils.TextError(err)
				}
			}
			if imgui.SmallButton(fnt.I.PlayArrow+" Play blend") && upv != nil {
				hs := make([]stingray.Hash, len(b.Clips))
				for k, ci := range b.Clips {
					hs[k] = info.VehicleClips[ci].Anim
				}
				w.playErr = upv.PlayBlendOn(w.unit, hs, ws)
				if w.playErr == nil {
					w.playing = bi
					// the parts go with the clip that weighs most
					top := 0
					for k := range ws {
						if ws[k] > ws[top] {
							top = k
						}
					}
					a.playMounted(w, upv, info.VehicleClips[b.Clips[top]])
				}
			}
			imgui.SameLine()
			if b.Own != nil {
				own := !w.manual[bi]
				if imgui.Checkbox("Weights from the state's formula", &own) {
					w.manual[bi] = !own
					changed = true
				}
				imgui.SetItemTooltip("On: weights computed from the animation variables above, as the game does.\nOff: set each weight by hand.")
				imgui.SameLine()
			}
			if !useOwn && imgui.SmallButton("Reset weights") {
				copy(ws, b.Weights)
				changed = true
			}
			if len(b.Formula) > 0 {
				imgui.SameLine()
				imgui.TextDisabled("(formula)")
				imgui.SetItemTooltip(strings.ReplaceAll(strings.Join(b.Formula, "\n"), "%", "%%"))
			}
			if useOwn && speed != 1 {
				imgui.TextDisabled(fmt.Sprintf("The formula's playback speed: %.2fx (not applied; use the speed slider)", speed))
			}
			for k := range b.Clips {
				imgui.SetNextItemWidth(imutils.S(120))
				if useOwn {
					imgui.ProgressBarV(ws[k], imgui.NewVec2(imutils.S(120), 0), fmt.Sprintf("%.2f", ws[k]))
					imgui.SameLine()
					imgui.TextUnformatted(names[k])
					continue
				}
				if imgui.SliderFloatV(fmt.Sprintf("%v##w%d", names[k], k), &ws[k], 0, 1, "%.2f", 0) {
					changed = true
				}
			}
			if an := w.player(upv); (changed || useOwn) && w.playing == bi && an != nil && an.Blending() {
				an.SetBlendWeights(ws)
			}
			imgui.TreePop()
		}
		imgui.PopID()
	}
}

// drawBlendVars draws sliders for the animation variables blend b's formula reads.
func (a *guiApp) drawBlendVars(w *animationsWin, info *vs.Info, b vs.Blend) (changed bool) {
	for _, vi := range b.Own.Vars {
		if vi >= len(info.Vars) || vi >= len(w.vars) {
			continue
		}
		v := info.Vars[vi]
		lo, hi := v.Min, v.Max
		if hi <= lo {
			lo, hi = lo-1, hi+1
		}
		imgui.SetNextItemWidth(imutils.S(200))
		if imgui.SliderFloatV(fmt.Sprintf("%v##var%d", v.Name, vi), &w.vars[vi], lo, hi, "%.2f", 0) {
			changed = true
		}
		imgui.SameLine()
		if imgui.SmallButton(fmt.Sprintf("default##vd%d", vi)) {
			w.vars[vi] = v.Default
			changed = true
		}
		imgui.SetItemTooltip(fmt.Sprintf("The state machine's default: %.2f", v.Default))
	}
	return changed
}

func (a *guiApp) drawDiverClips(w *animationsWin, info *vs.Info) {
	nSpecific := 0
	for _, c := range info.DiverClips {
		if c.Group != "generic" {
			nSpecific++
		}
	}
	if !imgui.CollapsingHeaderTreeNodeFlagsV(fmt.Sprintf("Diver clips (%d for \"%v\")###divclips", nSpecific, info.Short), imgui.TreeNodeFlagsDefaultOpen) {
		return
	}
	imgui.PushTextWrapPos()
	imgui.TextDisabled("Clips the diver plays for this unit, found through the diver's state machine events named after it. Tick a clip under a seat to put a diver dummy there with that clip in the export. Seats are guessed from the event names; check them. " + fnt.I.PlayArrow + " plays the clip on a diver in Preview.")
	imgui.PopTextWrapPos()
	if len(info.Seats) == 0 && nSpecific > 0 {
		imgui.TextUnformatted("No seat nodes on this unit (no attach_* points): the clips can be played, not seated.")
	}
	imgui.SetNextItemWidth(imutils.S(200))
	imgui.InputTextWithHint("##divfilter", fnt.I.Search+" Filter...", &w.divFilter, 0, nil)
	if len(info.Seats) > 0 {
		imgui.SameLine()
		imgui.Checkbox("Show generic vehicle_* clips", &w.generic)
		imgui.SameLine()
		seated := !w.noSeating
		if imgui.Checkbox("Seat divers in Preview", &seated) {
			w.noSeating = !seated
			if upv := a.preview.Unit(); upv != nil && w.noSeating {
				upv.RemoveRiders()
			}
		}
		imgui.SetItemTooltip("On: " + fnt.I.PlayArrow + " puts a diver on the clip's seat in the unit and plays both clips together.\nOff: " + fnt.I.PlayArrow + " opens the diver alone.")
		if upv := a.preview.Unit(); upv != nil && len(upv.Riders()) > 0 {
			imgui.SameLine()
			if imgui.SmallButton("Remove divers") {
				upv.RemoveRiders()
			}
		}
	}
	imgui.SameLine()
	if imgui.SmallButton("Clear##div") {
		w.diverSel = map[[2]int]bool{}
	}
	if len(info.DiverClips) == 0 {
		imgui.TextUnformatted("No diver clips named after this unit.")
		return
	}
	cols := int32(3 + len(info.Seats))
	flags := imgui.TableFlagsBorders | imgui.TableFlagsRowBg | imgui.TableFlagsScrollY | imgui.TableFlagsScrollX | imgui.TableFlagsResizable
	h := max(imgui.ContentRegionAvail().Y-imgui.FrameHeightWithSpacing()*2, imutils.S(140))
	if imgui.BeginTableV("##divtable", cols, flags, imgui.NewVec2(0, h), 0) {
		imgui.TableSetupColumnV("##play", imgui.TableColumnFlagsWidthFixed, imutils.S(22), 0)
		imgui.TableSetupColumnV("Clip", imgui.TableColumnFlagsWidthStretch, 3, 0)
		imgui.TableSetupColumnV("Len", imgui.TableColumnFlagsWidthFixed, imutils.S(44), 0)
		for _, s := range info.Seats {
			imgui.TableSetupColumnV(shortSeat(s.Name), imgui.TableColumnFlagsWidthFixed, 0, 0)
		}
		imgui.TableSetupScrollFreeze(2, 1)
		imgui.TableHeadersRow()
		for ci, c := range info.DiverClips {
			if c.Group == "generic" && !w.generic {
				continue
			}
			if !matchFilter(c.Label, w.divFilter) {
				continue
			}
			imgui.TableNextRow()
			imgui.TableNextColumn()
			if imgui.SmallButton(fnt.I.PlayArrow + fmt.Sprintf("##dp%d", ci)) {
				a.playDiverClip(w, info, ci)
			}
			if w.noSeating || len(info.Seats) == 0 {
				imgui.SetItemTooltip("Play on a diver (opens the diver in Preview)")
			} else {
				imgui.SetItemTooltip("Seat a diver and play this clip, together with the unit's clip of the same name if it has one")
			}
			imgui.TableNextColumn()
			imgui.TextUnformatted(c.Label)
			if imgui.IsItemHovered() {
				imgui.SetTooltip(strings.ReplaceAll(fmt.Sprintf("event %v\nanimation %v\nclick: show in Browser", c.Event, a.gameData.LookupHash(c.Anim)), "%", "%%"))
			}
			if imgui.IsItemClicked() {
				widgets.JumpToGamefile(stingray.NewFileID(c.Anim, animationTypeHash))
			}
			imgui.TableNextColumn()
			imgui.TextUnformatted(fmt.Sprintf("%.2fs", c.Length))
			for si := range info.Seats {
				imgui.TableNextColumn()
				k := [2]int{ci, si}
				sel := w.diverSel[k]
				if imgui.Checkbox(fmt.Sprintf("##d%d_%d", ci, si), &sel) {
					if sel {
						w.diverSel[k] = true
					} else {
						delete(w.diverSel, k)
					}
				}
			}
		}
		imgui.EndTable()
	}
}

func (a *guiApp) drawAnimExport(w *animationsWin, info *vs.Info) {
	opts := vs.Options{}
	for _, list := range [][]vs.Clip{info.VehicleClips, info.LooseClips} {
		for _, c := range list {
			if w.sel[c.Anim] {
				opts.VehicleClips = append(opts.VehicleClips, c)
			}
		}
	}
	for si, s := range info.Seats {
		d := vs.Diver{Seat: s}
		for ci, c := range info.DiverClips {
			if w.diverSel[[2]int{ci, si}] {
				d.Clips = append(d.Clips, c)
			}
		}
		if len(d.Clips) > 0 {
			opts.Divers = append(opts.Divers, d)
		}
	}
	format := a.extractorConfig.Model.Format
	if format == "raw" || format == "stl" || format == "" { // no clips in an .stl
		format = "glb"
	}
	imgui.TextUnformatted(fmt.Sprintf("Export: %d clip(s) of the unit, %d diver(s) on seats. Format: %v (Extractor config > Model)", len(opts.VehicleClips), len(opts.Divers), format))
	otherBuild := a.versions.previewDir.Load() != nil // the preview shows another build than the browsed one
	imgui.BeginDisabledV(w.exporting || otherBuild || len(opts.VehicleClips)+len(opts.Divers) == 0)
	if imgui.ButtonV(fnt.I.FileExport+" Export unit with these clips", imgui.NewVec2(-math.SmallestNonzeroFloat32, 0)) {
		cfg := a.extractorConfig
		cfg.Model.Format = format
		w.exporting, w.exportMsg, w.exportErr = true, "", nil
		gd, u, outDir := a.gameData, w.unit, a.preferences.ExportOutputDir
		archives := slices.SortedFunc(maps.Keys(a.selectedArchives), stingray.Hash.Cmp)
		go func() {
			files, err := gd.ExtractFileCustom(a.ctx, stingray.NewFileID(u, unitTypeHash), outDir, cfg, a.runner, archives, a.logger, func(string, ...any) {}, vs.Export(opts))
			w.mu.Lock()
			defer w.mu.Unlock()
			w.exporting, w.exportErr = false, err
			if err == nil {
				w.exportMsg = "Wrote " + strings.Join(files, ", ")
				a.logger.Infof("animation export: %v", w.exportMsg)
			} else {
				a.logger.Errorf("animation export: %v", err)
			}
		}()
	}
	imgui.EndDisabled()
	if otherBuild && imgui.IsItemHoveredV(imgui.HoveredFlagsAllowWhenDisabled) {
		imgui.SetTooltip("Preview shows another build than the browsed one: preview only.\nSwitch the browser to that build to export.")
	} else if imgui.IsItemHoveredV(imgui.HoveredFlagsAllowWhenDisabled) {
		imgui.SetTooltip("In Blender: File > Import > glTF, then pick each armature's action (NLA / Action editor).\nDiver dummies are named \"diver | <seat>\"; clips \"<seat> | <clip>\" and \"vehicle | <clip>\".")
	}
	if w.exporting {
		imgui.TextUnformatted("Exporting... (progress in the status bar / Logs)")
	} else if w.exportErr != nil {
		imutils.TextError(w.exportErr)
	} else if w.exportMsg != "" {
		imgui.PushTextWrapPos()
		imgui.TextUnformatted(w.exportMsg)
		imgui.PopTextWrapPos()
		if imgui.SmallButton(fnt.I.FolderOpen + " Open output folder") {
			_ = os.MkdirAll(a.preferences.ExportOutputDir, os.ModePerm)
			open.Start(a.preferences.ExportOutputDir)
		}
	}
}

// playDiverClip plays diver clip ci: seated on its seat in the unit (with the unit's clip of
// the same name, e.g. enter_back_left for frv_enter_back_left), or on a diver alone.
func (a *guiApp) playDiverClip(w *animationsWin, info *vs.Info, ci int) {
	c := info.DiverClips[ci]
	upv := a.preview.Unit()
	seat := -1
	for si := range info.Seats {
		if w.diverSel[[2]int{ci, si}] {
			seat = si
			break
		}
	}
	if seat < 0 && len(c.Seats) > 0 {
		seat = c.Seats[0]
	}
	if w.noSeating || seat < 0 || upv == nil || !upv.AnimationReady() {
		a.playOn(w, info.Avatar, []stingray.Hash{c.Anim}, nil)
		return
	}
	s := info.Seats[seat]
	w.playErr = nil
	// the unit's own clip of the same name plays along
	if vc, ok := matchingUnitClip(info, c, seat); ok {
		w.playErr = upv.PlayAnimation(vc.Anim)
		w.playing = -1
		a.playMounted(w, upv, vc)
	}
	if err := upv.AddRider(info.Avatar, s.Node, s.Name); err != nil {
		w.playErr = err
		return
	}
	if err := upv.PlayRider(s.Node, c.Anim, true); err != nil {
		w.playErr = err
	}
	slide := c.Slide
	if s.Door.Value == 0 {
		slide = 0
	}
	upv.SlideRider(s.Node, s.Door, slide)
}

// matchingUnitClip finds the unit's clip that goes with diver clip c on seat: the same name
// (frv_enter_boot -> enter_boot), else the same action for the same seat
// (frv_enter_front_left on the driver's seat -> enter_driver).
func matchingUnitClip(info *vs.Info, c vs.Clip, seat int) (vs.Clip, bool) {
	if info.Avatar != vs.Avatar { // Helldivers 1: known, not guessed
		i := slices.IndexFunc(info.VehicleClips, func(vc vs.Clip) bool { return c.With.Value != 0 && vc.Anim == c.With })
		if i < 0 {
			return vs.Clip{}, false
		}
		return info.VehicleClips[i], true
	}
	suffix := strings.TrimPrefix(c.Event, info.Short+"_")
	base := func(l string) string {
		if i := strings.LastIndex(l, "/"); i >= 0 {
			return l[i+1:]
		}
		return l
	}
	for _, vc := range info.VehicleClips {
		if base(vc.Label) == suffix {
			return vc, true
		}
	}
	verb, _, _ := strings.Cut(suffix, "_")
	for _, vc := range info.VehicleClips {
		b := base(vc.Label)
		if v, _, _ := strings.Cut(b, "_"); v != verb {
			continue
		}
		if slices.Contains(vs.GuessSeats(strings.TrimPrefix(b, verb+"_"), info.Seats), seat) {
			return vc, true
		}
	}
	return vs.Clip{}, false
}

// drawClipUsers: an animation file is open in Preview; list the units that play it.
func (a *guiApp) drawClipUsers(w *animationsWin, clip stingray.Hash) {
	imgui.TextUnformatted("Clip: " + a.gameData.LookupHash(clip))
	if w.playErr != nil {
		imutils.TextError(w.playErr)
	}
	dd := a.previewDataDir()
	units := ownerGuesses(a.gameData.LookupHash, dd, clip)
	u := &w.users
	u.mu.Lock()
	ready := u.dd == dd && u.done
	running := u.dd == dd && !u.done
	if ready {
		for _, x := range u.byAnim[clip] {
			if !slices.Contains(units, x) {
				units = append(units, x)
			}
		}
	}
	prog, total := u.progress, u.total
	u.mu.Unlock()
	switch {
	case ready:
		imgui.TextDisabled(fmt.Sprintf("Units whose state machine plays it, and units in its folder (%d):", len(units)))
	case running:
		imgui.TextDisabled(fmt.Sprintf("Scanning the build's units for state machines... %d / %d", prog, total))
	default:
		imgui.TextDisabled("Units in its folder:")
		imgui.SameLine()
		if imgui.SmallButton(fnt.I.Search + " Find every unit that plays it") {
			a.startAnimUsersScan(dd)
		}
		imgui.SetItemTooltip("Reads the state machine of every unit of this build once (in the background; can take a while on a full build).")
	}
	if len(units) == 0 {
		imgui.TextUnformatted("(none found)")
	}
	for i, x := range units {
		if imgui.SmallButton(fmt.Sprintf("%v Play on %v##u%d", fnt.I.PlayArrow, a.gameData.LookupHash(x), i)) {
			a.playOn(w, x, []stingray.Hash{clip}, nil)
		}
	}
	if w.pending != nil {
		imgui.TextDisabled("Opening the unit...")
	}
}

// ensure previews is used (UnitPreviewState methods are reached through a.preview.Unit()).

// readParts reads, in the background, the own clips of the units of the scene in Preview.
func (a *guiApp) readParts(w *animationsWin, units []previews.AssemblyUnit) {
	gd, dd := a.gameData, a.previewDataDir()
	if w.parts == nil || w.partsDD != dd {
		w.parts, w.partsDD = map[stingray.Hash]*vs.Info{}, dd
	}
	var list []stingray.Hash
	for _, u := range units {
		if _, asked := w.parts[u.Unit]; !asked && u.Skeleton {
			w.parts[u.Unit] = nil
			list = append(list, u.Unit)
		}
	}
	if len(list) == 0 {
		return
	}
	go func() {
		for _, u := range list {
			info, err := vs.InspectUnit(dd.Read, gd.LookupHash, gd.LookupThinHash, u)
			if err != nil {
				continue // no clips to play along
			}
			w.mu.Lock()
			if w.partsDD == dd {
				w.parts[u] = info
			}
			w.mu.Unlock()
		}
	}()
}

// playMounted plays, on every part that hangs on the unit listed, the part's clip that goes
// with clip c of that unit, in step with it; parts without one go back to rest.
func (a *guiApp) playMounted(w *animationsWin, upv *previews.UnitPreviewState, c vs.Clip) {
	if w.asmScene.Name.Value == 0 {
		return
	}
	for _, u := range upv.AssemblyMounted(w.unit) {
		if info := w.parts[u]; info != nil && !w.apart {
			if pc, ok := vs.MatchingClip(info.VehicleClips, c); ok && upv.PlayAlong(u, pc.Anim, w.unit, pc.Loop) == nil {
				continue
			}
		}
		upv.StopAlong(u)
	}
}

// drawAssemblyPartPicker: a Kit Assembler scene is in Preview; pick the part whose clips are
// listed and played (the base by default). Returns that part's unit.
func (a *guiApp) drawAssemblyPartPicker(w *animationsWin, scene stingray.FileID) stingray.Hash {
	upv := a.preview.Unit()
	if upv == nil {
		return stingray.Hash{}
	}
	units := upv.AssemblyUnits()
	if len(units) == 0 {
		return stingray.Hash{}
	}
	if w.asmScene != scene || !slices.ContainsFunc(units, func(u previews.AssemblyUnit) bool { return u.Unit == w.asmPart }) {
		w.asmScene, w.asmPart = scene, units[0].Unit
	}
	label := func(u previews.AssemblyUnit) string {
		s := u.Label
		if s == "" {
			s = a.gameData.LookupHash(u.Unit)
		}
		if !u.Skeleton {
			s += "  (no skeleton)"
		}
		return s
	}
	cur := slices.IndexFunc(units, func(u previews.AssemblyUnit) bool { return u.Unit == w.asmPart })
	imgui.TextUnformatted("Kit Assembler part:")
	imgui.SameLine()
	imgui.SetNextItemWidth(-math.SmallestNonzeroFloat32)
	if imgui.BeginCombo("##asmpart", label(units[cur])) {
		for i, u := range units {
			if imgui.SelectableBoolV(label(u)+fmt.Sprintf("##p%d", i), i == cur, 0, imgui.NewVec2(0, 0)) {
				w.asmPart = u.Unit
			}
		}
		imgui.EndCombo()
	}
	imgui.SetItemTooltip("Each part of the assembly plays its own clips; mounted parts follow their attach node while the part they hang on moves")
	a.readParts(w, units)
	along := !w.apart
	if imgui.Checkbox("Mounted parts play along", &along) {
		w.apart = !along
		if w.apart {
			for _, u := range units {
				upv.StopAlong(u.Unit)
			}
		}
	}
	imgui.SetItemTooltip("When a clip is played here, the parts mounted on this one play their own clip that goes with it, in step:\n" +
		"the one their state machine starts on the same animation event, else the one with the same name.\n" +
		"Clips picked on a part by hand stay until the next clip is played.")
	var names []string
	for _, u := range upv.AssemblyMounted(w.unit) {
		if p := upv.PartAnimation(u); p != nil && upv.PlaysAlong(u) {
			names = append(names, path.Base(a.gameData.LookupHash(u))+": "+path.Base(a.gameData.LookupHash(p.ClipName())))
		}
	}
	if len(names) > 0 {
		imgui.SameLine()
		imutils.TextDisabled(fmt.Sprintf("%v playing along (?)", len(names)))
		imgui.SetItemTooltip(strings.ReplaceAll(strings.Join(names, "\n"), "%", "%%"))
	}
	return w.asmPart
}
