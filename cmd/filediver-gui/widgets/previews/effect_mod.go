// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package previews

import (
	"errors"
	"fmt"
	"math"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/AllenDang/cimgui-go/imgui"
	"github.com/go-gl/mathgl/mgl32"
	"github.com/skratchdot/open-golang/open"
	"github.com/xypwn/filediver/cmd/filediver-gui/imutils"
	"github.com/xypwn/filediver/cmd/filediver-gui/widgets/previews/common"
	"github.com/xypwn/filediver/extractor/effectmod"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/particles"
	"github.com/xypwn/filediver/stingray/patch"
)

// effectModPanel changes the effect in the preview and saves it as an asset mod
// (FORK.md 183).
type effectModPanel struct {
	id          stingray.FileID
	file        []byte // of the effect, as in the game
	getResource common.GetResourceFunc
	lookupHash  func(stingray.Hash) string

	change    effectmod.Change
	shownOnly bool
	standIns  bool
	mod       *effectmod.Mod // what the preview shows; nil for the game's
	err       error
	saved     string
}

func (m *effectModPanel) clear() {
	*m = effectModPanel{change: effectmod.New(), standIns: true}
}

// SetSource tells which file the effect of the last Load came from. Without it, the effect
// can't be changed.
func (pv *ParticlesPreview) SetSource(id stingray.FileID, main []byte) {
	pv.mod.id, pv.mod.file = id, main
}

// skipHidden returns what effectmod.Build should leave alone.
func (pv *ParticlesPreview) skipHidden() func(int) bool {
	if !pv.mod.shownOnly {
		return nil
	}
	shown := map[int]bool{}
	for _, l := range pv.layers {
		shown[l.system] = shown[l.system] || !l.hidden
	}
	return func(i int) bool { return !shown[i] }
}

// applyChange shows the effect as it would be with the mod.
func (pv *ParticlesPreview) applyChange() {
	m := &pv.mod
	m.err, m.saved, m.mod = nil, "", nil
	effect, get := (*particles.Effect)(nil), m.getResource
	if m.change.None() {
		effect, m.err = particles.Load(m.file)
	} else if m.mod, m.err = effectmod.Build(m.id.Name, m.file, m.change, pv.skipHidden(), effectmod.GetResourceFunc(get), m.lookupHash); m.err == nil {
		effect = m.mod.Effect
		get = func(id stingray.FileID, typ stingray.DataType) ([]byte, bool, error) {
			for _, f := range m.mod.Files {
				if f.ID == id {
					return f.Parts[typ], true, nil
				}
			}
			return m.getResource(id, typ)
		}
	}
	if m.err != nil {
		return
	}
	variables, layers, player := pv.player.Variables, pv.layers, pv.player
	pv.effect, pv.player = effect, particles.NewPlayer(effect)
	copy(pv.player.Variables, variables)
	pv.player.Floor, pv.player.Wind, pv.player.Moving = player.Floor, player.Wind, player.Moving
	pv.layers, pv.fxLayers = nil, nil
	pv.loadHD2(get, m.lookupHash)
	for i := range pv.layers {
		if i < len(layers) {
			pv.layers[i].hidden = layers[i].hidden
			if m.mod != nil && layers[i].linkName != "" {
				// the game's own file can be opened, the changed copy can't
				pv.layers[i].link, pv.layers[i].linkName = layers[i].link, layers[i].linkName
			}
		}
	}
	// carry on where it was, or show something at least
	at := min(player.Time, pv.started+5)
	if pv.effect.Endless() {
		at = max(at, 1)
	}
	for pv.player.Time < at {
		pv.player.Step(1. / 30)
	}
}

// save writes the mod and returns its path.
func (pv *ParticlesPreview) saveMod() (string, error) {
	m := &pv.mod
	if m.mod == nil {
		return "", errors.New("nothing is changed yet")
	}
	files, notes := append([]patch.File(nil), m.mod.Files...), append([]string(nil), m.mod.Notes...)
	changed := []string{m.lookupHash(m.id.Name)}
	if m.standIns {
		have := map[stingray.FileID]bool{}
		for _, f := range files {
			have[f.ID] = true
		}
		for next := m.mod.Effect.Replacement; next.Value != 0; {
			id := stingray.NewFileID(next, stingray.Sum("particles"))
			if have[id] {
				break
			}
			b, ok, err := m.getResource(id, stingray.DataMain)
			if err != nil {
				return "", err
			}
			if !ok {
				notes = append(notes, fmt.Sprintf("the simpler effect %v is missing", m.lookupHash(next)))
				break
			}
			mod, err := effectmod.Build(next, b, m.change, nil, effectmod.GetResourceFunc(m.getResource), m.lookupHash)
			if err != nil {
				notes = append(notes, fmt.Sprintf("the simpler effect %v stays: %v", m.lookupHash(next), err))
				break
			}
			for _, f := range mod.Files {
				if !have[f.ID] {
					have[f.ID] = true
					files = append(files, f)
				}
			}
			changed = append(changed, m.lookupHash(next))
			next = mod.Effect.Replacement
		}
	}
	var readme strings.Builder
	fmt.Fprintf(&readme, "Changed particle effect for Helldivers 2, made with Filediver\r\n\r\nChange: %v\r\nEffects:\r\n", m.change.Text())
	for _, c := range changed {
		fmt.Fprintf(&readme, "  %v\r\n", c)
	}
	if len(notes) > 0 {
		readme.WriteString("\r\nWhat stays as it is:\r\n")
		for _, n := range notes {
			fmt.Fprintf(&readme, "  %v\r\n", n)
		}
	}
	readme.WriteString("\r\nInstall the zip with a mod manager. It only holds game assets. An update of the game\r\ncan change the format of effects; make the mod again if it stops working.\r\n")
	dir := "."
	if pv.outDir != nil {
		dir = *pv.outDir
	}
	dir = filepath.Join(dir, "patches")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	name := path.Base(m.lookupHash(m.id.Name))
	var f *os.File
	for i := 1; ; i++ {
		var err error
		file := filepath.Join(dir, fmt.Sprintf("effect_%v_%v.zip", name, i))
		if f, err = os.OpenFile(file, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644); err == nil {
			break
		} else if !errors.Is(err, os.ErrExist) || i > 999 {
			return "", err
		}
	}
	title := strings.TrimSuffix(filepath.Base(f.Name()), ".zip")
	err := patch.WriteZip(f, title, "Made with Filediver. Changes the effect "+m.lookupHash(m.id.Name)+": "+m.change.Text()+".",
		[]patch.Option{{Name: title, Files: files}}, readme.String())
	if err2 := f.Close(); err == nil {
		err = err2
	}
	if err != nil {
		os.Remove(f.Name())
		return "", err
	}
	return f.Name(), nil
}

func (pv *ParticlesPreview) drawModPanel() {
	m := &pv.mod
	if len(m.file) == 0 || !imgui.CollapsingHeaderTreeNodeFlagsV("Change it (makes an asset mod)", 0) {
		return
	}
	if pv.effect.Version != particles.VersionHD2 {
		imgui.TextDisabled("Only effects of the current version of the game can be changed.")
		return
	}
	apply := false
	width := imutils.S(150)
	slider := func(label string, v *float32, lo, hi float32, format, tip string, log bool) {
		imgui.SetNextItemWidth(width)
		flags := imgui.SliderFlags(0)
		if log {
			flags = imgui.SliderFlagsLogarithmic
		}
		imgui.SliderFloatV(label, v, lo, hi, format, flags)
		apply = apply || imgui.IsItemDeactivatedAfterEdit()
		if imgui.BeginPopupContextItem() { // right click
			*v = 1
			if lo < 0 {
				*v = 0
			}
			apply = true
			imgui.CloseCurrentPopup()
			imgui.EndPopup()
		}
		imutils.SetItemTooltip(tip + "\nRight click to reset")
	}
	apply = imgui.Checkbox("One colour", &m.change.Colored) || apply
	imgui.SetItemTooltip("Give everything the same hue")
	imgui.SameLine()
	if m.change.Colored {
		color := [3]float32(m.change.Color)
		imgui.ColorEdit3V("##color", &color, imgui.ColorEditFlagsNoInputs|imgui.ColorEditFlagsNoLabel)
		m.change.Color = mgl32.Vec3(color)
		apply = apply || imgui.IsItemDeactivatedAfterEdit()
		imgui.SameLine()
		apply = imgui.Checkbox("White parts too", &m.change.White) || apply
		imgui.SetItemTooltip("Without this, white hot cores and grey smoke stay as they are")
	} else {
		slider("Hue", &m.change.Hue, -180, 180, "%+.0f°", "Turn all colours around the colour wheel", false)
	}
	slider("Saturation", &m.change.Saturation, 0, 2, "%.2f", "0 = grey", false)
	imgui.SameLine()
	slider("Brightness", &m.change.Brightness, 0.05, 20, "%.2f", "Of everything that glows, and of lights", true)
	slider("Size", &m.change.Size, 0.1, 10, "%.2f", "Of the particles, and of how far and fast they go", true)
	imgui.SameLine()
	slider("Opacity", &m.change.Opacity, 0, 2, "%.2f", "0 = invisible", false)
	imgui.SameLine()
	slider("Amount", &m.change.Amount, 0, 4, "%.2f", "How many particles", false)
	apply = imgui.Checkbox("Shown parts only", &m.shownOnly) || apply
	imgui.SetItemTooltip("Leave the parts alone that are switched off below")
	if m.mod != nil && m.mod.Effect.Replacement.Value != 0 {
		imgui.SameLine()
		imgui.Checkbox("Simpler version too", &m.standIns)
		imutils.SetItemTooltip(fmt.Sprintf("Change this effect in the same way, which the game shows\nwhen many play at once or far away:\n%v", m.lookupHash(m.mod.Effect.Replacement)))
	}
	if imgui.Button("Reset") {
		m.change, apply = effectmod.New(), true
	}
	imgui.SameLine()
	imgui.BeginDisabledV(m.mod == nil)
	if imgui.Button("Save as mod") {
		m.saved, m.err = pv.saveMod()
	}
	imgui.EndDisabled()
	imgui.SetItemTooltip("Write a zip for a mod manager into the output folder")
	if m.saved != "" {
		imgui.SameLine()
		if imgui.Button("Open folder") {
			open.Start(filepath.Dir(m.saved))
		}
		imgui.SameLine()
		imutils.TextDisabled("Saved " + filepath.Base(m.saved))
	}
	if apply {
		pv.applyChange()
	}
	if m.err != nil {
		imutils.TextError(m.err)
	}
	if m.mod != nil {
		for _, n := range m.mod.Notes {
			imutils.TextDisabled("Note: " + n)
		}
	}
}

// HarnessChange changes the effect before pictures are taken of it. Factors of 0 are left
// alone here.
func (pv *ParticlesPreview) HarnessChange(change effectmod.Change) (files []patch.File, notes []string, err error) {
	if math.IsNaN(float64(change.Size)) {
		return nil, nil, errors.New("bad size")
	}
	pv.mod.change = change
	pv.applyChange()
	pv.vary = false
	pv.restart()
	if pv.mod.err != nil || pv.mod.mod == nil {
		return nil, nil, pv.mod.err
	}
	return pv.mod.mod.Files, pv.mod.mod.Notes, nil
}
