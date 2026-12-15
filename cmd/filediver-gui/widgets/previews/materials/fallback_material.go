package materials

import (
	"math"
	"slices"
	"sort"
	"strings"

	"github.com/go-gl/gl/v4.3-core/gl"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/unit/material"
)

var fallbackShaderSources = []string{
	"shaders/object.vert",
	"shaders/object.geom",
	"shaders/object.frag",
}

type FallbackMaterial struct {
	*BaseMaterial
	// Per-material switches. All fallback materials share one shader program, so these are
	// set in Use (setting them once at load let the last loaded material decide for all:
	// a character's shadow material switched its skin's colour lookup off).
	reconstructNormalZ, ignoreAlbedoAlpha, useGrayscaleLut int32
}

func (mat *FallbackMaterial) Use() bool {
	if !mat.BaseMaterial.Use() {
		return false
	}
	gl.Uniform1i(mat.uniforms.locations["shouldReconstructNormalZ"], mat.reconstructNormalZ)
	gl.Uniform1i(mat.uniforms.locations["ignoreAlbedoAlpha"], mat.ignoreAlbedoAlpha)
	gl.Uniform1i(mat.uniforms.locations["useGrayscaleLut"], mat.useGrayscaleLut)
	return true
}

func NewFallbackMaterial(id stingray.FileID, name string, shown bool) *FallbackMaterial {
	return &FallbackMaterial{
		BaseMaterial: &BaseMaterial{
			id:       id.Name,
			override: id,
			name:     name,
			shown:    shown,
		},
	}
}

func (mat *FallbackMaterial) Generate() error {
	return mat.generate(
		fallbackShaderSources,
		0,
		append(baseUniforms, "texAlbedo", "texNormal", "shouldReconstructNormalZ", "ignoreAlbedoAlpha", "texLut", "useGrayscaleLut"),
	)
}

var _ Material = &FallbackMaterial{}

// Colour slots the fallback shader knows, best first. Materials whose shader we don't model
// (trim sheets, props, effects, UI) name their colour map in many ways; before
// base_color_metal_map, base_color, color_map and diffuse_map were known, those meshes drew
// in the plain white default colour.
var fallbackAlbedoSlots = []string{
	"color_roughness", "color_specular_b", "albedo_iridescence",
	"covering_albedo", "input_image", "albedo", "albedoopacity_01",
	"base_color_metal_map", "base_color", "basecolor", "color_map", "diffuse_map",
	"albedo_map", "albedo_texture", "albedo_tex", "albedo_blend_tex",
}

// fallbackAlbedoLastResort are colour slots tried only when no usual colour slot exists
// (FORK.md 95): materials with them drew plain white. Screens (emissive_map), eyes (base),
// planets and moons (basemap_lowlands, biome_a_*), and props/effects whose only picture is a
// generic texture_map or texture_map_<hash>.
var fallbackAlbedoLastResort = []string{"texture_map", "emissive_map", "basemap_lowlands", "base"}

// pickFallbackAlbedo picks the colour slot of a material for the fallback shader. The
// last-resort slots are tried only when lastResort is set (the material has no colour
// setting of its own, so it would otherwise draw white).
func (ml *MaterialManager) pickFallbackAlbedo(mat *material.Material, lastResort bool) (string, stingray.Hash) {
	slot, name := ml.pickFallbackSlot(mat, fallbackAlbedoSlots,
		[]string{"albedo", "base_color", "basecolor", "diffuse", "color_map"},
		[]string{"lut", "lookup", "mask", "tint", "detail"})
	if slot != "" || !lastResort {
		return slot, name
	}
	return ml.pickFallbackSlot(mat, fallbackAlbedoLastResort,
		[]string{"texture_map", "biome_a"},
		[]string{"lut", "lookup", "mask", "noise", "normal", "distortion", "offset"})
}

// Normal slots, best first.
var fallbackNormalSlots = []string{
	"normal_specular_ao",
	"normal", "normals", "tex_normals", "normal_map", "covering_normal", "nac", "base_data", "nar", "normal_ao_roughness", "normal_xy_ao_rough_map", "normal_xy_roughness_opacity",
	"nar_tex", "nar_map", "base_normal_ao_dirt", "base_normal_ao_subsurface", "normal_tex",
}

// Normal slots that hold a full XYZ normal (all others hold XY and Z is rebuilt).
var fallbackNormalXYZSlots = []string{"normal_specular_ao"}

// fallbackKeepsAlpha says whether a colour slot's alpha is opacity. In most colour maps the
// alpha holds something else (metalness, roughness, iridescence), and the fallback shader
// discards pixels with alpha < 0.5, which punched holes into those meshes.
func fallbackKeepsAlpha(slot string) bool {
	return strings.Contains(slot, "opacity") || strings.Contains(slot, "alpha") || slot == "diffuse_map"
}

// pickFallbackSlot returns the first slot of mat named in prefer, or failing that the
// first slot (in sorted order) whose name looks like one of the hints.
func (ml *MaterialManager) pickFallbackSlot(mat *material.Material, prefer []string, hints []string, avoid []string) (string, stingray.Hash) {
	if mat == nil {
		return "", stingray.Hash{}
	}
	for _, slot := range prefer {
		if name, ok := mat.Textures[stingray.Sum(slot).Thin()]; ok {
			return slot, name
		}
	}
	var slots []string
	bySlot := map[string]stingray.Hash{}
	for slotHash, name := range mat.Textures {
		slot := ml.lookupThinHash(slotHash)
		slots = append(slots, slot)
		bySlot[slot] = name
	}
	sort.Strings(slots)
	for _, slot := range slots {
		lower := strings.ToLower(slot)
		skip := false
		for _, a := range avoid {
			if strings.Contains(lower, a) {
				skip = true
			}
		}
		if skip {
			continue
		}
		for _, h := range hints {
			if strings.Contains(lower, h) {
				return slot, bySlot[slot]
			}
		}
	}
	return "", stingray.Hash{}
}

func (ml *MaterialManager) updateFallbackMaterial(material *FallbackMaterial, mat *material.Material) {
	// Character skin ("character_lut" shader): the colour is a 256-wide gradient (Lut_Texture,
	// one row per variation) looked up by a grayscale map.
	var lutName stingray.Hash
	useGrayscaleLut := false
	if mat != nil {
		_, okGray := mat.Textures[stingray.Sum("grayscale").Thin()]
		lut, okLut := mat.Textures[stingray.Sum("Lut_Texture").Thin()]
		if okGray && okLut {
			useGrayscaleLut = true
			lutName = lut
		}
	}
	// Untextured materials (base_placeholder, standard with use_color_map = 0) keep their
	// colour in the base_color setting.
	colorSetting, hasColorSetting := fallbackColorSetting(mat)

	albedoSlot, albedoName := ml.pickFallbackAlbedo(mat, !hasColorSetting)
	normalSlot, normalName := ml.pickFallbackSlot(mat, fallbackNormalSlots,
		[]string{"normal"},
		[]string{"lut", "lookup", "vertex_normal", "detail", "dirt"})

	if useGrayscaleLut {
		albedoSlot, albedoName = "grayscale", mat.Textures[stingray.Sum("grayscale").Thin()]
	} else if hasColorSetting && (albedoSlot == "" || fallbackColorMapOff(mat)) {
		albedoSlot, albedoName = "", stingray.Hash{}
	}

	var load []string
	if useGrayscaleLut {
		load = append(load, "Lut_Texture")
	}
	if albedoSlot != "" {
		load = append(load, albedoSlot)
	}
	if normalSlot != "" {
		load = append(load, normalSlot)
	}
	ml.loadMaterialTexturesAsync(mat, load)

	albedoRemoveAlpha := albedoSlot != "" && !fallbackKeepsAlpha(albedoSlot)
	reconstructNormalZ := normalSlot != "" && !slices.Contains(fallbackNormalXYZSlots, normalSlot)
	albedoTexture := Texture{
		id:           0,
		target:       gl.TEXTURE_2D,
		name:         albedoName,
		override:     stingray.NewFileID(albedoName, stingray.Sum("texture")),
		slot:         "texAlbedo",
		created:      false,
		loaded:       false,
		defaultColor: []byte{255, 255, 255, 255},
		filter:       gl.LINEAR,
	}
	if albedoSlot == "" && !hasColorSetting && ml.isHologramMaterial(material.id, mat) {
		// fork: hologram effect shaders have no colour map and drew plain white
		colorSetting, hasColorSetting = []byte{90, 190, 255, 255}, true
	}
	if albedoSlot == "" && hasColorSetting {
		albedoTexture.defaultColor = colorSetting
	}
	// Told to the shader instead of swizzling the texture data: the data is filled in by a
	// background loader, which overwrote a swizzle set here (a race).
	ignoreAlpha := int32(0)
	if albedoRemoveAlpha {
		ignoreAlpha = 1
	}
	material.ignoreAlbedoAlpha = ignoreAlpha
	material.textures = append(material.textures, albedoTexture)

	normalTexture := Texture{
		id:           0,
		target:       gl.TEXTURE_2D,
		name:         normalName,
		override:     stingray.NewFileID(normalName, stingray.Sum("texture")),
		slot:         "texNormal",
		created:      false,
		loaded:       false,
		defaultColor: []byte{128, 128, 255, 128},
		filter:       gl.LINEAR,
	}
	material.textures = append(material.textures, normalTexture)

	lutTexture := Texture{
		id:           0,
		target:       gl.TEXTURE_2D,
		name:         lutName,
		override:     stingray.NewFileID(lutName, stingray.Sum("texture")),
		slot:         "texLut",
		created:      false,
		loaded:       false,
		defaultColor: []byte{255, 255, 255, 255},
		filter:       gl.LINEAR,
	}
	material.textures = append(material.textures, lutTexture)
	grayLut := int32(0)
	if useGrayscaleLut {
		grayLut = 1
	}
	material.useGrayscaleLut = grayLut

	material.reconstructNormalZ = 0
	if reconstructNormalZ {
		material.reconstructNormalZ = 1
	}
	gl.ProgramUniform1i(material.program, material.uniforms.locations["hasVisibilityMasks"], 0)

	ml.HandleGlobalBlocks(material.BaseMaterial)
}

// fallbackColorSettings name the colour settings of untextured materials, best first (fork:
// concrete walls such as the big wall kit and the tutorial walls keep theirs in
// concrete_basecolor and drew plain white).
var fallbackColorSettings = []string{"base_color", "basecolor", "base_colour", "concrete_basecolor", "albedo_color", "diffuse_color"}

// fallbackColorSetting returns the material's colour setting as an sRGB texel.
func fallbackColorSetting(mat *material.Material) ([]byte, bool) {
	if mat == nil {
		return nil, false
	}
	var c []float32
	for _, name := range fallbackColorSettings {
		if v, ok := mat.Settings[stingray.Sum(name).Thin()]; ok && len(v) >= 3 {
			c = v
			break
		}
	}
	if c == nil {
		return nil, false
	}
	texel := []byte{0, 0, 0, 255}
	for i := 0; i < 3; i++ {
		v := float64(c[i])
		if v < 0 {
			v = 0
		}
		if v > 1 {
			v = 1
		}
		// the setting is linear; the fallback shader works on display (sRGB) values
		texel[i] = byte(math.Round(math.Pow(v, 1/2.2) * 255))
	}
	return texel, true
}

// fallbackColorMapOff reports a use_color_map setting of 0 (the colour map is a dummy).
func fallbackColorMapOff(mat *material.Material) bool {
	if mat == nil {
		return false
	}
	v, ok := mat.Settings[stingray.Sum("use_color_map").Thin()]
	return ok && len(v) > 0 && v[0] == 0
}

// isHologramMaterial says whether a material (or its base shader) is one of the hologram
// effect shaders (fork).
func (ml *MaterialManager) isHologramMaterial(id stingray.Hash, mat *material.Material) bool {
	if ml.lookupHash == nil {
		return false
	}
	if IsHologramName(ml.lookupHash(id)) {
		return true
	}
	return mat != nil && mat.BaseMaterial.Value != 0 && IsHologramName(ml.lookupHash(mat.BaseMaterial))
}

// IsHologramName says whether a material or base shader name is a hologram effect
// shader's. It is the one test for both the hologram tint (isHologramMaterial) and the
// see-through pass, which adds holograms on top of the scene, so the two always agree.
func IsHologramName(name string) bool {
	return strings.Contains(strings.ToLower(name), "hologram")
}
