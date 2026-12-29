// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package previews

import (
	"fmt"
	"math"
	"strings"

	"github.com/AllenDang/cimgui-go/imgui"
	"github.com/go-gl/mathgl/mgl32"
	"github.com/xypwn/filediver/cmd/filediver-gui/imutils"
	"github.com/xypwn/filediver/cmd/filediver-gui/widgets/previews/common"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/particles"
)

// Helldivers 2's side of the effect preview (FORK.md 181).

type effectSummary struct {
	sprites, models, lights, decals int
	most                            uint32 // particles at once
	colors                          []mgl32.Vec3
}

// loadHD2 makes the layers of pv.effect.
func (pv *ParticlesPreview) loadHD2(getResource common.GetResourceFunc, lookupHash func(stingray.Hash) string) {
	pv.fxErr = nil
	if pv.fx == nil {
		if pv.fx, pv.fxErr = newEffectRenderer(); pv.fxErr != nil {
			return
		}
	}
	pv.summary = effectSummary{}
	for i := range pv.effect.Systems {
		sys := &pv.effect.Systems[i]
		pv.summary.most += sys.MaxParticles
		for k := range sys.Visualizers {
			vis := &sys.Visualizers[k]
			l := particleLayer{system: i, visualizer: k, tiles: mgl32.Vec2{1, 1}}
			var fl effectLayer
			kind := vis.Type.String()
			switch vis.Type {
			case particles.Light:
				pv.summary.lights++
			default:
				if vis.Type == particles.Mesh {
					pv.summary.models++
					l.link = stingray.NewFileID(vis.Unit, stingray.Sum("unit"))
				} else {
					pv.summary.sprites++
					l.link = stingray.NewFileID(vis.UnitMaterial, stingray.Sum("material"))
				}
				var err error
				if fl, err = pv.fx.loadLayer(vis, getResource, lookupHash); err != nil {
					l.note = err.Error()
				}
				if fl.look != nil {
					kind = fl.look.kind.String()
					if vis.Type == particles.Mesh {
						kind += " model"
					}
					if fl.look.kind == effectDecal {
						pv.summary.decals++
						pv.summary.sprites--
					}
				}
			}
			l.label = fmt.Sprintf("%v: %v", i+1, kind)
			if l.link.Name.Value != 0 {
				l.linkName = lookupHash(l.link.Name)
			}
			pv.layers = append(pv.layers, l)
			pv.fxLayers = append(pv.fxLayers, fl)
		}
	}
	pv.events = pv.player.Events()
	pv.player.Wind = mgl32.Vec3{pv.wind, 0, 0}
	pv.info = pv.describe()
}

// frameLights is for effects that only give light: it needs something to fall on.
func (pv *ParticlesPreview) frameLights() {
	if pv.summary.lights == 0 {
		return
	}
	pv.ground = true
	p := pv.samplePlayer()
	p.Step(1. / 15)
	n := 0
	for _, l := range pv.layers {
		if !pv.isLight(l) {
			continue
		}
		p.Sprites(l.system, l.visualizer, func(s particles.Sprite) {
			pv.center = pv.center.Add(s.Position)
			n++
		})
	}
	if n > 0 {
		pv.center = pv.center.Mul(1 / float32(n))
	}
	pv.distance = 6
}

// needsGround tells whether an effect needs a floor to make sense.
func (pv *ParticlesPreview) needsGround() bool {
	for i := range pv.effect.Systems {
		for _, op := range pv.effect.Systems[i].Init {
			if op.Type == particles.InitHD2BoxOnGround || op.Type == particles.InitHD2CylinderOnGround {
				return true
			}
		}
	}
	return pv.summary.decals > 0
}

func (pv *ParticlesPreview) describe() string {
	life := "endless"
	if !pv.effect.Endless() {
		life = fmt.Sprintf("%.3g s", pv.effect.Lifetime)
		if lo := pv.effect.LifetimeMin; lo != pv.effect.Lifetime {
			life = fmt.Sprintf("%.3g to %.3g s", lo, pv.effect.Lifetime)
		}
	}
	parts := []string{"Duration=" + life, fmt.Sprintf("Systems=%v", len(pv.effect.Systems))}
	for _, c := range []struct {
		n    int
		name string
	}{{pv.summary.sprites, "Sprites"}, {pv.summary.models, "Models"}, {pv.summary.lights, "Lights"}, {pv.summary.decals, "Decals"}} {
		if c.n > 0 {
			parts = append(parts, fmt.Sprintf("%v=%v", c.name, c.n))
		}
	}
	parts = append(parts, fmt.Sprintf("Particles<=%v", pv.summary.most))
	return strings.Join(parts, "  ")
}

// frameBeam gives an effect that is stretched between two points a length, as it has none
// until the game sets it.
func (pv *ParticlesPreview) frameBeam() {
	for i := range pv.effect.Systems {
		for _, op := range pv.effect.Systems[i].Sim {
			if op.Type != particles.SimHD2Beam || len(op.Args) < 5 {
				continue
			}
			a, b := op.Args[3], op.Args[4]
			if a < uint32(len(pv.player.Variables)) && b < uint32(len(pv.player.Variables)) &&
				pv.player.Variables[a].Sub(pv.player.Variables[b]).Len() < 0.01 {
				pv.player.Variables[b] = pv.player.Variables[a].Add(mgl32.Vec3{0, 5, 0})
				pv.effect.Variables[b].Value = pv.player.Variables[b]
			}
		}
	}
}

func (pv *ParticlesPreview) isLight(l particleLayer) bool {
	return pv.effect.HD2 && pv.effect.Systems[l.system].Visualizers[l.visualizer].Type == particles.Light
}

// modelRadius is the size of a layer's model, 1 for sprites.
func (pv *ParticlesPreview) modelRadius(l particleLayer) float32 {
	for i := range pv.fxLayers {
		if pv.layers[i].system == l.system && pv.layers[i].visualizer == l.visualizer && pv.fxLayers[i].model != nil {
			return 2 * pv.fxLayers[i].model.radius
		}
	}
	return 1
}

func (pv *ParticlesPreview) restart() {
	if pv.effect.HD2 && pv.vary {
		pv.player.RestartVaried()
	} else {
		pv.player.Restart()
	}
	for range chances {
		if !pv.late || pv.waitForSight(pv.player) || !pv.vary {
			break
		}
		pv.player.RestartVaried()
	}
	pv.started = pv.player.Time
}

// samplePlayer returns another player of the effect as it is shown, at its start.
func (pv *ParticlesPreview) samplePlayer() *particles.Player {
	p := pv.player.Copy()
	pv.skipEmpty(p)
	return p
}

// longestWait is how many seconds an effect gets to show something.
const longestWait = 30

// chances is how often to try effects that show something by chance only.
const chances = 8

func (pv *ParticlesPreview) skipEmpty(p *particles.Player) {
	if pv.late {
		pv.waitForSight(p)
	}
}

// waitForSight plays until something shows, and returns whether it did.
func (pv *ParticlesPreview) waitForSight(p *particles.Player) bool {
	seen := false
	for {
		for _, l := range pv.layers {
			p.Sprites(l.system, l.visualizer, func(s particles.Sprite) {
				seen = seen || s.Color[3] > 0.02 && s.Width != 0 && s.Height != 0
			})
			if seen {
				return true
			}
		}
		if p.Time >= longestWait {
			return false
		}
		p.Step(1. / 30)
	}
}

// findStart sets what an effect needs to show something: to move, or to skip an empty start.
func (pv *ParticlesPreview) findStart() {
	pv.moving, pv.late, pv.started, pv.empty = 0, false, 0, ""
	var p *particles.Player
	try := func() (seen bool) {
		for i := range chances {
			if i > 0 {
				pv.player.RestartVaried()
				pv.late = true
			}
			p = pv.samplePlayer()
			if pv.waitForSight(p) {
				return true
			}
		}
		pv.late = false
		return false
	}
	seen := try()
	if !seen && pv.effect.NeedsMoving() {
		pv.setMoving(10)
		seen = try()
	}
	switch {
	case seen && p.Time > 1:
		pv.late = true
	case !seen && pv.summary.most == 0:
		pv.empty = "Every part of this effect is switched off, so it shows nothing."
	case !seen && len(pv.layers) == 0:
		pv.empty = "No part of this effect can be seen."
	case !seen:
		pv.empty = fmt.Sprintf("Nothing shows in the first %v seconds.", longestWait)
	}
	pv.player.Restart()
	pv.skipEmpty(pv.player)
	pv.started = pv.player.Time
}

// setMoving lets the effect fly forward. The camera goes with it.
func (pv *ParticlesPreview) setMoving(speed float32) {
	pv.moving = speed
	pv.player.Moving = mgl32.Vec3{0, speed, 0}
}

func (pv *ParticlesPreview) drawHD2Controls(width float32) {
	imgui.SameLine()
	imgui.SetNextItemWidth(width)
	imgui.SliderFloatV("Exposure", &pv.exposure, 0.05, 20, "%.2f", imgui.SliderFlagsLogarithmic)
	imgui.SetItemTooltip("How bright glowing things look. The game's own values run far beyond\nwhat a screen shows, so they are squeezed here.")
	imgui.Checkbox("Ground", &pv.ground)
	imgui.SetItemTooltip("Show a floor at height 0 that catches the effect's light")
	pv.player.Floor = true
	imgui.SameLine()
	imgui.Checkbox("Glow", &pv.bloom)
	imgui.SameLine()
	imgui.Checkbox("Vary", &pv.vary)
	imgui.SetItemTooltip("Use other random numbers every time, as the game does")
	imgui.SameLine()
	imgui.SetNextItemWidth(width)
	if imgui.SliderFloatV("Wind", &pv.wind, 0, 20, "%.1f m/s", 0) {
		pv.player.Wind = mgl32.Vec3{pv.wind, 0, 0}
	}
	if pv.effect.NeedsMoving() {
		imgui.SameLine()
		imgui.SetNextItemWidth(width)
		if imgui.SliderFloatV("Flying", &pv.moving, 0, 100, "%.0f m/s", 0) {
			pv.setMoving(pv.moving)
		}
		imgui.SetItemTooltip("Parts of this effect only show when it moves, such as trails.\nThe camera moves with it.")
	}
	if pv.empty != "" {
		imgui.TextUnformatted(pv.empty)
	} else if pv.late {
		imgui.TextDisabled(fmt.Sprintf("The first %.1f seconds are skipped, as nothing shows.", pv.started))
	}
	if len(pv.events) > 0 {
		imgui.TextUnformatted("Triggers")
		imgui.SetItemTooltip("Parts of this effect wait for a signal from the game")
		for _, e := range pv.events {
			name := "any"
			if e != particles.EventAny {
				name = pv.lookupThin(e)
			}
			imgui.SameLine()
			if imgui.Button(name) {
				pv.player.Trigger(e)
			}
		}
	}
	if len(pv.effect.Variables) > 0 && imgui.CollapsingHeaderTreeNodeFlagsV("Values set by the game", 0) {
		imgui.PushItemWidth(imutils.S(260))
		for i := range pv.player.Variables {
			v := [3]float32(pv.player.Variables[i])
			if imgui.DragFloat3V(pv.lookupThin(pv.effect.Variables[i].Name), &v, 0.02, -1000, 1000, "%.3g", 0) {
				pv.player.Variables[i] = v
			}
		}
		imgui.PopItemWidth()
	}
	if pv.fxErr != nil {
		imutils.TextError(pv.fxErr)
	}
}

func (pv *ParticlesPreview) drawHD2(size imgui.Vec2, eye, right, up mgl32.Vec3, viewProjection mgl32.Mat4) {
	if pv.fx == nil {
		return
	}
	sc := effectScene{
		eye: eye, right: right, up: up, viewProjection: viewProjection, size: size,
		background: pv.background, exposure: pv.exposure, ground: pv.ground && eye[2] > 0,
		seconds: pv.player.Time, center: pv.center, reach: pv.distance * 6,
	}
	if pv.bloom {
		sc.bloom = 0.12
	}
	if pv.showGrid {
		sc.cell = float32(math.Pow(10, math.Floor(math.Log10(float64(pv.distance)/2))))
	}
	pv.fxErr = pv.fx.draw(pv.player, pv.fxLayers,
		func(i int) bool { return pv.layers[i].hidden || pv.layers[i].note != "" },
		func(i int) (int, int) { return pv.layers[i].system, pv.layers[i].visualizer }, sc)
}
