package previews

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"github.com/xypwn/filediver/videosound"
	"io"
	"log"
	"maps"
	"math"
	"path"
	"slices"
	"strconv"
	"time"

	"github.com/AllenDang/cimgui-go/imgui"
	"github.com/ebitengine/oto/v3"
	"github.com/xypwn/filediver/app/appconfig"
	"github.com/xypwn/filediver/cmd/filediver-gui/imutils"
	"github.com/xypwn/filediver/cmd/filediver-gui/widgets/previews/common"
	datalib "github.com/xypwn/filediver/datalibrary"
	"github.com/xypwn/filediver/dds"
	"github.com/xypwn/filediver/exec"
	"github.com/xypwn/filediver/soundinfo"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/animation"
	"github.com/xypwn/filediver/stingray/bitmapfont"
	"github.com/xypwn/filediver/stingray/entity"
	"github.com/xypwn/filediver/stingray/inspect"
	stingray_package "github.com/xypwn/filediver/stingray/package"
	"github.com/xypwn/filediver/stingray/particles"
	"github.com/xypwn/filediver/stingray/shading_environment"
	"github.com/xypwn/filediver/stingray/state_machine"
	stingray_strings "github.com/xypwn/filediver/stingray/strings"
	"github.com/xypwn/filediver/stingray/timpani"
	"github.com/xypwn/filediver/stingray/ttf"
	"github.com/xypwn/filediver/stingray/unit/material"
	"github.com/xypwn/filediver/stingray/unit/texture"
	stingray_wwise "github.com/xypwn/filediver/stingray/wwise"
)

type AutoPreviewType int

const (
	AutoPreviewEmpty AutoPreviewType = iota
	AutoPreviewUnit
	AutoPreviewTree
	AutoPreviewAudio
	AutoPreviewVideo
	AutoPreviewTexture
	AutoPreviewStrings
	AutoPreviewMaterial
	AutoPreviewXAML
	AutoPreviewFont
	AutoPreviewBitmapFont
	AutoPreviewParticles
	AutoPreviewPackage
	AutoPreviewStateMachine
	AutoPreviewAnimation
	AutoPreviewInspect
	AutoPreviewShaders // fork: FORK.md 166
)

type AutoPreview struct {
	// DataDir, if set, gives the data the preview reads from; videos use it
	// to look for their sound in Wwise (video_sounds.go).
	DataDir     func() *stingray.DataDir
	videoSounds videosound.Index
	soundInfo   soundinfo.Index

	activeType AutoPreviewType
	activeID   stingray.FileID
	previews   struct {
		unit         *UnitPreviewState
		audio        *WwisePreview
		video        *BinkPreview
		texture      *ImagePreview
		strings      *StringsPreview
		_package     *PackagePreview
		material     *MaterialPreview
		xaml         *XamlPreview
		font         *FontPreview
		bitmapFont   *BitmapFontPreview
		particles    *ParticlesPreview
		stateMachine *StateMachinePreview
		animation    *AnimationPreview
		inspect      *InspectPreview
		shaders      *ShaderPreview
	}

	// inspectBack is the preview type to return to when the inspect view was
	// opened by hand (ShowInspect) for a file that has its own preview.
	inspectBack AutoPreviewType

	effectModels effectModels // fork (FORK.md 184)

	hashes               map[stingray.Hash]string
	lookupHash           func(h stingray.Hash) string
	thinhashes           map[stingray.ThinHash]string
	lookupThinHash       func(h stingray.ThinHash) string
	getResourceGenerator common.GetResourceGeneratorFunc
	getOverride          func(stingray.FileID) stingray.FileID
	loadMs               uint32
	drawTime             float64
	debug                bool

	err error
}

type ExtractorPlanetParameters struct {
	Name                 *string
	UseCity              *bool
	UpdateAssetOverrides func(string, bool)
	Planets              map[string]datalib.PlanetData // fork (FORK.md 153): by lower case name
	EntityVars           shading_environment.ShadingEnvironmentEntityToShaderMapping
}

func NewAutoPreview(otoCtx *oto.Context, cfg *appconfig.Config, audioSampleRate int, hashes map[stingray.Hash]string, thinhashes map[stingray.ThinHash]string, getResourceGenerator common.GetResourceGeneratorFunc, getOverride func(stingray.FileID) stingray.FileID, runner *exec.Runner, planetParams ExtractorPlanetParameters, armorParams common.ExtractorArmorParameters, outDir *string) (*AutoPreview, error) {
	var err error
	pv := &AutoPreview{
		hashes:               hashes,
		thinhashes:           thinhashes,
		getResourceGenerator: getResourceGenerator,
		getOverride:          getOverride,
	}
	pv.lookupHash = func(h stingray.Hash) string {
		if val, contains := hashes[h]; contains {
			return val
		}
		return h.String()
	}

	pv.lookupThinHash = func(h stingray.ThinHash) string {
		if val, contains := thinhashes[h]; contains {
			return val
		}
		return h.String()
	}

	getArmorSet := func(hash stingray.Hash) (set datalib.ArmorSet, ok bool) {
		set, ok = armorParams.ArmorSets[hash]
		return
	}

	pv.previews.unit, err = NewUnitPreview(getResourceGenerator(true), pv.getOverride, armorParams, pv.lookupHash, pv.lookupThinHash, cfg, outDir)
	if err != nil {
		return nil, err
	}
	pv.previews.unit.SetPlanets(planetParams)
	pv.previews.audio = NewWwisePreview(otoCtx, audioSampleRate)
	pv.previews.video = NewBinkPreview(runner, otoCtx, audioSampleRate)
	pv.previews.texture = NewImagePreview()
	pv.previews.texture.Flags = LinearFilteringButton | IgnoreAlphaButton
	pv.previews.strings = NewStringsPreview()
	pv.previews._package = NewPackagePreview(pv.lookupHash, getArmorSet)
	pv.previews.material = NewMaterialPreview()
	pv.previews.xaml = NewXamlPreview()
	pv.previews.font = NewFontPreview()
	pv.previews.bitmapFont = NewBitmapFontPreview()
	if pv.previews.particles, err = NewParticlesPreview(); err != nil {
		return nil, err
	}
	pv.previews.particles.outDir = outDir
	pv.previews.stateMachine = NewStateMachinePreview(cfg, pv.lookupHash, pv.lookupThinHash)
	pv.previews.stateMachine.SetMode(ReadableTree)
	pv.previews.animation = NewAnimationPreview(pv.lookupHash, pv.lookupThinHash, AnimationPreviewOnly)
	pv.previews.inspect = NewInspectPreview()
	pv.previews.shaders = NewShaderPreview(pv.lookupHash, pv.lookupThinHash)
	return pv, nil
}

func (pv *AutoPreview) Delete() {
	pv.previews.unit.Delete()
	pv.previews.particles.Delete()
	pv.previews.audio.Delete()
	pv.previews.video.Delete()
	pv.previews.texture.Delete()
	pv.previews.xaml.Delete()
	pv.previews.font.Delete()
	pv.previews.bitmapFont.Delete()
}

func (pv *AutoPreview) Err() error {
	return pv.err
}

func (pv *AutoPreview) ActiveID() stingray.FileID {
	return pv.activeID
}

func (pv *AutoPreview) ActiveType() AutoPreviewType {
	return pv.activeType
}

func (pv *AutoPreview) NeedCJKFont() bool {
	return pv.previews.strings.NeedCJKFont() ||
		pv.activeType == AutoPreviewBitmapFont && pv.previews.bitmapFont.NeedCJKFont()
}

func (pv *AutoPreview) LoadFile(ctx context.Context, fileID stingray.FileID, maxVideoVerticalResolution int, colorGrading stingray.FileID, entityVarMapping shading_environment.ShadingEnvironmentEntityToShaderMapping) {
	// A video's sound must not keep playing under another file.
	pv.previews.video.Stop()
	if fileID == (stingray.FileID{}) {
		pv.activeID.Name.Value = 0
		pv.activeID.Type.Value = 0
		pv.activeType = AutoPreviewEmpty
		return
	}

	pv.activeID = fileID
	pv.err = nil
	pv.inspectBack = AutoPreviewEmpty
	pv.effectModels.showing, pv.effectModels.loaded, pv.effectModels.picked = false, false, 0
	pv.previews.inspect.Clear()
	defer func() {
		// Never just an error: whatever a failed preview could not show,
		// show what can be read from the file.
		if pv.err != nil && !pv.previews.inspect.Loaded() {
			pv.loadInspect(fileID)
		}
	}()

	var data [3][]byte
	// Fills data with the files of the according
	// data types. If the requested type doesn't
	// exist, the data slice of the missing type
	// remains nil.
	loadFiles := func(types ...stingray.DataType) error {
		for _, typ := range types {
			if data[typ] != nil {
				panic("programmer error: duplicate data type")
			}
			b, exists, err := pv.getResourceGenerator(false)(fileID, typ)
			if err != nil {
				return fmt.Errorf("reading file: %w", err)
			}
			if exists {
				data[typ] = b
			}
		}
		return nil
	}

	var entityInfo *entity.Entity
	entityData, exists, err := pv.getResourceGenerator(false)(colorGrading, stingray.DataMain)
	if err == nil && exists {
		entityInfo, err = entity.LoadEntity(bytes.NewReader(entityData), entityVarMapping)
	}
	loadStart := time.Now()
	switch fileID.Type {
	case stingray.Sum("unit"):
		pv.activeType = AutoPreviewUnit
		if err := loadFiles(stingray.DataMain, stingray.DataGPU); err != nil {
			pv.err = err
			return
		}
		pv.previews.unit.Clear()
		if err := pv.previews.unit.LoadUnit(
			fileID.Name,
			data[stingray.DataMain],
			data[stingray.DataGPU],
			entityInfo,
		); err != nil {
			pv.err = fmt.Errorf("loading unit: %w", err)
			return
		}
	case stingray.Sum("prefab"):
		pv.activeType = AutoPreviewUnit
		if err := loadFiles(stingray.DataMain); err != nil {
			pv.err = err
			return
		}
		pv.previews.unit.Clear()
		if err := pv.previews.unit.LoadPrefab(
			fileID.Name,
			data[stingray.DataMain],
			entityInfo,
		); err != nil {
			pv.err = fmt.Errorf("loading prefab: %w", err)
			return
		}
	case stingray.Sum("level"):
		pv.activeType = AutoPreviewUnit
		if err := loadFiles(stingray.DataMain); err != nil {
			pv.err = err
			return
		}
		pv.previews.unit.Clear()
		if err := pv.previews.unit.LoadLevel(
			fileID.Name,
			data[stingray.DataMain],
			entityInfo,
		); err != nil {
			pv.err = fmt.Errorf("loading prefab: %w", err)
			return
		}
	case stingray.Sum("speedtree"):
		pv.activeType = AutoPreviewUnit
		if err := loadFiles(stingray.DataMain, stingray.DataGPU); err != nil {
			pv.err = err
			return
		}
		pv.previews.unit.Clear()
		if err := pv.previews.unit.LoadSpeedtree(
			fileID.Name,
			data[stingray.DataMain],
			data[stingray.DataGPU],
			pv.thinhashes,
			entityInfo,
		); err != nil {
			pv.err = fmt.Errorf("loading speedtree: %w", err)
			return
		}
	case stingray.Sum("wwise_stream"):
		pv.previews.audio.ClearStreams()
		pv.activeType = AutoPreviewAudio
		if err := loadFiles(stingray.DataStream); err != nil {
			pv.err = err
			return
		}
		pv.previews.audio.Title = fileID.Name.String()
		var sourceID uint32
		if name, ok := pv.hashes[fileID.Name]; ok {
			// Streams are named <bank dir>/<source id>: label a video's sound (FORK.md item 88).
			if id, err := strconv.ParseUint(path.Base(name), 10, 32); err == nil {
				sourceID = uint32(id)
				if label, ok := videosound.SourceLabel(uint32(id)); ok {
					pv.previews.audio.Title += " - " + label
				}
			}
		}
		pv.previews.audio.LoadStream(fileID.Name.String(), data[stingray.DataStream], nil, true)
		if sourceID != 0 && pv.DataDir != nil { // FORK.md 267
			dd := pv.DataDir()
			pv.previews.audio.SetLastStreamSource(func() ([]soundinfo.Event, []string, bool) {
				src, ok := pv.soundInfo.Source(dd, pv.thinhashes, sourceID)
				var banks []string
				for _, b := range src.Banks {
					banks = append(banks, pv.lookupHash(b))
				}
				return src.Events, banks, ok
			})
		}
	case stingray.Sum("wwise_bank"):
		pv.previews.audio.ClearStreams()
		pv.activeType = AutoPreviewAudio
		if err := loadFiles(stingray.DataMain); err != nil {
			pv.err = err
			return
		}
		bnkFile, ok := pv.hashes[fileID.Name]
		if !ok {
			pv.err = fmt.Errorf("expected wwise bank file %v.wwise_bank to have a known name", fileID.Name)
			return
		}
		pv.previews.audio.Title = bnkFile
		dir := path.Dir(bnkFile)
		streams, err := stingray_wwise.BnkGetAllReferencedStreamData(
			bytes.NewReader(data[stingray.DataMain]),
			func(id uint32) (data []byte, exists bool, err error) {
				fileID := stingray.FileID{
					Name: stingray.Sum(path.Join(dir, fmt.Sprint(id))),
					Type: stingray.Sum("wwise_stream"),
				}
				return pv.getResourceGenerator(false)(fileID, stingray.DataStream)
			},
		)
		if err != nil {
			pv.err = fmt.Errorf("loading wwise bank: %w", err)
			return
		}
		var events map[uint32][]soundinfo.Event // FORK.md 238
		if pv.DataDir != nil {
			if events, err = pv.soundInfo.BankEvents(pv.DataDir(), pv.thinhashes, data[stingray.DataMain]); err != nil {
				log.Printf("Events of %v: %v", bnkFile, err)
			}
		}
		for _, id := range slices.Sorted(maps.Keys(streams)) {
			stream := streams[id]
			title := fmt.Sprint(id)
			if label, ok := videosound.SourceLabel(id); ok {
				title += " - " + label // FORK.md item 88
			}
			pv.previews.audio.LoadStream(title, stream.Data, stream.Err, false)
			pv.previews.audio.SetLastStreamEvents(events[id])
		}
	case stingray.Sum("timpani_bank"): // fork (FORK.md 125): Helldivers 1
		pv.previews.audio.ClearStreams()
		pv.activeType = AutoPreviewAudio
		if err := loadFiles(stingray.DataMain, stingray.DataStream); err != nil {
			pv.err = err
			return
		}
		pv.previews.audio.Title = pv.lookupHash(fileID.Name)
		sounds, err := timpani.LoadBank(data[stingray.DataMain], data[stingray.DataStream])
		if err != nil {
			pv.err = fmt.Errorf("loading sound bank: %w", err)
			return
		}
		for _, sound := range sounds {
			pv.previews.audio.AddTimpaniSound(pv.lookupHash(sound.Name), sound)
		}
	case stingray.Sum("bik"), stingray.Sum("bk2"):
		pv.activeType = AutoPreviewVideo
		if err := loadFiles(stingray.DataMain, stingray.DataStream, stingray.DataGPU); err != nil {
			pv.err = err
			return
		}
		rs := []io.Reader{bytes.NewReader(data[stingray.DataMain])}
		if data[stingray.DataStream] != nil {
			rs = append(rs, bytes.NewReader(data[stingray.DataStream]))
		} else {
			rs = append(rs, bytes.NewReader(data[stingray.DataGPU]))
		}
		r := io.MultiReader(rs...)

		// Skip stingray header
		if _, err := io.ReadFull(r, make([]byte, 16)); err != nil {
			pv.err = err
			return
		}

		if pv.DataDir != nil {
			dd := pv.DataDir()
			file, name := fileID.Name, pv.hashes[fileID.Name] // name "" if unknown
			pv.previews.video.FindSounds = func(length time.Duration, all bool, progress func(string)) []VideoSound {
				return findVideoSounds(&pv.videoSounds, dd, pv.lookupHash, file, name, length, all, progress)
			}
		}
		if err := pv.previews.video.Load(r, maxVideoVerticalResolution); err != nil {
			cmdNotRegisteredErr := &exec.CommandNotRegisteredError{}
			if errors.As(err, &cmdNotRegisteredErr) {
				pv.err = errors.New(`FFmpeg not found; go to Settings->Extensions to install FFmpeg`)
			} else {
				pv.err = err
			}
			return
		}
	case stingray.Sum("texture"):
		pv.activeType = AutoPreviewTexture
		if err := loadFiles(stingray.DataMain, stingray.DataStream, stingray.DataGPU); err != nil {
			pv.err = err
			return
		}
		r := io.MultiReader(
			bytes.NewReader(data[stingray.DataMain]),
			bytes.NewReader(data[stingray.DataStream]),
			bytes.NewReader(data[stingray.DataGPU]),
		)
		if _, err := texture.DecodeInfo(r); err != nil {
			pv.err = fmt.Errorf("loading stingray DDS info: %w", err)
			return
		}
		img, err := dds.Decode(r, false)
		if err != nil {
			pv.err = fmt.Errorf("loading DDS image: %w", err)
			return
		}
		ImagePreviewLoadDDS(pv.previews.texture, img)
	case stingray.Sum("strings"):
		pv.activeType = AutoPreviewStrings
		if err := loadFiles(stingray.DataMain); err != nil {
			pv.err = err
			return
		}
		data, err := stingray_strings.Load(
			bytes.NewReader(data[stingray.DataMain]),
		)
		if err != nil {
			pv.err = fmt.Errorf("loading strings file: %w", err)
			return
		}
		pv.previews.strings.Load(data, pv.thinhashes)
	case stingray.Sum("package"):
		pv.activeType = AutoPreviewPackage
		if err := loadFiles(stingray.DataMain); err != nil {
			pv.err = err
			return
		}
		data, err := stingray_package.LoadPackage(
			bytes.NewReader(data[stingray.DataMain]),
		)
		if err != nil {
			pv.err = fmt.Errorf("loading package file: %w", err)
			return
		}
		pv.previews._package.Load(data, fileID)
	case stingray.Sum("state_machine"):
		pv.activeType = AutoPreviewStateMachine
		if err := loadFiles(stingray.DataMain); err != nil {
			pv.err = err
			return
		}
		data, err := state_machine.LoadStateMachine(
			bytes.NewReader(data[stingray.DataMain]),
		)
		if err != nil {
			pv.err = fmt.Errorf("loading state machine file: %w", err)
			return
		}
		pv.previews.stateMachine.Load(data, fileID)
	case stingray.Sum("animation"):
		pv.activeType = AutoPreviewAnimation
		if err := loadFiles(stingray.DataMain); err != nil {
			pv.err = err
			return
		}
		data, err := animation.LoadAnimation(
			bytes.NewReader(data[stingray.DataMain]),
		)
		if err != nil {
			pv.err = fmt.Errorf("loading state machine file: %w", err)
			return
		}
		pv.previews.animation.Load(data, fileID)
	case stingray.Sum("material"):
		pv.activeType = AutoPreviewMaterial
		if err := loadFiles(stingray.DataMain); err != nil {
			pv.err = err
			return
		}
		data, err := material.LoadMain(bytes.NewReader(data[stingray.DataMain]))
		if err != nil {
			pv.err = fmt.Errorf("loading material: %w", err)
			return
		}

		err = pv.previews.material.LoadMaterial(fileID, data, pv.getResourceGenerator(false), pv.hashes, pv.thinhashes)
		if err != nil {
			pv.err = fmt.Errorf("loading material: %w", err)
			return
		}
	case stingray.Sum("shader_library"):
		pv.activeType = AutoPreviewShaders
		if err := loadFiles(stingray.DataGPU); err != nil {
			pv.err = err
			return
		}
		if err := pv.previews.shaders.LoadLibrary(data[stingray.DataGPU]); err != nil {
			pv.err = fmt.Errorf("loading shader library: %w", err)
			return
		}
	case stingray.Sum("shader_library_group"):
		pv.activeType = AutoPreviewShaders
		if err := loadFiles(stingray.DataMain); err != nil {
			pv.err = err
			return
		}
		if err := pv.previews.shaders.LoadGroup(data[stingray.DataMain]); err != nil {
			pv.err = fmt.Errorf("loading shader library group: %w", err)
			return
		}
	case stingray.Sum("xaml"):
		pv.activeType = AutoPreviewXAML
		if err := loadFiles(stingray.DataMain); err != nil {
			pv.err = err
			return
		}
		if err := pv.previews.xaml.LoadXaml(data[stingray.DataMain]); err != nil {
			pv.err = fmt.Errorf("loading xaml: %w", err)
			return
		}
	case stingray.Sum("ttf"), stingray.Sum("otf"):
		pv.activeType = AutoPreviewFont
		if err := loadFiles(stingray.DataMain); err != nil {
			pv.err = err
			return
		}
		ttf, err := ttf.LoadTTF(bytes.NewReader(data[stingray.DataMain]))
		if err != nil {
			pv.err = fmt.Errorf("loading ttf/otf: %w", err)
			return
		}
		if err := pv.previews.font.Load(ttf.Data); err != nil {
			pv.err = fmt.Errorf("loading ttf/otf into preview: %w", err)
			return
		}
	case stingray.Sum("font"): // fork (FORK.md 130): Helldivers 1
		pv.activeType = AutoPreviewBitmapFont
		if err := loadFiles(stingray.DataMain); err != nil {
			pv.err = err
			return
		}
		font, err := bitmapfont.Load(data[stingray.DataMain])
		if err != nil {
			pv.err = fmt.Errorf("loading font: %w", err)
			return
		}
		var tex []byte
		for typ := range stingray.NumDataType {
			b, _, err := pv.getResourceGenerator(false)(stingray.NewFileID(fileID.Name, stingray.Sum("texture")), typ)
			if err != nil {
				pv.err = fmt.Errorf("loading the font's texture: %w", err)
				return
			}
			tex = append(tex, b...)
		}
		r := bytes.NewReader(tex)
		if _, err := texture.DecodeInfo(r); err != nil {
			pv.err = fmt.Errorf("loading the font's texture: %w", err)
			return
		}
		img, err := dds.Decode(r, false)
		if err != nil {
			pv.err = fmt.Errorf("loading the font's texture: %w", err)
			return
		}
		pv.previews.bitmapFont.Load(font, img.Image)
	case stingray.Sum("particles"): // fork (FORK.md 131, 181)
		if err := loadFiles(stingray.DataMain); err != nil {
			pv.err = err
			return
		}
		effect, err := particles.Load(data[stingray.DataMain])
		pv.activeType = AutoPreviewParticles
		if err != nil {
			pv.err = fmt.Errorf("loading particle effect: %w", err)
			return
		}
		materialOf := func(slot stingray.ThinHash) stingray.Hash {
			if pv.DataDir == nil {
				return fileID.Name
			}
			dd := pv.DataDir()
			file := fileID.Name
			if dd != nil && dd.HD1Parts[fileID].File.Value != 0 {
				file = dd.HD1Parts[fileID].File // a variant uses the same materials
			}
			return dd.HD1SubMaterial(file, slot)
		}
		pv.previews.particles.Load(effect, materialOf, pv.getResourceGenerator(false), pv.lookupHash, pv.lookupThinHash)
		pv.previews.particles.SetSource(fileID, data[stingray.DataMain])
	default:
		pv.activeType = AutoPreviewInspect
		pv.loadInspect(fileID)
	}
	pv.loadMs = uint32(time.Since(loadStart).Milliseconds())
}

// loadInspect reads every data part of the file into the inspect view.
func (pv *AutoPreview) loadInspect(fileID stingray.FileID) {
	var data [3][]byte
	for _, typ := range []stingray.DataType{stingray.DataMain, stingray.DataStream, stingray.DataGPU} {
		b, exists, err := pv.getResourceGenerator(false)(fileID, typ)
		if err == nil && exists {
			data[typ] = b
		}
	}
	lk := inspect.Lookup{
		Hash: func(h stingray.Hash) (string, bool) { s, ok := pv.hashes[h]; return s, ok },
		Thin: func(h stingray.ThinHash) (string, bool) { s, ok := pv.thinhashes[h]; return s, ok },
	}
	pv.previews.inspect.Load(inspect.Inspect(fileID, pv.lookupHash(fileID.Type), data, lk), data)
	pv.addDataViews(fileID, data[stingray.DataMain]) // fork (FORK.md 216-217)
}

// CanShowInspect tells whether ShowInspect would switch to the inspect view.
func (pv *AutoPreview) CanShowInspect() bool {
	return pv.activeID != (stingray.FileID{}) && pv.activeType != AutoPreviewInspect && pv.activeID.Type != ArmorSetTypeHash &&
		pv.activeID.Type != MissionTypeHash && pv.err == nil
}

// ShowInspect shows the bytes, names and text of the current file instead of
// its own preview, with a button back.
func (pv *AutoPreview) ShowInspect() {
	if !pv.CanShowInspect() {
		return
	}
	if !pv.previews.inspect.Loaded() {
		pv.loadInspect(pv.activeID)
	}
	pv.inspectBack = pv.activeType
	pv.activeType = AutoPreviewInspect
}

// Unit gives the unit preview state.
func (pv *AutoPreview) Unit() *UnitPreviewState { return pv.previews.unit }

// ArmorSetTypeHash marks a preview that shows an assembled armor set (Armor Set window):
// ActiveID() is then {Name: kit package archive, Type: ArmorSetTypeHash}.
var ArmorSetTypeHash = stingray.Sum("armor_set")

// ShowArmorSet assembles the armor set of the kit in the unit preview.
func (pv *AutoPreview) ShowArmorSet(kitID uint32, kitArchive stingray.Hash) bool {
	if !pv.previews.unit.LoadArmorSetByKit(kitID) {
		return false
	}
	pv.err = nil
	pv.activeType = AutoPreviewUnit
	pv.activeID = stingray.NewFileID(kitArchive, ArmorSetTypeHash)
	return true
}

func (pv *AutoPreview) UpdateAssetOverrides(entityInfo *entity.Entity) {
	if pv.activeType != AutoPreviewUnit {
		return
	}
	pv.previews.unit.UpdateAssetOverrides(entityInfo)
}

func (pv *AutoPreview) MaterialSettingsEmpty() bool {
	return pv.previews.material.SettingsEmpty()
}

func (pv *AutoPreview) MaterialSettingsVisible() bool {
	return pv.previews.material.SettingsVisible()
}

func (pv *AutoPreview) SetMaterialSettingsVisible(visible bool) {
	pv.previews.material.SetSettingsVisible(visible)
}

func (pv *AutoPreview) Debug() bool {
	return pv.debug
}

func (pv *AutoPreview) SetDebug(debug bool) {
	pv.debug = debug
}

func (pv *AutoPreview) Draw(name string) bool {
	if pv.err != nil {
		imutils.TextError(pv.err)
		if pv.previews.inspect.Loaded() {
			imgui.SeparatorText("What can be read anyway")
			pv.previews.inspect.Draw(name)
		}
		return true
	}
	rootPos := imgui.CursorPos()
	drawStart := time.Now()
	switch pv.activeType {
	case AutoPreviewEmpty:
		return false
	case AutoPreviewUnit:
		if !pv.drawEffectModel(name) {
			pv.previews.unit.Draw(name)
		}
	case AutoPreviewAudio:
		pv.previews.audio.Draw(name)
	case AutoPreviewVideo:
		pv.previews.video.Draw()
	case AutoPreviewTexture:
		pv.previews.texture.Draw(name)
	case AutoPreviewStrings:
		pv.previews.strings.Draw()
	case AutoPreviewPackage:
		pv.previews._package.Draw(name)
	case AutoPreviewMaterial:
		pv.previews.material.Draw(name)
	case AutoPreviewXAML:
		pv.previews.xaml.Draw(name)
	case AutoPreviewFont:
		pv.previews.font.Draw(name)
	case AutoPreviewBitmapFont:
		pv.previews.bitmapFont.Draw(name)
	case AutoPreviewParticles:
		pv.previews.particles.Draw(name)
	case AutoPreviewStateMachine:
		pv.previews.stateMachine.Draw(name)
	case AutoPreviewAnimation:
		pv.previews.animation.Draw(name)
	case AutoPreviewShaders:
		pv.previews.shaders.Draw(name)
	case AutoPreviewInspect:
		if pv.inspectBack != AutoPreviewEmpty {
			if imgui.SmallButton("< Back to the preview") {
				pv.activeType = pv.inspectBack
				pv.inspectBack = AutoPreviewEmpty
				return true
			}
		}
		pv.previews.inspect.Draw(name)
	default:
		panic("unhandled case")
	}
	if pv.debug {
		drawMs := time.Since(drawStart).Milliseconds()
		pv.drawTime = pv.drawTime - (pv.drawTime / 120.0) + (time.Since(drawStart).Seconds() / 120.0)
		text := fmt.Sprintf("Load took %vms\nDraw took %vms (%.2f fps)", pv.loadMs, drawMs, math.Min(1.0/pv.drawTime, 1000.0))
		size := imgui.CalcTextSize(text)
		rootPos.X = imgui.ContentRegionAvail().X - size.X - imgui.CurrentStyle().ItemInnerSpacing().X
		rootPos.Y += imgui.CurrentStyle().ItemInnerSpacing().Y
		imgui.SetCursorPos(rootPos)
		imgui.SetNextItemAllowOverlap()
		imutils.Textf(text)
	}
	return true
}

func (pv *AutoPreview) DrawSettings() bool {
	if pv.err != nil {
		return true
	}
	switch pv.activeType {
	case AutoPreviewEmpty:
		return false
	case AutoPreviewMaterial:
		pv.previews.material.DrawSettings()
	case AutoPreviewUnit:
		pv.previews.unit.DrawSettings()
	}
	return true
}
