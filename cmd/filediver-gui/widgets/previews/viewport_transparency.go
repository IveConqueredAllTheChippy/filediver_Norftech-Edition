// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package previews

import (
	"slices"
	"strings"
	"time"

	"github.com/AllenDang/cimgui-go/imgui"
	"github.com/go-gl/gl/v4.3-core/gl"
	"github.com/go-gl/mathgl/mgl32"
	"github.com/xypwn/filediver/cmd/filediver-gui/widgets/previews/materials"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/hd1"
	"github.com/xypwn/filediver/stingray/unit/material"
)

// See-through pass (FORK.md items 32 and 47): an optional pass that draws see-through
// material groups after everything opaque, blended, with depth writes off and the meshes
// sorted back to front. Off by default; with it off nothing changes. The materials' shaders
// stay as they are (the blend uses a constant alpha per kind), so the pass costs one small
// sort of the few see-through meshes per frame and nothing at all while it is off.
//
// Three kinds, picked by the slot name, the material's own name and its base shader's name:
//   - glass: windows, visors, optics, the hidden "transparent" slots. Normal blend at the
//     glass opacity the user picks (default 35%).
//   - translucent: water, liquids, translucent/transparent effect shaders, smoke. Normal
//     blend at 55%.
//   - additive: additive/hologram/fresnel glow shaders. Added on top of the scene (they light
//     up what is behind them, never darken it), at 45% so white effect shaders do not burn out.
//
// Effects (translucent and additive) can be switched off separately; they then draw opaque,
// as before the pass existed.

// seeThroughKind says how drawSeeThrough blends a material group; 0 means opaque.
type seeThroughKind uint8

const (
	seeThroughNone seeThroughKind = iota
	seeThroughGlass
	seeThroughTranslucent
	seeThroughAdditive
	// seeThroughShield: energy shields (FORK.md 71), drawn by materials.ShieldMaterial,
	// which outputs a premultiplied glow; on by default, independent of the glass toggle.
	seeThroughShield
	// seeThroughCritter: ambient critters (FORK.md 94), drawn by materials.CritterMaterial,
	// which outputs premultiplied colour with its texture's opacity; always on (it is how
	// these materials look, not an optional effect).
	seeThroughCritter
	// seeThroughGlowFX: glow effects (FORK.md 114), drawn by materials.GlowFXMaterial, which
	// outputs a premultiplied glow; always on like the critters.
	seeThroughGlowFX
	// seeThroughSurface: glass, lenses and sprites drawn by materials.SurfaceMaterial
	// (FORK.md 163), which outputs premultiplied colour with an opacity of its own.
	seeThroughSurface
	// seeThroughDecal: decal boxes of levels and prefabs (FORK.md 155), drawn by drawDecals.
	seeThroughDecal
	// seeThroughHD1: see-through and glowing materials of the first Helldivers game
	// (FORK.md 133), drawn by materials.HD1Material, which outputs premultiplied colour;
	// always on, because it is how the game draws them.
	seeThroughHD1
	// seeThroughHD1Projector: decal boxes of that game (hd1_projectors.go, FORK.md 254).
	seeThroughHD1Projector
)

func (k seeThroughKind) String() string {
	switch k {
	case seeThroughGlass:
		return "glass"
	case seeThroughTranslucent:
		return "translucent"
	case seeThroughAdditive:
		return "additive"
	case seeThroughShield:
		return "shield"
	case seeThroughCritter:
		return "critter"
	case seeThroughGlowFX:
		return "glowfx"
	case seeThroughSurface:
		return "surface"
	case seeThroughDecal:
		return "decal"
	case seeThroughHD1:
		return "hd1"
	case seeThroughHD1Projector:
		return "hd1 projector"
	}
	return "opaque"
}

var (
	viewportSeeThrough        bool
	viewportSeeThroughFX              = true
	viewportGlassOpacity      float32 = defaultGlassOpacity
	viewportSeeThroughVersion         = 1
	viewportShields                   = true
	// OnViewportShieldsChanged, when set, is called after the user flips the shields toggle.
	OnViewportShieldsChanged func(bool)
	// OnViewportSeeThroughChanged, when set, is called after the user flips the glass toggle.
	OnViewportSeeThroughChanged func(bool)
	// OnViewportSeeThroughSettingsChanged, when set, is called after the user changes the
	// effects toggle or the glass opacity.
	OnViewportSeeThroughSettingsChanged func(fx bool, opacity float32)
)

const (
	defaultGlassOpacity = 0.35
	translucentOpacity  = 0.55
	additiveStrength    = 0.45
)

// SetViewportSeeThrough turns the see-through pass on or off.
func SetViewportSeeThrough(on bool) {
	if on != viewportSeeThrough {
		viewportSeeThrough = on
		viewportSeeThroughVersion++
	}
}

// SetViewportShields says whether energy shields draw as a see-through glow (on) or are
// hidden (off).
func SetViewportShields(on bool) {
	if on != viewportShields {
		viewportShields = on
		viewportSeeThroughVersion++
	}
}

// shieldClock drives the shields' scrolling noise.
var shieldClock = time.Now()

// SetViewportSeeThroughEffects says whether the pass also blends effect materials
// (translucent and additive kinds). Off: they draw opaque as before.
func SetViewportSeeThroughEffects(on bool) {
	if on != viewportSeeThroughFX {
		viewportSeeThroughFX = on
		viewportSeeThroughVersion++
	}
}

// SetViewportGlassOpacity sets how much glass covers what lies behind it (0.05-0.95);
// 0 or less means the default.
func SetViewportGlassOpacity(o float32) {
	if o <= 0 {
		o = defaultGlassOpacity
	}
	viewportGlassOpacity = min(max(o, 0.05), 0.95)
}

// ViewportGlassOpacity returns the glass opacity in use.
func ViewportGlassOpacity() float32 { return viewportGlassOpacity }

// seeThroughKindOf classifies a material slot. slot is the slot's (thin hash) name,
// matName the material file's name and baseName its base shader's name, each "" or a hex
// hash when unknown.
func seeThroughKindOf(slot, matName, baseName string) seeThroughKind {
	s := strings.ToLower(slot)
	if s == "transparent" || strings.Contains(s, "glass") {
		return seeThroughGlass
	}
	names := []string{strings.ToLower(matName), strings.ToLower(baseName)}
	has := func(words ...string) bool {
		for _, n := range names {
			for _, w := range words {
				if strings.Contains(n, w) {
					return true
				}
			}
		}
		return false
	}
	// Order matters: "illuminate_mesh_additive_fresnel" is additive, "prop_glass_emissive"
	// is glass, "mesh_particle_transparent_..." is translucent.
	switch {
	case has("additive", "_fresnel") || materials.IsHologramName(matName) || materials.IsHologramName(baseName):
		return seeThroughAdditive
	case has("glass", "optics", "visor"):
		return seeThroughGlass
	case has("translucent", "transparent", "liquid", "water", "smoke", "_erode"):
		if has("waterproof", "watertower", "water_tower", "watermelon", "water_pump", "water_tank") {
			return seeThroughNone
		}
		return seeThroughTranslucent
	}
	return seeThroughNone
}

// materialSeeThroughKind classifies one loaded material group.
func materialSeeThroughKind(slot string, materialName stingray.Hash, mat *material.Material, lookupHash func(stingray.Hash) string) seeThroughKind {
	if materials.IsHD1Projector(mat) {
		return seeThroughHD1Projector
	}
	if blend, ok := materials.HD1Blend(mat); ok {
		if blend == hd1.BlendAlpha || blend == hd1.BlendGlow {
			return seeThroughHD1
		}
		return seeThroughNone
	}
	if materials.IsShieldMaterial(mat) {
		return seeThroughShield
	}
	if materials.IsCritterMaterial(mat) {
		return seeThroughCritter
	}
	if materials.IsGlowFXMaterial(mat) || materials.IsPlanetGlow(mat) || materials.IsSpaceGlow(mat) {
		return seeThroughGlowFX
	}
	if materials.IsPlanetMaterial(mat) || materials.IsSpaceObject(mat) {
		return seeThroughNone // some have "hologram" in their name
	}
	var matName, baseName string
	if lookupHash != nil {
		if materialName.Value != 0 {
			matName = lookupHash(materialName)
		}
		if mat != nil && mat.BaseMaterial.Value != 0 {
			baseName = lookupHash(mat.BaseMaterial)
		}
	}
	return seeThroughKindOf(slot, matName, baseName)
}

// loadedSeeThroughKind classifies a material group after it is loaded. What the base shader's
// render states say wins over the names (FORK.md 161); names decide only when the shader file
// can't be read, or for holograms, which the game draws solid into a picture of their own.
func (pv *UnitPreviewState) loadedSeeThroughKind(slot string, materialName stingray.Hash, mat *material.Material, loaded materials.Material) seeThroughKind {
	if s, ok := loaded.(*materials.SurfaceMaterial); ok {
		if s.Recipe().Blend == materials.SurfaceSolid {
			return seeThroughNone
		}
		return seeThroughSurface
	}
	kind := materialSeeThroughKind(slot, materialName, mat, pv.lookupHash)
	if mat == nil || materials.IsPlanetMaterial(mat) || materials.IsSpaceObject(mat) {
		return kind // planets are drawn solid by their own shader (FORK.md 222)
	}
	if _, ok := materials.HD1Blend(mat); ok || materials.IsHD1Projector(mat) {
		return kind // the first game's materials say it themselves (FORK.md 133)
	}
	look, ok := pv.ml.BaseLook(mat.BaseMaterial)
	if !ok {
		return kind
	}
	return lookSeeThroughKind(kind, look, pv.lookupHash != nil && (materials.IsHologramName(pv.lookupHash(materialName)) || materials.IsHologramName(pv.lookupHash(mat.BaseMaterial))))
}

var seeThroughLayers = []stingray.ThinHash{
	stingray.Sum("hdr_transparent").Thin(), stingray.Sum("hdr_transparent_pre").Thin(),
	stingray.Sum("hdr_transparent_post").Thin(), stingray.Sum("transparent").Thin(),
}

// lookSeeThroughKind corrects a kind guessed from names by the shader's look.
func lookSeeThroughKind(guess seeThroughKind, look material.Look, hologram bool) seeThroughKind {
	switch guess {
	case seeThroughShield, seeThroughCritter, seeThroughGlowFX:
		return guess // these have a preview shader of their own
	}
	if hologram {
		return guess
	}
	switch look.Blend {
	case material.BlendOpaque, material.BlendMultiply:
		return seeThroughNone
	case material.BlendAdditive:
		return seeThroughAdditive
	}
	if guess != seeThroughNone {
		return guess
	}
	if slices.Contains(seeThroughLayers, look.Layer) {
		return seeThroughTranslucent
	}
	return seeThroughNone // terrain and decals: blended into the ground, solid on their own
}

// active says whether drawSeeThrough (rather than drawLists) draws this kind right now.
func (k seeThroughKind) active() bool {
	switch k {
	case seeThroughGlass, seeThroughSurface:
		return viewportSeeThrough
	case seeThroughTranslucent, seeThroughAdditive:
		return viewportSeeThrough && viewportSeeThroughFX
	case seeThroughShield:
		return viewportShields
	case seeThroughCritter, seeThroughGlowFX, seeThroughDecal, seeThroughHD1, seeThroughHD1Projector:
		return true
	}
	return false
}

// shownAtLoad returns whether a freshly loaded group of this kind starts shown, given
// whether its slot name alone would show it. It matches what syncSeeThrough would set, so a
// unit loaded while a toggle is already flipped (syncSeeThrough only runs on a change) does
// not draw shields opaque with Energy shields off, or keep the "transparent" slots hidden
// with the pass on.
func (k seeThroughKind) shownAtLoad(nameShown bool) bool {
	if k == seeThroughShield {
		return viewportShields
	}
	if k == seeThroughCritter || k == seeThroughGlowFX || k == seeThroughHD1 || k == seeThroughHD1Projector {
		return true
	}
	return nameShown || k.active()
}

// syncSeeThrough shows the hidden "transparent" glass slots while the pass is on (they start
// hidden because drawn opaque they cover what is behind them) and hides them again when it
// is turned off. It also rebuilds the list of meshes drawSeeThrough draws when a toggle or
// the loaded meshes changed.
func (pv *UnitPreviewState) syncSeeThrough() {
	if pv.seeThroughVersion != viewportSeeThroughVersion {
		pv.seeThroughVersion = viewportSeeThroughVersion
		pv.seeThroughStale = true
		for _, objs := range pv.objects {
			for _, obj := range objs {
				for i, m := range obj.materials {
					if m == nil || i >= len(obj.seeThrough) || obj.seeThrough[i] == seeThroughNone {
						continue
					}
					if k := obj.seeThrough[i]; k == seeThroughCritter || k == seeThroughGlowFX || k == seeThroughDecal || k == seeThroughHD1 || k == seeThroughHD1Projector {
						continue // always drawn by the pass
					}
					if obj.seeThrough[i] == seeThroughShield {
						// shields off: hidden (their shader is meant to be blended)
						m.SetShown(viewportShields)
						continue
					}
					if materialShown(m.Name()) {
						continue
					}
					m.SetShown(obj.seeThrough[i].active())
				}
			}
		}
	}
	if pv.seeThroughStale {
		pv.seeThroughStale = false
		pv.seeThroughMeshes = pv.activeSeeThroughMeshes(pv.seeThroughMeshes[:0])
	}
}

// activeSeeThroughMeshes appends to list one item per mesh and class (blended or
// additive) that has active see-through groups; depth is left for drawSeeThrough.
func (pv *UnitPreviewState) activeSeeThroughMeshes(list []seeThroughItem) []seeThroughItem {
	for fileID, objs := range pv.objects {
		for mesh, obj := range objs {
			var blended, additive bool
			for _, k := range obj.seeThrough {
				if !k.active() || k == seeThroughDecal {
					continue
				}
				if k == seeThroughAdditive {
					additive = true
				} else {
					blended = true
				}
			}
			if blended {
				list = append(list, seeThroughItem{fileID: fileID, mesh: mesh})
			}
			if additive {
				list = append(list, seeThroughItem{fileID: fileID, mesh: mesh, additive: true})
			}
		}
	}
	return list
}

// isSeeThroughGroup says whether drawLists leaves this group to drawSeeThrough.
func (obj *unitPreviewObject) isSeeThroughGroup(group int) bool {
	return group < len(obj.seeThrough) && obj.seeThrough[group].active()
}

// seeThroughItem is one mesh's see-through groups of one class (blended or additive).
type seeThroughItem struct {
	fileID   stingray.FileID
	mesh     string
	depth    float32
	additive bool
}

// sortSeeThrough orders the items for drawing: blended ones farthest first, then additive
// ones (their order does not change the picture); ties by name so frames do not flicker.
// View space looks down -Z, so the most negative depth is the farthest.
func sortSeeThrough(items []seeThroughItem) {
	slices.SortFunc(items, func(a, b seeThroughItem) int {
		if a.additive != b.additive {
			if a.additive {
				return 1
			}
			return -1
		}
		switch {
		case a.depth < b.depth:
			return -1
		case a.depth > b.depth:
			return 1
		}
		if c := stingray.Hash.Cmp(a.fileID.Name, b.fileID.Name); c != 0 {
			return c
		}
		return strings.Compare(a.mesh, b.mesh)
	})
}

// meshViewDepth returns the view-space depth of the mesh's bounding box centre, taking the
// farthest of its instances (assembly parts and repeated nodes carry their own matrix).
func (pv *UnitPreviewState) meshViewDepth(fileID stingray.FileID, mesh string, obj *unitPreviewObject, viewModel mgl32.Mat4) float32 {
	box := pv.aabb[fileID][mesh]
	centre := box[0].Add(box[1]).Mul(0.5).Vec4(1)
	local := pv.aabbMat[fileID][mesh].Mul4x1(centre)
	list := pv.objectDrawList[fileID][mesh]
	const stride = 7 * 4 // model matrix (16) + normal matrix (12) per instance
	if len(list) < 16 {
		return viewModel.Mul4x1(local).Z()
	}
	objInv := obj.matrix.Inv()
	var depth float32
	for i := 0; i+16 <= len(list); i += stride {
		var inst mgl32.Mat4
		copy(inst[:], list[i:i+16])
		// the draw list holds node * obj.matrix; the box lives in node space
		z := viewModel.Mul4(inst.Mul4(objInv)).Mul4x1(local).Z()
		if i == 0 || z < depth {
			depth = z
		}
	}
	return depth
}

// drawSeeThrough draws the see-through groups after the opaque scene: glass and translucent
// groups blended farthest mesh first, then additive groups added on top.
func (pv *UnitPreviewState) drawSeeThrough(model, view, projection mgl32.Mat4, viewPosition mgl32.Vec3) {
	pv.seeThroughDraws = 0
	if len(pv.seeThroughMeshes) == 0 { // syncSeeThrough lists only meshes with an active kind
		return
	}
	// the list syncSeeThrough keeps; only the depths (the camera moves) and the instance
	// counts (the draw list changes) are per frame, into a buffer kept between frames
	items := pv.seeThroughItems[:0]
	viewModel := view.Mul4(model)
	for _, it := range pv.seeThroughMeshes {
		obj, ok := pv.objects[it.fileID][it.mesh]
		if !ok || obj.numInstances <= 0 || pv.skyUnitInSkyPass(it.fileID) { // fork: sky objects stay opaque (FORK.md 93)
			continue
		}
		it.depth = pv.meshViewDepth(it.fileID, it.mesh, &obj, viewModel)
		items = append(items, it)
	}
	pv.seeThroughItems = items
	if len(items) == 0 {
		return
	}
	sortSeeThrough(items)

	blendWasOn := gl.IsEnabled(gl.BLEND)
	gl.Enable(gl.DEPTH_TEST)
	gl.Enable(gl.BLEND)
	gl.DepthMask(false)
	materials.SeeThroughPass, materials.GlassOpacityScale = true, viewportGlassOpacity/defaultGlassOpacity
	defer func() { materials.SeeThroughPass = false }()
	pv.drawHD1Projectors(items, model, view, projection, viewPosition)
	for _, it := range items {
		obj := pv.objects[it.fileID][it.mesh]
		pv.updateBones(it.fileID, obj.matrix, obj.skinMap)
		gl.BindVertexArray(obj.vao)
		udims := pv.udimsFor(it.fileID)
		for group, ibo := range obj.ibos {
			if group >= len(obj.materials) || group >= len(obj.seeThrough) {
				continue
			}
			kind := obj.seeThrough[group]
			if !kind.active() || kind == seeThroughHD1Projector || (kind == seeThroughAdditive) != it.additive {
				continue
			}
			m := obj.materials[group]
			if !m.Use() {
				continue
			}
			switch kind {
			case seeThroughAdditive:
				gl.BlendColor(0, 0, 0, additiveStrength)
				gl.BlendFunc(gl.CONSTANT_ALPHA, gl.ONE)
			case seeThroughTranslucent:
				gl.BlendColor(0, 0, 0, translucentOpacity)
				gl.BlendFunc(gl.CONSTANT_ALPHA, gl.ONE_MINUS_CONSTANT_ALPHA)
			case seeThroughCritter, seeThroughGlowFX, seeThroughSurface, seeThroughHD1:
				// premultiplied colour from shaders/critter.frag (FORK.md 94) and glowfx.frag (114),
				// surface.frag (163) or hd1.frag (133)
				gl.BlendFunc(gl.ONE, gl.ONE_MINUS_SRC_ALPHA)
			case seeThroughShield:
				// premultiplied glow from shaders/shield.frag
				gl.BlendFunc(gl.ONE, gl.ONE_MINUS_SRC_ALPHA)
				t := float32(time.Since(shieldClock).Seconds())
				_ = m.SetUniform("time", 1, &t)
			default:
				gl.BlendColor(0, 0, 0, viewportGlassOpacity)
				gl.BlendFunc(gl.CONSTANT_ALPHA, gl.ONE_MINUS_CONSTANT_ALPHA)
			}
			if err := setMaterialUniforms(m, model, view, projection, viewPosition, udims, &obj.hasVisibilityMasks); err != nil {
				panic(err) // as drawLists: a uniform of the wrong type is a bug
			}
			pv.seeThroughDraws++
			gl.BindBuffer(gl.ELEMENT_ARRAY_BUFFER, ibo)
			gl.DrawElementsInstanced(gl.TRIANGLES, obj.numIndices[group], obj.indexType[group], nil, obj.numInstances)
		}
	}
	gl.DepthMask(true)
	gl.BlendFunc(gl.SRC_ALPHA, gl.ONE_MINUS_SRC_ALPHA)
	if !blendWasOn {
		gl.Disable(gl.BLEND)
	}
	gl.BindVertexArray(0)
	gl.UseProgram(0)
}

// setMaterialUniforms sets the per-draw uniforms of drawLists and drawSeeThrough; a
// material without one of them simply does not use it. It returns the first error
// other than a missing uniform (a value of the wrong type).
//
// hasVisibilityMasks is set on every draw: materials share their shader program, so a
// flag set once at load was overwritten by the next unit loaded (a seated diver turned
// the walker's masks off and its damage and cable pieces showed).
func setMaterialUniforms(m materials.Material, model, view, projection mgl32.Mat4, viewPosition mgl32.Vec3, udims any, hasMasks *int32) error {
	var first error
	set := func(name string, count int32, value any) {
		if err := m.SetUniform(name, count, value); err != nil && err != materials.UNIFORM_NOT_FOUND && first == nil {
			first = err
		}
	}
	set("model", 1, model)
	set("view", 1, view)
	set("projection", 1, projection)
	set("viewPosition", 1, viewPosition)
	set("udimShown[0]", 64, udims)
	set("hasVisibilityMasks", 1, hasMasks)
	return first
}

// DrawViewportSeeThroughCheckbox draws the see-through toggles (lighting popup and
// Preferences): the main toggle and, while it is on, the effects toggle and the glass
// opacity slider.
func DrawViewportSeeThroughCheckbox() {
	shields := viewportShields
	if imgui.Checkbox("Energy shields", &shields) {
		SetViewportShields(shields)
		if OnViewportShieldsChanged != nil {
			OnViewportShieldsChanged(shields)
		}
	}
	imgui.SetItemTooltip("Draw energy shields (Illuminate walkers, gates and ships, the directional shield,\nshield armour) as a see-through glow in their own colour. Off: shields are hidden.")
	on := viewportSeeThrough
	if imgui.Checkbox("See-through glass", &on) {
		SetViewportSeeThrough(on)
		if OnViewportSeeThroughChanged != nil {
			OnViewportSeeThroughChanged(on)
		}
	}
	imgui.SetItemTooltip("Draw glass, windows and visors see-through, after everything else.\nOff: glass draws solid and the hidden \"transparent\" parts stay hidden.")
	if !on {
		return
	}
	imgui.Indent()
	changed := false
	fx := viewportSeeThroughFX
	if imgui.Checkbox("Effects too (water, smoke, glow)", &fx) {
		SetViewportSeeThroughEffects(fx)
		changed = true
	}
	imgui.SetItemTooltip("Also blend translucent effect materials (water, smoke, liquids) and\nadd glowing ones (additive, hologram) on top instead of drawing them solid.")
	pct := int32(viewportGlassOpacity*100 + 0.5)
	imgui.SetNextItemWidth(160)
	if imgui.SliderIntV("Glass opacity", &pct, 5, 95, "%d%%", 0) {
		SetViewportGlassOpacity(float32(pct) / 100)
	}
	if imgui.IsItemDeactivatedAfterEdit() {
		changed = true
	}
	imgui.Unindent()
	if changed && OnViewportSeeThroughSettingsChanged != nil {
		OnViewportSeeThroughSettingsChanged(viewportSeeThroughFX, viewportGlassOpacity)
	}
}
