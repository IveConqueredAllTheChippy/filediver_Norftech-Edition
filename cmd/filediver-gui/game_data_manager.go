package main

import (
	"context"
	"errors"
	"fmt"
	"github.com/xypwn/filediver/nameguess"
	"os"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/qmuntal/gltf"
	"github.com/xypwn/filediver/app"
	"github.com/xypwn/filediver/app/appconfig"
	"github.com/xypwn/filediver/buildarchive"
	fnt "github.com/xypwn/filediver/cmd/filediver-gui/fonts"
	"github.com/xypwn/filediver/cmd/filediver-gui/textutils"
	datalib "github.com/xypwn/filediver/datalibrary"
	"github.com/xypwn/filediver/exec"
	"github.com/xypwn/filediver/extractor/blend_helper"
	"github.com/xypwn/filediver/extractor/single_glb_helper"
	"github.com/xypwn/filediver/hashes"
	"github.com/xypwn/filediver/stingray"
	stingray_strings "github.com/xypwn/filediver/stingray/strings"
)

type GameDataExport struct {
	sync.Mutex
	Cancel           func()
	Done             bool
	Canceled         bool
	CurrentFileIndex int
	CurrentFileName  string
	NumFiles         int
}

type GameData struct {
	*app.App
	// Build shown when the game directory is a game version archive (else nil).
	ArchivedBuild  *buildarchive.Build
	KnownFileNames map[stingray.FileID]string
	HashFileNames  map[stingray.FileID]string
	// Kit and slot of armour piece units, by name hash (see armorPartLabels).
	ArmorPartLabels           map[stingray.Hash]string
	ArmorPartShort            map[stingray.Hash]string   // short form, for thumbnails
	armorLabelText            map[stingray.FileID]string // lower-case, for the search
	SortedSearchResultFileIDs []stingray.FileID
	unitCountCache            int // unitCount() + 1, 0 = not counted
	// SearchGen counts changes of SortedSearchResultFileIDs (the slice is reused in
	// place), so views built from it (the folder tree) know when to build again.
	SearchGen uint64

	FilterExpr    *app.FilterExprProgram
	FilterExprErr error

	AssetOverridesDirty bool
	ColorGrading        stingray.FileID

	// fork item 53: SearchBase is the search result before the Browser's column
	// filters (same order); ColumnPass (may be nil) keeps a file of it.
	// SortedSearchResultFileIDs is SearchBase without the files ColumnPass drops.
	SearchBase []stingray.FileID
	ColumnPass func(i int, id stingray.FileID) bool

	// Held (fork item 86) lists, for a lean download, the files whose every
	// part is in the store (nil: not a lean download); OnlyHeld hides the rest.
	Held     map[stingray.FileID]bool
	OnlyHeld bool

	// OnFileExported (may be nil) is told, from the export goroutine, what each
	// exported file wrote, for the export size estimate.
	OnFileExported func(typ, format string, raw int64, outPaths []string)
}

func NewGameData(a *app.App) *GameData {
	gd := &GameData{App: a}
	gd.KnownFileNames = make(map[stingray.FileID]string)
	gd.HashFileNames = make(map[stingray.FileID]string)
	if kitBatchMode {
		// batch kit rendering: no browser list, so skip naming and sorting every file
		return gd
	}
	labels, short, paths := armorPartLabels(gd.ArmorSets)
	gd.ArmorPartLabels, gd.ArmorPartShort = labels, short
	gd.armorLabelText = make(map[stingray.FileID]string)
	unitType := stingray.Sum("unit")
	for id := range gd.DataDir.Files {
		if id.Type != unitType {
			continue
		}
		if _, known := gd.Hashes[id.Name]; !known {
			if p, ok := paths[id.Name]; ok {
				gd.Hashes[id.Name] = p
			}
		}
	}
	for id := range gd.DataDir.Files {
		gd.KnownFileNames[id] = strings.ToLower(gd.LookupHash(id.Name) + "." + gd.LookupHash(id.Type))
		gd.HashFileNames[id] = id.Name.String() + "." + id.Type.String()
		if l, ok := labels[id.Name]; ok && id.Type == unitType {
			// Path and label together, so a query can mix both.
			gd.armorLabelText[id] = gd.KnownFileNames[id] + " " + strings.ToLower(l)
		}
	}
	gd.UpdateSearchQuery("", nil, nil)
	return gd
}

func (gd *GameData) UpdateSearchQuery(query string, allowedTypes map[stingray.Hash]struct{}, allowedArchives map[stingray.Hash]struct{}) {
	gd.SearchGen++
	gd.FilterExpr, gd.FilterExprErr = nil, nil
	if idx := strings.Index(query, "?"); idx != -1 {
		exprStr := query[idx+1:]
		query = query[:idx]
		gd.FilterExpr, gd.FilterExprErr = app.CompileMetadataFilterExpr(exprStr)
		if gd.FilterExprErr != nil {
			return
		}
	}

	queryMatcher := textutils.NewQuery(query)

	gd.SortedSearchResultFileIDs = gd.SortedSearchResultFileIDs[:0]

	// returns whether to continue
	maybeAdd := func(fileID stingray.FileID) bool {
		if gd.OnlyHeld && gd.Held != nil && !gd.Held[fileID] {
			return true
		}
		if len(allowedTypes) > 0 {
			if _, allowed := allowedTypes[fileID.Type]; !allowed {
				return true
			}
		}
		if !queryMatcher.MatchesAny(gd.KnownFileNames[fileID], gd.HashFileNames[fileID], gd.armorLabelText[fileID]) {
			return true
		}
		if gd.FilterExpr != nil {
			matches, err := app.MetadataFilterExprMatches(gd.FilterExpr, gd.Metadata[fileID])
			if err != nil {
				gd.FilterExprErr = err
				return false
			}
			if !matches {
				return true
			}
		}
		gd.SortedSearchResultFileIDs = append(gd.SortedSearchResultFileIDs, fileID)
		return true
	}

	if len(allowedArchives) == 0 {
		for fileID := range gd.DataDir.Files {
			if !maybeAdd(fileID) {
				break
			}
		}
	} else {
		seen := make(map[stingray.FileID]bool)
		medium_cape := stingray.NewFileID(stingray.Sum("content/fac_helldivers/capes/medium_cape"), stingray.Sum("unit"))
		shock_trooper_cape := stingray.NewFileID(stingray.Sum("content/fac_helldivers/capes/shock_trooper_cape"), stingray.Sum("unit"))
	archiveLoop:
		for archiveID := range allowedArchives {
			if armorSet, contains := gd.ArmorSets[archiveID]; contains && armorSet.Type == datalib.KitCape && !seen[medium_cape] {
				gd.SortedSearchResultFileIDs = append(gd.SortedSearchResultFileIDs, medium_cape, shock_trooper_cape)
				seen[medium_cape] = true
				seen[shock_trooper_cape] = true
			}
			if files, ok := gd.DataDir.Archives[archiveID]; ok {
				for _, fileID := range files {
					if seen[fileID] {
						continue
					}
					if !maybeAdd(fileID) {
						break archiveLoop
					}
					seen[fileID] = true
				}
			}
		}
	}
	slices.SortFunc(gd.SortedSearchResultFileIDs, func(a, b stingray.FileID) int {
		return strings.Compare(gd.KnownFileNames[a], gd.KnownFileNames[b])
	})
	gd.SearchBase = append(gd.SearchBase[:0], gd.SortedSearchResultFileIDs...)
	gd.applyColumnPass()
}

// ReapplyColumns makes SortedSearchResultFileIDs again from SearchBase after
// the column filters changed (no new search).
func (gd *GameData) ReapplyColumns() {
	gd.SearchGen++
	gd.applyColumnPass()
}

func (gd *GameData) applyColumnPass() {
	gd.SortedSearchResultFileIDs = gd.SortedSearchResultFileIDs[:0]
	for i, id := range gd.SearchBase {
		if gd.ColumnPass == nil || gd.ColumnPass(i, id) {
			gd.SortedSearchResultFileIDs = append(gd.SortedSearchResultFileIDs, id)
		}
	}
}

func (gd *GameData) UpdateAssetOverrides(planetName string, city bool) {
	gd.App.UpdateAssetOverrides(planetName, city)
	planet := gd.GetPlanet(planetName, city)
	gd.ColorGrading = stingray.FileID{}
	if planet != nil {
		gd.ColorGrading = stingray.NewFileID(planet.PaletteGroupLowland.AssetGrading, stingray.Sum("entity"))
	}
	gd.AssetOverridesDirty = true
}

func (gd *GameData) GoExport(extractCtx context.Context, files []stingray.FileID, outDir string, cfg appconfig.Config, runner *exec.Runner, archiveIDs []stingray.Hash, printer app.Printer, allowMp4Export bool) *GameDataExport {
	_ = cfg == cfg // make sure we can't create side effects

	ex := &GameDataExport{}
	ex.NumFiles = len(files)
	extractCtx, cancel := context.WithCancel(extractCtx)
	ex.Cancel = cancel

	go func() {
		defer func() {
			if err := recover(); err != nil {
				printer.Fatalf("%v", err)
			}

			printer.NoStatus()
			ex.Lock()
			ex.Done = true
			ex.Unlock()
		}()

		var documents map[string]*gltf.Document = make(map[string]*gltf.Document)
		var documentsToClose []func() error
		if cfg.Unit.SingleFile {
			for _, key := range []string{"unit", "geometry_group", "material", "level", "prefab", "speedtree"} {
				name := "combined_" + key
				var format string
				switch key {
				case "unit", "geometry_group", "level", "prefab", "speedtree":
					format = cfg.Model.Format
				case "material":
					format = cfg.Material.Format
				default:
					panic("unknown format: " + key)
				}
				doc, close := single_glb_helper.CreateCloseableGltfDocument(extractCtx, printer.Statusf, outDir, name, format, runner, gd.GameBuildInfo)
				documents[key] = doc
				documentsToClose = append(documentsToClose, func() error { return close(doc) })
			}
		}

		handleErr := func(err error) (canceled bool) {
			if errors.Is(err, context.Canceled) {
				ex.Lock()
				ex.Canceled = true
				ex.Unlock()
				canceled = true
			} else if scriptErr := (&blend_helper.ScriptExitError{}); errors.As(err, &scriptErr) {
				printer.Errorf("%v", scriptErr.FullError())
			} else {
				printer.Errorf("%v", err)
			}
			return
		}

		typeFormats := appconfig.GetTypeFormats(cfg)

		if cfg.Video.Format == "mp4" {
			for _, fileID := range files {
				if fileID.Type == stingray.Sum("bk2") {
					if runtime.GOOS == "windows" && !allowMp4Export {
						printer.Errorf("MP4 export not enabled, exporting as bk2 (you can enable MP4 export in Settings->Preferences)")
					} else if runtime.GOOS == "linux" {
						printer.Errorf("MP4 export is not available on Linux at the moment")
					}
					cfg.Video.Format = "bk2"
					break
				}
			}
		}

		for _, fileID := range files {
			currFileName := gd.LookupHash(fileID.Name) + "." + gd.LookupHash(fileID.Type)
			ex.Lock()
			ex.CurrentFileName = currFileName
			ex.Unlock()
			statusf := func(_ string, _ ...any) {}
			printer.Statusf("File: %v", currFileName)

			var gltfDoc *gltf.Document
			if doc, ok := documents[gd.LookupHash(fileID.Type)]; ok {
				gltfDoc = doc
			}
			outPaths, err := gd.ExtractFile(extractCtx, fileID, outDir, cfg, runner, gltfDoc, archiveIDs, printer, statusf)
			if err == nil && gd.OnFileExported != nil && !cfg.Unit.SingleFile {
				typ := gd.LookupHash(fileID.Type)
				gd.OnFileExported(typ, typeFormats[typ], sumSizes(partSizes(gd.DataDir.Files[fileID])), outPaths)
			}
			if err != nil {
				if canceled := handleErr(err); canceled {
					break
				}
			}

			ex.Lock()
			ex.CurrentFileIndex++
			ex.Unlock()
		}
		if len(documentsToClose) > 0 {
			printer.Statusf("processing combined documents")
		}
		for _, close := range documentsToClose {
			if err := close(); err != nil {
				if canceled := handleErr(err); canceled {
					break
				}
			}
		}
	}()
	return ex
}

type GameDataLoad struct {
	sync.Mutex
	ProgressTask string
	Progress     float32
	Result       *GameData
	Err          error
	Done         bool
}

func (gd *GameDataLoad) loadGameData(ctx context.Context, gameDir, build, cacheDir string) {
	if gameDir == "" {
		var err error
		gameDir, err = app.DetectGameDir()
		if err != nil {
			gd.Lock()
			gd.Err = fmt.Errorf("Helldivers 2 Steam installation path not found: %w, please select the game directory manually under \"%v Extractor config\"", err, fnt.I.SettingsApplications)
			gd.Done = true
			gd.Unlock()
			return
		}
	}

	a, archivedBuild, err := app.OpenGameSource(ctx, gameDir, build, append(hashes.ParseHashes(hashes.Hashes), foundNames()...), append(hashes.ParseHashes(hashes.ThinHashes), foundThinNames()...), stingray_strings.LanguageFriendlyNameToHash["English (US)"], func(task string, curr, total int) {
		gd.Lock()
		gd.ProgressTask = task
		if curr == 0 && total == 0 {
			gd.Progress = -1
		} else {
			gd.Progress = float32(curr+1) / float32(total)
		}
		gd.Unlock()
	}, true, cacheDir)
	if err != nil {
		gd.Lock()
		gd.Err = err
		gd.Done = true
		gd.Unlock()
		return
	}

	res := NewGameData(a)
	res.ArchivedBuild = archivedBuild
	if res.Held = heldFiles(a.DataDir, archivedBuild); res.Held != nil {
		res.OnlyHeld = true
		res.UpdateSearchQuery("", nil, nil)
	}
	if kitBatchMode {
		fmt.Fprintf(os.Stderr, "[load] NewGameData done, %.0f s after program start\n", time.Since(kitBatchProcessStart).Seconds())
	}
	gd.Lock()
	gd.Result = res
	gd.Done = true
	gd.Unlock()
}

// GoLoadGameData asynchronously loads the game data.
// Pass string "<auto-detect>" or empty string to gameDir to auto-detect.
// build selects the build when gameDir is a game version archive.
func (gd *GameDataLoad) GoLoadGameData(ctx context.Context, gameDir, build, cacheDir string) {
	gd.Progress = 0
	gd.Result = nil
	gd.Err = nil
	gd.Done = false
	if gameDir == "<auto-detect>" {
		gameDir = ""
	}
	go gd.loadGameData(ctx, gameDir, build, cacheDir)
}

// nameGuessJobsDir is where the name guesser add-on keeps its jobs (set at start).
var nameGuessJobsDir string

// foundThinNames are the thin names (tiers A and B) the name guesser add-on found.
func foundThinNames() []string {
	if nameGuessJobsDir == "" {
		return nil
	}
	return nameguess.FoundThinNames(nameGuessJobsDir)
}

// foundNames are the names the name guesser add-on found (see name_guesser.go).
func foundNames() []string {
	if nameGuessJobsDir == "" {
		return nil
	}
	return nameguess.FoundNames(nameGuessJobsDir)
}

// unitCount is the number of unit files in the browsed build (cached).
func (gd *GameData) unitCount() int {
	if gd.unitCountCache == 0 {
		n := 0
		for id := range gd.DataDir.Files {
			if id.Type == unitTypeHash {
				n++
			}
		}
		gd.unitCountCache = n + 1
	}
	return gd.unitCountCache - 1
}
