// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package previews

import (
	"fmt"

	"github.com/AllenDang/cimgui-go/imgui"
	"github.com/go-gl/mathgl/mgl32"

	"github.com/xypwn/filediver/stingray/level"
)

// The splines and trigger boxes of Helldivers 2 levels (FORK.md 268), drawn over the picture.

// showSceneOutlines draws them.
var showSceneOutlines bool

// sceneOutline is a line drawing in the axes of the level opened.
type sceneOutline struct {
	name    string
	trigger bool
	lines   [][]mgl32.Vec3
}

func (pv *UnitPreviewState) addSceneOutlines(info *level.Level) {
	for _, s := range info.Splines {
		pv.scene.outlines = append(pv.scene.outlines, sceneOutline{name: pv.lookupThinHash(s.Name), lines: [][]mgl32.Vec3{s.Line(16)}})
	}
	for _, b := range info.TriggerBoxes {
		pv.scene.outlines = append(pv.scene.outlines, sceneOutline{name: "trigger", trigger: true, lines: b.Outline()})
	}
}

// moveOutlines puts the outlines of a level placed in another one where it stands.
func moveOutlines(outlines []sceneOutline, m mgl32.Mat4) {
	for _, o := range outlines {
		for _, line := range o.lines {
			for i := range line {
				line[i] = m.Mul4x1(line[i].Vec4(1)).Vec3()
			}
		}
	}
}

func (s *scene) drawOutlineSwitch() {
	if len(s.outlines) == 0 {
		return
	}
	imgui.Checkbox(fmt.Sprintf("Show paths and triggers (%v)", len(s.outlines)), &showSceneOutlines)
	imgui.SetItemTooltip("Paths: curves in the level that the game moves things along.\nTriggers: boxes that start something when somebody enters them.\nThe game never draws them")
}

// drawSceneOutlines draws them over the picture. transform goes from the level to clip space.
func (pv *UnitPreviewState) drawSceneOutlines(dl *imgui.DrawList, pos, size imgui.Vec2, transform mgl32.Mat4) {
	o := overlay{dl, pos, size, transform}
	for _, x := range pv.scene.outlines {
		color := overlayColor(1, 0.3, 0.3)
		if x.trigger {
			color = overlayColor(1, 0.6, 0.2)
		}
		o.outline(x.lines, color)
		if len(x.lines) > 0 && len(x.lines[0]) > 0 {
			o.text(x.lines[0][0], color, x.name)
		}
	}
}
