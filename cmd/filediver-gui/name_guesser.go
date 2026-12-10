// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package main

// Tools > Name Guesser: starts and watches the name guesser add-on
// (cmd/filediver-nameguess, a separate download under Settings > Extensions).
//
// Filediver only writes a job folder (package nameguess) and starts the
// add-on in its own window; the add-on reads the build itself, guesses on the
// GPU and keeps going when Filediver is closed. This window shows its
// progress, stops or continues it, and loads the names it found.
//
// Target groups: hand-picked files with hint words ("these are human heads").
// Files come from the preview, from the files ticked for export, or as
// pasted hashes. Groups are kept in <filediver data>/nameguess/groups.txt
// (plain text, editable by hand) and copied into each new job.

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/AllenDang/cimgui-go/imgui"
	"github.com/ncruces/zenity"
	"github.com/skratchdot/open-golang/open"
	"github.com/xypwn/filediver/app"
	fnt "github.com/xypwn/filediver/cmd/filediver-gui/fonts"
	"github.com/xypwn/filediver/cmd/filediver-gui/github"
	"github.com/xypwn/filediver/cmd/filediver-gui/imutils"
	"github.com/xypwn/filediver/cmd/filediver-gui/widgets"
	"github.com/xypwn/filediver/nameguess"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/tablekey"
)

const nameGuesserWindowName = "Name Guesser"

// nameGuesserWindowTitle is the window title and Tools menu label (ImGui keys the saved layout on it).
var nameGuesserWindowTitle = fnt.I.Psychology + " " + nameGuesserWindowName

const nameGuesserFeatures = `- Guess the names of unnamed files on the GPU (Tools > Name Guesser)
- Runs on its own, also after Filediver is closed`

// nameGuesserSettings are the window's choices, kept in nameguess/settings.json.
type nameGuesserSettings struct {
	Focus      string
	Effort     string
	Duty       int
	KeyFile    string
	CloseAfter bool
	Mode       string // nameguess.ModeFiles, ModeThin or ModeWwise
	SourceDir  string // Filediver source folder for addnames (Found names)
}

type nameGuesserJob struct {
	dir    string
	job    *nameguess.Job
	status *nameguess.Status
	names  int
}

type nameGuesserWindow struct {
	loaded   bool
	settings nameGuesserSettings
	groups   []nameguess.Group
	sel      int // selected group, -1 none
	newName  string
	words    string
	folders  string
	paste    string
	err      error
	msg      string

	jobs      []nameGuesserJob
	jobsRead  time.Time
	keyStatus string
	keyFor    string

	ext     *widgets.Extension
	extInit bool
	extErr  error // the release asset could not be found

	review nameReview
}

func (a *guiApp) nameGuessDir() string     { return filepath.Join(a.downloadsDir, "nameguess") }
func (a *guiApp) nameGuessJobsDir() string { return nameguess.JobsDir(a.downloadsDir) }

func (w *nameGuesserWindow) load(a *guiApp) {
	w.loaded = true
	w.sel = -1
	w.settings = nameGuesserSettings{Focus: nameguess.FocusAll, Effort: nameguess.EffortQuick, Duty: 100, KeyFile: os.Getenv(tablekey.EnvVar)}
	if b, err := os.ReadFile(filepath.Join(a.nameGuessDir(), "settings.json")); err == nil {
		readJSON(b, &w.settings)
	}
	gs, err := nameguess.LoadGroups(filepath.Join(a.nameGuessDir(), "groups.txt"))
	if err != nil {
		w.err = fmt.Errorf("groups.txt: %w", err)
	}
	w.groups = gs
	if len(w.groups) > 0 {
		w.sel = 0
		w.syncFields()
	}
}

func (w *nameGuesserWindow) save(a *guiApp) {
	os.MkdirAll(a.nameGuessDir(), 0777)
	if b, err := writeJSON(&w.settings); err == nil {
		os.WriteFile(filepath.Join(a.nameGuessDir(), "settings.json"), b, 0666)
	}
	if err := nameguess.SaveGroups(filepath.Join(a.nameGuessDir(), "groups.txt"), w.groups); err != nil {
		w.err = err
	}
}

func (w *nameGuesserWindow) syncFields() {
	if w.sel < 0 || w.sel >= len(w.groups) {
		return
	}
	g := &w.groups[w.sel]
	w.words = strings.Join(g.Words, " ")
	w.folders = strings.Join(g.Folders, " ")
}

// initExtension sets up the download of the add-on: an asset of the fork's release of the same
// version as this Filediver.
func (w *nameGuesserWindow) initExtension(a *guiApp) {
	w.extInit = true
	asset := github.ReleaseAsset{Filename: nameguess.ExeName + "-" + runtime.GOOS + ".zip"}
	asset.User, asset.Repo = updateRepoUser, updateRepoName
	info := github.ReleaseAssetInfo{ReleaseAsset: asset}
	if version != "" {
		if i, err := asset.FetchInfo(version); err == nil {
			info = i
		} else {
			w.extErr = err
		}
	} else {
		w.extErr = errors.New("this is a development build: no release to download the add-on from")
	}
	w.ext = widgets.NewExtension(a.ctx, a.downloadsDir, nameguess.ExeName, info, false)
}

// addonPath finds the add-on: next to filediver, or in the extensions folder.
func (a *guiApp) nameGuesserAddonPath() string {
	exe := nameguess.ExeName
	if runtime.GOOS == "windows" {
		exe += ".exe"
	}
	var dirs []string
	if self, err := os.Executable(); err == nil {
		dirs = append(dirs, filepath.Dir(self))
	}
	dirs = append(dirs, filepath.Join(a.downloadsDir, nameguess.ExeName))
	for _, d := range dirs {
		p := filepath.Join(d, exe)
		if fi, err := os.Stat(p); err == nil && fi.Mode().IsRegular() {
			return p
		}
	}
	return ""
}

func (w *nameGuesserWindow) refreshJobs(a *guiApp, force bool) {
	if !force && time.Since(w.jobsRead) < 2*time.Second {
		return
	}
	w.jobsRead = time.Now()
	w.jobs = w.jobs[:0]
	for i, d := range nameguess.ListJobs(a.nameGuessJobsDir()) {
		if i >= 8 {
			break
		}
		j, err := nameguess.LoadJob(d)
		if err != nil {
			continue
		}
		s, _ := nameguess.LoadStatus(d)
		n := len(nameguess.ReadLines(filepath.Join(d, "found-names.txt")))
		if j.Mode != nameguess.ModeFiles {
			n = max(0, len(nameguess.ReadLines(filepath.Join(d, "found-thin.tsv"))))
		}
		w.jobs = append(w.jobs, nameGuesserJob{dir: d, job: j, status: s, names: n})
	}
}

// unnamedOf counts the hashes that are not named in the opened build.
func (a *guiApp) unnamedOf(hs []uint64) int {
	if a.gameData == nil {
		return 0
	}
	n := 0
	for _, h := range hs {
		if _, ok := a.gameData.Hashes[stingray.Hash{Value: h}]; !ok {
			n++
		}
	}
	return n
}

func (w *nameGuesserWindow) addToGroup(a *guiApp, ids []stingray.FileID) {
	if w.sel < 0 || w.sel >= len(w.groups) {
		w.msg = "Make or pick a group first."
		return
	}
	g := &w.groups[w.sel]
	if g.Types == nil {
		g.Types = map[uint64]string{}
	}
	added := 0
	for _, id := range ids {
		if slices.Contains(g.Hashes, id.Name.Value) {
			continue
		}
		g.Hashes = append(g.Hashes, id.Name.Value)
		if a.gameData != nil && id.Type.Value != 0 {
			g.Types[id.Name.Value] = a.gameData.LookupHash(id.Type)
		}
		added++
	}
	w.msg = fmt.Sprintf("Added %d files to %q (%d were in it already).", added, g.Name, len(ids)-added)
	w.save(a)
}

func (a *guiApp) drawNameGuesserWindow() {
	if !a.isNameGuesserOpen {
		return
	}
	imgui.SetNextWindowSizeV(imutils.SVec2(760, 820), imgui.CondFirstUseEver)
	defer imgui.End()
	if !imgui.BeginV(nameGuesserWindowTitle, &a.isNameGuesserOpen, 0) {
		return
	}
	w := &a.nameGuesser
	if !w.loaded {
		w.load(a)
	}
	if !w.extInit {
		w.initExtension(a)
	}
	grey := imgui.NewVec4(0.75, 0.75, 0.75, 1)
	changed := false

	// ---- the add-on
	addon := a.nameGuesserAddonPath()
	if imgui.CollapsingHeaderBoolPtrV("Add-on", nil, imgui.TreeNodeFlagsDefaultOpen*boolFlag(addon == "")) {
		if addon != "" {
			imutils.Textcf(grey, "Add-on: %v", addon)
		} else {
			imutils.Textcf(grey, "The name guesser is a separate download (about 6 MB). It needs an NVIDIA graphics card\nfor real speed (it falls back to the CPU, which is about 300 times slower).")
		}
		w.drawExtension("Name guesser add-on")
	}

	// ---- what to guess
	imgui.SeparatorText("What to guess")
	if a.gameData == nil {
		imgui.TextUnformatted("Loading game data...")
	} else {
		label := a.nameGuessLabel()
		unnamed := 0
		for id := range a.gameData.DataDir.Files {
			if _, ok := a.gameData.Hashes[id.Name]; !ok {
				unnamed++
			}
		}
		imutils.Textf("Build: %v (%d files without a name)", label, unnamed)
		if imgui.RadioButtonBool("File names", w.settings.Mode == nameguess.ModeFiles) {
			w.settings.Mode, changed = nameguess.ModeFiles, true
		}
		imgui.SetItemTooltip("Names of files and packages (64-bit hashes). Starts with package-based guessing:\nunnamed files are named after the named files in the same package.")
		imgui.SameLine()
		if imgui.RadioButtonBool("Thin hashes", w.settings.Mode == nameguess.ModeThin) {
			w.settings.Mode, changed = nameguess.ModeThin, true
		}
		imgui.SetItemTooltip("32-bit names used inside files: bones, animation events and variables, entity\nsettings, level variables. Guessed file by file from the named ones next to them.")
		imgui.SameLine()
		if imgui.RadioButtonBool("Wwise sound events", w.settings.Mode == nameguess.ModeWwise) {
			w.settings.Mode, changed = nameguess.ModeWwise, true
		}
		imgui.SetItemTooltip("Names of sound events (32-bit FNV-1 ids), guessed bank by bank from the named events.\nWith Full, also a wide search on the GPU that keeps only double-checked names.")
		if w.settings.Mode != nameguess.ModeFiles {
			imutils.Textcf(grey, "32-bit names: every hit gets a tier (A: two hashes agree, B: unlikely to be chance,\nC: check by eye). This mode guesses everything it can; groups below are tried first\n(paste 8-digit hashes into a group).")
		}
		newHashes, newOK := a.nameGuessNewFiles()
		imgui.BeginDisabledV(w.settings.Mode != nameguess.ModeFiles)
		if imgui.RadioButtonBool("Every unnamed file", w.settings.Focus == nameguess.FocusAll) {
			w.settings.Focus, changed = nameguess.FocusAll, true
		}
		imgui.BeginDisabledV(!newOK)
		if imgui.RadioButtonBool(fmt.Sprintf("Only the unnamed files new in this build (%d)", len(newHashes)), w.settings.Focus == nameguess.FocusList) {
			w.settings.Focus, changed = nameguess.FocusList, true
		}
		imgui.EndDisabled()
		if !newOK {
			if imgui.IsItemHoveredV(imgui.HoveredFlagsAllowWhenDisabled) {
				imgui.SetTooltip("Open the build from a game version archive and press \"Diff from last build\" in the browser first.")
			}
		}
		if imgui.RadioButtonBool("Only my groups (below)", w.settings.Focus == nameguess.FocusNone) {
			w.settings.Focus, changed = nameguess.FocusNone, true
		}
		imgui.EndDisabled()
		if w.settings.Focus == nameguess.FocusList && !newOK {
			w.settings.Focus = nameguess.FocusAll
		}
	}

	// ---- groups
	imgui.SeparatorText("Target groups")
	imutils.Textcf(grey, "Hand-pick files that are clearly something and say what: the guesser tries those first,\nbuilding names around your words (\"human head crew\") in likely folders.")
	if imgui.BeginTableV("##groups", 3, imgui.TableFlagsBorders|imgui.TableFlagsRowBg|imgui.TableFlagsSizingStretchProp, imgui.NewVec2(0, 0), 0) {
		imgui.TableSetupColumn("Group")
		imgui.TableSetupColumn("Words")
		imgui.TableSetupColumn("Files (unnamed)")
		imgui.TableHeadersRow()
		for i := range w.groups {
			g := &w.groups[i]
			imgui.TableNextRow()
			imgui.TableNextColumn()
			if imgui.SelectableBoolV(g.Name+"##g"+fmt.Sprint(i), w.sel == i, imgui.SelectableFlagsSpanAllColumns, imgui.NewVec2(0, 0)) {
				w.sel = i
				w.syncFields()
			}
			imgui.TableNextColumn()
			imgui.TextUnformatted(strings.Join(g.Words, " "))
			imgui.TableNextColumn()
			imutils.Textf("%d (%d)", len(g.Hashes), a.unnamedOf(g.Hashes))
		}
		imgui.EndTable()
	}
	imgui.SetNextItemWidth(imutils.S(200))
	imgui.InputTextWithHint("##newgroup", "new group name", &w.newName, 0, nil)
	imgui.SameLine()
	imgui.BeginDisabledV(strings.TrimSpace(w.newName) == "")
	if imgui.Button(fnt.I.Add + " New group") {
		w.groups = append(w.groups, nameguess.Group{Name: strings.TrimSpace(w.newName), Types: map[uint64]string{}})
		w.sel = len(w.groups) - 1
		w.newName = ""
		w.syncFields()
		w.save(a)
	}
	imgui.EndDisabled()
	if w.sel >= 0 && w.sel < len(w.groups) {
		g := &w.groups[w.sel]
		imgui.SameLine()
		if imgui.Button(fnt.I.Delete + " Delete group") {
			w.groups = slices.Delete(w.groups, w.sel, w.sel+1)
			w.sel = min(w.sel, len(w.groups)-1)
			w.syncFields()
			w.save(a)
		} else {
			imutils.Textf("Group %q", g.Name)
			if imgui.InputTextWithHint("Hint words", "human head crew", &w.words, 0, nil) {
				g.Words = strings.Fields(strings.ToLower(strings.ReplaceAll(w.words, ",", " ")))
				changed = true
			}
			imgui.SetItemTooltip("Words the names likely contain, separated by spaces. Plurals and\nmisspellings are tried too. human_head counts as one piece.")
			if imgui.InputTextWithHint("Likely folders", "content/fac_helldivers/...", &w.folders, 0, nil) {
				g.Folders = nil
				for _, f := range strings.Fields(strings.ReplaceAll(w.folders, "\\", "/")) {
					g.Folders = append(g.Folders, strings.Trim(strings.ToLower(f), "/"))
				}
				changed = true
			}
			imgui.SetItemTooltip("Optional. Folders the files probably sit in, separated by spaces.\nWithout any, folders near the files (same packages) are used.")
			if a.preview != nil && a.preview.ActiveID() != (stingray.FileID{}) {
				if imgui.Button(fnt.I.Add + " Add the file in Preview") {
					w.addToGroup(a, []stingray.FileID{a.preview.ActiveID()})
				}
				imgui.SameLine()
			}
			imgui.BeginDisabledV(len(a.filesSelectedForExport) == 0)
			if imgui.Button(fmt.Sprintf("%v Add the %d files ticked for export", fnt.I.Add, len(a.filesSelectedForExport))) {
				ids := make([]stingray.FileID, 0, len(a.filesSelectedForExport))
				for id := range a.filesSelectedForExport {
					ids = append(ids, id)
				}
				slices.SortFunc(ids, func(x, y stingray.FileID) int { return x.Name.Cmp(y.Name) })
				w.addToGroup(a, ids)
			}
			imgui.EndDisabled()
			imgui.InputTextMultiline("##paste", &w.paste, imgui.NewVec2(imutils.S(420), imutils.S(50)), 0, nil)
			imgui.SameLine()
			if imgui.Button(fnt.I.ContentPaste + " Add pasted hashes") {
				var ids []stingray.FileID
				for _, f := range strings.FieldsFunc(w.paste, func(r rune) bool { return !strings.ContainsRune("0123456789abcdefABCDEFxX", r) }) {
					digits := len(strings.TrimPrefix(strings.ToLower(f), "0x"))
					if h, ok := nameguess.ParseHash(f); ok && (digits == 16 || digits == 8 && w.settings.Mode != nameguess.ModeFiles) {
						ids = append(ids, stingray.FileID{Name: stingray.Hash{Value: h}})
					}
				}
				w.addToGroup(a, ids)
				w.paste = ""
			}
			if len(g.Hashes) > 0 {
				if imgui.TreeNodeStr(fmt.Sprintf("%d files##files", len(g.Hashes))) {
					del := -1
					for i, h := range g.Hashes {
						name := "(unnamed)"
						if a.gameData != nil {
							if s, ok := a.gameData.Hashes[stingray.Hash{Value: h}]; ok {
								name = s
							}
						}
						imgui.PushIDInt(int32(i))
						if imgui.SmallButton(fnt.I.Close) {
							del = i
						}
						imgui.PopID()
						imgui.SameLine()
						imutils.Textf("%016x %v %v", h, g.Types[h], name)
					}
					if del >= 0 {
						g.Hashes = slices.Delete(g.Hashes, del, del+1)
						changed = true
					}
					imgui.TreePop()
				}
			}
		}
	}
	if w.msg != "" {
		imutils.Textcf(grey, "%v", w.msg)
	}

	// ---- how hard
	imgui.SeparatorText("Run")
	if imgui.RadioButtonBool("Quick (a few hours on an RTX 4080)", w.settings.Effort != nameguess.EffortFull) {
		w.settings.Effort, changed = nameguess.EffortQuick, true
	}
	imgui.SameLine()
	if imgui.RadioButtonBool("Full (a day or more: adds the long misspelling search)", w.settings.Effort == nameguess.EffortFull) {
		w.settings.Effort, changed = nameguess.EffortFull, true
	}
	duty := int32(w.settings.Duty)
	imgui.SetNextItemWidth(imutils.S(200))
	if imgui.SliderInt("GPU load %", &duty, 10, 100) {
		w.settings.Duty, changed = int(duty), true
	}
	imgui.SetItemTooltip("Lower it to keep the PC usable for games or rendering. Can be changed while it runs.")

	// table key
	imgui.SetNextItemWidth(imutils.S(360))
	if imgui.InputTextWithHint("Table key file", "optional: your .hd2key file", &w.settings.KeyFile, 0, nil) {
		changed = true
	}
	imgui.SameLine()
	if imgui.Button(fnt.I.FolderOpen + "##key") {
		if p, err := zenity.SelectFile(zenity.Title("Table key file"), zenity.FileFilters{{Name: "Key files", Patterns: []string{"*.hd2key", "*.lua", "*.txt"}}, {Name: "All files", Patterns: []string{"*"}}}); err == nil {
			w.settings.KeyFile, changed = p, true
		}
	}
	if w.keyFor != w.settings.KeyFile {
		w.keyFor = w.settings.KeyFile
		w.keyStatus = ""
		if w.settings.KeyFile != "" {
			if _, err := tablekey.Load(w.settings.KeyFile); err != nil {
				w.keyStatus = "Key file not usable: " + err.Error()
			} else {
				w.keyStatus = "Key file OK. The guesser opens the sealed settings tables with it and uses their text."
			}
		}
	}
	if w.keyStatus != "" {
		imutils.Textcf(grey, "%v", w.keyStatus)
	} else {
		imutils.Textcf(grey, "If you have the key of the sealed settings tables, the new tables give the guesser extra words.\nOnly the file's path is stored; the key itself is never copied.")
	}
	imgui.Checkbox("Close Filediver after starting (the guesser keeps running in its own window)", &w.settings.CloseAfter)

	canStart := a.gameData != nil && addon != "" && (w.settings.Focus != nameguess.FocusNone || len(w.groups) > 0 || w.settings.Mode != nameguess.ModeFiles)
	imgui.BeginDisabledV(!canStart)
	if imgui.ButtonV(fnt.I.PlayArrow+" Start guessing", imgui.NewVec2(imgui.ContentRegionAvail().X, 0)) {
		if err := a.startNameGuesser(addon); err != nil {
			w.err = err
		} else {
			w.err = nil
			w.refreshJobs(a, true)
		}
	}
	imgui.EndDisabled()
	if addon == "" {
		imutils.Textcf(grey, "Download the add-on above first (or put %v next to Filediver).", nameguess.ExeName)
	}
	if w.err != nil {
		imutils.TextError(w.err)
	}

	// ---- jobs
	imgui.SeparatorText("Jobs")
	w.refreshJobs(a, false)
	if len(w.jobs) == 0 {
		imutils.Textcf(grey, "None yet.")
	}
	total := 0
	for i := range w.jobs {
		jb := &w.jobs[i]
		total += jb.names
		imgui.PushIDStr(jb.dir)
		s := jb.status
		state := "not started"
		if s != nil {
			state = s.State
			if (s.State == "running" || s.State == "preparing") && !s.Running() {
				state = "not running (closed?)"
			}
		}
		mode := "file names"
		switch jb.job.Mode {
		case nameguess.ModeThin:
			mode = "thin hashes"
		case nameguess.ModeWwise:
			mode = "Wwise events"
		}
		imutils.Textf("%v  [%v]  %v, %v, %v, %d names found", filepath.Base(jb.dir), state, jb.job.Label, mode, jb.job.Effort, jb.names)
		if s != nil {
			if s.State == "running" && s.Total > 0 {
				imgui.ProgressBarV(float32(s.Done/s.Total), imgui.NewVec2(imutils.S(300), 0),
					fmt.Sprintf("stage %d/%d %s, %s, %s", s.StageIndex+1, s.Stages, s.Stage, s.Phase, speedText(s.Speed)))
				imgui.SameLine()
			}
			if s.Message != "" {
				imutils.Textcf(grey, "%v", s.Message)
			}
		}
		if s != nil && s.Running() {
			if imgui.Button(fnt.I.Stop + " Stop") {
				nameguess.Control(jb.dir, "stop")
			}
			imgui.SameLine()
			d := int32(jb.job.Duty)
			imgui.SetNextItemWidth(imutils.S(150))
			if imgui.SliderInt("GPU load %##run", &d, 10, 100) {
				jb.job.Duty = int(d)
			}
			if imgui.IsItemDeactivatedAfterEdit() {
				nameguess.Control(jb.dir, fmt.Sprintf("duty %d", jb.job.Duty))
			}
		} else if s == nil || s.State != "done" {
			imgui.BeginDisabledV(addon == "")
			if imgui.Button(fnt.I.PlayArrow + " Continue") {
				if err := launchNameGuesser(addon, jb.dir); err != nil {
					w.err = err
				}
			}
			imgui.EndDisabled()
		}
		imgui.SameLine()
		if imgui.Button(fnt.I.FolderOpen + " Folder") {
			openPath(jb.dir)
		}
		if s != nil && len(s.Recent) > 0 {
			if imgui.TreeNodeStr("Latest names") {
				for _, n := range slices.Backward(s.Recent) {
					imgui.TextUnformatted(n)
				}
				imgui.TreePop()
			}
		}
		imgui.PopID()
		imgui.Separator()
	}
	if total > 0 {
		if imgui.Button(fnt.I.Refresh + " Load found names into Filediver (reloads the game data)") {
			a.gameData = nil
			a.gameDataLoad.GoLoadGameData(a.ctx, a.extractorConfig.Gamedir, a.extractorConfig.Build, a.cacheDir)
		}
		imgui.SetItemTooltip("Names found by the guesser are read from its job folders each time Filediver loads the game data.")
	}
	a.drawNameReview()
	if changed {
		w.save(a)
	}
}

func boolFlag(b bool) imgui.TreeNodeFlags {
	if b {
		return 1
	}
	return 0
}

// nameGuessLabel names the opened build.
func (a *guiApp) nameGuessLabel() string {
	if a.gameData != nil && a.gameData.ArchivedBuild != nil {
		return a.gameData.ArchivedBuild.Label()
	}
	return "game folder"
}

// nameGuessNewFiles are the unnamed files the build diff lists as added (ok: a diff is open).
func (a *guiApp) nameGuessNewFiles() ([]uint64, bool) {
	if !a.diffReady() {
		return nil, false
	}
	seen := map[uint64]bool{}
	var out []uint64
	for _, r := range a.diff.rows {
		if r.kind == diffAdded && r.name == "" && !seen[r.id.Name.Value] {
			seen[r.id.Name.Value] = true
			out = append(out, r.id.Name.Value)
		}
	}
	return out, true
}

func (a *guiApp) startNameGuesser(addon string) error {
	w := &a.nameGuesser
	gameDir := a.extractorConfig.Gamedir
	if gameDir == "" || gameDir == "<auto-detect>" {
		var err error
		if gameDir, err = app.DetectGameDir(); err != nil {
			return err
		}
	}
	build := ""
	if a.gameData.ArchivedBuild != nil {
		build = a.gameData.ArchivedBuild.Label()
	}
	j := &nameguess.Job{Version: 1, Created: time.Now(), GameDir: gameDir, Build: build, Label: a.nameGuessLabel(),
		Focus: w.settings.Focus, Effort: w.settings.Effort, Duty: w.settings.Duty, KeyFile: w.settings.KeyFile, Mode: w.settings.Mode}
	if j.Mode != nameguess.ModeFiles {
		j.Focus = nameguess.FocusAll
	}
	if j.Duty == 0 {
		j.Duty = 100
	}
	dir, err := nameguess.NewJobDir(a.nameGuessJobsDir(), j.Label)
	if err != nil {
		return err
	}
	if j.Focus == nameguess.FocusList {
		hs, ok := a.nameGuessNewFiles()
		if !ok || len(hs) == 0 {
			return errors.New("the build diff lists no new unnamed files")
		}
		if err := nameguess.WriteFocus(dir, hs); err != nil {
			return err
		}
	}
	var gs []nameguess.Group
	for _, g := range w.groups {
		if len(g.Hashes) > 0 {
			gs = append(gs, g)
		}
	}
	if len(gs) > 0 {
		if err := nameguess.SaveGroups(filepath.Join(dir, "groups.txt"), gs); err != nil {
			return err
		}
	} else if j.Focus == nameguess.FocusNone && j.Mode == nameguess.ModeFiles {
		return errors.New("no group has any files")
	}
	if err := nameguess.SaveJob(dir, j); err != nil {
		return err
	}
	if err := launchNameGuesser(addon, dir); err != nil {
		return err
	}
	a.logger.Infof("Name guesser started: %v", dir)
	if w.settings.CloseAfter {
		a.closeRequested = true
	}
	return nil
}

// launchNameGuesser starts the add-on in its own window, detached from Filediver.
func launchNameGuesser(addon, jobDir string) error {
	cmd := exec.Command(addon, "-job", jobDir)
	cmd.Dir = filepath.Dir(addon)
	detach(cmd)
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}

func openPath(p string) { open.Start(p) }

func readJSON(b []byte, v any) error { return json.Unmarshal(b, v) }

func writeJSON(v any) ([]byte, error) { return json.MarshalIndent(v, "", "  ") }

// drawExtension shows the add-on download, or why there is none.
func (w *nameGuesserWindow) drawExtension(title string) {
	if w.extErr != nil {
		imgui.TextUnformatted(title)
		imutils.Textcf(imgui.NewVec4(0.8, 0.8, 0.8, 1), "%v", nameGuesserFeatures)
		imutils.Textcf(imgui.NewVec4(0.8, 0.8, 0.8, 1), "No download for this version (%v).\nPut %v next to Filediver instead.", w.extErr, nameguess.ExeName)
		return
	}
	w.ext.DrawAndUpdate(title, nameGuesserFeatures)
}

func speedText(perSec float64) string {
	if perSec >= 1e9 {
		return fmt.Sprintf("%.1f billion names/s", perSec/1e9)
	}
	return fmt.Sprintf("%.0f million names/s", perSec/1e6)
}
