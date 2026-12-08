package materials

import (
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
		append(baseUniforms, "texAlbedo", "texNormal", "shouldReconstructNormalZ", "ignoreAlbedoAlpha"),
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
	albedoSlot, albedoName := ml.pickFallbackSlot(mat, fallbackAlbedoSlots,
		[]string{"albedo", "base_color", "basecolor", "diffuse", "color_map"},
		[]string{"lut", "lookup", "mask", "tint", "detail"})
	normalSlot, normalName := ml.pickFallbackSlot(mat, fallbackNormalSlots,
		[]string{"normal"},
		[]string{"lut", "lookup", "vertex_normal", "detail", "dirt"})

	var load []string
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
	// Told to the shader instead of swizzling the texture data: the data is filled in by a
	// background loader, which overwrote a swizzle set here (a race).
	ignoreAlpha := int32(0)
	if albedoRemoveAlpha {
		ignoreAlpha = 1
	}
	gl.ProgramUniform1i(material.program, material.uniforms.locations["ignoreAlbedoAlpha"], ignoreAlpha)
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

	if reconstructNormalZ {
		gl.ProgramUniform1i(material.program, material.uniforms.locations["shouldReconstructNormalZ"], 1)
	} else {
		gl.ProgramUniform1i(material.program, material.uniforms.locations["shouldReconstructNormalZ"], 0)
	}
	gl.ProgramUniform1i(material.program, material.uniforms.locations["hasVisibilityMasks"], 0)

	ml.HandleGlobalBlocks(material.BaseMaterial)
}
