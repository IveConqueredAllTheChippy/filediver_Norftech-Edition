package previews

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"io"
	"maps"
	"slices"
	"strings"

	"github.com/AllenDang/cimgui-go/imgui"
	fnt "github.com/xypwn/filediver/cmd/filediver-gui/fonts"
	"github.com/xypwn/filediver/cmd/filediver-gui/imutils"
	"github.com/xypwn/filediver/cmd/filediver-gui/widgets"
	"github.com/xypwn/filediver/cmd/filediver-gui/widgets/previews/common"
	"github.com/xypwn/filediver/dds"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/unit/material"
	"github.com/xypwn/filediver/stingray/unit/texture"
)

type MaterialPreview struct {
	*ImagePreview
	settings         map[string][]float32
	settingKeys      []string
	settingsVisible  bool
	baseMaterial     stingray.Hash
	baseMaterialName string

	// fork (FORK.md 166): the material's shaders, read when their window is first opened
	shaders        *ShaderPreview
	shadersVisible bool
	shadersLoaded  bool
	shadersFrom    stingray.FileID
	shadersErr     error
	loadShaders    func() error
}

func NewMaterialPreview() *MaterialPreview {
	return &MaterialPreview{
		ImagePreview:    NewImagePreview(),
		settings:        make(map[string][]float32),
		settingsVisible: true,
	}
}

// materialPart is one material of the previewed file: the file's only one, or one of a set.
type materialPart struct {
	prefix string // "" or "name: "
	*material.Material
}

func materialParts(mat *material.Material, thinhashes map[stingray.ThinHash]string) []materialPart {
	if len(mat.Set) == 0 {
		return []materialPart{{Material: mat}}
	}
	parts := make([]materialPart, len(mat.Set))
	for i := range mat.Set {
		name, ok := thinhashes[mat.Set[i].Name]
		if !ok {
			name = mat.Set[i].Name.String()
		}
		parts[i] = materialPart{name + ": ", &mat.Set[i].Material}
	}
	return parts
}

func (pv *MaterialPreview) Draw(name string) {
	pv.ImagePreview.Draw(name)
	imgui.SameLine()
	imgui.BeginDisabledV(pv.SettingsEmpty())
	label := "Settings"
	if !pv.SettingsEmpty() && pv.settingsVisible {
		label = "Hide " + label
	} else {
		label = "Show " + label
	}
	if imgui.Button(label) {
		pv.SetSettingsVisible(!pv.settingsVisible)
	}
	if pv.SettingsEmpty() {
		imgui.SetItemTooltip("Material has no settings")
	}
	imgui.EndDisabled()
	imgui.SameLine()
	shaderLabel := "Show Shaders"
	if pv.shadersVisible {
		shaderLabel = "Hide Shaders"
	}
	if imgui.Button(shaderLabel) {
		pv.shadersVisible = !pv.shadersVisible
	}
	imgui.SetItemTooltip("Inputs, passes and readable text of the shaders that draw this material")
}

func (pv *MaterialPreview) LoadMaterial(fileID stingray.FileID, mat *material.Material, getResource common.GetResourceFunc, hashes map[stingray.Hash]string, thinhashes map[stingray.ThinHash]string) error {
	if mat == nil {
		return fmt.Errorf("attempted to load nil material")
	}

	clear(pv.settings)
	pv.settingKeys = nil
	pv.baseMaterial = stingray.Hash{}
	pv.shaders, pv.shadersLoaded, pv.shadersErr = nil, false, nil
	thin := func(h stingray.ThinHash) string {
		if n, ok := thinhashes[h]; ok {
			return n
		}
		return h.String()
	}
	pv.loadShaders = func() error {
		hash := func(h stingray.Hash) string {
			if n, ok := hashes[h]; ok {
				return n
			}
			return h.String()
		}
		from, gpu, err := findShaders(fileID, mat, getResource, thin)
		pv.shadersFrom = from
		if err != nil {
			return err
		}
		pv.shaders = NewShaderPreview(hash, thin)
		if from.Type == stingray.Sum("shader_library") {
			return pv.shaders.LoadLibrary(gpu)
		}
		return pv.shaders.LoadMaterial(gpu)
	}

	parts := materialParts(mat, thinhashes)
	type slot struct {
		part materialPart
		key  stingray.ThinHash
	}
	var slots []slot
	for _, part := range parts {
		for _, key := range slices.SortedFunc(maps.Keys(part.Textures), stingray.ThinHash.Cmp) {
			slots = append(slots, slot{part, key})
		}
	}

	var imgsToLoad []image.Image
	var imgInfoTexts []string

	for i, slot := range slots {
		key := slot.key
		path := slot.part.Textures[key]
		var imageName, pathName string
		var ok bool
		imageName, ok = thinhashes[key]
		if !ok {
			imageName = "Unknown texture usage: " + key.String()
		}
		if pathName, ok = hashes[path]; !ok {
			pathName = path.String()
		}

		var img *dds.DDS
		if path.Value != 0 {
			dataMain, fileExists, err := getResource(stingray.FileID{Name: path, Type: stingray.Sum("texture")}, stingray.DataMain)
			if err != nil {
				return fmt.Errorf("material texture %v: %w", pathName, err)
			}
			if !fileExists {
				return fmt.Errorf("material texture %v: referenced texture does not exist", pathName)
			}

			dataGPU, _, err := getResource(stingray.FileID{Name: path, Type: stingray.Sum("texture")}, stingray.DataGPU)
			if err != nil {
				return fmt.Errorf("material texture %v: %w", pathName, err)
			}

			dataStream, _, err := getResource(stingray.FileID{Name: path, Type: stingray.Sum("texture")}, stingray.DataStream)
			if err != nil && !errors.Is(err, stingray.ErrFileDataTypeNotExist) {
				return fmt.Errorf("material texture %v: %w", pathName, err)
			}

			r := io.MultiReader(
				bytes.NewReader(dataMain),
				bytes.NewReader(dataStream),
				bytes.NewReader(dataGPU),
			)
			if _, err := texture.DecodeInfo(r); err != nil {
				return fmt.Errorf("material texture %v: loading stingray DDS info: %w", pathName, err)
			}
			img, err = dds.Decode(r, false)
			if err != nil {
				return fmt.Errorf("material texture %v: loading DDS image: %w", pathName, err)
			}
		}

		var infoB strings.Builder
		fmt.Fprintf(&infoB, "Usage=%v%v (%v/%v)\n", slot.part.prefix, imageName, i+1, len(slots))
		if path.Value != 0 {
			fmt.Fprintf(&infoB, "Size=(%v,%v)\nFormat=%v\nPath=%v\n", img.Bounds().Dx(), img.Bounds().Dy(), img.Info.DXT10Header.DXGIFormat, path)
		} else {
			fmt.Fprintf(&infoB, "Usage=N/A (0/0)\nSize=N/A\nFormat=N/A\nPath=N/A\n")
		}
		if img != nil {
			imgsToLoad = append(imgsToLoad, img.Image)
		} else {
			imgsToLoad = append(imgsToLoad, nil)
		}
		imgInfoTexts = append(imgInfoTexts, infoB.String())
	}

	for _, part := range parts {
		for key, value := range part.Settings {
			keyName, ok := thinhashes[key]
			if !ok {
				keyName = "unknown setting: " + key.String()
			}
			keyName = part.prefix + keyName
			pv.settings[keyName] = value
			pv.settingKeys = append(pv.settingKeys, keyName)
		}
	}
	slices.Sort(pv.settingKeys)

	pv.baseMaterial = mat.BaseMaterial
	if bmName, ok := hashes[mat.BaseMaterial]; ok {
		pv.baseMaterialName = bmName
	} else {
		pv.baseMaterialName = mat.BaseMaterial.String()
	}

	pv.Flags = LinearFilteringButton | IgnoreAlphaButton | MultipleImages
	pv.LoadImages(imgsToLoad)
	pv.Alt = "<material has no textures>"
	infoText := fmt.Sprintf("Num Settings=%v\n", len(pv.settings))
	if len(mat.Set) > 0 {
		infoText = fmt.Sprintf("Material set with %v materials\n", len(mat.Set)) + infoText
	}
	libraryShader := ""
	var libraryFile stingray.FileID
	if mat.LibraryShader.Value != 0 {
		libraryShader = thin(mat.LibraryShader)
		if file, ok := material.LibraryFile(mat.LibraryShader, thin); ok {
			libraryFile = stingray.NewFileID(file, stingray.Sum("shader_library"))
		}
	}
	pv.DrawInfo = func() {
		imgui.TextUnformatted(infoText)
		if libraryShader != "" {
			imgui.TextUnformatted("Library shader:")
			imgui.SameLine()
			if libraryFile.Name.Value != 0 {
				widgets.GamefileLinkTextF(libraryFile, "%v", libraryShader)
			} else {
				imgui.TextUnformatted(libraryShader)
			}
			return
		}
		imgui.TextUnformatted("Base material:")
		imgui.SameLine()
		if (pv.baseMaterial == stingray.Hash{}) {
			imgui.TextUnformatted("none")
		} else {
			fileID := stingray.FileID{
				Name: pv.baseMaterial,
				Type: stingray.Sum("material"),
			}
			widgets.GamefileLinkTextF(fileID, "%v", pv.baseMaterialName)
		}
	}
	for i := range pv.Images {
		pv.Images[i].DrawInfo = func() { imgui.TextUnformatted(imgInfoTexts[i]) }
		pv.Images[i].Alt = "<no texture>"
	}

	return nil
}

func (pv *MaterialPreview) SettingsEmpty() bool {
	return len(pv.settings) == 0
}

func (pv *MaterialPreview) SettingsVisible() bool {
	return pv.settingsVisible
}

func (pv *MaterialPreview) SetSettingsVisible(visible bool) {
	pv.settingsVisible = visible
}

func (pv *MaterialPreview) drawShaders() {
	if !pv.shadersVisible {
		return
	}
	imgui.SetNextWindowSizeV(imutils.SVec2(800, 500), imgui.CondFirstUseEver)
	if imgui.BeginV("Material Shaders", &pv.shadersVisible, imgui.WindowFlagsNoFocusOnAppearing) {
		if !pv.shadersLoaded && pv.loadShaders != nil {
			pv.shadersLoaded = true
			pv.shadersErr = pv.loadShaders()
		}
		if pv.shadersFrom.Name.Value != 0 {
			name := pv.shadersFrom.Name.String()
			if pv.shaders != nil {
				name = pv.shaders.lookupHash(pv.shadersFrom.Name)
			}
			imgui.TextUnformatted("Shaders of")
			imgui.SameLine()
			widgets.GamefileLinkTextF(pv.shadersFrom, "%v", name)
		}
		if pv.shadersErr != nil {
			imutils.TextWrapped(pv.shadersErr.Error())
		} else if pv.shaders != nil {
			pv.shaders.Draw("material shaders")
		}
	}
	imgui.End()
}

func (pv *MaterialPreview) DrawSettings() {
	pv.drawShaders()
	if pv.SettingsEmpty() || !pv.settingsVisible {
		return
	}
	if imgui.BeginV(fnt.I.DisplaySettings+" Material Settings", &pv.settingsVisible, imgui.WindowFlagsNoFocusOnAppearing) {
		const tableFlags = imgui.TableFlagsResizable | imgui.TableFlagsBorders | imgui.TableFlagsScrollY | imgui.TableFlagsRowBg
		if imgui.BeginTableV("##Material Settings", 2, tableFlags, imgui.NewVec2(0, 0), 0) {
			imgui.TableSetupColumnV("Name", imgui.TableColumnFlagsWidthStretch, 1, 0)
			imgui.TableSetupColumnV("Value", imgui.TableColumnFlagsWidthStretch, 2, 0)
			imgui.TableSetupScrollFreeze(0, 1)
			imgui.TableHeadersRow()

			for _, id := range pv.settingKeys {
				imgui.PushIDStr(id)

				imgui.TableNextColumn()
				imutils.CopyableTextf("%v", id)

				imgui.TableNextColumn()
				settingValue := pv.settings[id]
				formatted := make([]string, len(settingValue))
				for i := range settingValue {
					formatted[i] = fmt.Sprintf("%.3f", settingValue[i])
				}
				settingString := strings.Join(formatted, ", ")
				if len(settingValue) > 1 {
					settingString = "(" + settingString + ")"
				}
				imgui.TextUnformatted(settingString)

				imgui.PopID()
			}
			imgui.EndTable()
		}
	}
	imgui.End()
}

// SetShadersVisible opens or closes the shader window.
func (pv *MaterialPreview) SetShadersVisible(visible bool) {
	pv.shadersVisible = visible
}
