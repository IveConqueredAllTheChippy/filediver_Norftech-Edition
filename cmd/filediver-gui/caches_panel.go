// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package main

// The cache list in Preferences (FORK.md 203): what each kind of cache takes up on disk, a
// button to clear it, and the limit for the caches of archived builds.

import (
	"fmt"
	"slices"
	"time"

	"github.com/AllenDang/cimgui-go/imgui"
	"github.com/xypwn/filediver/app"
	fnt "github.com/xypwn/filediver/cmd/filediver-gui/fonts"
	"github.com/xypwn/filediver/cmd/filediver-gui/imutils"
)

type cachesPanel struct {
	sizes    []int64
	measured time.Time
	confirm  string // cache whose Clear button was clicked once
}

// buildCacheChoices are the limits offered, in MB (see [Preferences.BuildCacheMB]).
var buildCacheChoices = []int{-1, 100, 0, 500, 1000, 2000}

// applyBuildCacheLimit hands the preference to package app.
func applyBuildCacheLimit(mb int) {
	switch {
	case mb < 0:
		app.BuildCacheLimit.Store(0)
	case mb == 0:
		app.BuildCacheLimit.Store(app.DefaultBuildCacheLimit)
	default:
		app.BuildCacheLimit.Store(int64(mb) << 20)
	}
}

func (a *guiApp) drawCachesPanel() {
	c := &a.cachesPanel
	if !imgui.TreeNodeExStr("Caches on disk") {
		return
	}
	defer imgui.TreePop()
	kinds := app.CacheKinds(a.cacheDir)
	if len(c.sizes) != len(kinds) || time.Since(c.measured) > 2*time.Second {
		c.sizes = c.sizes[:0]
		for _, k := range kinds {
			c.sizes = append(c.sizes, k.Size())
		}
		c.measured = time.Now()
	}
	if imgui.BeginTableV("##caches", 3, imgui.TableFlagsSizingFixedFit, imgui.NewVec2(0, 0), 0) {
		var total int64
		for i, k := range kinds {
			total += c.sizes[i]
			imgui.PushIDInt(int32(i))
			imgui.TableNextRow()
			imgui.TableNextColumn()
			imgui.AlignTextToFramePadding()
			imgui.TextUnformatted(k.Name)
			imutils.SetItemTooltip(k.Help)
			imgui.TableNextColumn()
			imgui.TextUnformatted(humanBytes(c.sizes[i]))
			imgui.TableNextColumn()
			imgui.BeginDisabledV(c.sizes[i] == 0)
			label := fnt.I.Delete + " Clear"
			if c.confirm == k.Name {
				label = fnt.I.Delete + " Really clear?"
			}
			if imgui.Button(label + "###clear") {
				if k.Slow && c.confirm != k.Name {
					c.confirm = k.Name
				} else {
					c.confirm = ""
					if err := k.Clear(); err != nil {
						a.showErrorPopup(err)
					}
					c.sizes = nil
				}
			}
			imgui.EndDisabled()
			if c.sizes == nil {
				imgui.PopID()
				break
			}
			imgui.PopID()
		}
		imgui.TableNextRow()
		imgui.TableNextColumn()
		imgui.TextUnformatted("Together")
		imgui.TableNextColumn()
		imgui.TextUnformatted(humanBytes(total))
		imgui.EndTable()
	}
	choices := buildCacheChoices
	if !slices.Contains(choices, a.preferences.BuildCacheMB) {
		choices = append(slices.Clone(choices), a.preferences.BuildCacheMB)
	}
	if imutils.ComboChoiceAny("Limit for archived builds", &a.preferences.BuildCacheMB, choices,
		func(x, y int) bool { return x == y },
		func(mb int) string {
			switch {
			case mb < 0:
				return "Keep none"
			case mb == 0:
				return fmt.Sprintf("%v MB (default)", app.DefaultBuildCacheLimit>>20)
			}
			return fmt.Sprintf("%v MB", mb)
		}) {
		applyBuildCacheLimit(a.preferences.BuildCacheMB)
		app.PruneBuildCaches(a.cacheDir)
		c.sizes = nil
	}
	imgui.SetItemTooltip("The builds not opened for longest make room for new ones.\nNothing is cached while the drive has less than 2 GB left.")
}
