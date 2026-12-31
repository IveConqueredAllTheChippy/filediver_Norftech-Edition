// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package main

// Kit Assembler parts from another build of a game version archive: pick a build and the
// "Mounted parts" tab lists that build's assemblies (its own mounts and units, from its
// tables or the built-in entity data) and its single units (e.g. the cut APC), and
// assembles them in Preview straight from that build's archived files. Only the build's
// archive list is opened (as the versions slider does), never the whole build, and the
// browser keeps showing the browsed build. Preview only: nothing from another build is
// exported (cut content rule).

import (
	"errors"
	"fmt"
	"io/fs"
	"path"
	"slices"
	"strings"
	"sync"

	"github.com/AllenDang/cimgui-go/imgui"
	"github.com/xypwn/filediver/app"
	"github.com/xypwn/filediver/buildarchive"
	fnt "github.com/xypwn/filediver/cmd/filediver-gui/fonts"
	"github.com/xypwn/filediver/cmd/filediver-gui/imutils"
	"github.com/xypwn/filediver/cmd/filediver-gui/widgets/previews"
	datalib "github.com/xypwn/filediver/datalibrary"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/tablekey"
)

// maxUnitHits is how many single units a search lists.
const maxUnitHits = 200

// asmSource is another build the Kit Assembler reads parts from.
type asmSource struct {
	build *buildarchive.Build
	dd    *stingray.DataDir

	// filled in the background (asmSourceLoad), then taken over on the GUI thread
	mu     sync.Mutex
	loaded bool
	tl     []byte // plaintext tables to parse on the GUI thread (datalib swaps globals)
	ents   []byte
	data   *datalib.BuildEntityData
	source string
	err    error
	parsed bool
}

// otherBuild tells whether the Kit Assembler reads from another build than the browsed one.
func (w *kitAssemblerWindow) otherBuild() bool { return w.src != nil }

// srcFiles is the file list of the build the Kit Assembler reads from.
func (w *kitAssemblerWindow) srcFiles(gd *GameData) map[stingray.FileID][]stingray.FileInfo {
	if w.src != nil && w.src.dd != nil {
		return w.src.dd.Files
	}
	return gd.DataDir.Files
}

func (w *kitAssemblerWindow) srcHas(gd *GameData, id stingray.FileID) bool {
	_, ok := w.srcFiles(gd)[id]
	return ok
}

// srcName names the build the Kit Assembler reads from.
func (w *kitAssemblerWindow) srcName(a *guiApp) string {
	if w.src != nil {
		return w.src.build.Label()
	}
	if b := a.versions.build; b != nil {
		return b.Label()
	}
	return "this game build"
}

// drawAsmSourcePicker draws the build picker (archives only) and keeps w.src up to date.
// ready is false while another build is still opening.
func (a *guiApp) drawAsmSourcePicker(gd *GameData, w *kitAssemblerWindow) (ready bool) {
	v := &a.versions
	if v.store == nil || v.build == nil {
		w.srcLabel, w.src = "", nil
		return true
	}
	label := func(b *buildarchive.Build) string {
		s := b.Label()
		if b == v.build {
			s += "  (browsed)"
		}
		if t := b.Title(); t != "" {
			s += "  " + t
		}
		return s
	}
	cur := v.build
	if w.srcLabel != "" {
		if b, err := v.store.Find(w.srcLabel); err == nil && b.Label() == w.srcLabel {
			cur = b
		}
	}
	imgui.TextUnformatted("Parts from build")
	imgui.SameLine()
	imgui.SetNextItemWidth(imutils.S(320))
	if imutils.ComboChoiceAny("##asmbuild", &cur, v.store.Builds,
		func(x, y *buildarchive.Build) bool { return x == y }, label) {
		w.srcLabel = cur.Label()
		if cur == v.build {
			w.srcLabel = ""
		}
		w.src = nil
		w.mounted.built = false
		w.unitHits, w.asmMatches = nil, nil
	}
	imgui.SetItemTooltip("Assemble units of any archived build (old or cut vehicles such as the APC) without browsing it:\n" +
		"only that build's archive list is opened, and the parts are read from it on demand.\n" +
		"Preview only: parts from another build are not exported.")
	if w.srcLabel == "" {
		w.src = nil
		return true
	}
	if w.src == nil {
		b, err := v.store.Find(w.srcLabel)
		if err != nil || b.Label() != w.srcLabel {
			imutils.TextError(fmt.Errorf("build %q is not in this archive", w.srcLabel))
			return false
		}
		dd, err := v.versionDir(b.Label())
		if err != nil {
			imutils.TextError(err)
			return false
		}
		if dd == nil {
			imutils.Textf("%v Opening the archive list of %v...", fnt.I.HourglassTop, b.Label())
			return false
		}
		w.src = &asmSource{build: b, dd: dd}
		go asmSourceLoad(w.src)
	}
	w.src.mu.Lock()
	loaded := w.src.loaded
	w.src.mu.Unlock()
	if !loaded {
		imutils.Textf("%v Reading the mount data of %v...", fnt.I.HourglassTop, w.src.build.Label())
		return false
	}
	if !w.src.parsed {
		w.src.parsed = true
		if w.src.tl != nil {
			w.src.data, w.src.err = app.ExtractEntityTables(w.src.tl, w.src.ents)
			w.src.tl, w.src.ents = nil, nil
			if w.src.data != nil {
				w.src.data.Build = w.src.build.Label()
			}
		}
		w.mounted.built = false
	}
	switch {
	case w.src.data != nil:
		imutils.TextDisabled(fmt.Sprintf("Mounts and units of %v from %v. Preview only (no export).", w.src.build.Label(), w.src.source))
	case w.src.err != nil:
		imgui.PushTextWrapPos()
		imutils.TextError(fmt.Errorf("mount data of %v: %w; single units only", w.src.build.Label(), w.src.err))
		imgui.PopTextWrapPos()
	default:
		imutils.TextDisabled(fmt.Sprintf("No mount data for %v (sealed, not built in, no key file): search single units by name.", w.src.build.Label()))
	}
	return true
}

// asmSourceLoad reads what the Kit Assembler needs of src's build (in the background).
func asmSourceLoad(src *asmSource) {
	var tl, ents []byte
	var data *datalib.BuildEntityData
	source := ""
	fsys, err := src.build.DataFS()
	if err == nil {
		tl, ents, data, source, err = loadEntityTables(fsys)
	}
	src.mu.Lock()
	src.tl, src.ents, src.data, src.source, src.err, src.loaded = tl, ents, data, source, err, true
	src.mu.Unlock()
}

// loadEntityTables reads a build's entity tables, raw (parse them on the GUI
// thread: datalib swaps globals), or when they are sealed and no key file is
// set, the entity data built into Filediver for that build. source says which
// one was found. A build without the tables is no error (all nil).
func loadEntityTables(fsys fs.FS) (tl, ents []byte, data *datalib.BuildEntityData, source string, err error) {
	keys, kerr := tablekey.FromEnvOptional()
	if kerr != nil {
		keys = nil
	}
	tl, ents, err = app.ReadEntityTables(fsys, keys)
	switch {
	case err == nil:
		source = "its own tables"
	case errors.Is(err, tablekey.ErrSealed):
		data, err = app.EmbeddedEntityData(fsys)
		if data != nil {
			source = "the built-in data for build " + data.Build
		}
	}
	if err != nil {
		tl, ents = nil, nil
	}
	if errors.Is(err, fs.ErrNotExist) {
		err = nil
	}
	return tl, ents, data, source, err
}

// buildMounted (re)builds the mounted-part assemblies of the build the Kit Assembler reads.
func (w *kitAssemblerWindow) buildMounted(gd *GameData) {
	if w.src == nil {
		w.mounted.build(gd)
		return
	}
	dd := w.src.dd
	has := func(id stingray.FileID) bool { _, ok := dd.Files[id]; return ok }
	w.mounted.buildFrom(gd, w.src.data, has)
}

// searchUnits lists the units of the build the Kit Assembler reads whose path contains q
// (or whose hash is q).
func (w *kitAssemblerWindow) searchUnits(gd *GameData, q string) {
	w.unitHits = w.unitHits[:0]
	w.unitHitsMore = 0
	ql := strings.ToLower(strings.TrimSpace(q))
	if ql == "" {
		return
	}
	hq := strings.TrimPrefix(ql, "0x")
	exact, isHash := stingray.Hash{}, false
	if h, err := stingray.ParseHash(hq); err == nil && len(hq) == 16 {
		exact, isHash = h, true
	}
	for id := range w.srcFiles(gd) {
		if id.Type != unitTypeHash {
			continue
		}
		if isHash {
			if id.Name == exact {
				w.unitHits = append(w.unitHits, id.Name)
			}
			continue
		}
		if strings.Contains(strings.ToLower(gd.LookupHash(id.Name)), ql) {
			w.unitHits = append(w.unitHits, id.Name)
		}
	}
	slices.SortFunc(w.unitHits, func(x, y stingray.Hash) int {
		return strings.Compare(gd.LookupHash(x), gd.LookupHash(y))
	})
	if len(w.unitHits) > maxUnitHits {
		w.unitHitsMore = len(w.unitHits) - maxUnitHits
		w.unitHits = w.unitHits[:maxUnitHits]
	}
}

// showAssembly assembles parts in Preview, read from the build the Kit Assembler reads
// (the versions slider keeps pointing the preview at that build while it shows).
func (a *guiApp) showAssembly(w *kitAssemblerWindow, id stingray.Hash, name string, parts []previews.AssemblyPart, skin *datalib.UnitSkinOverride) previews.AssemblyResult {
	v := &a.versions
	v.fileID = stingray.NewFileID(id, previews.AssemblyTypeHash)
	if w.src != nil {
		v.selected, v.wantedLabel = w.src.build.Index(), w.src.build.Label()
		v.previewDir.Store(w.src.dd)
		name += "  [build " + w.src.build.Label() + "]"
	} else {
		v.selected, v.wantedLabel = -1, ""
		v.previewDir.Store(nil)
	}
	res := a.preview.ShowAssembly(id, name, parts, skin)
	w.lastActive = a.preview.ActiveID()
	return res
}

// drawSingleUnits lists the single units a search found, each to be shown alone.
func (a *guiApp) drawSingleUnits(gd *GameData, w *kitAssemblerWindow) {
	if len(w.unitHits) == 0 {
		return
	}
	title := fmt.Sprintf("Single units in %v (%v%v)###singleunits", w.srcName(a), len(w.unitHits), map[bool]string{true: "+", false: ""}[w.unitHitsMore > 0])
	if !imgui.CollapsingHeaderTreeNodeFlagsV(title, imgui.TreeNodeFlagsDefaultOpen) {
		return
	}
	if w.unitHitsMore > 0 {
		imutils.TextDisabled(fmt.Sprintf("%v more: narrow the search.", w.unitHitsMore))
	}
	rows := min(len(w.unitHits), 8)
	h := float32(rows)*imgui.FrameHeightWithSpacing() + 2*imgui.CurrentStyle().WindowPadding().Y
	if imgui.BeginChildStrV("##unithits", imgui.NewVec2(0, h), imgui.ChildFlagsBorders|imgui.ChildFlagsResizeY, 0) {
		for i, u := range w.unitHits {
			imgui.PushIDInt(int32(i))
			if imgui.SmallButton(fnt.I.Preview + " Show") {
				parts := []previews.AssemblyPart{{Unit: u, Parent: -1, Label: path.Base(gd.LookupHash(u))}}
				res := a.showAssembly(w, u, gd.LookupHash(u), parts, nil)
				w.asmStatus = "Showing " + gd.LookupHash(u) + " from " + w.srcName(a)
				if res.FirstError != nil {
					w.asmStatus += fmt.Sprintf(". Problem: %v", res.FirstError)
				}
			}
			imgui.SetItemTooltip("Show this unit alone in Preview (the Animations window can play its clips)")
			imgui.SameLine()
			imgui.TextUnformatted(gd.LookupHash(u))
			if n := len(w.mounted.byUnit[u]); n > 0 {
				imgui.SameLine()
				imutils.TextDisabled(fmt.Sprintf("(in %v assemblies)", n))
			}
			imgui.PopID()
		}
	}
	imgui.EndChild()
}
