// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package materials

import (
	"slices"
	"strings"
	"time"

	"github.com/go-gl/gl/v4.3-core/gl"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/unit/material"
)

// Surfaces, glass, lenses and effect sprites (FORK.md 163): the families that drew with the
// plain fallback (white, grey or a flat picture). SurfaceRecipeOf turns a material's textures and
// settings into one SurfaceRecipe; one shader (shaders/surface.frag) draws them all. The rules
// follow what the game's shaders compute (read with the exporter of FORK.md 160 and written
// anew here). What needs the running game is left out: distance and depth fades, particle age and
// colour, terrain colour, weather.
//
// Whether a surface is solid, see-through or added light comes from the base shader's own render
// states (material.Look), not from its name.

type SurfaceMode int32

// keep in step with shaders/surface.frag
const (
	SurfaceTexture SurfaceMode = iota
	SurfaceColour
	SurfaceGlass
	SurfaceConcrete
	SurfaceGlow
	SurfaceLens
	SurfaceLut
	SurfaceEye
	SurfaceRim
	SurfaceKit
)

func (m SurfaceMode) String() string {
	names := [...]string{"texture", "colour", "glass", "concrete", "glow", "lens", "colour strip", "eye", "rim glow", "building kit"}
	if m >= 0 && int(m) < len(names) {
		return names[m]
	}
	return "?"
}

// Where a surface's opacity comes from.
const (
	surfaceAlphaNone int32 = iota
	surfaceAlphaPicture
	surfaceAlphaGrey
	surfaceAlphaData
)

// How a surface is put on the picture.
const (
	SurfaceSolid int32 = iota
	SurfaceSeeThrough
	SurfaceAdded
)

// What a colour picture gives.
const (
	surfaceRGB int32 = iota
	surfaceGrey
	surfaceTintOnly // shape and opacity only, the colour is the tint
)

const (
	surfaceNormalNone int32 = iota
	surfaceNormalXY
	surfaceNormalXYZ
)

// SurfaceRecipe is what the surface shader needs to know about one material.
type SurfaceRecipe struct {
	Mode SurfaceMode
	// slots of the material that feed the shader's four pictures, "" for none
	Color, Data, Normal, Emissive string
	Layers                        string // picture with several layers

	NormalKind, DataKind int32
	Unlit, Display       bool
	Grey                 int32 // surfaceRGB, surfaceGrey or surfaceTintOnly
	EmissiveMap          bool
	OneSided             bool
	Channel              [4]float32
	AlphaFrom            int32
	AlphaExp             float32
	Tint, Edge           [4]float32
	Light                [3]float32
	Rough                [4]float32
	Params, Params2      [4]float32
	Tile, Scroll         [2]float32
	Flipbook             [4]float32
	Blend                int32
}

// surfaceSettings reads a material's settings by name.
type surfaceSettings struct{ mat *material.Material }

func (s surfaceSettings) vec(n int, names ...string) []float32 {
	for _, name := range names {
		if v, ok := s.mat.Settings[stingray.Sum(name).Thin()]; ok && len(v) >= n {
			return v
		}
	}
	return nil
}

func (s surfaceSettings) num(def float32, names ...string) float32 {
	if v := s.vec(1, names...); v != nil {
		return v[0]
	}
	return def
}

func (s surfaceSettings) rgb(def [3]float32, names ...string) [3]float32 {
	if v := s.vec(3, names...); v != nil {
		return [3]float32{max(v[0], 0), max(v[1], 0), max(v[2], 0)}
	}
	return def
}

func (s surfaceSettings) pair(def [2]float32, names ...string) [2]float32 {
	if v := s.vec(2, names...); v != nil {
		return [2]float32{v[0], v[1]}
	}
	return def
}

func (s surfaceSettings) has(slots ...string) bool {
	for _, slot := range slots {
		if _, ok := s.mat.Textures[stingray.Sum(slot).Thin()]; !ok {
			return false
		}
	}
	return true
}

func (s surfaceSettings) first(slots ...string) string {
	for _, slot := range slots {
		if s.has(slot) {
			return slot
		}
	}
	return ""
}

func rgba(c [3]float32, a float32) [4]float32 { return [4]float32{c[0], c[1], c[2], a} }

func scale3(c [3]float32, k float32) [3]float32 { return [3]float32{c[0] * k, c[1] * k, c[2] * k} }

var white3 = [3]float32{1, 1, 1}

// surfaceBlend translates a look. Terrain is blended into the ground by the game; on its own it
// is a solid surface.
func surfaceBlend(look material.Look, known bool, mat *material.Material) int32 {
	if s := (surfaceSettings{mat}); !known || s.has("albedo_blend_tex") {
		return SurfaceSolid
	}
	switch look.Blend {
	case material.BlendOpaque, material.BlendMultiply:
		return SurfaceSolid
	case material.BlendAdditive:
		return SurfaceAdded
	}
	return SurfaceSeeThrough
}

var (
	surfaceColourNames = []string{"tint", "color_tint", "color", "colour", "base_color", "particle_color", "smoke_color", "color_main", "beam_color", "glow_color", "tint_color", "color_base", "Tint"}
	surfaceLightNames  = []string{"emissive_color", "emissive", "emissivebasecolor", "glow_color"}
	surfaceScrollNames = []string{"panning_speed", "pan_speed", "scroll_speed", "base_panning", "texture_panning_speed", "uv_speed", "panning", "tex_speed"}
)

// surfaceSolidSlots are the colour pictures of solid props and debris the packed families leave out.
var surfaceSolidSlots = []string{"base_color_metal_map", "base_color_emissive_map", "albedo_emissive", "base_color", "albedo", "Albedo", "albedo_flag"}

// SurfaceRecipeOf works out how to draw a material; look is its base shader's (known false: not
// available). ok is false when the surface shader has nothing better to offer than the plain
// fallback.
func SurfaceRecipeOf(mat *material.Material, look material.Look, known bool, lookupThin func(stingray.ThinHash) string) (r SurfaceRecipe, ok bool) {
	if mat == nil {
		return r, false
	}
	s := surfaceSettings{mat}
	r = SurfaceRecipe{
		Channel: [4]float32{1, 0, 0, 0}, AlphaExp: 1, Tint: [4]float32{1, 1, 1, 1},
		Rough: [4]float32{0.6, 0, 0.6, 0}, Tile: [2]float32{1, 1}, Flipbook: [4]float32{1, 1, 0, 0},
		Blend: surfaceBlend(look, known, mat), OneSided: known && !look.TwoSided,
	}
	r.Rough[0] = s.num(0.6, "roughness", "roughness_base", "roughness_val")
	r.Rough[1] = s.num(0, "metallic", "metalness", "Metallic", "metalic")
	r.Light = scale3(s.rgb([3]float32{}, surfaceLightNames...), s.num(1, "emissive_intensity", "emissive_power"))
	if s.has("concrete_sampler") {
		// grey concrete: two colours by the grain, worn edges, laid out by the trim map
		r.Mode = SurfaceConcrete
		r.Data, r.Normal = "concrete_sampler", s.first("texture_map_319d3bb5", "nac")
		r.Tint = rgba(s.rgb(white3, "concrete_basecolor"), 1)
		r.Edge = rgba(s.rgb([3]float32{0.2, 0.2, 0.2}, "concrete_secondarycolor"), 1)
		r.Params2 = rgba(s.rgb([3]float32{0.4, 0.4, 0.4}, "curvature_color_01"), 1)
		r.Params[0] = r.Rough[0]
		// the game tiles by metres; a trim sheet's own layout is a few metres across
		t := max(s.num(0.25, "concrete_tiling")*8, 1)
		r.Tile, r.Light, r.Blend = [2]float32{t, t}, s.rgb([3]float32{}, "color"), SurfaceSolid
		return r, true
	}
	if s.has("pattern_data", "surface_data_array") && s.vec(3, "secondary_color") != nil {
		// building kits (platforms, walls): three colours by the height of a surface picture
		r.Mode, r.Blend = SurfaceKit, SurfaceSolid
		r.Data, r.Layers = "pattern_data", "surface_data_array"
		r.Tint = rgba(s.rgb(white3, "base_color"), 1)
		r.Edge = rgba(s.rgb(white3, "secondary_color"), 1)
		r.Params2 = rgba(s.rgb(white3, "tertiary_color"), 1)
		r.Params = [4]float32{s.num(1, "pattern_tiling"), s.num(1, "surface_tiling"), s.num(0, "material_surface"), s.num(0, "pattern_value_tint")}
		r.Rough = [4]float32{s.num(0.5, "base_roughness"), s.num(0, "roughness_pattern"), s.num(0, "roughness_surface"), 0}
		r.Light = [3]float32{}
		return r, true
	}
	if s.has("reticle_texture", "normals") {
		r.Mode = SurfaceLens
		r.Color, r.Normal, r.Emissive = "reticle_texture", "normals", s.first("lens_emissive_texture")
		r.Tint = rgba(s.rgb([3]float32{}, "lens_color"), 1)
		r.Edge = rgba(scale3(s.rgb(white3, "reticle_color"), s.num(1, "reticle_color_intensity")), 1)
		r.Light = scale3(s.rgb([3]float32{}, "lens_emissive_color"), s.num(1, "lens_emissive_intensity")*s.num(1, "lens_emissive_opacity"))
		size := s.pair([2]float32{0.2, 0.2}, "reticule_scale")
		r.Params = [4]float32{min(max(s.num(0.4, "lens_opacity_mul"), 0), 1), s.num(1, "reticle_opacity"), size[0], size[1]}
		r.Rough[0], r.Blend = 0.1, SurfaceSeeThrough
		if r.Emissive == "" {
			r.Light = [3]float32{}
		}
		return r, true
	}
	if s.has("eye_lut", "base") {
		r.Mode, r.Color, r.Data = SurfaceEye, "base", "eye_lut"
		r.Normal, r.NormalKind = s.first("normal"), surfaceNormalNone
		r.Params[0], r.Params[1] = s.num(1, "color_intensity"), s.num(0.5, "iris_color_picker")
		r.Rough[0] = 0.15
		return r, true
	}
	if s.has("grayscale", "Lut_Texture", "nar") {
		// skin and cloth of characters: a grey picture coloured by a strip
		r.Mode, r.Color, r.Emissive = SurfaceLut, "grayscale", "Lut_Texture"
		r.Data, r.DataKind = "nar", 1
		r.Params = [4]float32{1, 0.125}
		return r, true
	}
	if s.has("base_data") && s.vec(3, "albedo_color") != nil {
		r.Mode, r.Data = SurfaceColour, "base_data"
		r.Tint = rgba(s.rgb(white3, "albedo_color"), 1)
		r.Edge = rgba(s.rgb(white3, "albedo_color_curavture"), 1)
		r.Rough[2], r.Rough[3] = s.num(r.Rough[0], "roughness_curavture"), s.num(r.Rough[1], "metallic_curavture")
		r.Light = scale3(s.rgb([3]float32{}, "emissive_color"), s.num(0, "emissive_intensity"))
		return r, true
	}
	if s.has("normal_xy_roughness_opacity") || r.Blend == SurfaceSeeThrough && s.vec(1, "opacity_base", "glass_thickness", "opacity") != nil {
		r.Mode, r.Data = SurfaceGlass, s.first("normal_xy_roughness_opacity")
		r.Tint = rgba(s.rgb([3]float32{0.5, 0.5, 0.5}, "base_color", "glass_color"), 1)
		r.Edge = rgba(s.rgb([3]float32{}, "alpha_color"), 1)
		r.Params = [4]float32{min(max(s.num(0.2, "opacity_base", "opacity"), 0), 1), s.num(0, "alpha_color_weight"), s.num(0.1, "roughness_base", "roughness"), 0}
		if r.Data != "" {
			r.Params[3] = 1
		}
		r.Rough[0], r.Rough[1] = r.Params[2], 0
		if t := s.num(1, "texture_tile"); t > 0 {
			r.Tile = [2]float32{t, t}
		}
		r.Blend = SurfaceSeeThrough
		return r, true
	}
	if s.vec(1, "glow_falloff") != nil && len(mat.Textures) == 0 {
		r.Mode, r.Unlit = SurfaceGlow, true
		r.Tint = rgba(s.rgb(white3, surfaceColourNames...), 1)
		r.Params = [4]float32{s.num(2.5, "glow_falloff"), min(max(s.num(0, "inner_radius"), 0), 0.95)}
		r.Params2 = [4]float32{s.num(1, "width"), s.num(1, "height")}
		r.Light, r.Blend = [3]float32{}, SurfaceAdded
		return r, true
	}
	if s.has("albedo_blend_tex", "nar_tex") {
		// terrain pieces; the picture holds display values. The game lays it out by metres
		r.Color, r.Display = "albedo_blend_tex", true
		r.Data, r.DataKind = "nar_tex", 1
		r.Light = [3]float32{}
		return r, true
	}

	// Sprites and beams: anything the game blends, with its picture, tint, sheet and scrolling.
	if r.Blend != SurfaceSolid {
		holo := known && (look.Layer == hologramLayer || look.Layer == hologramGridLayer)
		return surfaceEffect(s, r, holo, lookupThin)
	}

	if s.has("data_map_fad03be1", "gas_giant_lookup") {
		r.Mode, r.Color, r.Emissive = SurfaceLut, "data_map_fad03be1", "gas_giant_lookup"
		r.Params, r.Rough[0] = [4]float32{1, 0.5}, 1
		return r, true
	}
	if slot := s.first(surfaceSolidSlots...); known && slot != "" && !s.has("eye_lut") {
		// a picture with full lighting; its opacity only where the game's shader cuts holes
		r.Color, r.Light = slot, [3]float32{}
		if n := s.first("normal", "normal_map"); n != "" {
			r.Normal, r.NormalKind = n, surfaceNormalXY
		}
		if s.has("nar") {
			r.Data, r.DataKind = "nar", 1
		}
		if look.Cutout && (slot == "base_color" || slot == "albedo") {
			r.AlphaFrom = surfaceAlphaPicture
		}
		if c := s.num(1, "flipbook_columns"); c >= 1 && c <= 64 {
			if n := s.num(1, "flipbook_rows"); n >= 1 && n <= 64 {
				r.Flipbook = [4]float32{c, n, 0, 0.4}
				if c*n > 1 && s.num(0, "Animated", "use_flipbook") > 0 {
					r.Flipbook[2] = 15
				}
			}
		}
		return r, true
	}

	// One colour, no picture.
	if c := s.vec(3, "base_color", "colour", "color", "albedo"); c != nil && (len(mat.Textures) <= 1 || s.has("pattern_data")) {
		r.Mode = SurfaceColour
		r.Tint = rgba([3]float32{max(c[0], 0), max(c[1], 0), max(c[2], 0)}, 1)
		if e := s.first("emissive_map", "emissivemask", "emissive_mask"); e != "" {
			r.Emissive, r.EmissiveMap = e, true
			if u, v := s.num(0, "scroll_speed_u"), s.num(0, "scroll_speed_v"); u != 0 || v != 0 {
				r.Scroll = [2]float32{u, v}
			}
		} else if len(mat.Textures) != 0 && !s.has("pattern_data") {
			return r, false
		}
		return r, true
	}
	return r, false
}

// surfaceEffect is the recipe for see-through and added materials without one of their own.
// holo: the game colours the ship's holograms by script and their files only say white, so
// those come out in hologram blue.
func surfaceEffect(s surfaceSettings, r SurfaceRecipe, holo bool, lookupThin func(stingray.ThinHash) string) (SurfaceRecipe, bool) {
	r.Unlit = r.Blend == SurfaceAdded
	tint := s.rgb(white3, surfaceColourNames...)
	if max(tint[0], tint[1], tint[2]) < 0.001 {
		tint = white3 // black: the game's code sets the colour
	}
	opacity := s.num(1, "alpha_mult", "alpha_multiplier", "opacity_mult", "global_opacity", "base_opacity", "opacity")
	r.Tint = rgba(tint, min(max(opacity, 0), 1))
	r.AlphaExp = min(max(s.num(1, "alpha_exp", "opacity_exp"), 0.05), 8)
	r.Scroll = s.pair([2]float32{}, surfaceScrollNames...)
	if t := s.pair([2]float32{1, 1}, "tiling", "uv_scale", "base_tiling"); t[0] != 0 && t[1] != 0 {
		r.Tile = t
	}
	r.Light = [3]float32{} // the tint holds the colour; light of its own would hide the picture
	if v := s.vec(2, "rows_and_columns", "rows_columns", "columns_and_rows"); v != nil {
		// all three count across first in the game's code
		r.Flipbook = [4]float32{v[0], v[1], 0, 0.4}
	} else if v := s.vec(2, "Frames", "frames"); v != nil {
		r.Flipbook = [4]float32{v[0], v[1], 0, 0.4}
	} else if c := s.num(1, "flipbook_columns"); c > 0 {
		r.Flipbook = [4]float32{c, s.num(1, "flipbook_rows"), 0, 0.4}
	}
	for i := range 2 {
		if f := r.Flipbook[i]; !(f >= 1 && f <= 64) {
			r.Flipbook = [4]float32{1, 1, 0, 0}
			break
		}
	}
	if r.Flipbook[0]*r.Flipbook[1] > 1 {
		r.Flipbook[2] = 15
		if f := s.num(0, "FPS", "fps", "flipbook_speed"); f > 0 {
			r.Flipbook[2] = min(f, 60)
		}
	}
	if c := s.vec(3, "channel_picker", "greyscale_channel", "channel_selection", "noise_01_channel"); c != nil {
		ch := [4]float32{c[0], c[1], c[2]}
		if len(c) > 3 {
			ch[3] = c[3]
		}
		if sum := ch[0] + ch[1] + ch[2] + ch[3]; sum > 0 {
			r.Channel = [4]float32{ch[0] / sum, ch[1] / sum, ch[2] / sum, ch[3] / sum}
		}
	}

	// grey picture coloured by a strip: fire, explosions
	if strip := s.first("lut_emissive", "color_lut", "gradient_map"); strip != "" {
		grey := s.first("texture_grayscale_map", "base_color")
		used := strip == "lut_emissive" || s.num(0, "use_lut_color", "use_lut") > 0
		if grey != "" && used {
			r.Mode, r.Color, r.Emissive, r.Unlit = SurfaceLut, grey, strip, true
			exp := s.num(1, "lut_exp")
			if !(exp > 0) {
				exp = 1
			}
			r.Params = [4]float32{min(exp, 8), 0.5}
			r.AlphaFrom = surfaceAlphaGrey
			return r, true
		}
	}
	ml := &MaterialManager{lookupThinHash: lookupThin}
	slot, _ := ml.pickFallbackAlbedo(s.mat, true)
	r.AlphaFrom = surfaceAlphaPicture
	if slot == "" {
		// only noises, masks and packed smoke: they give the shape, the tint gives the colour
		slot = surfaceMaskSlot(s.mat, lookupThin)
		r.Grey = surfaceTintOnly
		if slot != "texture_rgba_map" {
			r.AlphaFrom = surfaceAlphaGrey
		}
	} else if s.num(0, "texture_is_grayscale", "use_grayscale", "greyscale") > 0 {
		r.Grey, r.AlphaFrom = surfaceGrey, surfaceAlphaGrey
		if r.Blend == SurfaceSeeThrough {
			r.Grey = surfaceTintOnly
		}
	}
	if slot == "" {
		// no picture at all: the shape glows at its silhouette
		r.Mode, r.Unlit, r.Grey, r.AlphaFrom = SurfaceRim, true, surfaceRGB, surfaceAlphaNone
		if s.vec(3, surfaceColourNames...) == nil || holo && plainTint(r.Tint) {
			r.Tint = [4]float32{hologramBlue[0], hologramBlue[1], hologramBlue[2], r.Tint[3]}
		}
		r.Params = [4]float32{min(max(s.num(1.5, "power", "fresnel_exp", "fresnel"), 0.5), 5), 0.15}
		return r, true
	}
	if holo && r.Grey == surfaceTintOnly && plainTint(r.Tint) {
		r.Tint = [4]float32{hologramBlue[0], hologramBlue[1], hologramBlue[2], r.Tint[3]}
	}
	r.Color = slot
	if s.num(0, "no_alpha") > 0 {
		r.AlphaFrom = surfaceAlphaNone
	}
	if n := s.first("normal", "normal_map"); n != "" {
		r.Normal, r.NormalKind = n, surfaceNormalXY
	}
	return r, true
}

var (
	hologramLayer     = stingray.Sum("hologram").Thin()
	hologramGridLayer = stingray.Sum("hologram_grid").Thin()
	hologramBlue      = [3]float32{0.1, 0.51, 1}
)

// plainTint says whether a tint is just white or black.
func plainTint(t [4]float32) bool {
	return t[0] == t[1] && t[1] == t[2] && (t[0] == 0 || t[0] == 1)
}

// surfaceMaskSlot picks a noise or mask picture for effects without a colour picture.
func surfaceMaskSlot(mat *material.Material, lookupThin func(stingray.ThinHash) string) string {
	var names []string
	for h := range mat.Textures {
		if n := lookupThin(h); !strings.HasPrefix(n, "0x") {
			names = append(names, n)
		}
	}
	slices.Sort(names)
	for _, words := range [][]string{{"texture_rgba", "smoke_pack", "texture_data", "texture_pack", "pack_map"}, {"tex", "mask"}, {"noise", "erode", "flicker"}, {""}} {
		for _, n := range names {
			l := strings.ToLower(n)
			if strings.Contains(l, "normal") || strings.Contains(l, "dist") || strings.Contains(l, "motion") || strings.Contains(l, "lut") || strings.Contains(l, "sdf") {
				continue
			}
			for _, w := range words {
				if strings.Contains(l, w) {
					return n
				}
			}
		}
	}
	return ""
}

// HarnessNoSurface turns this family off (gridharness, before/after pictures).
var HarnessNoSurface bool

// SeeThroughPass is set while the viewport blends see-through surfaces; without it they draw solid.
var SeeThroughPass bool

// GlassOpacityScale is the viewer's glass opacity setting, 1 for the default.
var GlassOpacityScale float32 = 1

var surfaceClock = time.Now()

// surfaceSlots are the shader's pictures.
var surfaceSlots = []string{"ibl_brdf_lut", "surf_color", "surf_data", "surf_normal", "surf_emissive", "surf_layers"}

var surfaceShaderSources = []string{
	"shaders/object.vert",
	"shaders/object.geom",
	"shaders/surface.frag",
}

type SurfaceMaterial struct {
	*BaseMaterial
	recipe SurfaceRecipe
}

func NewSurfaceMaterial(id stingray.FileID, name string, shown bool) *SurfaceMaterial {
	return &SurfaceMaterial{
		BaseMaterial: &BaseMaterial{
			id:       id.Name,
			override: id,
			name:     name,
			shown:    shown,
		},
	}
}

// Recipe says how the material is drawn.
func (mat *SurfaceMaterial) Recipe() SurfaceRecipe { return mat.recipe }

func (mat *SurfaceMaterial) Generate() error {
	return mat.generate(surfaceShaderSources, 0, nil)
}

func (mat *SurfaceMaterial) Use() bool {
	if !mat.BaseMaterial.Use() {
		return false
	}
	// per material: the program is shared by all surface materials
	loc := func(name string) int32 {
		if l, ok := mat.uniforms.locations[name]; ok {
			return l
		}
		return -1
	}
	num := func(name string, v int32) { gl.Uniform1i(loc(name), v) }
	flag := func(name string, v bool) {
		if v {
			num(name, 1)
		} else {
			num(name, 0)
		}
	}
	vec4 := func(name string, v [4]float32) { gl.Uniform4f(loc(name), v[0], v[1], v[2], v[3]) }
	vec2 := func(name string, v [2]float32) { gl.Uniform2f(loc(name), v[0], v[1]) }
	r := &mat.recipe
	num("surfMode", int32(r.Mode))
	num("surfNormalKind", r.NormalKind)
	num("surfDataKind", r.DataKind)
	flag("surfUnlit", r.Unlit)
	flag("surfDisplayColour", r.Display)
	num("surfGrey", r.Grey)
	vec4("surfChannel", r.Channel)
	num("surfAlphaFrom", r.AlphaFrom)
	gl.Uniform1f(loc("surfAlphaExp"), r.AlphaExp)
	vec4("surfTint", r.Tint)
	vec4("surfEdge", r.Edge)
	gl.Uniform3f(loc("surfEmissive"), r.Light[0], r.Light[1], r.Light[2])
	flag("surfEmissiveMap", r.EmissiveMap)
	flag("surfOneSided", r.OneSided)
	vec4("surfRough", r.Rough)
	vec4("surfParams", r.Params)
	if r.Mode == SurfaceGlass || r.Mode == SurfaceLens {
		vec4("surfParams2", [4]float32{GlassOpacityScale})
	} else {
		vec4("surfParams2", r.Params2)
	}
	vec2("surfTile", r.Tile)
	vec2("surfScroll", r.Scroll)
	vec4("surfFlipbook", r.Flipbook)
	gl.Uniform1f(loc("time"), float32(time.Since(surfaceClock).Seconds()))
	if SeeThroughPass {
		num("surfBlend", r.Blend)
	} else {
		num("surfBlend", SurfaceSolid)
	}
	return true
}

var _ Material = &SurfaceMaterial{}

// surfaceRecipe is SurfaceRecipeOf with the base shader's look.
func (ml *MaterialManager) surfaceRecipe(mat *material.Material) (SurfaceRecipe, bool) {
	if mat == nil || HarnessNoSurface {
		return SurfaceRecipe{}, false
	}
	look, known := ml.BaseLook(mat.BaseMaterial)
	return SurfaceRecipeOf(mat, look, known, ml.lookupThinHash)
}

func (ml *MaterialManager) updateSurfaceMaterial(material *SurfaceMaterial, mat *material.Material, r SurfaceRecipe) {
	for i, slot := range []string{r.Color, r.Data, r.Normal, r.Emissive, r.Layers} {
		if slot != "" {
			mat.Textures[stingray.Sum(surfaceSlots[i+1]).Thin()] = mat.Textures[stingray.Sum(slot).Thin()]
		}
	}
	material.recipe = r
	ml.setupMaterialCommon(surfaceSlots, material, mat)
	ml.HandleGlobalBlocks(material.BaseMaterial)
}

type baseLook struct {
	look material.Look
	ok   bool
}

// BaseLook is how a base shader is drawn, from its render states (FORK.md 161); read once per
// base shader. ok is false when the file is missing or has no normal drawing pass.
func (ml *MaterialManager) BaseLook(base stingray.Hash) (material.Look, bool) {
	if base.Value == 0 || ml.getResource == nil {
		return material.Look{}, false
	}
	if l, ok := ml.baseLooks[base]; ok {
		return l.look, l.ok
	}
	var l baseLook
	if data, exists, err := ml.getResource(stingray.NewFileID(base, stingray.Sum("material")), stingray.DataGPU); err == nil && exists {
		if gpu, err := material.ParseGPU(data); err == nil {
			l.look, l.ok = gpu.Look()
		}
	}
	if ml.baseLooks == nil {
		ml.baseLooks = map[stingray.Hash]baseLook{}
	}
	ml.baseLooks[base] = l
	return l.look, l.ok
}
