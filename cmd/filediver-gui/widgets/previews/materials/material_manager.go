package materials

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"maps"
	"math/rand/v2"
	"os"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/AllenDang/cimgui-go/imgui"
	"github.com/go-gl/gl/v4.3-core/gl"
	"github.com/go-gl/mathgl/mgl32"
	fnt "github.com/xypwn/filediver/cmd/filediver-gui/fonts"
	"github.com/xypwn/filediver/cmd/filediver-gui/glutils"
	"github.com/xypwn/filediver/cmd/filediver-gui/imutils"
	"github.com/xypwn/filediver/cmd/filediver-gui/widgets/previews/common"
	"github.com/xypwn/filediver/dds"
	extr_entity "github.com/xypwn/filediver/extractor/entity"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/entity"
	"github.com/xypwn/filediver/stingray/unit/material"
	"github.com/xypwn/filediver/stingray/unit/texture"
)

var seed = rand.Uint32()

type textureData struct {
	Slot           string
	Name           stingray.Hash
	Targets        []uint32
	Bounds         image.Rectangle
	Depth          int32
	InternalFormat int32
	Format         uint32
	Swizzles       []uint32
	Type           uint32
	Buffer         uint32
	Data           []uint8
}

func getTarget(slot string) uint32 {
	switch slot {
	case "customization_camo_tiler_array", "composite_array", "pattern_masks_array", "id_masks_array", "customization_material_detail_tiler_array", "surface_data_array", "snow_pnrb_array", "triplanar_detail_albedo", "triplanar_detail_data", "lut_color", "albedo_array", "normal_array", "color_roughness_lut", "surf_layers", "noise_array":
		return gl.TEXTURE_2D_ARRAY
	}
	return gl.TEXTURE_2D
}

var globalBlockNames = []string{
	"TriplanarBlock",
	"LightingBlock",
	"BoneMatricesBlock",
	"StudioLightBlock",
}

type MaterialManager struct {
	textureCache       *glutils.TextureCache
	textureSweepTicker *time.Ticker
	doSweep            bool
	stopTextureSweep   func()

	textureData      map[stingray.Hash]textureData
	textureDataMutex sync.Mutex
	textureWaitGroup sync.WaitGroup
	globalBlocks     map[string]*UniformBlock

	skinTone int // fork (FORK.md 138): see SetSkinTone

	entityInfo             *entity.Entity
	assetGradingLut        []extr_entity.Vec4F16
	assetGradingLutTexture uint32
	assetGradingLutBuffer  uint32

	iblLutTexture uint32

	grounds groundArrays // fork (FORK.md 153): see terrain_material.go

	detailerLoadState   atomic.Uint32 // fork: a DetailerLoadState, set by the loading goroutine
	detailerTextureData textureData

	lookupThinHash func(stingray.ThinHash) string
	lookupHash     func(stingray.Hash) string
	getResource    common.GetResourceFunc
	baseLooks      map[stingray.Hash]baseLook // fork (FORK.md 161)
	getOverride    func(stingray.FileID) stingray.FileID
}

func (ml *MaterialManager) Sweep() {
	if ml.doSweep {
		ml.textureCache.Sweep()
		ml.doSweep = false
	}
}

func (ml *MaterialManager) Delete() {
	ml.DeleteAssetGradingLut()
	ml.ReleaseGrounds()
	ml.ReleaseMaterialDetailer()
	ml.ReleaseIBLLookup()
	for _, block := range ml.globalBlocks {
		gl.DeleteBuffers(1, &block.ubo)
	}
	ml.textureCache.DeleteAll()
	ml.stopTextureSweep()
}

func (ml *MaterialManager) DeleteMaterial(material Material) {
	if material != nil {
		material.Delete(ml.textureCache)
	}
}

func (ml *MaterialManager) ReleaseMaterial(material Material) {
	if material != nil {
		material.ReleaseTextures(ml.textureCache)
	}
}

func (ml *MaterialManager) DeleteAssetGradingLut() {
	if ml.assetGradingLut != nil {
		gl.DeleteBuffers(1, &ml.assetGradingLutBuffer)
		ml.assetGradingLutBuffer = 0
		gl.DeleteTextures(1, &ml.assetGradingLutTexture)
		ml.assetGradingLutTexture = 0
		ml.assetGradingLut = nil
	}
}

func (ml *MaterialManager) ReleaseMaterialDetailer() {
	materialDetailerHash := stingray.Sum("content/art_shared/textures/customization/material_library/detail_tilers/customization_detail_tiler_array")
	materialDetailerID := stingray.NewFileID(materialDetailerHash, stingray.Sum("texture"))
	ml.textureCache.Release(materialDetailerID, gl.TEXTURE_2D_ARRAY)
}

func (ml *MaterialManager) SetEntity(entityInfo *entity.Entity) {
	ml.entityInfo = entityInfo
}

func (ml *MaterialManager) DrawGlobalBlocks(flags imgui.TreeNodeFlags, color *imgui.Vec4) {
	if !imutils.TreeNodeExcf(*color, flags, "%s Global Material Settings", fnt.I.Texture) {
		return
	}
	imgui.PushStyleColorVec4(imgui.ColText, *color)
	sortedKeys := slices.Sorted(maps.Keys(ml.globalBlocks))
	for idx, key := range sortedKeys {
		ml.globalBlocks[key].draw(idx)
	}
	imgui.PopStyleColor()
	imgui.TreePop()
}

func (ml *MaterialManager) HandleGlobalBlocks(material *BaseMaterial) {
	for idx, block := range material.uniformBlocks {
		if slices.Contains(globalBlockNames, block.name) {
			existing, ok := ml.globalBlocks[block.name]
			if !ok {
				ml.globalBlocks[block.name] = material.uniformBlocks[idx]
				existing = material.uniformBlocks[idx]
				switch existing.name {
				case "LightingBlock":
					existing.Set("ambient_color", []float32{0.5, 0.5, 0.5})
					existing.SetDefault("ambient_color", []float32{0.5, 0.5, 0.5})
					existing.Set("light_color", []float32{1.25, 1.25, 1.25})
					existing.SetDefault("light_color", []float32{1.25, 1.25, 1.25})
				case "BoneMatricesBlock":
					matrices := make([]mgl32.Mat4, 0)
					matrix := mgl32.Ident4()
					for range 256 {
						matrices = append(matrices, matrix)
					}
					existing.Set("animate", []uint32{0})
					existing.SetDefault("animate", []uint32{0})
					existing.Set("bones[0]", matrices)
					existing.SetDefault("bones[0]", matrices)
				case "StudioLightBlock":
					existing.setStudioLights(mgl32.Ident4())
				}
			} else if existing.ubo != material.uniformBlocks[idx].ubo {
				gl.DeleteBuffers(1, &material.uniformBlocks[idx].ubo)
			}
			material.uniformBlocks[idx] = existing
		}
	}
}

// Studio light rig directions in view space (x right, y up, z towards the viewer): the
// key light from the front-left, a fill from the right, a rim from behind.
var (
	studioKeyDir  = mgl32.Vec3{-0.55, 0.60, 0.60}.Normalize()
	studioFillDir = mgl32.Vec3{0.75, 0.10, 0.45}.Normalize()
	studioRimDir  = mgl32.Vec3{0.25, 0.55, -0.80}.Normalize()
)

// setStudioLights sets the rig's world-space directions for a camera with this view
// matrix (see shaders/studio_lights.glsl).
func (block *UniformBlock) setStudioLights(view mgl32.Mat4) {
	camToWorld := view.Mat3().Transpose()
	// Set takes a slice (gl.Ptr), not a plain vector value.
	key := camToWorld.Mul3x1(studioKeyDir)
	fill := camToWorld.Mul3x1(studioFillDir)
	rim := camToWorld.Mul3x1(studioRimDir)
	block.Set("key_dir", key[:])
	block.Set("fill_dir", fill[:])
	block.Set("rim_dir", rim[:])
}

// SetStudioLightView points the studio light rig for this frame's camera: once per frame
// on the CPU instead of in every vertex.
func (ml *MaterialManager) SetStudioLightView(view mgl32.Mat4) {
	if block, ok := ml.globalBlocks["StudioLightBlock"]; ok {
		block.setStudioLights(view)
	}
}

func (ml *MaterialManager) GetGlobalBlock(name string) (*UniformBlock, error) {
	block, ok := ml.globalBlocks[name]
	if !ok {
		return nil, fmt.Errorf("block %v not found", name)
	}
	return block, nil
}

func (ml *MaterialManager) ReleaseIBLLookup() {
	iblID := stingray.NewFileID(stingray.Sum("generated_ibl_lut"), stingray.Sum("texture"))
	ml.textureCache.Release(iblID, gl.TEXTURE_2D)
}

func (ml *MaterialManager) GenerateIBLLookup(size int32) {
	var fbo, rbo uint32
	gl.GenFramebuffers(1, &fbo)
	gl.GenRenderbuffers(1, &rbo)
	gl.BindFramebuffer(gl.FRAMEBUFFER, fbo)
	gl.BindRenderbuffer(gl.RENDERBUFFER, rbo)
	gl.RenderbufferStorage(gl.RENDERBUFFER, gl.DEPTH_COMPONENT24, size, size)
	gl.FramebufferRenderbuffer(gl.FRAMEBUFFER, gl.DEPTH_ATTACHMENT, gl.RENDERBUFFER, rbo)
	gl.Viewport(0, 0, size, size)

	var iblPlaneVAO, iblPlaneVBO, iblPlaneIBO uint32
	iblID := stingray.NewFileID(stingray.Sum("generated_ibl_lut"), stingray.Sum("texture"))
	iblLut, _ := ml.textureCache.Acquire(iblID, gl.TEXTURE_2D)
	// fork: generated here, it cannot be loaded again: never sweep it
	ml.textureCache.Pin(iblID, gl.TEXTURE_2D)

	gl.BindTexture(gl.TEXTURE_2D, iblLut)
	gl.TexImage2D(gl.TEXTURE_2D, 0, gl.RG16F, size, size, 0, gl.RG, gl.FLOAT, nil)
	gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_MAG_FILTER, gl.LINEAR)
	gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_MIN_FILTER, gl.LINEAR)
	gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_S, gl.CLAMP_TO_EDGE)
	gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_T, gl.CLAMP_TO_EDGE)
	gl.FramebufferTexture2D(gl.FRAMEBUFFER, gl.COLOR_ATTACHMENT0, gl.TEXTURE_2D, iblLut, 0)

	gl.GenVertexArrays(1, &iblPlaneVAO)
	gl.GenBuffers(1, &iblPlaneVBO)
	gl.GenBuffers(1, &iblPlaneIBO)

	vertices := []float32{
		-1.0, -1.0, 0.0, 0.0, 0.0,
		1.0, -1.0, 0.0, 1.0, 0.0,
		1.0, 1.0, 0.0, 1.0, 1.0,
		-1.0, 1.0, 0.0, 0.0, 1.0,
	}
	indices := []uint8{
		0, 1, 2,
		0, 2, 3,
	}
	gl.BindVertexArray(iblPlaneVAO)
	gl.BindBuffer(gl.ARRAY_BUFFER, iblPlaneVBO)
	gl.BufferData(gl.ARRAY_BUFFER, binary.Size(vertices), gl.Ptr(vertices), gl.STATIC_DRAW)
	gl.BindBuffer(gl.ELEMENT_ARRAY_BUFFER, iblPlaneIBO)
	gl.BufferData(gl.ELEMENT_ARRAY_BUFFER, binary.Size(indices), gl.Ptr(indices), gl.STATIC_DRAW)
	gl.VertexAttribPointerWithOffset(0, 3, gl.FLOAT, false, 5*4, 0)
	gl.EnableVertexAttribArray(0)
	gl.VertexAttribPointerWithOffset(1, 2, gl.FLOAT, false, 5*4, 3*4)
	gl.EnableVertexAttribArray(1)

	iblShader, err := glutils.CreateProgramFromSources(
		unitPreviewShaderCode,
		"shaders/integrate_ibl.vert",
		"shaders/integrate_ibl.frag",
	)
	if err != nil {
		panic(err)
	}

	gl.UseProgram(iblShader)

	gl.ClearDepth(1.0)
	gl.Disable(gl.DEPTH_TEST)
	gl.Clear(gl.COLOR_BUFFER_BIT | gl.DEPTH_BUFFER_BIT)
	gl.DrawElements(gl.TRIANGLES, 6, gl.UNSIGNED_BYTE, nil)

	gl.BindBuffer(gl.ARRAY_BUFFER, 0)
	gl.BindBuffer(gl.ELEMENT_ARRAY_BUFFER, 0)
	gl.BindVertexArray(0)

	gl.DeleteProgram(iblShader)
	gl.DeleteBuffers(1, &iblPlaneIBO)
	gl.DeleteBuffers(1, &iblPlaneVBO)
	gl.DeleteVertexArrays(1, &iblPlaneVAO)

	gl.BindFramebuffer(gl.FRAMEBUFFER, 0)
	gl.BindRenderbuffer(gl.RENDERBUFFER, 0)
	gl.DeleteRenderbuffers(1, &rbo)
	gl.DeleteFramebuffers(1, &fbo)
}

func (ml *MaterialManager) ClearTextureData() {
	ml.textureData = make(map[stingray.Hash]textureData)
}

func (ml *MaterialManager) loadDDS(fileName stingray.Hash) (*dds.DDS, error) {
	file := stingray.FileID{Name: fileName, Type: stingray.Sum("texture")}
	var texMain, texStream, texGPU []byte
	var err error
	var exists bool
	if texMain, exists, err = ml.getResource(file, stingray.DataMain); err != nil {
		return nil, fmt.Errorf("load texture %v.texture: %v", fileName.String(), err)
	} else if !exists {
		return nil, fmt.Errorf("%v.texture does not exist", fileName.String())
	}
	texStream, _, _ = ml.getResource(file, stingray.DataStream)
	texGPU, _, _ = ml.getResource(file, stingray.DataGPU)
	dataR := io.MultiReader(
		bytes.NewReader(texMain),
		bytes.NewReader(texStream),
		bytes.NewReader(texGPU),
	)
	if _, err := texture.DecodeInfo(dataR); err != nil {
		return nil, fmt.Errorf("loading stingray DDS info: %w", err)
	}
	dds, err := dds.Decode(dataR, false)
	if err != nil {
		return nil, fmt.Errorf("loading DDS image: %w", err)
	}
	return dds, nil
}

func (ml *MaterialManager) UpdateAssetGradingLut() error {
	if ml.assetGradingLut == nil {
		gl.GenTextures(1, &ml.assetGradingLutTexture)
		gl.GenBuffers(1, &ml.assetGradingLutBuffer)
	}
	if ml.entityInfo != nil {
		entityAssetGradingLut, err := extr_entity.CreateColorGradingLut(ml.entityInfo)
		if err == nil {
			ml.assetGradingLut = entityAssetGradingLut
		}
	} else {
		ml.assetGradingLut = extr_entity.CreateIdentityColorGradingLut()
	}

	assetGradingData, err := binary.Append(nil, binary.LittleEndian, ml.assetGradingLut)
	if err != nil {
		return err
	}

	gl.BindBuffer(gl.TEXTURE_BUFFER, ml.assetGradingLutBuffer)
	gl.BufferData(gl.TEXTURE_BUFFER, len(assetGradingData), gl.Ptr(assetGradingData), gl.STATIC_DRAW)
	gl.BindBuffer(gl.TEXTURE_BUFFER, 0)

	gl.BindTexture(gl.TEXTURE_BUFFER, ml.assetGradingLutTexture)
	gl.TexBuffer(gl.TEXTURE_BUFFER, gl.RGBA16F, ml.assetGradingLutBuffer)
	gl.BindTexture(gl.TEXTURE_BUFFER, 0)

	return nil
}

func (ml *MaterialManager) addAssetGradingLut(material *BaseMaterial) error {
	err := ml.UpdateAssetGradingLut()
	if err != nil {
		return err
	}

	assetGradingHash := stingray.Sum("asset_grading_lut")
	material.textures = append(material.textures, Texture{
		id:       ml.assetGradingLutTexture,
		target:   gl.TEXTURE_BUFFER,
		name:     assetGradingHash,
		override: stingray.NewFileID(assetGradingHash, stingray.Sum("texture")),
		slot:     "asset_grading_lut",
		created:  false,
		loaded:   true,
		filter:   gl.LINEAR,
	})

	return nil
}

type DetailerLoadState = uint32

const (
	DetailerNotLoaded DetailerLoadState = iota
	DetailerLoading
	DetailerLoaded
	DetailerUploaded
)

func (ml *MaterialManager) loadMaterialDetailer() {
	slot := "customization_material_detail_tiler_array"
	materialDetailerHash := stingray.Sum("content/art_shared/textures/customization/material_library/detail_tilers/customization_detail_tiler_array")
	materialDetailerID := stingray.NewFileID(materialDetailerHash, stingray.Sum("texture"))
	var target uint32 = gl.TEXTURE_2D_ARRAY

	if ml.textureCache.Contains(materialDetailerID, target) {
		// Already loaded, so we don't need to reload the data
		return
	}

	ml.textureDataMutex.Lock()
	if ml.textureData == nil {
		ml.textureData = make(map[stingray.Hash]textureData)
	}
	ml.textureData[materialDetailerHash] = textureData{
		Slot:    slot,
		Name:    materialDetailerHash,
		Targets: []uint32{target},
	}
	ml.textureDataMutex.Unlock()

	ml.detailerLoadState.Store(DetailerLoading)

	textureLoader := ml.getTextureLoaderFunc(materialDetailerHash)
	go func() {
		textureLoader()
		ml.textureDataMutex.Lock()
		ml.detailerTextureData = ml.textureData[materialDetailerHash]
		ml.textureDataMutex.Unlock()
		ml.detailerLoadState.Store(DetailerLoaded)
	}()
}

func (ml *MaterialManager) uploadMaterialDetailer(data textureData) {
	if len(data.Targets) == 0 {
		return
	}
	detailerId := stingray.NewFileID(data.Name, stingray.Sum("texture"))
	textureId, _ := ml.textureCache.Acquire(detailerId, data.Targets[0])
	// fork: shared by every armour material and ~110 MB to decode again: never sweep it
	ml.textureCache.Pin(detailerId, data.Targets[0])
	texture := Texture{
		id:       textureId,
		override: detailerId,
		name:     data.Name,
		target:   data.Targets[0],
		loaded:   false,
		filter:   gl.LINEAR,
	}

	// Upload even when the cache already held a texture for it: a material finalized while the
	// detailer was still decoding has put the 1x1 placeholder there, and skipping the upload kept
	// that placeholder for the rest of the session (Model Grid tiles came out flat or white).
	setupTexture(texture.id, texture.target, int32(texture.filter))
	err := uploadStingrayTexture(texture.id, texture.target, data)
	if err != nil {
		ml.releaseMaterialDetailer()
		ml.detailerLoadState.Store(DetailerNotLoaded)
	} else {
		ml.detailerLoadState.Store(DetailerUploaded)
	}
	// We can discard the texture data after uploading, so the garbage collector will reclaim the ~110MB of memory
	ml.detailerTextureData = textureData{}
}

// DumpTexturePNG writes the first image of a texture as PNG (debug aid for the batch kit renderer).
func (ml *MaterialManager) DumpTexturePNG(name stingray.Hash, path string) error {
	d, err := ml.loadDDS(name)
	if err != nil {
		return err
	}
	if len(d.Images) == 0 {
		return errors.New("no images")
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return png.Encode(f, d.Images[0].Image)
}

// WaitMaterialDetailer blocks until the shared detail texture array (loaded in the background when
// the manager is created) is decoded, then uploads it. Without this, a material created right after
// start-up gets an empty array and the first draw fails. Used by the batch kit renderer.
func (ml *MaterialManager) WaitMaterialDetailer() {
	if ml.detailerLoadState.Load() == DetailerNotLoaded {
		ml.loadMaterialDetailer()
	}
	for ml.detailerLoadState.Load() == DetailerLoading {
		time.Sleep(20 * time.Millisecond)
	}
	if ml.detailerLoadState.Load() == DetailerLoaded {
		ml.uploadMaterialDetailer(ml.detailerTextureData)
	}
}

func (ml *MaterialManager) releaseMaterialDetailer() {
	materialDetailerHash := stingray.Sum("content/art_shared/textures/customization/material_library/detail_tilers/customization_detail_tiler_array")
	materialDetailerID := stingray.NewFileID(materialDetailerHash, stingray.Sum("texture"))
	ml.textureCache.Release(materialDetailerID, gl.TEXTURE_2D_ARRAY)
}

func (ml *MaterialManager) getTextureLoaderFunc(nameHash stingray.Hash) func() {
	return func() {
		ml.textureDataMutex.Lock()
		data := ml.textureData[nameHash]
		ml.textureDataMutex.Unlock()
		// Placeholder until (or if never) the real texture loads: a valid 1x1 texel, so the
		// upload never hands GL the GL_NONE format (that left the texture incomplete and an
		// error pending, and the next Material.Use then skipped a whole mesh).
		data.Bounds = image.Rect(0, 0, 1, 1)
		data.Data = []uint8{128, 128, 128, 255}
		data.Depth = 1
		data.Format = gl.RGBA
		data.InternalFormat = gl.RGBA8
		data.Type = gl.UNSIGNED_BYTE
		ml.textureDataMutex.Lock()
		ml.textureData[nameHash] = data
		ml.textureDataMutex.Unlock()

		ddsImage, err := ml.loadDDS(nameHash)
		if err != nil {
			fmt.Printf("[warning] texture %v (slot %v) not loaded, using a grey placeholder: %v\n", ml.lookupHash(nameHash), data.Slot, err)
			return
		}
		data.Bounds = ddsImage.Bounds()
		data.Depth = int32(len(ddsImage.Images))

		for idx := range ddsImage.Images {
			if ddsImage.Info.DXT10Header != nil && ddsImage.Info.DXT10Header.DXGIFormat == dds.DXGIFormatR16G16B16A16Float {
				data.Format = gl.RGBA
				data.InternalFormat = gl.RGBA16F
				data.Type = gl.HALF_FLOAT
				data.Data = ddsImage.Images[0].MipMaps[0].Raw
			} else if ddsImage.Info.DXT10Header != nil && ddsImage.Info.DXT10Header.DXGIFormat == dds.DXGIFormatR32G32B32A32Float {
				fmt.Printf("loading %v as rgba32f\n", data.Slot)
				data.Format = gl.RGBA
				data.InternalFormat = gl.RGBA32F
				data.Type = gl.FLOAT
				data.Data = ddsImage.Images[0].MipMaps[0].Raw
			} else if ddsImage.Info.DXT10Header != nil && ddsImage.Info.DXT10Header.DXGIFormat == dds.DXGIFormatR16G16Float {
				data.Format = gl.RGBA
				data.InternalFormat = gl.RG16F
				data.Type = gl.HALF_FLOAT
				data.Data = ddsImage.Images[0].MipMaps[0].Raw
			} else {
				switch img := ddsImage.Images[idx].Image.(type) {
				case *image.NRGBA:
					data.Format = gl.RGBA
					data.InternalFormat = gl.RGBA
					data.Type = gl.UNSIGNED_BYTE
					if idx == 0 {
						data.Data = make([]uint8, 0, ddsImage.Bounds().Dx()*ddsImage.Bounds().Dy()*int(data.Depth)*4)
					}
					data.Data = append(data.Data, img.Pix...)
				case *image.NRGBA64:
					// Go stores 16-bit samples big-endian; GL wants them in host (little-endian) order.
					data.Format = gl.RGBA
					data.InternalFormat = gl.RGBA16
					data.Type = gl.UNSIGNED_SHORT
					if idx == 0 {
						data.Data = make([]uint8, 0, len(img.Pix)*int(data.Depth))
					}
					data.Data = appendSwapped16(data.Data, img.Pix)
				case *image.Gray16:
					data.Format = gl.RED
					data.InternalFormat = gl.R16
					data.Type = gl.UNSIGNED_SHORT
					data.Swizzles = []uint32{gl.RED, gl.RED, gl.RED, gl.ONE}
					if idx == 0 {
						data.Data = make([]uint8, 0, len(img.Pix)*int(data.Depth))
					}
					data.Data = appendSwapped16(data.Data, img.Pix)
				case *image.Gray:
					data.Format = gl.RED
					data.InternalFormat = gl.RED
					data.Type = gl.UNSIGNED_BYTE
					data.Swizzles = []uint32{gl.RED, gl.RED, gl.RED, gl.RED}
					if idx == 0 {
						data.Data = make([]uint8, 0, ddsImage.Bounds().Dx()*ddsImage.Bounds().Dy()*int(data.Depth))
					}
					data.Data = append(data.Data, img.Pix...)
				default:
					fmt.Printf("[error] Failed to convert image %v of %v (%T), using a grey placeholder\n", idx, data.Slot, img)
					return
				}
			}
		}
		ml.textureDataMutex.Lock()
		ml.textureData[nameHash] = data
		ml.textureDataMutex.Unlock()
	}
}

func (ml *MaterialManager) loadMaterialTextureAsync(slotHash stingray.ThinHash, nameHash stingray.Hash) {
	slot := ml.lookupThinHash(slotHash)
	target := getTarget(slot)

	ml.textureDataMutex.Lock()
	existing, contains := ml.textureData[nameHash]
	ml.textureDataMutex.Unlock()

	overrideID := ml.getOverride(stingray.NewFileID(nameHash, stingray.Sum("texture")))

	if contains && slices.Contains(existing.Targets, target) {
		// already loading, so we don't need to create another load request
		fmt.Printf("texture data already loading for %v.texture with override %v.texture\n", ml.lookupHash(nameHash), ml.lookupHash(overrideID.Name))
		return
	}
	targets := make([]uint32, 0)
	data := textureData{}
	if contains {
		targets = existing.Targets
		data = existing
	}
	targets = append(targets, target)
	data.Slot = slot
	data.Name = nameHash
	data.Targets = targets

	ml.textureDataMutex.Lock()
	ml.textureData[nameHash] = data
	ml.textureDataMutex.Unlock()

	if ml.textureCache.Contains(overrideID, target) {
		// Already loaded, so we don't need to reload the data
		fmt.Printf("texture data already cached for %v.texture in slot %v\n", ml.lookupHash(overrideID.Name), slot)
		return
	}

	fmt.Printf("Loading texture %v in slot %v\n", ml.lookupHash(nameHash), slot)

	ml.textureWaitGroup.Go(ml.getTextureLoaderFunc(nameHash))
}

func (ml *MaterialManager) loadMaterialTextureSync(slotHash stingray.ThinHash, nameHash stingray.Hash) {
	slot := ml.lookupThinHash(slotHash)
	target := getTarget(slot)

	ml.textureDataMutex.Lock()
	existing, contains := ml.textureData[nameHash]
	ml.textureDataMutex.Unlock()

	overrideID := ml.getOverride(stingray.NewFileID(nameHash, stingray.Sum("texture")))

	if contains && slices.Contains(existing.Targets, target) {
		// already loading, so we don't need to create another load request
		fmt.Printf("texture data already loading for %v.texture with override %v.texture\n", ml.lookupHash(nameHash), ml.lookupHash(overrideID.Name))
		return
	}
	targets := make([]uint32, 0)
	data := textureData{}
	if contains {
		targets = existing.Targets
		data = existing
	}
	targets = append(targets, target)
	data.Slot = slot
	data.Name = nameHash
	data.Targets = targets

	ml.textureDataMutex.Lock()
	ml.textureData[nameHash] = data
	ml.textureDataMutex.Unlock()

	if ml.textureCache.Contains(overrideID, target) {
		// Already loaded, so we don't need to reload the data
		fmt.Printf("texture data already cached for %v.texture\n", ml.lookupHash(overrideID.Name))
		return
	}

	ml.getTextureLoaderFunc(nameHash)()
}

func (ml *MaterialManager) loadMaterialTexturesAsync(mat *material.Material, textureNames []string) {
	if mat == nil || textureNames == nil {
		return
	}
	if ml.textureData == nil {
		ml.textureData = make(map[stingray.Hash]textureData)
	}
	slotHashes := slices.SortedFunc(maps.Keys(mat.Textures), stingray.ThinHash.Cmp)
	for _, slotHash := range slotHashes {
		slot := ml.lookupThinHash(slotHash)
		if !slices.Contains(textureNames, slot) {
			continue
		}
		nameHash := mat.Textures[slotHash]
		ml.loadMaterialTextureAsync(slotHash, nameHash)
	}
}

func (ml *MaterialManager) FinalizeMaterialTextures(material Material) error {
	if material == nil {
		return nil
	}
	for idx, texture := range material.Textures() {
		if texture.override == texture.previousOverride {
			continue
		}
		var id uint32
		uniform := material.GetUniform(texture.slot)
		if texture.name.Value == 0 {
			if texture.defaultColor == nil {
				texture.defaultColor = make([]byte, 4)
			}
			gl.GenTextures(1, &material.Textures()[idx].id)
			id = material.Textures()[idx].id
			setupTexture(id, texture.target, int32(texture.filter))
			gl.BindTexture(texture.target, id)
			gl.TexImage2D(texture.target, 0, gl.RGBA, 1, 1, 0, gl.RGBA, gl.UNSIGNED_BYTE, gl.Ptr(texture.defaultColor))
			gl.BindTexture(texture.target, 0)
			gl.ProgramUniform1i(material.Program(), uniform, int32(idx))
			// fork: mark it done, or every later finalize made (and leaked) another one
			material.Textures()[idx].previousOverride = texture.override
			continue
		} else if !texture.loaded {
			if texture.acquired {
				// fork: the override changed without a release: give back the old reference
				material.Textures()[idx].release(ml.textureCache)
			}
			id, created := ml.textureCache.Acquire(texture.override, texture.target)
			material.Textures()[idx].id = id
			material.Textures()[idx].created = created
			material.Textures()[idx].previousOverride = texture.override
			material.Textures()[idx].acquired = true
			var err error
			if material.Textures()[idx].created {
				setupTexture(id, texture.target, int32(texture.filter))
				err = uploadStingrayTexture(id, texture.target, ml.textureDataForUpload(texture.name))
			}
			if err != nil {
				ml.textureCache.Delete(texture.override, texture.target)
				return err
			}
		}
		gl.ProgramUniform1i(material.Program(), uniform, int32(idx))
	}

	if material.Bakeable() {
		return ml.FinalizeMaterialTextures(material.GetBakeable())
	}
	return nil
}

// textureDataForUpload returns the decoded texture for a texture the cache has just (re)created.
// fork: the decoded data can be missing even though a load was recorded: a texture that was
// still cached when it was asked for never got decoded ("already cached"), and after
// ClearTextureData the entry only names the slot. Once the cache swept that texture and a
// material asked for it again, the empty data was uploaded as a 0x0 texture, which samples
// black, and the "already loading" check kept it that way until restart. Decode it now.
func (ml *MaterialManager) textureDataForUpload(name stingray.Hash) textureData {
	ml.textureDataMutex.Lock()
	data, ok := ml.textureData[name]
	ml.textureDataMutex.Unlock()
	if ok && (len(data.Data) > 0 || data.Buffer != 0) {
		return data
	}
	ml.textureDataMutex.Lock()
	if ml.textureData == nil {
		ml.textureData = make(map[stingray.Hash]textureData)
	}
	ml.textureDataMutex.Unlock()
	ml.getTextureLoaderFunc(name)()
	ml.textureDataMutex.Lock()
	data = ml.textureData[name]
	ml.textureDataMutex.Unlock()
	return data
}

func (ml *MaterialManager) Wait() {
	ml.textureWaitGroup.Wait()
}

func (ml *MaterialManager) setupMaterialCommon(textureNames []string, previewMaterial Material, mat *material.Material) {
	slot := "ibl_brdf_lut"
	iblBRDFHash := stingray.Sum("generated_ibl_lut")
	mat.Textures[stingray.Sum(slot).Thin()] = iblBRDFHash

	for _, slot := range textureNames {
		slotHash := stingray.Sum(slot).Thin()
		if _, contains := mat.Textures[slotHash]; !contains {
			mat.Textures[slotHash] = stingray.Sum("content/art_shared/textures/black_all_channels_dummy")
		}
	}

	ml.loadMaterialTexturesAsync(mat, textureNames)

	// fork: named by the caller's own list, so a sampler that is no game texture slot
	// (glow_noise, surf_color) is found too; the names list does not know those
	names := make(map[stingray.ThinHash]string, len(textureNames))
	for _, slot := range textureNames {
		names[stingray.Sum(slot).Thin()] = slot
	}
	sortedSlots := slices.SortedFunc(maps.Keys(mat.Textures), stingray.ThinHash.Cmp)
	for _, slotHash := range sortedSlots {
		slot, ok := names[slotHash]
		if !ok {
			continue
		}
		textureHash := mat.Textures[slotHash]
		target := getTarget(slot)
		texture := NewTexture(
			textureHash,
			ml.getOverride(stingray.NewFileID(textureHash, stingray.Sum("texture"))),
			target,
			gl.LINEAR,
			slot,
			false,
			false,
		)

		previewMaterial.AddTexture(texture)
	}

	previewMaterial.InitSettings(mat.Settings, ml.lookupThinHash)
}

func (ml *MaterialManager) ReloadTextures(material Material, mat *material.Material) {
	if material == nil {
		return
	}
	if material.Bakeable() {
		// fork: the bake copy holds its own list of the same textures
		defer ml.ReloadTextures(material.GetBakeable(), mat)
	}
	for texIdx := range material.Textures() {
		texture := material.Textures()[texIdx]
		textureID := stingray.NewFileID(texture.name, stingray.Sum("texture"))
		textureOverrideID := ml.getOverride(textureID)
		if texture.override == textureOverrideID {
			continue
		}

		material.Textures()[texIdx].release(ml.textureCache)
		material.Textures()[texIdx].override = textureOverrideID
		nameHash := mat.Textures[stingray.Sum(texture.slot).Thin()]

		ml.loadMaterialTextureAsync(stingray.Sum(texture.slot).Thin(), nameHash)
	}
}

func (ml *MaterialManager) LoadMaterial(id stingray.FileID, name string, shown bool, mat *material.Material, existing Material, objectId stingray.FileID) Material {
	if existing != nil {
		existing.ReleaseTextures(ml.textureCache)
	}

	var err error
	defer func() {
		if err != nil {
			fmt.Printf("[error] material generation: %v\n", err)
		}
	}()

	if isHD1Material(mat) {
		// fork (FORK.md 125): the first game's materials have shaders of their own
		toReturn, ok := existing.(*HD1Material)
		if existing == nil || !ok || toReturn.look != hd1LookOf(mat) {
			toReturn = NewHD1Material(id, name, shown, mat)
			err = toReturn.Generate()
		}

		ml.updateHD1Material(toReturn, mat)
		return toReturn
	}

	if IsShieldMaterial(mat) {
		// fork (FORK.md 71): energy shields draw as a see-through glow
		toReturn, ok := existing.(*ShieldMaterial)
		if existing == nil || !ok {
			toReturn = NewShieldMaterial(id, name, shown)
			err = toReturn.Generate()
		}

		ml.updateShieldMaterial(toReturn, mat)
		return toReturn
	}

	if IsCritterMaterial(mat) {
		// fork (FORK.md 94): ambient critters draw half see-through, opacity from their textures
		toReturn, ok := existing.(*CritterMaterial)
		if existing == nil || !ok {
			toReturn = NewCritterMaterial(id, name, shown)
			err = toReturn.Generate()
		}

		ml.updateCritterMaterial(toReturn, mat)
		return toReturn
	}

	if IsGlowFXMaterial(mat) {
		// fork (FORK.md 114): glow effects (eye and searchlight cones, beacon, thrusters) draw as additive light
		toReturn, ok := existing.(*GlowFXMaterial)
		if existing == nil || !ok {
			toReturn = NewGlowFXMaterial(id, name, shown)
			err = toReturn.Generate()
		}

		ml.updateGlowFXMaterial(toReturn, mat)
		return toReturn
	}

	if IsPlanetMaterial(mat) {
		// fork (FORK.md 222): planets, coloured from their data maps as in the game
		toReturn, ok := existing.(*PlanetMaterial)
		if existing == nil || !ok {
			toReturn = NewPlanetMaterial(id, name, shown)
			err = toReturn.Generate()
		}

		ml.updatePlanetMaterial(toReturn, mat, objectId.Name)
		return toReturn
	}

	if IsSpaceObject(mat) {
		// fork (FORK.md 276-278): moons, gas giants, rings and suns
		toReturn, ok := existing.(*SpaceObjectMaterial)
		if existing == nil || !ok {
			toReturn = NewSpaceObjectMaterial(id, name, shown)
			err = toReturn.Generate()
		}

		ml.updateSpaceObjectMaterial(toReturn, mat)
		return toReturn
	}

	if isSkinMaterial(mat) {
		// fork (FORK.md 138): bare skin on armour, coloured by the skin tone table
		toReturn, ok := existing.(*SkinMaterial)
		if existing == nil || !ok {
			toReturn = NewSkinMaterial(id, name, shown)
			err = toReturn.Generate()
		}

		ml.updateSkinMaterial(toReturn, mat)
		return toReturn
	}

	if kind := headKindOf(mat); kind != nil {
		// fork (FORK.md 271, 272): skin and eyes of the crew's heads
		toReturn, ok := existing.(*HeadMaterial)
		if existing == nil || !ok || toReturn.kind != kind {
			toReturn = NewHeadMaterial(id, name, shown, kind)
			err = toReturn.Generate()
		}

		ml.updateHeadMaterial(toReturn, mat)
		return toReturn
	}

	if isLutMaterial(mat) {
		toReturn, ok := existing.(*LutMaterial)
		if existing == nil || !ok {
			toReturn = NewLutMaterial(id, name, shown)
			err = toReturn.Generate()
		}

		ml.updateLutMaterial(toReturn, mat)
		return toReturn
	}

	if isBugsMaterial(mat) {
		toReturn, ok := existing.(*BugsMaterial)
		if existing == nil || !ok {
			toReturn = NewBugsMaterial(id, name, shown)
			err = toReturn.Generate()
		}

		ml.updateBugsMaterial(toReturn, mat)
		return toReturn
	}

	if isSquidFleshMaterial(mat) {
		toReturn, ok := existing.(*SquidFleshMaterial)
		if existing == nil || !ok {
			toReturn = NewSquidFleshMaterial(id, name, shown)
			err = toReturn.Generate()
		}

		ml.updateSquidFleshMaterial(toReturn, mat)
		return toReturn
	}

	if isSquidMasterMaterial(mat) {
		toReturn, ok := existing.(*SquidMasterMaterial)
		if existing == nil || !ok {
			toReturn = NewSquidMasterMaterial(id, name, shown)
			err = toReturn.Generate()
		}

		ml.updateSquidMasterMaterial(toReturn, mat)
		return toReturn
	}

	if isSquidObjectiveMaterial(mat) {
		toReturn, ok := existing.(*SquidObjectiveMaterial)
		if existing == nil || !ok {
			toReturn = NewSquidObjectiveMaterial(id, name, shown)
			err = toReturn.Generate()
		}

		ml.updateSquidObjectiveMaterial(toReturn, mat)
		return toReturn
	}

	if isSquidRuinMaterial(mat) {
		toReturn, ok := existing.(*SquidRuinMaterial)
		if existing == nil || !ok {
			toReturn = NewSquidRuinMaterial(id, name, shown)
			err = toReturn.Generate()
		}

		ml.updateSquidRuinMaterial(toReturn, mat)
		return toReturn
	}

	if isSquidRuinTriplanarMaterial(mat) {
		toReturn, ok := existing.(*SquidRuinTriplanarMaterial)
		if existing == nil || !ok {
			toReturn = NewSquidRuinTriplanarMaterial(id, name, shown)
			err = toReturn.Generate()
		}

		ml.updateSquidRuinTriplanarMaterial(toReturn, mat)
		return toReturn
	}

	if isRockMaterial(mat) {
		toReturn, ok := existing.(*RockMaterial)
		if existing == nil || !ok {
			toReturn = NewRockMaterial(id, name, shown)
			err = toReturn.Generate()
		}

		ml.updateRockMaterial(toReturn, mat)
		return toReturn
	}

	if isVistaMaterial(mat) {
		toReturn, ok := existing.(*VistaMaterial)
		if existing == nil || !ok {
			toReturn = NewVistaMaterial(id, name, shown)
			err = toReturn.Generate()
		}

		ml.updateVistaMaterial(toReturn, mat)
		return toReturn
	}

	if isStandardMaterial(mat) {
		toReturn, ok := existing.(*StandardMaterial)
		if existing == nil || !ok {
			toReturn = NewStandardMaterial(id, name, shown)
			err = toReturn.Generate()
		}

		ml.updateStandardMaterial(toReturn, mat)
		return toReturn
	}

	if isBuildingMaterial(mat) {
		toReturn, ok := existing.(*BuildingMaterial)
		if existing == nil || !ok {
			toReturn = NewBuildingMaterial(id, name, shown)
			err = toReturn.Generate()
		}

		ml.updateBuildingMaterial(toReturn, mat)
		return toReturn
	}

	if isEmissiveMaterial(mat) {
		toReturn, ok := existing.(*EmissiveMaterial)
		if existing == nil || !ok {
			toReturn = NewEmissiveMaterial(id, name, shown)
			err = toReturn.Generate()
		}

		ml.updateEmissiveMaterial(toReturn, mat)
		return toReturn
	}

	if isEmissiveMaskedMaterial(mat) {
		toReturn, ok := existing.(*EmissiveMaskedMaterial)
		if existing == nil || !ok {
			toReturn = NewEmissiveMaskedMaterial(id, name, shown)
			err = toReturn.Generate()
		}

		ml.updateEmissiveMaskedMaterial(toReturn, mat)
		return toReturn
	}

	if isBotEmissiveMaterial(mat) {
		toReturn, ok := existing.(*BotEmissiveMaterial)
		if existing == nil || !ok {
			toReturn = NewBotEmissiveMaterial(id, name, shown)
			err = toReturn.Generate()
		}

		ml.updateBotEmissiveMaterial(toReturn, mat)
		return toReturn
	}

	if isSignMaterial(mat) {
		toReturn, ok := existing.(*SignMaterial)
		if existing == nil || !ok {
			toReturn = NewSignMaterial(id, name, shown)
			err = toReturn.Generate()
		}

		ml.updateSignMaterial(toReturn, mat)
		return toReturn
	}

	if isSpeedtreeMaterial(mat) {
		if objectId.Type == stingray.Sum("speedtree") {
			toReturn, ok := existing.(*SpeedtreeMaterial)
			if existing == nil || !ok {
				toReturn = NewSpeedtreeMaterial(id, name, shown)
				err = toReturn.Generate()
			}

			ml.updateSpeedtreeMaterial(toReturn, mat)
			return toReturn
		} else {
			// Apparently speedtree materials aren't unique to speedtree file types
			toReturn, ok := existing.(*SpeedtreeUnitMaterial)
			if existing == nil || !ok {
				toReturn = NewSpeedtreeUnitMaterial(id, name, shown)
				err = toReturn.Generate()
			}

			ml.updateSpeedtreeUnitMaterial(toReturn, mat)
			return toReturn
		}
	}

	if hasFleshTextures(mat) {
		// fork (FORK.md 70): an unknown shader with the flesh textures draws as flesh
		// rather than white.
		toReturn, ok := existing.(*SquidFleshMaterial)
		if existing == nil || !ok {
			toReturn = NewSquidFleshMaterial(id, name, shown)
			err = toReturn.Generate()
		}

		ml.updateSquidFleshMaterial(toReturn, mat)
		return toReturn
	}

	if isPackedMaterial(mat) {
		// fork (FORK.md 113): packed colour/metal/roughness families draw with full shading
		toReturn, ok := existing.(*PackedMaterial)
		if existing == nil || !ok {
			toReturn = NewPackedMaterial(id, name, shown)
			err = toReturn.Generate()
		}

		ml.updatePackedMaterial(toReturn, mat)
		return toReturn
	}

	if recipe, ok := ml.surfaceRecipe(mat); ok {
		// fork (FORK.md 163): surfaces, glass, lenses and effect sprites
		toReturn, ok := existing.(*SurfaceMaterial)
		if existing == nil || !ok {
			toReturn = NewSurfaceMaterial(id, name, shown)
			err = toReturn.Generate()
		}

		ml.updateSurfaceMaterial(toReturn, mat, recipe)
		return toReturn
	}

	toReturn, ok := existing.(*FallbackMaterial)
	if existing == nil || !ok {
		toReturn = NewFallbackMaterial(id, name, shown)
		err = toReturn.Generate()
	}

	ml.updateFallbackMaterial(toReturn, mat)
	return toReturn
}

func NewMaterialManager(getResource common.GetResourceFunc, getOverride func(stingray.FileID) stingray.FileID, lookupThinHash func(stingray.ThinHash) string, lookupHash func(stingray.Hash) string) *MaterialManager {
	ml := &MaterialManager{}

	ml.getResource = getResource
	ml.getOverride = getOverride
	ml.lookupHash = lookupHash
	ml.lookupThinHash = lookupThinHash
	ml.globalBlocks = make(map[string]*UniformBlock)

	// Keep textures for a minute of disuse
	duration, _ := time.ParseDuration("1m")
	ml.textureCache = glutils.NewTextureCache(duration)

	sweepInterval, _ := time.ParseDuration("30s")
	ml.textureSweepTicker = time.NewTicker(sweepInterval)

	done := make(chan bool)
	ml.stopTextureSweep = func() {
		done <- true
	}
	// schedule a texture sweep every time the ticker ticks
	go func() {
		for {
			select {
			case <-done:
				return
			case <-ml.textureSweepTicker.C:
				ml.doSweep = true
			}
		}
	}()

	ml.detailerLoadState.Store(DetailerNotLoaded)
	ml.loadMaterialDetailer()

	return ml
}

// appendSwapped16 appends big-endian 16-bit samples as little-endian ones.
func appendSwapped16(dst, src []uint8) []uint8 {
	for i := 0; i+1 < len(src); i += 2 {
		dst = append(dst, src[i+1], src[i])
	}
	return dst
}
