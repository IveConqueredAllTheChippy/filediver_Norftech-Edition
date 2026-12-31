package app

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/text/cases"
	language_lib "golang.org/x/text/language"

	"github.com/gobwas/glob"
	"github.com/qmuntal/gltf"
	"github.com/xypwn/filediver/app/appconfig"
	datalib "github.com/xypwn/filediver/datalibrary"
	"github.com/xypwn/filediver/datalibrary/enum"
	"github.com/xypwn/filediver/dds"
	"github.com/xypwn/filediver/exec"
	"github.com/xypwn/filediver/extractor"
	extr_ah_bin "github.com/xypwn/filediver/extractor/ah_bin"
	extr_animation "github.com/xypwn/filediver/extractor/animation"
	extr_bik "github.com/xypwn/filediver/extractor/bink"
	extr_bitmapfont "github.com/xypwn/filediver/extractor/bitmapfont"
	extr_bones "github.com/xypwn/filediver/extractor/bones"
	extr_entity "github.com/xypwn/filediver/extractor/entity"
	extr_gamedata "github.com/xypwn/filediver/extractor/gamedata"
	extr_geogroup "github.com/xypwn/filediver/extractor/geometry_group"
	extr_inspect "github.com/xypwn/filediver/extractor/inspect"
	extr_level "github.com/xypwn/filediver/extractor/level"
	extr_material "github.com/xypwn/filediver/extractor/material"
	materialgeometry "github.com/xypwn/filediver/extractor/material_geometry"
	extr_package "github.com/xypwn/filediver/extractor/package"
	extr_physics "github.com/xypwn/filediver/extractor/physics"
	extr_prefab "github.com/xypwn/filediver/extractor/prefab"
	extr_ragdoll "github.com/xypwn/filediver/extractor/ragdoll"
	extr_shading_environment "github.com/xypwn/filediver/extractor/shading_environment"
	extr_speedtree "github.com/xypwn/filediver/extractor/speedtree"
	extr_state_machine "github.com/xypwn/filediver/extractor/state_machine"
	extr_strings "github.com/xypwn/filediver/extractor/strings"
	extr_texture "github.com/xypwn/filediver/extractor/texture"
	extr_timpani "github.com/xypwn/filediver/extractor/timpani"
	extr_ttf "github.com/xypwn/filediver/extractor/ttf"
	extr_unit "github.com/xypwn/filediver/extractor/unit"
	extr_wwise "github.com/xypwn/filediver/extractor/wwise"
	extr_xaml "github.com/xypwn/filediver/extractor/xaml"
	"github.com/xypwn/filediver/steampath"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/ah_bin"
	"github.com/xypwn/filediver/stingray/hd1"
	stingray_package "github.com/xypwn/filediver/stingray/package"
	"github.com/xypwn/filediver/stingray/shading_environment"
	stingray_strings "github.com/xypwn/filediver/stingray/strings"
	"github.com/xypwn/filediver/stingray/unit"
	stingray_material "github.com/xypwn/filediver/stingray/unit/material"
	"github.com/xypwn/filediver/tablekey"
	"github.com/xypwn/filediver/util"
)

// Returns error if steam path couldn't be found.
func DetectGameDir() (string, error) {
	dir, err := steampath.GetAppPath("553850", "Helldivers 2")
	if err != nil {
		// fork, FORK.md 127: Steam's list doesn't always have the game
		if found, findErr := steampath.FindApp("553850", "Helldivers 2", VerifyGameDir); findErr == nil {
			return found, nil
		}
	}
	return dir, err
}

func VerifyGameDir(path string) error {
	if info, err := os.Stat(path); err != nil || !info.IsDir() {
		return fmt.Errorf("invalid game directory: %v: not a directory", path)
	}
	if info, err := os.Stat(filepath.Join(path, "settings.ini")); err == nil && info.Mode().IsRegular() {
		// We were given the "data" directory => go back
		path = filepath.Dir(path)
	}
	if info, err := os.Stat(filepath.Join(path, gameDataFolderName(path), "settings.ini")); err != nil || !info.Mode().IsRegular() {
		return fmt.Errorf("invalid game directory: %v: valid data directory not found", path)
	}
	return nil
}

type App struct {
	Hashes             map[stingray.Hash]string
	ThinHashes         map[stingray.ThinHash]string
	ArmorSets          map[stingray.Hash]datalib.ArmorSet
	ArmorSetsSource    string         // where ArmorSets came from (this build's tables, or embedded live copy)
	HD1Assemblies      []hd1.Assembly // fork (FORK.md 128): mounted parts of the first game
	EntitySource       string         // where mounts, units and visibility masks come from (see entity_data.go)
	SkinOverrideGroups []datalib.UnitSkinOverrideGroup
	WeaponPaintSchemes []datalib.WeaponCustomizableItem
	AttachmentSlots    map[stingray.Hash]enum.WeaponCustomizationSlot
	EntityVarMapping   shading_environment.ShadingEnvironmentEntityToShaderMapping
	Planets            map[string]datalib.PlanetData
	PlanetOverrides    datalib.PlanetOverridesMap
	PlanetRegionsMap   map[stingray.ThinHash]datalib.GenerationRegionVariantList
	EnvironmentMap     map[enum.PlanetType]datalib.EnvironmentSettings
	AssetOverrides     *map[stingray.FileID]stingray.FileID
	DataDir            *stingray.DataDir
	Language           stingray.ThinHash
	LanguageMap        map[uint32]string
	Metadata           map[stingray.FileID]FileMetadata
	GameBuildInfo      *ah_bin.BuildInfo
}

func getLowerCaser(language stingray.ThinHash) cases.Caser {
	languageTag, contains := stingray_strings.LanguageHashToLanguageTag[language]
	if !contains {
		languageTag = language_lib.English
	}
	return cases.Lower(languageTag)
}

func getFileMetadata(dataDir *stingray.DataDir) map[stingray.FileID]FileMetadata {
	metadata := make(map[stingray.FileID]FileMetadata, len(dataDir.Files))
	for fileID := range dataDir.Files {
		meta := FileMetadata{
			AvailableFields: make(map[string]bool),
			Name:            fileID.Name,
			Type:            fileID.Type,
		}
		for _, info := range dataDir.Files[fileID] {
			meta.Archives = append(meta.Archives, info.ArchiveID)
		}
		meta.addAvailableFields("Name", "Type", "Archives")
		switch fileID.Type {
		case stingray.Sum("texture"):
			const stingrayHeaderSize = 0xc0
			const textureHeaderSize = stingrayHeaderSize + 0x04 /*DDS magic*/ + 0x7c /*DDS header*/ + 0x14 /*DXT10 header*/
			b, err := dataDir.ReadAtMost(fileID, stingray.DataMain, textureHeaderSize)
			if err != nil {
				// ignore for now
				continue
			}
			bR := bytes.NewReader(b)
			if _, err := bR.Seek(stingrayHeaderSize, io.SeekCurrent); err != nil {
				// ignore for now
				continue
			}
			info, err := dds.DecodeInfo(bR)
			if err != nil {
				// ignore for now
				continue
			}
			meta.Width = int(info.Header.Width)
			meta.Height = int(info.Header.Height)
			meta.Format = info.DXT10Header.DXGIFormat.String()
			meta.addAvailableFields("Width", "Height", "Format")
		case stingray.Sum("strings"):
			b, err := dataDir.ReadAtMost(fileID, stingray.DataMain, 0x10)
			if err != nil {
				// ignore for now
				continue
			}
			hdr, err := stingray_strings.LoadHeader(bytes.NewReader(b))
			if err != nil {
				// ignore for now
				continue
			}
			meta.Language = hdr.Language
			meta.addAvailableFields("Language")
		case stingray.Sum("material"):
			b, err := dataDir.Read(fileID, stingray.DataMain)
			if err != nil {
				// ignore for now
				continue
			}
			mat, err := stingray_material.LoadMain(bytes.NewReader(b))
			if err != nil {
				// ignore for now
				continue
			}
			slots := make([]stingray.ThinHash, 0)
			textures := make([]stingray.Hash, 0)
			if mat.Textures != nil {
				slots = slices.Collect(maps.Keys(mat.Textures))
				textures = slices.Collect(maps.Values(mat.Textures))
			}
			meta.BaseMaterial = mat.BaseMaterial
			meta.TextureSlots = slots
			meta.TextureNames = textures
			meta.MaterialVersion = int(mat.Version)
			meta.addAvailableFields("BaseMaterial")
			meta.addAvailableFields("MaterialVersion")
			meta.addAvailableFields("TextureSlots")
			meta.addAvailableFields("TextureNames")
		case stingray.Sum("unit"):
			b, err := dataDir.Read(fileID, stingray.DataMain)
			if err != nil {
				// ignore for now
				continue
			}
			unitInfo, err := unit.LoadInfo(bytes.NewReader(b))
			if err != nil {
				continue
			}
			meta.Bones = unitInfo.BonesHash
			meta.StateMachine = unitInfo.StateMachine
			meta.GeometryGroup = unitInfo.GeometryGroup
			meta.MeshMaterials = make([]stingray.Hash, 0)
			meta.MaterialSlots = make([]stingray.ThinHash, 0)
			for key, value := range unitInfo.Materials {
				meta.MaterialSlots = append(meta.MaterialSlots, key)
				meta.MeshMaterials = append(meta.MeshMaterials, value)
			}
			meta.addAvailableFields("MeshMaterials", "MaterialSlots", "Bones", "StateMachine", "GeometryGroup")
		}
		metadata[fileID] = meta
	}
	return metadata
}

func LoadSkinOverrides(dataDir *stingray.DataDir, languageMap map[uint32]string) ([]datalib.UnitSkinOverrideGroup, error) {
	var getResource datalib.GetResourceFunc = func(id stingray.FileID, typ stingray.DataType) (data []byte, exists bool, err error) {
		fileInfo, ok := dataDir.Files[id]
		if !ok || !fileInfo[0].Exists(typ) {
			return nil, false, nil
		}
		exists = true
		data, err = dataDir.Read(id, typ)
		return
	}

	customizationSettings, err := datalib.ParseUnitCustomizationSettings(getResource, languageMap)
	if err != nil {
		return nil, fmt.Errorf("error parsing unit customization settings: %v\n", err)
	}

	var hellpodIdx int = -1
	var hellpodRackIdx int = -1
	for i := range customizationSettings {
		if customizationSettings[i].CollectionType == datalib.CollectionHellpod {
			hellpodIdx = i
		} else if customizationSettings[i].CollectionType == datalib.CollectionHellpodRack {
			hellpodRackIdx = i
		}
	}
	if hellpodIdx != -1 && hellpodRackIdx != -1 {
		for i := range customizationSettings[hellpodRackIdx].Skins {
			customizationSettings[hellpodRackIdx].Skins[i].Name = customizationSettings[hellpodIdx].Skins[i].Name
			for j, ammoRack := range customizationSettings[hellpodRackIdx].Skins[i].Customization.MaterialsTexturesOverrides {
				if ammoRack.MaterialID == stingray.Sum("m_ammo_rack").Thin() || ammoRack.MaterialID.Value == 0xefd45abb {
					// Rattlesnake overrides the wrong material ids, fix it so they use the correct ones
					customizationSettings[hellpodRackIdx].Skins[i].Customization.MaterialsTexturesOverrides[j].MaterialID = stingray.Sum("m_rack").Thin()
				}
			}
		}
	}

	skinOverrideGroups := make([]datalib.UnitSkinOverrideGroup, 0)
	for _, setting := range customizationSettings {
		skinOverrideGroups = append(skinOverrideGroups, setting.GetSkinOverrideGroup())
	}

	return skinOverrideGroups, nil
}

func LoadPaintSchemes(dataDir *stingray.DataDir, languageMap map[uint32]string) ([]datalib.WeaponCustomizableItem, error) {
	var getResource datalib.GetResourceFunc = func(id stingray.FileID, typ stingray.DataType) (data []byte, exists bool, err error) {
		fileInfo, ok := dataDir.Files[id]
		if !ok || !fileInfo[0].Exists(typ) {
			return nil, false, nil
		}
		exists = true
		data, err = dataDir.Read(id, typ)
		return

	}

	weaponCustomizations, err := datalib.ParseWeaponCustomizationSettings(getResource, languageMap)
	if err != nil {
		return nil, fmt.Errorf("error parsing weapon customization settings: %v", err)
	}

	for _, customization := range weaponCustomizations {
		if len(customization.Items) == 0 || len(customization.Items[0].Slots) == 0 {
			continue
		}
		if customization.Items[0].Slots[0] == enum.WeaponCustomizationSlot_PaintScheme {
			return customization.Items, nil
		}
	}

	return nil, fmt.Errorf("could not find any weapon customization settings?")
}

func LoadAttachmentSlots(dataDir *stingray.DataDir, languageMap map[uint32]string, lookupHash datalib.HashLookup) (map[stingray.Hash]enum.WeaponCustomizationSlot, error) {
	var getResource datalib.GetResourceFunc = func(id stingray.FileID, typ stingray.DataType) (data []byte, exists bool, err error) {
		fileInfo, ok := dataDir.Files[id]
		if !ok || !fileInfo[0].Exists(typ) {
			return nil, false, nil
		}
		exists = true
		data, err = dataDir.Read(id, typ)
		return

	}

	weaponCustomizations, err := datalib.ParseWeaponCustomizationSettings(getResource, languageMap)
	if err != nil {
		return nil, fmt.Errorf("error parsing weapon customization settings: %v", err)
	}

	result := make(map[stingray.Hash]enum.WeaponCustomizationSlot)
	for _, customization := range weaponCustomizations {
		if len(customization.Items) == 0 || len(customization.Items[0].Slots) == 0 {
			continue
		}
		if customization.Items[0].Slots[0] == enum.WeaponCustomizationSlot_AmmoType ||
			customization.Items[0].Slots[0] == enum.WeaponCustomizationSlot_AmmoTypeAlternate ||
			customization.Items[0].Slots[0] == enum.WeaponCustomizationSlot_Internals ||
			customization.Items[0].Slots[0] == enum.WeaponCustomizationSlot_Triggers ||
			customization.Items[0].Slots[0] == enum.WeaponCustomizationSlot_PaintScheme {
			// These slots don't have units that will be overwritten
			continue
		}
		for _, item := range customization.Items {
			if item.AddPath.Value == 0x0 || item.Archive.Value == 0x0 {
				continue
			}
			_, ok := dataDir.Files[stingray.NewFileID(item.AddPath, stingray.Sum("unit"))]
			// Some items in the settings just use the unit path as the add path, others are indirect and use the package
			unitHashes := []stingray.Hash{item.AddPath}
			if !ok {
				archiveData, exists, err := getResource(stingray.NewFileID(item.Archive, stingray.Sum("package")), stingray.DataMain)
				if !exists || err != nil {
					return nil, fmt.Errorf("failed to load package file %v: %v", lookupHash(item.Archive), err)
				}
				archive, err := stingray_package.LoadPackage(bytes.NewReader(archiveData))
				if err != nil {
					return nil, fmt.Errorf("failed to parse package file %v: %v", lookupHash(item.Archive), err)
				}
				clear(unitHashes)
				for _, item := range archive.Items {
					if item.Type == stingray.Sum("unit") {
						unitHashes = append(unitHashes, item.Name)
					}
				}
			}
			//fmt.Printf("Adding %v: %v to attachment slots\n", lookupHash(unitHash), item.Slots[0].String())

			if len(unitHashes) == 0 {
				return nil, fmt.Errorf("expected each attachment to have at least some unit hash: %v", item.AddPath.String())
			}

			for _, unitHash := range unitHashes {
				if _, contains := result[unitHash]; contains {
					continue
					//return nil, fmt.Errorf("expected each attachment to appear only once in weapon customization settings: %v", item.AddPath.String())
				}
				// smg underbarrel flamerthrower canister doesn't have its own weapon customization setting, so we have to set it manually
				if unitHash == stingray.Sum("content/fac_helldivers/equipment/attachment/magazine/smg_flamer_cannister") {
					result[unitHash] = enum.WeaponCustomizationSlot_Magazine
					continue
				}
				result[unitHash] = item.Slots[0]
			}
		}
	}

	return result, nil
}

func LoadEntityVariableMappings(dataDir *stingray.DataDir) (entityVarMapping shading_environment.ShadingEnvironmentEntityToShaderMapping) {
	shadingEnvironmentMappings, err := shading_environment.LoadMappingsFromDataDir(dataDir)
	if err == nil {
		entityVarMapping = make(shading_environment.ShadingEnvironmentEntityToShaderMapping)
		for _, mapping := range shadingEnvironmentMappings {
			maps.Copy(entityVarMapping, mapping.ToEntityMap())
		}
	}
	return
}

// Load configures game data loading for a caller with special needs (the GUI's batch
// kit render sets it once, before loading). The zero value is a normal load.
var Load struct {
	// Quick skips the per-file metadata and, because the result is then incomplete,
	// the cache write.
	Quick bool
	// Trace, when set, is called with the name of each finished load step.
	Trace func(step string)
}

func trace(step string) {
	if Load.Trace != nil {
		Load.Trace(step)
	}
}

// Open game dir and read metadata.
func OpenGameDir(
	ctx context.Context, gameDir string,
	hashStrings []string, thinhashes []string,
	language stingray.ThinHash, onProgress func(task string, curr, total int),
	// If useCache, cacheDir is used as the directory for the
	// cache key and cache data files.
	// cacheFilediverVersion is must be the current filediver version.
	useCache bool, cacheDir string,
) (*App, error) {

	var cacheKey CacheKey
	var cacheData CacheData
	if useCache {
		onProgress("reading cache", 0, 0)
		var err error
		cacheKey, cacheData, err = readCache(gameDir, cacheDir)
		if err != nil {
			return nil, err
		}
	}

	dataPath := filepath.Join(gameDir, gameDataFolderName(gameDir))
	var dataDir *stingray.DataDir
	if cacheData.Valid && cacheData.DataDir != nil {
		dataDir = cacheData.DataDir
		// the file system is not part of the cache
		dataDir.FS = os.DirFS(dataPath)
		dataDir.Path = dataPath
	} else {
		cacheData.Valid = false
		var err error
		dataDir, err = stingray.OpenDataDir(ctx, dataPath, func(curr, total int) {
			onProgress("reading data folder", curr, total)
		})
		if err != nil {
			return nil, err
		}
	}

	onProgress("processing data", 0, 0)

	a, err := openGameData(dataDir, hashStrings, thinhashes, language, cacheData)
	if err != nil {
		return nil, err
	}

	// (a quick load skips the file metadata, so its result is not cached)
	if useCache && !cacheData.Valid && !Load.Quick {
		onProgress("writing cache", 0, 0)
		dd := *dataDir
		dd.FS = nil // an interface; reopened from the game folder on load
		if err := writeCache(cacheDir, cacheKey, CacheData{
			Valid:              true,
			Metadata:           a.Metadata,
			DataDir:            &dd,
			SkinOverrideGroups: a.SkinOverrideGroups,
		}); err != nil {
			return nil, err
		}
		onProgress("done", 0, 0)
	}
	return a, nil
}

// OpenGameData reads game metadata from an already opened data directory,
// for example one opened with [stingray.OpenDataDirFS].
func OpenGameData(dataDir *stingray.DataDir, hashStrings []string, thinhashes []string, language stingray.ThinHash) (*App, error) {
	return openGameData(dataDir, hashStrings, thinhashes, language, CacheData{})
}

// openGameData is [OpenGameData]; parts found in cache are taken from there
// when cache.Valid.
func openGameData(dataDir *stingray.DataDir, hashStrings []string, thinhashes []string, language stingray.ThinHash, cache CacheData) (*App, error) {
	var err error
	trace("OpenDataDir done")
	if dataDir.IsHD1 {
		return openHD1GameData(dataDir, hashStrings, thinhashes, language, cache), nil
	}
	hashesMap := make(map[stingray.Hash]string)
	for _, h := range hashStrings {
		hashesMap[stingray.Sum(h)] = h
	}
	trace("wwise hashes + hash list")
	thinHashesMap := make(map[stingray.ThinHash]string)
	for _, h := range thinhashes {
		thinHashesMap[stingray.Sum(h).Thin()] = h
	}

	mapping := stingray_strings.LoadLanguageMap(dataDir, language)
	trace("language map")

	buildInfo, err := ah_bin.LoadFromDataDir(dataDir)
	if err != nil && err != ah_bin.NotFound {
		// Fork item 75: a folder made from parts of a build (a lean download, an
		// exported archive) may list the build info file without its data; the
		// build info is only a label, so carry on without it.
		fmt.Fprintf(os.Stderr, "[WARNING] game build info: %v\n", err)
		buildInfo = nil
	}

	trace("build info")
	lookupHash := func(hash stingray.Hash) string {
		if name, ok := hashesMap[hash]; ok {
			return name
		}
		return hash.String()
	}

	lookupThinHash := func(hash stingray.ThinHash) string {
		if name, ok := thinHashesMap[hash]; ok {
			return name
		}
		return hash.String()
	}

	lookupString := func(stringId uint32) string {
		if stringId == 0 {
			return ""
		}
		if name, ok := mapping[stringId]; ok {
			return name
		}
		return strconv.FormatUint(uint64(stringId), 10)
	}

	// Armor sets: the opened build's own tables when they can be read (plain in release
	// builds, sealed later: see game_tables.go), else filediver's embedded live copies.
	var passives map[uint32]datalib.HelldiverCustomizationPassiveBonusSettings
	var armorSets map[stingray.Hash]datalib.ArmorSet
	armorSetsSource := "embedded (live)"
	keys, kerr := tablekey.FromEnvOptional()
	if kerr != nil {
		fmt.Fprintf(os.Stderr, "[WARNING] key file: %v\n", kerr)
	}
	// Mounts, units and visibility masks: the opened build's own (see entity_data.go).
	entitySource := useBuildEntityData(dataDir.FS, keys)
	if entitySource == "" {
		entitySource = "embedded (live)"
	}
	fmt.Fprintf(os.Stderr, "[INFO] mounts, units and damage masks from %v\n", entitySource)
	if d, source := useBuildKitData(dataDir.FS, keys); d != nil {
		_, armorSets = d.Resolve(mapping, lookupHash, lookupThinHash, lookupString)
		armorSetsSource = source
	}
	if armorSets == nil {
		passives, err = datalib.LoadPassiveBonusDefinitions(lookupHash, lookupThinHash, lookupString)
		if err != nil {
			return nil, fmt.Errorf("error loading passive bonus definitions: %v", err)
		}
		armorSets, err = datalib.LoadArmorSetDefinitions(mapping, passives)
		if err != nil {
			return nil, fmt.Errorf("error loading armor set definitions: %v", err)
		}
	}
	if n := addPackageKits(dataDir, armorSets, lookupHash); n > 0 {
		armorSetsSource += fmt.Sprintf(" + %v new kits from their packages", n)
	}
	fmt.Fprintf(os.Stderr, "[INFO] armor sets: %v kits from %v\n", len(armorSets), armorSetsSource)

	var skinOverrideGroups []datalib.UnitSkinOverrideGroup
	if cache.Valid {
		skinOverrideGroups = cache.SkinOverrideGroups
	} else {
		skinOverrideGroups, err = LoadSkinOverrides(dataDir, mapping)
		if err != nil {
			// Optional cosmetic metadata; older game builds use other layouts.
			fmt.Fprintf(os.Stderr, "[WARNING] skipping skin overrides: %v\n", err)
			skinOverrideGroups = nil
		}
	}

	trace("skin overrides")
	weaponPaintSchemes, err := LoadPaintSchemes(dataDir, mapping)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[WARNING] skipping weapon paint schemes: %v\n", err)
		weaponPaintSchemes = nil
	}
	trace("paint schemes")
	attachmentSlots, err := LoadAttachmentSlots(dataDir, mapping, lookupHash)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[WARNING] skipping weapon attachment slots: %v\n", err)
		attachmentSlots = make(map[stingray.Hash]enum.WeaponCustomizationSlot)
	}

	trace("attachment slots")
	entityVarMapping := LoadEntityVariableMappings(dataDir)
	trace("entity variable mappings")

	trace("before planet data")
	planetData, err := datalib.LoadPlanetData(lookupHash, lookupThinHash, lookupString)
	if err != nil {
		return nil, fmt.Errorf("error loading planet data: %v", err)
	}
	planetMap := make(map[string]datalib.PlanetData)
	caser := getLowerCaser(language)
	for _, planet := range planetData {
		if planet.PlanetNameLoc == "" {
			continue
		}
		planetNameLower := caser.String(planet.PlanetNameLoc)
		planetMap[planetNameLower] = planet
	}
	planetOverrides, err := datalib.LoadPlanetOverrideSettings(lookupHash, lookupThinHash, lookupString)
	if err != nil {
		return nil, fmt.Errorf("error loading planet overrides data: %v", err)
	}
	planetOverridesMap := make(datalib.PlanetOverridesMap)
	for _, override := range planetOverrides {
		maps.Copy(planetOverridesMap, override.ToMap())
	}

	environmentSettings, err := datalib.LoadEnvironmentSettings()
	if err != nil {
		return nil, fmt.Errorf("error loading environment settings: %v", err)
	}
	environmentMap := make(map[enum.PlanetType]datalib.EnvironmentSettings)
	for _, setting := range environmentSettings {
		environmentMap[setting.PlanetType] = setting
	}

	planetRegionMappings := make(map[stingray.ThinHash]datalib.GenerationRegionVariantList)
	regionGroups, err := datalib.LoadRegionGroups(lookupHash, lookupThinHash, lookupString)
	if err == nil {
		for _, group := range regionGroups {
			maps.Copy(planetRegionMappings, group.RegionsMap())
		}
	}

	var assetOverrides map[stingray.FileID]stingray.FileID

	// per-file metadata (only used by the browser's filters) takes minutes to read; a quick load skips it
	fileMetadata := map[stingray.FileID]FileMetadata(nil)
	if cache.Valid {
		fileMetadata = cache.Metadata
	} else if !Load.Quick {
		fileMetadata = getFileMetadata(dataDir)
	}
	trace("OpenGameDir done")
	return &App{
		Hashes:             hashesMap,
		ThinHashes:         thinHashesMap,
		ArmorSets:          armorSets,
		ArmorSetsSource:    armorSetsSource,
		EntitySource:       entitySource,
		SkinOverrideGroups: skinOverrideGroups,
		WeaponPaintSchemes: weaponPaintSchemes,
		AttachmentSlots:    attachmentSlots,
		EntityVarMapping:   entityVarMapping,
		Planets:            planetMap,
		PlanetOverrides:    planetOverridesMap,
		PlanetRegionsMap:   planetRegionMappings,
		EnvironmentMap:     environmentMap,
		AssetOverrides:     &assetOverrides,
		DataDir:            dataDir,
		Language:           language,
		LanguageMap:        mapping,
		Metadata:           fileMetadata,
		GameBuildInfo:      buildInfo,
	}, nil
}

func (a *App) hashNameVariationsForMatch(h stingray.Hash) []string {
	res := []string{
		h.StringEndian(binary.LittleEndian),
		h.StringEndian(binary.BigEndian),
		"0x" + h.StringEndian(binary.BigEndian),
		"0x" + strings.TrimLeft(h.StringEndian(binary.BigEndian), "0"),
		strings.ToUpper(h.StringEndian(binary.LittleEndian)),
		strings.ToUpper(h.StringEndian(binary.BigEndian)),
		"0x" + strings.ToUpper(h.StringEndian(binary.BigEndian)),
		"0x" + strings.ToUpper(strings.TrimLeft(h.StringEndian(binary.BigEndian), "0")),
	}
	if name, ok := a.Hashes[h]; ok {
		res = append(res, name)
	}
	return res
}

func (a *App) matchFileID(id stingray.FileID, glb glob.Glob, nameOnly bool) bool {
	nameVariations := a.hashNameVariationsForMatch(id.Name)

	var typeVariations []string
	if !nameOnly {
		typeVariations = a.hashNameVariationsForMatch(id.Type)
	}

	for _, name := range nameVariations {
		if nameOnly {
			if glb.Match(name) {
				return true
			}
		} else {
			for _, typ := range typeVariations {
				if glb.Match(name + "." + typ) {
					return true
				}
			}
		}
	}

	return false
}

func (a *App) MatchingFiles(
	includeGlob string,
	excludeGlob string,
	includeOnlyTypes []string,
	includeArchiveIDs []stingray.Hash,
	metadataFilter string,
	infof func(format string, args ...any),
) (
	map[stingray.FileID]struct{},
	error,
) {
	var inclGlob glob.Glob
	inclGlobNameOnly := !strings.Contains(includeGlob, ".")
	if includeGlob != "" {
		var err error
		inclGlob, err = glob.Compile(includeGlob)
		if err != nil {
			return nil, err
		}
	}
	var exclGlob glob.Glob
	exclGlobNameOnly := !strings.Contains(excludeGlob, ".")
	if excludeGlob != "" {
		var err error
		exclGlob, err = glob.Compile(excludeGlob)
		if err != nil {
			return nil, err
		}
	}
	var metadataFilterProg *FilterExprProgram
	if metadataFilter != "" {
		var err error
		metadataFilterProg, err = CompileMetadataFilterExpr(metadataFilter)
		if err != nil {
			return nil, err
		}
	}

	var includeArchiveFiles map[stingray.FileID]struct{} = make(map[stingray.FileID]struct{})
	for _, includeArchiveID := range includeArchiveIDs {
		files, ok := a.DataDir.Archives[includeArchiveID]
		if !ok {
			return nil, fmt.Errorf("archive %v does not exist", includeArchiveID.String())
		}
		for _, f := range files {
			includeArchiveFiles[f] = struct{}{}
		}
		if _, contains := a.ArmorSets[includeArchiveID]; !contains {
			continue
		}
		if a.ArmorSets[includeArchiveID].Type == datalib.KitCape {
			typeVariations := a.hashNameVariationsForMatch(stingray.Sum("unit"))
			if len(includeOnlyTypes) == 0 || slices.ContainsFunc(includeOnlyTypes, func(includedType string) bool {
				return slices.Contains(typeVariations, includedType)
			}) {
				infof("Archive of cape '%v' detected, adding cape units to export", util.PrettyTitleCase(a.ArmorSets[includeArchiveID].Name))
				includeArchiveFiles[stingray.NewFileID(stingray.Sum("content/fac_helldivers/capes/medium_cape"), stingray.Sum("unit"))] = struct{}{}
				includeArchiveFiles[stingray.NewFileID(stingray.Sum("content/fac_helldivers/capes/shock_trooper_cape"), stingray.Sum("unit"))] = struct{}{}
			}
		}
	}

	res := make(map[stingray.FileID]struct{})
	for id := range a.DataDir.Files {
		shouldIncl := true
		if len(includeArchiveIDs) != 0 {
			if _, ok := includeArchiveFiles[id]; !ok {
				shouldIncl = false
			}
		}
		if len(includeOnlyTypes) != 0 {
			typeVariations := a.hashNameVariationsForMatch(id.Type)
			// fork (FORK.md 211): one matching type is enough; it used to need all of them
			if !slices.ContainsFunc(includeOnlyTypes, func(includedType string) bool {
				return slices.Contains(typeVariations, includedType)
			}) {
				continue
			}
		}
		if includeGlob != "" {
			// Include all files in archive even if they don't match the includeGlob - includeGlob will only add files to read
			shouldIncl = (len(includeArchiveIDs) != 0 && shouldIncl) || a.matchFileID(id, inclGlob, inclGlobNameOnly)
		}
		if excludeGlob != "" {
			if a.matchFileID(id, exclGlob, exclGlobNameOnly) {
				shouldIncl = false
			}
		}
		if metadataFilterProg != nil && shouldIncl {
			matches, err := MetadataFilterExprMatches(metadataFilterProg, a.Metadata[id])
			if err != nil {
				return nil, err
			}
			if !matches {
				shouldIncl = false
			}
		}
		if !shouldIncl {
			continue
		}

		res[id] = struct{}{}
	}

	return res, nil
}

// Prints hash if human-readable name is unknown.
func (a *App) LookupHash(hash stingray.Hash) string {
	if name, ok := a.Hashes[hash]; ok {
		return name
	}
	return hash.String()
}

// Prints hash if human-readable name is unknown.
func (a *App) LookupThinHash(hash stingray.ThinHash) string {
	if name, ok := a.ThinHashes[hash]; ok {
		return name
	}
	return hash.String()
}

// Prints string if string id is known.
func (a *App) LookupString(stringId uint32) string {
	if name, ok := a.LanguageMap[stringId]; ok {
		return name
	}
	if stringId == 0 {
		return ""
	}
	return strconv.FormatUint(uint64(stringId), 10)
}

func (a *App) GetPlanet(planetName string, city bool) *datalib.PlanetData {
	caser := getLowerCaser(a.Language)
	planetName = caser.String(planetName)
	var planet datalib.PlanetData
	var contains bool
	if planet, contains = a.Planets[planetName]; !contains {
		return nil
	}
	return &planet
}

func (a *App) GetAssetOverrides(planetName string, city bool) map[stingray.FileID]stingray.FileID {
	planet := a.GetPlanet(planetName, city)
	if planet == nil {
		return nil
	}
	return planet.AssetOverrides(a.PlanetOverrides, city)
}

func (a *App) UpdateAssetOverrides(planetName string, city bool) {
	assetOverrides := a.GetAssetOverrides(planetName, city)
	*a.AssetOverrides = assetOverrides
}

func getSourceExtractFunc(extrCfg appconfig.Config, typ string) (extr extractor.ExtractFunc) {
	switch extrCfg.Raw.Format {
	case "main":
		extr = extractor.ExtractFuncRawSingleType(typ, stingray.DataMain)
	case "stream":
		extr = extractor.ExtractFuncRawSingleType(typ, stingray.DataStream)
	case "gpu":
		extr = extractor.ExtractFuncRawSingleType(typ, stingray.DataGPU)
	case "combined":
		extr = extractor.ExtractFuncRawCombined(typ)
	default:
		extr = extractor.ExtractFuncRaw(typ)
	}
	return
}

// Returns path to extracted file/directory.
func (a *App) ExtractFile(ctx context.Context, id stingray.FileID, outDir string, extrCfg appconfig.Config, runner *exec.Runner, gltfDoc *gltf.Document, archiveIDs []stingray.Hash, printer Printer, statusf func(format string, args ...any)) ([]string, error) {
	if ctxErr := ctx.Err(); errors.Is(ctxErr, context.Canceled) {
		return nil, ctxErr
	}

	typ := a.LookupHash(id.Type)

	typeFormats := appconfig.GetTypeFormats(extrCfg)
	extrFormat := typeFormats[typ]

	var extr extractor.ExtractFunc
	if extrFormat == "raw" {
		extr = getSourceExtractFunc(extrCfg, typ)
	} else {
		switch typ {
		case "animation":
			extr = extr_animation.ExtractAnimationJson
		case "bik", "bk2":
			if extrFormat == "bik" || extrFormat == "bk2" {
				extr = extr_bik.ExtractBink(typ)
			} else {
				extr = extr_bik.ConvertBinkToMP4(typ)
			}
		case "wwise_stream":
			if extrFormat == "wwise" {
				extr = extr_wwise.ExtractWem
			} else {
				extr = extr_wwise.ConvertWem
			}
		case "wwise_bank":
			if extrFormat == "wwise" {
				extr = extr_wwise.ExtractBnk
			} else {
				extr = extr_wwise.ConvertBnk
			}
		case "timpani_bank": // fork (FORK.md 125): Helldivers 1
			extr = extr_timpani.ExtractBank
		case "material":
			if extrFormat == "folder" {
				extr = extr_material.ConvertToFolder
			} else {
				extr = materialgeometry.Convert(gltfDoc)
			}
		case "unit":
			extr = extr_unit.Convert(gltfDoc)
		case "geometry_group":
			extr = extr_geogroup.Convert(gltfDoc)
		case "prefab":
			if extrFormat == "model" && typeFormats["unit"] == "raw" {
				extr = getSourceExtractFunc(extrCfg, typ)
			} else {
				extr = extr_prefab.Convert(gltfDoc)
			}
		case "level":
			if extrFormat == "model" && typeFormats["unit"] == "raw" {
				extr = getSourceExtractFunc(extrCfg, typ)
			} else {
				extr = extr_level.Convert(gltfDoc)
			}
		case "speedtree":
			if extrFormat == "model" && typeFormats["unit"] == "raw" {
				extr = getSourceExtractFunc(extrCfg, typ)
			} else {
				extr = extr_speedtree.Convert(gltfDoc)
			}
		case "texture":
			if extrFormat == "dds" {
				extr = extr_texture.ExtractDDS
			} else {
				extr = extr_texture.ConvertToPNG
			}
		case "state_machine":
			extr = extr_state_machine.ExtractStateMachineJson
		case "strings":
			extr = extr_strings.ExtractStringsJSON
		case "package":
			extr = extr_package.ExtractPackageJSON
		case "bones":
			extr = extr_bones.ExtractBonesJSON
		case "ah_bin":
			extr = extr_ah_bin.ExtractAhBinJSON
		case "entity":
			extr = extr_entity.ExtractEntityJSON
		case "shading_environment":
			extr = extr_shading_environment.ExtractShadingEnvironmentJSON
		case "shading_environment_mapping":
			extr = extr_shading_environment.ExtractShadingEnvironmentMappingJSON
		case "xaml":
			if extrFormat == "svg" {
				extr = extr_xaml.ExtractSVG
			} else {
				extr = extr_xaml.ExtractXAML
			}
		case "ttf":
			extr = extr_ttf.ExtractTTF
		case "otf":
			extr = extr_ttf.ExtractOTF
		case "lua":
			extr = extr_inspect.ExtractLua
		case "ragdoll_profile": // fork (FORK.md 174)
			extr = extr_ragdoll.Extract
		case "physics":
			extr = extr_physics.ExtractCollision(extrFormat != "json") // fork (FORK.md 211)
		case "font": // fork (FORK.md 212)
			extr = extr_gamedata.Font
			if a.DataDir.IsHD1 { // fork (FORK.md 130)
				extr = extr_bitmapfont.Extract
			}
		case "texture_atlas":
			extr = extr_gamedata.Atlas
		case "camera_shake": // fork (FORK.md 213)
			extr = extr_gamedata.CameraShake
		case "hash_lookup", "geleta", "wwise_properties", "network_config": // fork (FORK.md 214)
			extr = extr_gamedata.Tables(typ, getSourceExtractFunc(extrCfg, typ), false)
		case "vector_field", "renderable":
			extr = extr_gamedata.Tables(typ, getSourceExtractFunc(extrCfg, typ), true)
		case "havok_physics_properties": // fork (FORK.md 215)
			extr = extr_gamedata.Both(extr_gamedata.Tables(typ, getSourceExtractFunc(extrCfg, typ), false),
				extr_gamedata.Havok(typ, getSourceExtractFunc(extrCfg, typ)))
		case "havok_ai_properties", "ik_skeleton":
			extr = extr_gamedata.Havok(typ, getSourceExtractFunc(extrCfg, typ))
		case "cloth": // fork (FORK.md 265)
			extr = extr_gamedata.Both(extr_gamedata.ClothOBJ, extr_gamedata.Havok(typ, getSourceExtractFunc(extrCfg, typ)))
		case "config", "render_config": // fork (FORK.md 102)
			extr = extr_inspect.ExtractConfigJSON(typ)
		case "mouse_cursor":
			extr = extr_inspect.ExtractCursorPNG
		case "runtime_font":
			extr = extr_inspect.ExtractRuntimeFont
		case "shader_library", "shader_library_group":
			extr = extr_inspect.ExtractShaderLibrary(getSourceExtractFunc(extrCfg, typ), typ)
		case "wwise_dep":
			extr = extr_inspect.ExtractWwiseDepJSON
		case "wwise_metadata": // fork (FORK.md 103)
			extr = extr_inspect.ExtractWwiseMetadataTSV
		default:
			// fork (FORK.md 101): every type without a converter of its own gets a readable
			// report (.txt and .json) next to its raw data
			extr = extr_inspect.WithReport(getSourceExtractFunc(extrCfg, typ), typ)
		}
	}
	return a.ExtractFileCustom(ctx, id, outDir, extrCfg, runner, archiveIDs, printer, statusf, extr)
}

// ExtractFileCustom runs a given extractor on id with the same context setup as ExtractFile
// (output path, planet overrides, entity material overrides, cleanup on error).
func (a *App) ExtractFileCustom(ctx context.Context, id stingray.FileID, outDir string, extrCfg appconfig.Config, runner *exec.Runner, archiveIDs []stingray.Hash, printer Printer, statusf func(format string, args ...any), extr extractor.ExtractFunc) ([]string, error) {
	if ctxErr := ctx.Err(); errors.Is(ctxErr, context.Canceled) {
		return nil, ctxErr
	}
	name, typ := a.LookupHash(id.Name), a.LookupHash(id.Type)

	outPath := filepath.Join(outDir, name)
	if err := os.MkdirAll(filepath.Dir(outPath), os.ModePerm); err != nil {
		return nil, err
	}
	extrCtx, getOutFiles := extractor.NewContext(
		ctx,
		id,
		a.Hashes,
		a.ThinHashes,
		a.ArmorSets,
		a.SkinOverrideGroups,
		a.WeaponPaintSchemes,
		a.AttachmentSlots,
		a.EntityVarMapping,
		a.Planets,
		a.PlanetRegionsMap,
		a.EnvironmentMap,
		a.GameBuildInfo,
		a.LanguageMap,
		a.DataDir,
		runner,
		extrCfg,
		outPath,
		archiveIDs,
		func(format string, args ...any) {
			name, typ := a.LookupHash(id.Name), a.LookupHash(id.Type)
			printer.Warnf("extract %v.%v: %v", name, typ, fmt.Sprintf(format, args...))
		},
		statusf,
	)

	caser := getLowerCaser(a.Language)
	planetName := caser.String(extrCfg.Planet.Name)
	if planet, contains := a.Planets[planetName]; contains {
		a.UpdateAssetOverrides(planetName, extrCfg.Planet.City)
		extrCtx = extrCtx.WithAssetOverrides(*a.AssetOverrides).WithColorGrading(planet.PaletteGroupLowland.AssetGrading)
	}

	extrCtx = (func() *extractor.Context {
		if !extrCfg.Unit.EntityOverrideDefault {
			return extrCtx
		}
		if extrCfg.Unit.EntityName == "" {
			return extrCtx
		}
		entityHash, err := stingray.ParseOrSum(extrCfg.Unit.EntityName)
		if err != nil {
			return extrCtx
		}

		materialSwapData, err := datalib.GetMaterialSwapComponentDataForHash(entityHash)
		if err != nil {
			return extrCtx
		}

		var materialSwap datalib.MaterialSwapComponent
		if _, err := binary.Decode(materialSwapData, binary.LittleEndian, &materialSwap); err != nil {
			return extrCtx
		}

		materialOverrides := make(map[stingray.ThinHash]stingray.Hash)
		for _, materialSlot := range materialSwap.MaterialSlots {
			if materialSlot.MaterialSlotName.Value == 0x0 {
				continue
			}
			materialOverrides[materialSlot.MaterialSlotName] = materialSlot.SwapSettings[0].Material
		}

		return extrCtx.WithMaterialOverrides(materialOverrides)
	})()

	err := runExtractor(extr, extrCtx)
	outFiles := getOutFiles()
	if err != nil {
		{
			var err error
			var errPath string
			for _, path := range outFiles {
				if e := os.Remove(path); e != nil && !errors.Is(e, os.ErrNotExist) && err == nil {
					err = e
					errPath = path
				}
			}
			if err != nil {
				return nil, fmt.Errorf("cleanup %v: %w", errPath, err)
			}
		}
		return nil, fmt.Errorf("extract %v.%v: %w", name, typ, err)
	}

	return outFiles, nil
}

// runExtractor runs extr and turns a panic into an error, so one broken
// file fails on its own instead of ending a whole export batch (the GUI's
// export loop only recovers once, around every file).
func runExtractor(extr extractor.ExtractFunc, ctx *extractor.Context) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("extractor crashed: %v\n%s", r, debug.Stack())
		}
	}()
	return extr(ctx)
}
