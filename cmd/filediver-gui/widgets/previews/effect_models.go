// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package previews

import (
	"fmt"
	"math"
	"path"
	"slices"
	"strings"
	"sync"

	"github.com/AllenDang/cimgui-go/imgui"
	"github.com/go-gl/mathgl/mgl32"
	"github.com/xypwn/filediver/cmd/filediver-gui/widgets"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/particles"
)

// Models that are made for particle effects are grey in the unit preview, because their
// material and colours are in the effect. This finds the effects of a model, and shows the
// model the way an effect does (FORK.md 184).

type effectModels struct {
	mu    sync.Mutex
	dir   *stingray.DataDir // users is of these files, or is being read from them
	users map[stingray.Hash][]stingray.Hash
	ready bool

	// of the preview
	showing bool // the model as in an effect, instead of the unit preview
	picked  int
	moving  bool // what the effect does with it, instead of a still
	empty   bool // nothing to see
	always  bool // the user wanted to see the last one that way
	loaded  bool // the current unit has been looked at
}

// find returns the effects that use a unit; ok is false as long as they are being read.
func (m *effectModels) find(dir *stingray.DataDir, unit stingray.Hash) (users []stingray.Hash, ok bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.dir != dir {
		m.dir, m.users, m.ready = dir, nil, false
		var ids []stingray.FileID
		for id := range dir.Files {
			if id.Type == stingray.Sum("particles") {
				ids = append(ids, id)
			}
		}
		go m.read(dir, ids)
	}
	return m.users[unit], m.ready
}

func (m *effectModels) read(dir *stingray.DataDir, ids []stingray.FileID) {
	users := map[stingray.Hash][]stingray.Hash{}
	for _, id := range ids {
		b, err := dir.Read(id, stingray.DataMain)
		if err != nil {
			continue
		}
		e, err := particles.LoadHD2(b)
		if err != nil {
			continue
		}
		for i := range e.Systems {
			if e.Systems[i].MaxParticles == 0 {
				continue // switched off
			}
			for _, v := range e.Systems[i].Visualizers {
				if v.Type == particles.Mesh && !slices.Contains(users[v.Unit], id.Name) {
					users[v.Unit] = append(users[v.Unit], id.Name)
				}
			}
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.dir == dir {
		m.users, m.ready = users, true
	}
}

// drawEffectModel draws the choice above the unit preview, and the model as in an effect if
// the user wants that. It returns whether it did the latter.
func (pv *AutoPreview) drawEffectModel(name string) bool {
	m := &pv.effectModels
	if pv.DataDir == nil || pv.activeID.Type != stingray.Sum("unit") {
		return false
	}
	unitName := pv.lookupHash(pv.activeID.Name)
	if strings.Contains(unitName, "/") && !strings.Contains(unitName, "effects/") {
		return false // no need to read all effects for these
	}
	dir := pv.DataDir()
	if dir == nil {
		return false
	}
	users, ok := m.find(dir, pv.activeID.Name)
	if !ok || len(users) == 0 {
		return false
	}
	if !m.loaded {
		m.loaded = true
		slices.SortFunc(users, func(a, b stingray.Hash) int {
			return strings.Compare(pv.lookupHash(a), pv.lookupHash(b))
		})
		if m.always {
			pv.showEffectModel(users[0])
		}
	}
	show := m.showing
	if imgui.Checkbox("As in the effect", &show) {
		m.always, m.showing = show, false
		if show {
			pv.showEffectModel(users[min(m.picked, len(users)-1)])
		}
	}
	imgui.SetItemTooltip("This model gets its material, colours and size from a particle effect")
	imgui.SameLine()
	at := users[min(m.picked, len(users)-1)]
	imgui.SetNextItemWidth(imgui.ContentRegionAvail().X * 0.5)
	if imgui.BeginCombo("##effect", fmt.Sprintf("%v (%v of %v)", path.Base(pv.lookupHash(at)), min(m.picked, len(users)-1)+1, len(users))) {
		for i, u := range users {
			if imgui.SelectableBoolV(fmt.Sprintf("%v##%v", pv.lookupHash(u), i), i == m.picked, 0, imgui.Vec2{}) {
				m.picked, m.always = i, true
				pv.showEffectModel(u)
			}
		}
		imgui.EndCombo()
	}
	imgui.SameLine()
	widgets.GamefileLinkTextF(stingray.NewFileID(at, stingray.Sum("particles")), "open the effect")
	if m.showing {
		imgui.SameLine()
		if imgui.Checkbox("Moving", &m.moving) {
			m.empty = !pv.previews.particles.showModel(pv.activeID.Name, !m.moving)
		}
		imgui.SetItemTooltip("Let it do what it does in the effect")
		if m.empty {
			imgui.TextUnformatted("This effect doesn't show the model by itself; try another one.")
		}
		pv.previews.particles.Draw(name)
	}
	return m.showing
}

func (pv *AutoPreview) showEffectModel(u stingray.Hash) {
	id := stingray.NewFileID(u, stingray.Sum("particles"))
	b, ok, err := pv.getResourceGenerator(false)(id, stingray.DataMain)
	if err != nil || !ok {
		return
	}
	e, err := particles.LoadHD2(b)
	if err != nil {
		return
	}
	p := pv.previews.particles
	p.Load(e, nil, pv.getResourceGenerator(false), pv.lookupHash, pv.lookupThinHash)
	p.SetSource(id, b)
	m := &pv.effectModels
	m.empty = !p.showModel(pv.activeID.Name, !m.moving)
	m.showing = true
}

// showOnly hides all parts but those of some systems, and looks at them.
func (pv *ParticlesPreview) showOnly(systems []int) {
	for i := range pv.layers {
		pv.layers[i].hidden = !slices.Contains(systems, pv.layers[i].system)
	}
	pv.ground = false
	pv.frameEffect()
}

// showModel hides everything but a model. If still, its parts stand side by side, in the
// colour and size they have when they show best; else they do what they do in the effect.
// It returns whether there is something to see.
func (pv *ParticlesPreview) showModel(name stingray.Hash, still bool) bool {
	pv.ground, pv.modelOnly = false, true
	var shown []int
	for i := range pv.layers {
		l := &pv.layers[i]
		v := &pv.effect.Systems[l.system].Visualizers[l.visualizer]
		l.hidden = v.Type != particles.Mesh || v.Unit != name
		pv.fxLayers[i].still = nil
		if !l.hidden && l.note == "" && pv.fxLayers[i].model != nil {
			shown = append(shown, i)
		}
	}
	if !still {
		pv.frameEffect()
		return len(shown) > 0
	}
	best := map[int]particles.Sprite{}
	score := map[int]float32{}
	p := pv.samplePlayer()
	const seconds, step = 6, 1. / 20
	for range int(seconds / step) {
		for _, i := range shown {
			p.Sprites(pv.layers[i].system, pv.layers[i].visualizer, func(s particles.Sprite) {
				size := math.Cbrt(math.Abs(float64(s.Width * s.Height * s.Depth)))
				light := min(max(s.Color[0], s.Color[1], s.Color[2]), 1)
				if n := s.Color[3] * (0.1 + light) * float32(size); n > score[i] {
					best[i], score[i] = s, n
				}
			})
		}
		p.Step(step)
	}
	// Models of the same shape and size once only.
	type kind struct {
		model *effectModel
		look  *effectLook
	}
	seen := map[kind]bool{}
	var x, reach, height float32
	for _, i := range shown {
		l := &pv.fxLayers[i]
		k := kind{l.model, l.look}
		s, ok := best[i]
		if !ok || seen[k] {
			pv.layers[i].hidden = true
			continue
		}
		seen[k] = true
		size := mgl32.Vec3{s.Width, s.Height, s.Depth}
		var low, high mgl32.Vec3
		for a := range size {
			low[a] = min(l.model.low[a]*size[a], l.model.high[a]*size[a])
			high[a] = max(l.model.low[a]*size[a], l.model.high[a]*size[a])
		}
		s.Align, s.AxisX, s.AxisY = particles.FaceCamera, mgl32.Vec3{1, 0, 0}, mgl32.Vec3{0, 1, 0}
		s.Rotation = 0
		s.Position = mgl32.Vec3{x - low[0], -(low[1] + high[1]) / 2, -(low[2] + high[2]) / 2}
		x += (high[0] - low[0]) * 1.2
		reach = max(reach, high[1]-low[1])
		height = max(height, high[2]-low[2])
		l.still = &s
	}
	if len(best) == 0 {
		return false
	}
	pv.yaw, pv.pitch = 0.6, 0.35
	pv.center = mgl32.Vec3{x / 1.2 / 2, 0, 0}
	pv.distance = mgl32.Clamp(mgl32.Vec3{x / 1.2, reach, height}.Len()*1.3, 0.02, 2000)
	return true
}
