// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package main

// Vehicle Animations window: for the unit open in Preview, lists its own clips and the diver
// clips the avatar plays for it (named events such as lav_enter_driver), lets the user tick
// clips per seat, and exports the vehicle with a diver dummy on each used seat in one file.

import (
	"fmt"
	"maps"
	"math"
	"os"
	"slices"
	"strings"
	"sync"

	"github.com/AllenDang/cimgui-go/imgui"
	"github.com/skratchdot/open-golang/open"
	fnt "github.com/xypwn/filediver/cmd/filediver-gui/fonts"
	"github.com/xypwn/filediver/cmd/filediver-gui/imutils"
	"github.com/xypwn/filediver/cmd/filediver-gui/widgets"
	vs "github.com/xypwn/filediver/extractor/vehicle_scene"
	"github.com/xypwn/filediver/stingray"
)

var vehicleAnimsWindowName = fnt.I.Animation + " Vehicle Animations"

type vehicleAnims struct {
	mu        sync.Mutex
	vehicle   stingray.Hash
	loading   bool
	info      *vs.Info
	err       error
	vehSel    map[int]bool
	diverSel  map[[2]int]bool // (diver clip, seat)
	vehFilter string
	divFilter string
	generic   bool

	exporting bool
	exportMsg string
	exportErr error
}

func (va *vehicleAnims) load(a *guiApp, h stingray.Hash) {
	va.vehicle, va.loading, va.info, va.err = h, true, nil, nil
	va.vehSel, va.diverSel = map[int]bool{}, map[[2]int]bool{}
	gd := a.gameData
	go func() {
		info, err := vs.Inspect(gd.DataDir.Read, gd.LookupHash, gd.LookupThinHash, h)
		va.mu.Lock()
		defer va.mu.Unlock()
		if va.vehicle != h {
			return
		}
		va.loading, va.info, va.err = false, info, err
		if info != nil {
			for ci, c := range info.DiverClips {
				if c.Group == "generic" {
					continue
				}
				for _, s := range c.Seats {
					va.diverSel[[2]int{ci, s}] = true
				}
			}
		}
	}()
}

func shortSeat(n string) string {
	return strings.TrimPrefix(strings.TrimPrefix(n, "attach_"), "seat_")
}

func (a *guiApp) drawVehicleAnimsWindow() {
	if !a.isVehicleAnimsOpen {
		return
	}
	defer imgui.End()
	if !imgui.BeginV(vehicleAnimsWindowName, &a.isVehicleAnimsOpen, 0) {
		return
	}
	if a.gameData == nil || a.preview == nil {
		imgui.TextUnformatted("Loading game data...")
		return
	}
	va := &a.vehicleAnims
	active := a.preview.ActiveID()
	va.mu.Lock()
	defer va.mu.Unlock()
	if active.Type == unitTypeHash && active.Name != va.vehicle && !va.exporting {
		va.load(a, active.Name)
	}
	if va.vehicle.Value == 0 {
		imgui.PushTextWrapPos()
		imgui.TextUnformatted("Open a vehicle unit in Preview (e.g. search \"vehicles/\" and click a unit, or use the Model Grid).")
		imgui.PopTextWrapPos()
		return
	}
	imgui.TextUnformatted("Vehicle: " + a.gameData.LookupHash(va.vehicle))
	if va.loading {
		imgui.TextUnformatted("Reading state machines...")
		return
	}
	if va.err != nil {
		imutils.TextError(va.err)
		return
	}
	info := va.info

	// ---- export
	opts := vs.Options{}
	for _, i := range slices.Sorted(maps.Keys(va.vehSel)) {
		if va.vehSel[i] {
			opts.VehicleClips = append(opts.VehicleClips, info.VehicleClips[i])
		}
	}
	for si, s := range info.Seats {
		d := vs.Diver{Seat: s}
		for ci, c := range info.DiverClips {
			if va.diverSel[[2]int{ci, si}] {
				d.Clips = append(d.Clips, c)
			}
		}
		if len(d.Clips) > 0 {
			opts.Divers = append(opts.Divers, d)
		}
	}
	format := a.extractorConfig.Model.Format
	if format == "raw" || format == "" {
		format = "glb"
	}
	imgui.TextUnformatted(fmt.Sprintf("Scene: %d vehicle clip(s), %d diver(s) on seats. Format: %v (Extractor config > Model)", len(opts.VehicleClips), len(opts.Divers), format))
	imgui.BeginDisabledV(va.exporting || len(opts.VehicleClips)+len(opts.Divers) == 0)
	if imgui.ButtonV(fnt.I.FileExport+" Export vehicle scene", imgui.NewVec2(-math.SmallestNonzeroFloat32, 0)) {
		cfg := a.extractorConfig
		cfg.Model.Format = format
		va.exporting, va.exportMsg, va.exportErr = true, "", nil
		gd, veh, outDir := a.gameData, va.vehicle, a.exportDir
		archives := slices.SortedFunc(maps.Keys(a.selectedArchives), stingray.Hash.Cmp)
		go func() {
			files, err := gd.ExtractFileCustom(a.ctx, stingray.NewFileID(veh, unitTypeHash), outDir, cfg, a.runner, archives, a.logger, func(string, ...any) {}, vs.Export(opts))
			va.mu.Lock()
			defer va.mu.Unlock()
			va.exporting, va.exportErr = false, err
			if err == nil {
				va.exportMsg = "Wrote " + strings.Join(files, ", ")
				a.logger.Infof("vehicle scene: %v", va.exportMsg)
			} else {
				a.logger.Errorf("vehicle scene: %v", err)
			}
		}()
	}
	imgui.EndDisabled()
	if va.exporting {
		imgui.TextUnformatted("Exporting... (progress in the status bar / Logs)")
	} else if va.exportErr != nil {
		imutils.TextError(va.exportErr)
	} else if va.exportMsg != "" {
		imgui.PushTextWrapPos()
		imgui.TextUnformatted(va.exportMsg)
		imgui.PopTextWrapPos()
		if imgui.SmallButton(fnt.I.FolderOpen + " Open output folder") {
			_ = os.MkdirAll(a.exportDir, os.ModePerm)
			open.Start(a.exportDir)
		}
	}
	imgui.Separator()

	// ---- vehicle clips
	if imgui.CollapsingHeaderTreeNodeFlagsV(fmt.Sprintf("Vehicle clips (%d)###vehclips", len(info.VehicleClips)), imgui.TreeNodeFlagsDefaultOpen) {
		if len(info.VehicleClips) == 0 {
			imgui.TextUnformatted("This unit has no state machine clips.")
		} else {
			imgui.SetNextItemWidth(imutils.S(200))
			imgui.InputTextWithHint("##vehfilter", fnt.I.Search+" Filter...", &va.vehFilter, 0, nil)
			imgui.SameLine()
			if imgui.SmallButton("All##veh") {
				for i, c := range info.VehicleClips {
					if strings.Contains(c.Label, va.vehFilter) {
						va.vehSel[i] = true
					}
				}
			}
			imgui.SameLine()
			if imgui.SmallButton("None##veh") {
				va.vehSel = map[int]bool{}
			}
			if imgui.BeginChildStrV("##vehlist", imgui.NewVec2(0, imutils.S(150)), imgui.ChildFlagsBorders|imgui.ChildFlagsResizeY, 0) {
				for i, c := range info.VehicleClips {
					if va.vehFilter != "" && !strings.Contains(c.Label, va.vehFilter) {
						continue
					}
					sel := va.vehSel[i]
					if imgui.Checkbox(fmt.Sprintf("%v  (%.2fs)##v%d", c.Label, c.Length, i), &sel) {
						va.vehSel[i] = sel
					}
					imgui.SameLine()
					if imgui.SmallButton(fnt.I.Search + "##gov" + fmt.Sprint(i)) {
						widgets.JumpToGamefile(stingray.NewFileID(c.Anim, stingray.Sum("animation")))
					}
					imgui.SetItemTooltip("Show this animation file in the Browser")
				}
			}
			imgui.EndChild()
		}
	}

	// ---- diver clips
	nSpecific := 0
	for _, c := range info.DiverClips {
		if c.Group != "generic" {
			nSpecific++
		}
	}
	if imgui.CollapsingHeaderTreeNodeFlagsV(fmt.Sprintf("Diver clips (%d for \"%v\")###divclips", nSpecific, info.Short), imgui.TreeNodeFlagsDefaultOpen) {
		imgui.PushTextWrapPos()
		imgui.TextDisabled("Found through the diver's state machine events named after the vehicle. Tick a clip under a seat to put a diver dummy there with that clip. Seats were guessed from the event names; check them.")
		imgui.PopTextWrapPos()
		if len(info.Seats) == 0 {
			imgui.TextUnformatted("No seat nodes found on this unit (no attach_* points).")
		}
		imgui.SetNextItemWidth(imutils.S(200))
		imgui.InputTextWithHint("##divfilter", fnt.I.Search+" Filter...", &va.divFilter, 0, nil)
		imgui.SameLine()
		imgui.Checkbox("Show generic vehicle_* clips", &va.generic)
		imgui.SameLine()
		if imgui.SmallButton("Clear##div") {
			va.diverSel = map[[2]int]bool{}
		}
		if len(info.DiverClips) == 0 {
			imgui.TextUnformatted("No diver clips named after this vehicle.")
		} else if len(info.Seats) > 0 {
			cols := int32(2 + len(info.Seats))
			flags := imgui.TableFlagsBorders | imgui.TableFlagsRowBg | imgui.TableFlagsScrollY | imgui.TableFlagsScrollX | imgui.TableFlagsResizable
			h := imgui.ContentRegionAvail().Y - imgui.FrameHeightWithSpacing()*3
			if h < imutils.S(120) {
				h = imutils.S(120)
			}
			if imgui.BeginTableV("##divtable", cols, flags, imgui.NewVec2(0, h), 0) {
				imgui.TableSetupColumnV("Clip", imgui.TableColumnFlagsWidthStretch, 3, 0)
				imgui.TableSetupColumnV("Len", imgui.TableColumnFlagsWidthFixed, imutils.S(44), 0)
				for _, s := range info.Seats {
					imgui.TableSetupColumnV(shortSeat(s.Name), imgui.TableColumnFlagsWidthFixed, 0, 0)
				}
				imgui.TableSetupScrollFreeze(1, 1)
				imgui.TableHeadersRow()
				for ci, c := range info.DiverClips {
					if c.Group == "generic" && !va.generic {
						continue
					}
					if va.divFilter != "" && !strings.Contains(c.Label, va.divFilter) {
						continue
					}
					imgui.TableNextRow()
					imgui.TableNextColumn()
					imgui.TextUnformatted(c.Label)
					if imgui.IsItemHovered() {
						imgui.SetTooltip(strings.ReplaceAll(fmt.Sprintf("event %v\nanimation %v\nclick: show in Browser", c.Event, a.gameData.LookupHash(c.Anim)), "%", "%%"))
					}
					if imgui.IsItemClicked() {
						widgets.JumpToGamefile(stingray.NewFileID(c.Anim, stingray.Sum("animation")))
					}
					imgui.TableNextColumn()
					imgui.TextUnformatted(fmt.Sprintf("%.2fs", c.Length))
					for si := range info.Seats {
						imgui.TableNextColumn()
						k := [2]int{ci, si}
						sel := va.diverSel[k]
						if imgui.Checkbox(fmt.Sprintf("##d%d_%d", ci, si), &sel) {
							if sel {
								va.diverSel[k] = true
							} else {
								delete(va.diverSel, k)
							}
						}
					}
				}
				imgui.EndTable()
			}
		}
	}

	imgui.PushTextWrapPos()
	imgui.TextDisabled("In Blender: File > Import > glTF, then pick each armature's action (NLA / Action editor). Diver dummies are named \"diver | <seat>\"; clips are named \"<seat> | <clip>\" and \"vehicle | <clip>\".")
	imgui.PopTextWrapPos()
}
