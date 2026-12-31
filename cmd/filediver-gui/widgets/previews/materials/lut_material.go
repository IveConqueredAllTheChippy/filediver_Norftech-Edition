package materials

import (
	"maps"

	"github.com/xypwn/filediver/cmd/filediver-gui/glutils"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/unit/material"
)

// Textures used by the lut fragment shader
var lutTextureNames = []string{
	"decal_sheet",
	"composite_array",
	"customization_camo_tiler_array",
	"customization_material_detail_tiler_array",
	"pattern_lut",
	"base_data",
	"material_lut",
	"pattern_masks_array",
	"id_masks_array",
	"ibl_brdf_lut",
	"cape_lut",                    // fork: cape emblem layers and gradient tint (lut.frag)
	"cape_gradient",               // fork: cape gradient (lut.frag applyCapeGradient)
	"ibl_iridescence_generic_lut", // fork (FORK.md 270): the game's rainbow
}

var lutShaderSources = []string{
	"shaders/object.vert",
	"shaders/object.geom",
	"shaders/lut.frag",
}

type LutMaterial struct {
	*BaseMaterial
	bakeMaterial *BakeableMaterial
}

func isLutMaterial(mat *material.Material) bool {
	if mat == nil {
		return false
	}
	_, containsIdMasks := mat.Textures[stingray.Sum("id_masks_array").Thin()]
	_, containsMaterialLut := mat.Textures[stingray.Sum("material_lut").Thin()]
	return containsIdMasks && containsMaterialLut
}

func NewLutMaterial(id stingray.FileID, name string, shown bool) *LutMaterial {
	return &LutMaterial{
		BaseMaterial: &BaseMaterial{
			id:       id.Name,
			override: id,
			name:     name,
			shown:    shown,
		},
		bakeMaterial: &BakeableMaterial{
			BaseMaterial: &BaseMaterial{
				id:       id.Name,
				override: id,
				name:     name,
				shown:    shown,
			},
		},
	}
}

func (mat *LutMaterial) Generate() error {
	if err := mat.bakeMaterial.generate(lutShaderSources, 0, append(baseUniforms, lutTextureNames...)); err != nil {
		return err
	}

	return mat.generate(
		lutShaderSources,
		0,
		append(baseUniforms, lutTextureNames...),
	)
}

// Delete also frees the bake copy (fork: upstream leaves its program, buffers and textures behind).
func (mat *LutMaterial) Delete(textureCache *glutils.TextureCache) {
	mat.BaseMaterial.Delete(textureCache)
	mat.bakeMaterial.Delete(textureCache)
}

func (mat *LutMaterial) UseBakeable() bool {
	mat.bakeMaterial.shown = true // fork: Use refuses hidden materials, and the bake then never got past one
	return mat.bakeMaterial.Use()
}

func (mat *LutMaterial) ReleaseTextures(textureCache *glutils.TextureCache) {
	mat.BaseMaterial.ReleaseTextures(textureCache)
	mat.bakeMaterial.ReleaseTextures(textureCache)
}

func (mat *LutMaterial) SetUniform(name string, count int32, value any) error {
	err := mat.BaseMaterial.SetUniform(name, count, value)
	if err != nil {
		return err
	}
	// fork: the bake shaders have no camera, so uniforms such as projection are not in them
	if err := mat.bakeMaterial.SetUniform(name, count, value); err != nil && err != UNIFORM_NOT_FOUND {
		return err
	}
	return nil
}

func (mat *LutMaterial) Bakeable() bool {
	return mat.bakeMaterial.Bakeable()
}

func (mat *LutMaterial) SetTextureLocation(location, value int32) {
	mat.BaseMaterial.SetTextureLocation(location, value)
	mat.bakeMaterial.SetTextureLocation(location, value)
}

func (mat *LutMaterial) SetTextureSettings(idx int, id uint32, override stingray.FileID, created bool) {
	mat.BaseMaterial.SetTextureSettings(idx, id, override, created)
	mat.bakeMaterial.SetTextureSettings(idx, id, override, created)
}

func (mat *LutMaterial) GetBakeable() Material {
	return mat.bakeMaterial
}

func (ml *MaterialManager) handleLutUniformBlocks(material *BaseMaterial, originalTextures map[stingray.ThinHash]stingray.Hash, capeMask uint32, transparentLut int32) {
	for _, block := range material.uniformBlocks {
		if _, contains := block.uniformOffsets["seed"]; contains {
			block.Set("seed", &seed)
			block.SetDefault("seed", &seed)
		}
		if _, contains := block.uniformOffsets["use_decals"]; contains {
			val, contains := originalTextures[stingray.Sum("decal_sheet").Thin()]
			hasValue := val.Value != 0x0
			useDecals := uint32(0)
			if (contains || hasValue) && capeMask == 0 {
				// fork: a cape's decal_sheet is the emblem atlas for its cape_lut icon
				// layers, not an armour decal; drawn as one it browned the whole cape.
				useDecals = 1
			}
			block.Set("use_decals", &useDecals)
			block.SetDefault("use_decals", &useDecals)
		}
		if _, contains := block.uniformOffsets["cape_mask"]; contains {
			block.Set("cape_mask", &capeMask)
			block.SetDefault("cape_mask", &capeMask)
		}
		if _, contains := block.uniformOffsets["transparent_lut"]; contains {
			block.Set("transparent_lut", &transparentLut)
			block.SetDefault("transparent_lut", &transparentLut)
		}
	}
}

func (ml *MaterialManager) updateLutMaterial(material *LutMaterial, mat *material.Material) {
	// Wait for the shared detail texture array before the material is finalized. The Model
	// Grid renders its first tiles right after start-up, while the array is still decoding;
	// those materials got the placeholder instead (see uploadMaterialDetailer).
	ml.WaitMaterialDetailer()

	originalTextures := maps.Clone(mat.Textures)

	slot := "customization_material_detail_tiler_array"
	materialDetailerHash := stingray.Sum("content/art_shared/textures/customization/material_library/detail_tilers/customization_detail_tiler_array")
	mat.Textures[stingray.Sum(slot).Thin()] = materialDetailerHash

	// fork (FORK.md 270): shared by the whole game, no material names it
	mat.Textures[stingray.Sum("ibl_iridescence_generic_lut").Thin()] = stingray.Sum("content/art_shared/shading_global_lookups/ibl_iridescence_generic_lut")

	if _, contains := mat.Textures[stingray.Sum("pattern_lut").Thin()]; !contains {
		mat.Textures[stingray.Sum("pattern_lut").Thin()] = stingray.Hash{Value: 0xcf0cc31b981786c9}
	}

	// fork: capes (see lut.frag getCapeLutRow)
	capeMask := uint32(0)
	if _, contains := originalTextures[stingray.Sum("cape_lut").Thin()]; contains {
		capeMask = 1
	}

	transparentLut := int32(0)
	if mat.BaseMaterial.Value == 0x8e7efcdf45ac19cf {
		transparentLut = 1
	}

	ml.setupMaterialCommon(lutTextureNames, material, mat)
	ml.setupMaterialCommon(lutTextureNames, material.bakeMaterial, mat)

	ml.handleLutUniformBlocks(material.BaseMaterial, originalTextures, capeMask, transparentLut)
	ml.handleLutUniformBlocks(material.bakeMaterial.BaseMaterial, originalTextures, capeMask, transparentLut)

	ml.HandleGlobalBlocks(material.BaseMaterial)
	ml.HandleGlobalBlocks(material.bakeMaterial.BaseMaterial)
}

var _ Material = &LutMaterial{}
