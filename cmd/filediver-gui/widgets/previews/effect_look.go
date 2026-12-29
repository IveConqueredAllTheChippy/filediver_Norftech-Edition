// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package previews

import (
	"bytes"
	"errors"
	"fmt"
	"path"
	"strings"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/xypwn/filediver/cmd/filediver-gui/widgets/previews/common"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/unit/material"
)

// Looks of Helldivers 2's effect materials (FORK.md 181). The game has over a hundred base
// shaders for effects; each belongs to one of the few families below. The families and their
// formulas are our own, made to fit the names and values of the materials' settings, so the
// result is close to the game but not the same.

type effectKind int32

// The numbers are used in shaders/effect.frag.
const (
	effectGlow            effectKind = iota // a dot of light, no texture
	effectSmoke                             // lit flipbook over the particle's life, may glow from inside
	effectFire                              // heat flipbook coloured by a ramp
	effectPacked                            // lit; normal and opacity in one texture
	effectLit                               // lit, see-through colour texture
	effectUnlit                             // glowing colour texture
	effectSolid                             // lit, with hard edges
	effectEnergy                            // moving noise: arcs, beams, shields, thrusters
	effectDecal                             // paints the ground
	effectDistortion                        // bends the picture behind it
	effectVertexAnimation                   // solid shapes whose movement is in a texture
)

func (k effectKind) String() string {
	return [...]string{"glow", "smoke", "fire", "liquid", "lit sprite", "glowing sprite", "solid", "energy", "decal", "heat haze", "animated model"}[k]
}

type effectLook struct {
	kind      effectKind
	base      string // last part of the base shader's name
	additive  bool
	opaque    bool // writes depth
	animated  bool // the tile follows the particle's life instead of being picked at random
	looping   bool // the tile follows time
	atlas     mgl32.Vec2
	pivot     mgl32.Vec2 // from the texture's top left
	size      mgl32.Vec2
	textures  [4]stingray.Hash // what each is depends on kind
	colorMaps [4]bool          // stored as display colours
	values    map[string][4]float32
}

// effectSettings reads a material's settings by name. The first name that exists wins.
type effectSettings struct{ mat *material.Material }

func (s effectSettings) get(names ...string) []float32 {
	for _, n := range names {
		if v := s.mat.Settings[stingray.Sum(n).Thin()]; len(v) > 0 {
			return v
		}
	}
	return nil
}

func (s effectSettings) float(def float32, names ...string) float32 {
	if v := s.get(names...); v != nil {
		return v[0]
	}
	return def
}

func (s effectSettings) on(names ...string) bool { return s.float(0, names...) != 0 }

func (s effectSettings) vec2(def mgl32.Vec2, names ...string) mgl32.Vec2 {
	switch v := s.get(names...); len(v) {
	case 0:
		return def
	case 1:
		return mgl32.Vec2{v[0], v[0]}
	default:
		return mgl32.Vec2{v[0], v[1]}
	}
}

func (s effectSettings) vec4(def mgl32.Vec4, names ...string) [4]float32 {
	copy(def[:], s.get(names...))
	return def
}

func (s effectSettings) texture(names ...string) stingray.Hash {
	for _, n := range names {
		if h := s.mat.Textures[stingray.Sum(n).Thin()]; h.Value != 0 {
			return h
		}
	}
	return stingray.Hash{}
}

var white4 = mgl32.Vec4{1, 1, 1, 1}

// newEffectLook picks the look of a material from its base shader's name and settings.
func newEffectLook(mat *material.Material, baseName string) *effectLook {
	s := effectSettings{mat}
	base := path.Base(baseName)
	l := &effectLook{
		base:  base,
		atlas: s.vec2(mgl32.Vec2{1, 1}, "rows_and_columns", "columns_and_rows", "rows_columns", "frames", "Frames"),
		pivot: s.vec2(mgl32.Vec2{0.5, 0.5}, "pivot_point", "pivot_point_9e765de0", "pivot"),
		size:  s.vec2(mgl32.Vec2{1, 1}, "global_size_mult"),
	}
	if c := s.get("flipbook_columns"); c != nil {
		l.atlas = mgl32.Vec2{c[0], s.float(1, "flipbook_rows")}
	} else if s.get("rows_columns") != nil || strings.HasPrefix(base, "master_liquid") {
		l.atlas[0], l.atlas[1] = l.atlas[1], l.atlas[0] // rows first; rows_and_columns has them last
	}
	for i := range l.atlas {
		l.atlas[i] = max(1, float32(int(l.atlas[i]+0.5)))
	}
	l.values = map[string][4]float32{
		"alphaCurve": {s.float(1, "alpha_exp", "opacity_exp"), s.float(1, "alpha_mult", "opacity_mult"), 0, 0},
		"lifeCurve":  {s.float(1, "lifetime_exponent", "lifetime_exp"), 0, 0, 0},
		"softness":   {max(s.float(0.25, "depth_distance_fade", "depth_fade_distance", "depth_fade_dist", "depth_dist", "depthfade"), 0.02), 0, 0, 0},
	}
	has := func(parts ...string) bool {
		for _, p := range parts {
			if strings.Contains(base, p) {
				return true
			}
		}
		return false
	}
	switch {
	case strings.HasPrefix(base, "distortion"):
		l.kind = effectDistortion
		l.textures[0] = s.texture("texture_map")
		l.values["strength"] = [4]float32{s.float(0.2, "distortion_strength")}
	case has("glow_procedural"):
		l.kind, l.additive = effectGlow, true
		l.values["glow"] = [4]float32{s.float(5, "glow_falloff"), s.float(1, "core_exp"), s.float(0, "core_mult"), s.float(0, "inner_mask") * s.float(0, "inner_radius")}
		l.values["emission"] = [4]float32{s.float(1, "emissive"), 1, 0, 0}
		l.values["tint"] = white4
	case has("smoke_frameblend", "explosion_frameblend"):
		l.kind, l.animated = effectSmoke, true
		l.textures = [4]stingray.Hash{s.texture("texture_rgba_map"), s.texture("texture_grayscale_map"), s.texture("lut_emissive")}
		l.colorMaps[2] = true
		l.values["smokeColor"] = s.vec4(white4, "smoke_color")
		l.values["smokeColor2"] = s.vec4(white4, "smoke_color_secondary")
		l.values["smokeColor2"] = withW(l.values["smokeColor2"], s.float(0, "use_two_colors"))
		l.values["scatter"] = withW(s.vec4(mgl32.Vec4{}, "sss_color"), s.float(0, "sss_intensity"))
		l.values["normals"] = [4]float32{s.float(1, "normal_strength"), s.float(0.5, "ao_lowest_value"), 0, 0}
		l.values["useParticleColor"] = [4]float32{s.float(0, "use_particle_color")}
		l.values["tint"] = s.vec4(white4, "color_tint")
		l.values["emission"] = [4]float32{s.float(0, "emissive_mult"), s.float(1, "emissive_exp"), s.float(1, "lut_exp"), s.float(0, "emissiveness_base")}
	case base == "master_fire" || base == "fire_trails":
		l.kind, l.additive, l.animated = effectFire, true, true
		l.textures = [4]stingray.Hash{{}, s.texture("texture_grayscale_map", "tex_mask", "base_color"), s.texture("lut_emissive")}
		l.colorMaps[2] = true
		l.values["tint"] = s.vec4(white4, "color_tint")
		l.values["emission"] = [4]float32{s.float(1, "emissive_mult"), s.float(1, "emissive_exp"), s.float(1, "lut_exp"), 0}
	case has("master_liquid_atlas", "packed_data", "erode_packed", "liquid_cutfade", "scrolling_smoke_card", "master_lit_scrolling", "acid_puke") &&
		s.texture("texture_data", "texture_pack", "smoke_pack", "data_tex") != (stingray.Hash{}):
		l.kind = effectPacked
		l.animated = s.on("animated", "play_flipbook")
		l.opaque = has("opaque")
		l.textures[0] = s.texture("texture_data", "texture_pack", "smoke_pack", "data_tex")
		l.values["channel"] = [4]float32{0, 0, 1, 0}
		if v := s.get("b_is_alpha"); v != nil && v[0] == 0 {
			l.values["channel"] = [4]float32{0, 0, 0, 1} // blue is the brightness instead
		}
		l.values["normals"] = [4]float32{s.float(1, "normal_strength", "nrm_str"), 1, 0, 0}
		l.values["tint"] = s.vec4(white4, "smoke_color", "Tint", "color", "tint")
		l.values["erosion"] = [4]float32{s.float(0, "alpha_erode", "subtract_alpha"), max(s.float(0.35, "erosion_softness", "erode_softness"), 0.02), 0, 0}
		l.values["shine"] = [4]float32{s.float(0.3, "spec_intensity", "specular", "specular_val"), s.float(0.5, "roughness", "roughness_val"), 0, 0}
		l.values["emission"] = [4]float32{s.float(0, "emissive_boost", "emissiveness", "emissive_intensity"), 1, 0, 0}
	case has("master_mesh_vertex_animation"):
		l.kind, l.opaque = effectVertexAnimation, true
		l.textures = [4]stingray.Hash{s.texture("texture_map"), s.texture("vertex_normal_map")}
		l.values["boundsMin"] = withW(s.vec4(mgl32.Vec4{}, "bounding_min"), s.float(1, "num_frames"))
		l.values["boundsMax"] = s.vec4(mgl32.Vec4{}, "bounding_max")
		l.values["tint"] = s.vec4(white4, "color_base")
		l.values["rim"] = withW(s.vec4(white4, "color_rim"), s.float(1, "rim_power"))
		l.values["shine"] = [4]float32{s.float(0.3, "specular_base"), s.float(0.3, "roughness_base"), 0, 0}
		l.values["emission"] = [4]float32{s.float(0, "emissive_boost"), 1, 0, 0}
	case has("decal"):
		l.kind = effectDecal
		l.textures = [4]stingray.Hash{s.texture("color_map", "base_color", "albedo", "texture_map"), s.texture("normal", "normal_map"), s.texture("erode_map")}
		l.colorMaps[0] = true
		l.values["tint"] = s.vec4(white4, "base_color", "color_tint")
		l.values["erosion"] = [4]float32{1, max(s.float(0.2, "erode_softness"), 0.02), s.float(1, "erode_mult"), 0}
		l.values["normals"] = [4]float32{s.float(1, "nrm_str"), 1, 0, 0}
		l.values["shine"] = [4]float32{s.float(0, "specular"), s.float(0.8, "roughness"), 0, 0}
		l.values["emission"] = withW(s.vec4(mgl32.Vec4{}, "emissive_tint"), s.float(0, "emissive_intensity"))
	case has("gbuffer_solid") || strings.HasPrefix(base, "mesh_particle") && !has("transparent") || strings.Contains(baseName, "art_shared/"):
		l.setSolid(s)
	case has("translucent_lit", "scrolling_cloud", "liquid", "lit_flipbook") && s.texture("base_color") != (stingray.Hash{}):
		l.kind = effectLit
		l.animated = has("flipbook")
		l.textures = [4]stingray.Hash{s.texture("base_color"), s.texture("normal", "normal_map")}
		l.colorMaps[0] = true
		l.values["tint"] = white4
		l.values["grey"] = [4]float32{s.float(0, "texture_is_grayscale", "base_is_data")}
		l.values["erosion"] = [4]float32{s.float(0, "subtract_alpha")}
		l.values["normals"] = [4]float32{s.float(1, "normal_strength"), 1, 0, 0}
		l.values["emission"] = [4]float32{s.float(0, "emissive_intensity", "emissive", "intensity"), 1, 0, 0}
		if has("translucent_lit_flipbook") {
			l.values["emission"] = [4]float32{}
		}
	case s.texture("base_color") != (stingray.Hash{}):
		l.kind = effectUnlit
		l.additive = !has("translucent", "premultiplied")
		l.looping = s.on("Animated", "looping_animation")
		l.animated = has("flipbook") && s.on("Animated") && !l.looping
		l.textures = [4]stingray.Hash{s.texture("base_color"), {}, s.texture("color_lut", "gradient_map")}
		if !s.on("use_lut_color", "use_lut") {
			l.textures[2] = stingray.Hash{}
		}
		l.colorMaps[0], l.colorMaps[2] = true, true
		l.values["tint"] = white4
		l.values["grey"] = [4]float32{s.float(0, "texture_is_grayscale")}
		l.values["erosion"] = [4]float32{s.float(0, "subtract_alpha")}
		l.values["channel"] = s.vec4(mgl32.Vec4{}, "greyscale_channel")
		l.values["emission"] = [4]float32{s.float(1, "emissive_intensity", "intensity"), 1, s.float(1, "lut_exp"), 0}
		if base == "beam" {
			l.setNoise("noise1", mgl32.Vec4{1, 1, 0, 0}, s, "uv_multiplier", "panning_speed")
			l.values["scroll"] = [4]float32{1}
		}
	case base == "tracer" || base == "tracer_unlit":
		l.kind, l.additive = effectUnlit, true
		l.textures[0] = s.firstTexture("texture_map_39265ef9", "texture_map")
		l.values["tint"] = white4
		l.values["grey"] = [4]float32{1}
		l.values["channel"] = [4]float32{1, 0, 0, 0}
		l.values["emission"] = [4]float32{s.float(1, "emissive_intensity"), 1, 1, 0}
	default:
		l.setEnergy(s, has)
	}
	return l
}

func withW(v [4]float32, w float32) [4]float32 {
	v[3] = w
	return v
}

// firstTexture falls back to any texture of the material (the one with the lowest slot
// number, so that it is always the same).
func (s effectSettings) firstTexture(names ...string) stingray.Hash {
	if h := s.texture(names...); h.Value != 0 {
		return h
	}
	var best stingray.ThinHash
	var h stingray.Hash
	for slot, tex := range s.mat.Textures {
		if tex.Value != 0 && (h.Value == 0 || slot.Value < best.Value) {
			best, h = slot, tex
		}
	}
	return h
}

func (l *effectLook) setSolid(s effectSettings) {
	l.kind, l.opaque = effectSolid, true
	l.textures = [4]stingray.Hash{
		s.texture("base_color", "albedo", "albedo_emissive", "base_color_metal_map", "tex0", "base_data", "color_roughness", "diffuse_map", "triplanar_detail_albedo", "texture_map"),
		s.texture("normal_map", "normal", "nar", "normal_xy_ao_rough_map", "tex1", "base_normal_ao_dirt"),
	}
	l.colorMaps[0] = true
	if len(s.get("normal_map")) > 0 || s.get("use_normal") != nil && !s.on("use_normal") {
		l.textures[1] = stingray.Hash{}
	}
	cutoff := s.float(0.33, "cutoff", "opacity_threshold", "alpha_cutoff")
	if s.texture("base_color_metal_map", "albedo_emissive", "color_roughness").Value != 0 {
		cutoff = -1 // the opacity channel holds something else
	}
	l.values["tint"] = s.vec4(white4, "color_tint")
	l.values["cutoff"] = [4]float32{cutoff, s.float(0, "cutoff_over_life"), s.float(0, "cutoff_start"), s.float(1, "cutoff_end")}
	l.values["burn"] = withW(s.vec4(mgl32.Vec4{}, "burn_color"), s.float(0, "add_burning")*s.float(0, "burn_intensity"))
	l.values["normals"] = [4]float32{s.float(1, "normal_intensity", "normal_strength"), 1, 0, 0}
	l.values["shine"] = [4]float32{s.float(0.2, "spec", "specular"), s.float(0.7, "roughness"), 0, 0}
	l.values["emission"] = [4]float32{0, 1, 0, 0}
	if s.on("ignore_textures") {
		l.textures = [4]stingray.Hash{}
	}
	if s.texture("albedo_emissive").Value != 0 {
		l.values["emission"] = [4]float32{s.float(0, "emissive_intensity"), 1, 1, 0}
	} else if v := s.float(0, "emissive", "emissive_intensity"); v > 0 {
		l.values["emission"] = [4]float32{v, 1, 0, 0}
	}
}

// setNoise fills in how a noise texture is laid out: tiles, and the tiles it moves per second.
func (l *effectLook) setNoise(name string, def mgl32.Vec4, s effectSettings, tile, speed string) {
	t, v := s.vec2(def.Vec2(), tile), s.vec2(mgl32.Vec2{def[2], def[3]}, speed)
	l.values[name] = [4]float32{t[0], t[1], v[0], v[1]}
}

// setEnergy covers every shader that moves noise over a sprite or model: arcs, beams,
// shields, thrusters, and what isn't known by name.
func (l *effectLook) setEnergy(s effectSettings, has func(...string) bool) {
	l.kind, l.additive = effectEnergy, !has("translucent", "transparent_lit")
	noise := func(slot int, name string, textures, tiles, speeds, channels, exps, intensities []string) {
		l.textures[slot] = s.texture(textures...)
		t, v := s.vec2(mgl32.Vec2{1, 1}, tiles...), s.vec2(mgl32.Vec2{}, speeds...)
		l.values[name] = [4]float32{t[0], t[1], v[0], v[1]}
		c := s.vec4(mgl32.Vec4{}, channels...)
		if c == ([4]float32{}) {
			c = [4]float32{1, 0, 0, 0}
		}
		l.values[name+"Channel"] = c
		l.values[name+"Curve"] = [4]float32{max(s.float(1, exps...), 0.05), s.float(1, intensities...), 0, 0}
	}
	noise(0, "noise1",
		[]string{"tex", "tex_01", "noise_01", "noise_pack_01", "texture_map_01", "texture_map_f11a51e5", "emissive_pack", "noise_tex", "noise_map_01", "detail_tex", "smoke_pack", "texture_map"},
		[]string{"energy_tile", "tex_01_tile", "noise_01_tile", "base_tiling", "tiling_01", "tex_tile", "noise_tile", "detail_tile", "tiling"},
		[]string{"energy_speed", "tex_01_speed", "noise_01_speed", "base_panning", "pan_speed", "tex_speed", "noise_speed", "detail_speed"},
		[]string{"tex_01_channel", "noise_01_channel", "channel_picker", "detail_channel", "channel_select"},
		[]string{"tex_01_exp", "noise_01_exp_max", "energy_exp_min"},
		[]string{"tex_01_intensity"})
	noise(1, "noise2",
		[]string{"tex_02", "noise_02", "noise_pack_02", "noise_tex", "noise_map_02", "erode_tex"},
		[]string{"tex_02_tile", "noise_02_tile", "noise_tile", "erode_tile"},
		[]string{"tex_02_speed", "noise_02_speed", "noise_speed"},
		[]string{"tex_02_channel", "noise_02_channel", "noise_channel", "erode_channel"},
		[]string{"tex_02_exp", "noise_exp"},
		[]string{"tex_02_intensity"})
	if l.textures[1] == l.textures[0] {
		l.textures[1] = stingray.Hash{}
	}
	// what bends the noise
	l.textures[2] = s.texture("dist_tex", "distortion_tex", "distortion_text")
	t, v := s.vec2(mgl32.Vec2{1, 1}, "dist_tile", "dist_tex_tile"), s.vec2(mgl32.Vec2{}, "distortion_u_speed", "dist_speed", "dist_tex_speed")
	l.values["bend"] = [4]float32{t[0], t[1], v[0], v[1]}
	d := s.vec2(mgl32.Vec2{}, "distortion_str", "distortion")
	l.values["bendAmount"] = [4]float32{d[0], d[1], 0, 0}
	// where there is any
	l.textures[3] = s.texture("mask_atlas_tex", "mask_tex")
	if s.get("use_mask_tex") != nil && !s.on("use_mask_tex") {
		l.textures[3] = stingray.Hash{}
	}
	l.values["maskChannel"] = s.vec4(mgl32.Vec4{1, 0, 0, 0}, "mask_channel")
	mask := [4]float32{0, 1, 1, 0} // round mask, radius, falloff, inner radius
	switch {
	case s.get("use_procedural_mask") != nil:
		mask = [4]float32{s.float(0, "use_procedural_mask"), s.float(1, "mask_radius"), s.float(1, "mask_falloff"), 0}
	case s.get("round_mask") != nil:
		mask = [4]float32{s.float(0, "round_mask"), 1, s.float(1, "round_mask_falloff"), 0}
	case s.get("glow_falloff") != nil:
		mask = [4]float32{1, 1, s.float(1, "glow_falloff"), s.float(0, "inner_mask_amount") * s.float(0, "inner_radius")}
	case s.get("mask_falloff") != nil:
		mask = [4]float32{1, 1, s.float(1, "mask_falloff"), 0}
	}
	l.values["mask"] = mask
	core := [4]float32{0, 1, 1, 0} // on, thinness, exponent, fades at the ends
	switch {
	case s.get("base_thinness", "beam_core_thinness") != nil:
		core = [4]float32{1, s.float(10, "base_thinness", "beam_core_thinness"), s.float(1, "core_exp"), max(s.float(0, "fade_ends"), s.float(0, "pinch_ends"))}
	case has("thruster"):
		core = [4]float32{2, 1, max(s.float(1, "gradient_subtract_exp")/4, 0.3), 0}
	case has("ribbon", "trail", "streak"):
		core = [4]float32{1, 2, 1, 0}
	}
	l.values["core"] = core
	tint := s.vec4(white4, "tint_01", "tint", "color_main", "color_tint", "color", "color_01", "base_color", "inner_glow_color", "gradient_color_01")
	l.values["tint"] = withW(tint, 1)
	l.values["tint2"] = withW(s.vec4(tint, "tint_02", "color_02", "color_outer", "end_color", "gradient_color_02"), 1)
	if s.get("color_over_life") != nil && !s.on("color_over_life") {
		l.values["tint2"] = l.values["tint"]
	}
	if !s.on("particle_color", "use_particle_color") && has("stun_energy", "tesla_beam") {
		l.values["plainColor"] = [4]float32{1} // the particle's colour holds other data
	}
	l.values["emission"] = [4]float32{s.float(20, "emissive_intensity", "intensity", "color_intensity", "emissive_mult", "glow_intensity", "inner_glow_intensity", "color_mult", "emissive"), 1, 1, 0}
	l.values["alphaCurve"] = [4]float32{1, max(s.float(1, "alpha_mult"), 0.05), 0, 0}
}

// loadEffectLook reads the material that a part of an effect is drawn with.
func loadEffectLook(id stingray.Hash, getResource common.GetResourceFunc, lookupHash func(stingray.Hash) string) (*effectLook, error) {
	b, ok, err := getResource(stingray.NewFileID(id, stingray.Sum("material")), stingray.DataMain)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, errors.New("its material is missing")
	}
	mat, err := material.LoadMain(bytes.NewReader(b))
	if err != nil {
		return nil, fmt.Errorf("its material: %w", err)
	}
	base := mat.BaseMaterial
	if base.Value == 0 {
		base = id // it is a base shader itself
	}
	l := newEffectLook(mat, lookupHash(base))
	if strings.HasSuffix(l.base, "_screen") {
		return l, errors.New("it sticks to the player's view")
	}
	return l, nil
}
