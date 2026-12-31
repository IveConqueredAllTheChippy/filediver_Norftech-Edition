// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package previews

import (
	"fmt"
	"strings"

	"github.com/AllenDang/cimgui-go/imgui"
	fnt "github.com/xypwn/filediver/cmd/filediver-gui/fonts"
	"github.com/xypwn/filediver/cmd/filediver-gui/imutils"
)

// The Level view window (fork, FORK.md 152): what a level is shown for (biome, enemy,
// difficulty), which of its layers are on, and whether things stand whole or broken.

var (
	defaultSceneMeshes sceneMeshes // what a newly opened level or prefab shows
	wantedBiome        string      // shown instead of the level's default biome, if set
)

// SetSceneDefaults sets what levels and prefabs are opened with (gridharness).
func SetSceneDefaults(biome string, destroyed bool) {
	wantedBiome, defaultSceneMeshes = biome, sceneIntact
	if destroyed {
		defaultSceneMeshes = sceneDestroyed
	}
}

// drawLevelViewButton is the window's toolbar button.
func (pv *UnitPreviewState) drawLevelViewButton() {
	imgui.BeginDisabledV(pv.scene == nil)
	if imgui.Button(fnt.I.Layers) {
		pv.sceneViewShown = !pv.sceneViewShown
	}
	imgui.EndDisabled()
	if pv.scene == nil {
		imgui.SetItemTooltip("Layers and biomes are only for levels and prefabs")
	} else {
		imgui.SetItemTooltip("Biome, enemy, layers, intact or destroyed")
	}
}

func (pv *UnitPreviewState) drawLevelView() {
	defer imgui.End()
	if !imgui.BeginV(fnt.I.Layers+" Level view", &pv.sceneViewShown, 0) {
		return
	}
	s := pv.scene
	for i, name := range []string{"Intact", "Destroyed"} {
		if i > 0 {
			imgui.SameLine()
		}
		if imgui.RadioButtonBool(name, s.showing == sceneMeshes(i)) && s.showing != sceneMeshes(i) {
			s.showing = sceneMeshes(i)
			pv.applySceneMeshes()
		}
	}
	imgui.SetItemTooltip("Shows the wrecks and pieces of the things that can break")

	if len(s.prefabs) > 0 {
		imgui.BeginDisabledV(s.allVariants)
		imgui.SetNextItemWidth(120)
		changed := imgui.InputInt("Random pick", &s.variant)
		imgui.EndDisabled()
		imgui.SetItemTooltip("Many prefabs hold several versions of a thing and the game picks one at random.\nAnother number shows another pick")
		imgui.SameLine()
		changed = imgui.Checkbox("Show all", &s.allVariants) || changed
		if changed {
			pv.applyVariants()
		}
	}
	if len(s.helpers) > 0 {
		if imgui.Checkbox("Show markers", &showSceneHelpers) {
			pv.refitZoom()
		}
		imgui.SetItemTooltip("Shows the boxes that mark where enemies, samples and weapons appear,\nand the areas for sound, damage and fog. The game never draws them")
	}
	s.drawOutlineSwitch() // FORK.md 268
	if pv.mission.Load() != nil {
		imgui.TextDisabled("Planet, enemy and difficulty are set in the Sample Mission window")
		return
	}
	pv.drawPlanetChoice()
	if len(s.layers) > 0 {
		pv.drawLayerChoice(s)
	}
	if pv.scene != s {
		return // loaded again on another planet
	}
	if n := len(s.missing); n > 0 && imgui.CollapsingHeaderTreeNodeFlagsV(fmt.Sprintf("Left out (%v)###missing", n), 0) {
		imgui.PushTextWrapPos()
		for _, m := range s.missing {
			imutils.Textf("%s", m)
		}
		imgui.PopTextWrapPos()
	}
}

func (pv *UnitPreviewState) drawLayerChoice(s *scene) {
	changed, enemy := false, s.choice.Faction
	combo := func(label string, value *string, options []string) {
		if len(options) == 0 {
			return
		}
		shown := *value
		if shown == "" {
			shown = "none"
		}
		imgui.SetNextItemWidth(180)
		if imgui.BeginCombo(label, shown) {
			for _, o := range append([]string{""}, options...) {
				name := o
				if name == "" {
					name = "none"
				}
				if imgui.SelectableBoolV(name, o == *value, 0, imgui.NewVec2(0, 0)) && o != *value {
					*value, changed = o, true
				}
			}
			imgui.EndCombo()
		}
	}
	combo("Biome", &s.choice.Biome, s.biomes)
	combo("Enemy", &s.choice.Faction, s.factions)
	difficulty := int32(s.choice.Difficulty)
	imgui.SetNextItemWidth(180)
	if imgui.SliderInt("Difficulty", &difficulty, 1, 10) {
		s.choice.Difficulty, changed = int(difficulty), true
	}
	imgui.SeparatorText("Layers")
	if imgui.Button("Follow the choices above") {
		for i := range s.layers {
			s.layers[i].forced = 0
		}
		changed = true
	}
	imgui.SetItemTooltip("Undoes every tick made by hand below")
	for i := range s.layers {
		l := &s.layers[i]
		imgui.PushIDInt(int32(i))
		imgui.BeginDisabledV(l.objects == 0)
		on := s.layerShown(l)
		name := l.name
		if strings.HasPrefix(name, "0x") {
			name = "unnamed " + name
		}
		if imgui.Checkbox(fmt.Sprintf("%v (%v)", name, l.objects), &on) {
			l.forced, changed = -1, true
			if on {
				l.forced = 1
			}
		}
		imgui.EndDisabled()
		if len(l.Tags) > 0 {
			tags := make([]string, len(l.Tags))
			for i, t := range l.Tags {
				tags[i] = pv.lookupThinHash(t)
			}
			imgui.SameLine()
			imutils.TextDisabled(strings.Join(tags, ", "))
		}
		imgui.PopID()
	}
	if changed {
		pv.applyLayers()
		pv.refitZoom()
		pv.followPlanet(enemy != s.choice.Faction)
	}
}

// SceneInfo lists what the level or prefab shows, one LAYER or LEFTOUT row each (gridharness).
func (pv *UnitPreviewState) SceneInfo() string {
	s := pv.scene
	if s == nil {
		return ""
	}
	var b strings.Builder
	if look := pv.look.Load(); look != nil {
		fmt.Fprintf(&b, "PLANET\t%v\tground %v\t%v overrides\n", look.Planet.Setup(), look.DefaultGround, len(look.Overrides))
	}
	fmt.Fprintf(&b, "SCENE\t%v\tbiome=%v\tenemy=%v\tdifficulty=%v\tgrounded=%v\tterrains=%v\n", pv.root.name,
		s.choice.Biome, s.choice.Faction, s.choice.Difficulty, len(s.grounded), len(s.grounds))
	for i := range s.layers {
		l := &s.layers[i]
		fmt.Fprintf(&b, "LAYER\t%v\t%v\tshown=%v\n", l.name, l.objects, s.layerShown(l))
	}
	for _, m := range s.missing {
		fmt.Fprintf(&b, "LEFTOUT\t%v\n", m)
	}
	for id, meshes := range pv.objects {
		for mesh, object := range meshes {
			for _, m := range object.materials {
				if pv.sceneHelperHidden(id) || !pv.objectsShown[id][mesh] || m == nil || !m.Shown() {
					continue
				}
				base := ""
				if mat, err := loadMaterialInfo(pv.getResource, m.ID()); err == nil {
					base = pv.lookupHash(mat.BaseMaterial)
				}
				fmt.Fprintf(&b, "MESH\t%v\t%v\t%v\t%v\t%T\n", pv.lookupHash(pv.sourceUnit(id).Name), mesh, pv.lookupHash(m.ID().Name), base, m)
			}
		}
	}
	return b.String()
}
