// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package main

// Patch Exporter add-on window (fork item 75). The exporter is a separate
// program (repository Norftech-HD2-Patch-Exporter). This window hands it a
// list of files and the open game folder or archived build, starts it, and
// follows its progress through the status file it writes. The exporter only
// writes files into the export folder; it refuses to write into a game
// install.

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/AllenDang/cimgui-go/imgui"
	"github.com/xypwn/filediver/app"
	"github.com/xypwn/filediver/buildarchive"
	fnt "github.com/xypwn/filediver/cmd/filediver-gui/fonts"
	"github.com/xypwn/filediver/cmd/filediver-gui/github"
	"github.com/xypwn/filediver/cmd/filediver-gui/imutils"
	"github.com/xypwn/filediver/cmd/filediver-gui/widgets"
	"github.com/xypwn/filediver/stingray"
)

const (
	patchExporterWindowName = "Patch Exporter"
	patchExporterExeName    = "patch-exporter"
	patchExporterRepoUser   = "IveConqueredAllTheChippy"
	patchExporterRepoName   = "Norftech-HD2-Patch-Exporter"
)

var patchExporterWindowTitle = fnt.I.Package2 + " " + patchExporterWindowName

const patchExporterFeatures = `- Write files as a game-format patch archive (Tools > Patch Exporter)
- Takes ticked files or cut content, with their materials, textures and animations`

// patchExporterSettings are the window's choices, kept in patch-exporter/settings.json.
type patchExporterSettings struct {
	What     string // ticked, cut, preview
	CutBuild string // first, last, open
	Deps     string // none, direct, full
	Lean     bool
	Archive  string
	Patch    int
	Loose    bool
}

// patchExporterStatus mirrors the exporter's -status file.
type patchExporterStatus struct {
	Stage    string   `json:"stage"`
	Message  string   `json:"message"`
	Done     int      `json:"done"`
	Total    int      `json:"total"`
	Files    int      `json:"files"`
	Bytes    int64    `json:"bytes"`
	Outputs  []string `json:"outputs"`
	Error    string   `json:"error"`
	Finished bool     `json:"finished"`
}

type patchExporterWindow struct {
	loaded   bool
	settings patchExporterSettings

	extInit bool
	ext     *widgets.Extension
	extErr  error

	running    bool
	started    time.Time
	statusPath string
	outDir     string
	status     patchExporterStatus
	statusRead time.Time
	msg        string
}

func (a *guiApp) patchExporterDir() string { return filepath.Join(a.downloadsDir, "patch-exporter") }

func (w *patchExporterWindow) load(a *guiApp) {
	w.loaded = true
	w.settings = patchExporterSettings{What: "ticked", CutBuild: "first", Deps: "full", Lean: true, Archive: "9ba626afa44a3aa3"}
	if b, err := os.ReadFile(filepath.Join(a.patchExporterDir(), "settings.json")); err == nil {
		readJSON(b, &w.settings)
	}
}

func (w *patchExporterWindow) save(a *guiApp) {
	os.MkdirAll(a.patchExporterDir(), 0777)
	if b, err := writeJSON(&w.settings); err == nil {
		os.WriteFile(filepath.Join(a.patchExporterDir(), "settings.json"), b, 0666)
	}
}

// initExtension sets up the download of the add-on: the latest release of its own repository.
func (w *patchExporterWindow) initExtension(a *guiApp) {
	w.extInit = true
	asset := github.ReleaseAsset{Filename: patchExporterExeName + "-" + runtime.GOOS + ".zip"}
	asset.User, asset.Repo = patchExporterRepoUser, patchExporterRepoName
	info := github.ReleaseAssetInfo{ReleaseAsset: asset}
	if i, err := asset.FetchInfo(""); err == nil {
		info = i
	} else {
		w.extErr = err
	}
	w.ext = widgets.NewExtension(a.ctx, a.downloadsDir, patchExporterExeName, info, false)
}

func (w *patchExporterWindow) drawExtension(title string) {
	if w.extErr != nil {
		imgui.TextUnformatted(title)
		imutils.Textcf(imgui.NewVec4(0.8, 0.8, 0.8, 1), "%v", patchExporterFeatures)
		imutils.Textcf(imgui.NewVec4(0.8, 0.8, 0.8, 1), "No download found (%v).\nPut %v next to Filediver instead.", w.extErr, patchExporterExeName)
		return
	}
	w.ext.DrawAndUpdate(title, patchExporterFeatures)
}

// patchExporterAddonPath finds the add-on: next to Filediver, or in the extensions folder.
func (a *guiApp) patchExporterAddonPath() string {
	exe := patchExporterExeName
	if runtime.GOOS == "windows" {
		exe += ".exe"
	}
	var dirs []string
	if self, err := os.Executable(); err == nil {
		dirs = append(dirs, filepath.Dir(self))
	}
	dirs = append(dirs, filepath.Join(a.downloadsDir, patchExporterExeName))
	for _, d := range dirs {
		p := filepath.Join(d, exe)
		if fi, err := os.Stat(p); err == nil && fi.Mode().IsRegular() {
			return p
		}
	}
	return ""
}

// patchExportList builds the exporter's selection list: one "0xTYPE:0xNAME [@build]" line per file.
func (a *guiApp) patchExportList(s patchExporterSettings) ([]string, error) {
	line := func(id stingray.FileID, build string) string {
		l := fmt.Sprintf("0x%016x:0x%016x", id.Type.Value, id.Name.Value)
		if build != "" {
			l += "\t@" + build
		}
		if a.gameData != nil {
			if n, ok := a.gameData.Hashes[id.Name]; ok {
				l += "\t# " + n
			}
		}
		return l
	}
	var out []string
	switch s.What {
	case "ticked":
		for id := range a.filesSelectedForExport {
			out = append(out, line(id, ""))
		}
	case "preview":
		if a.preview != nil && a.preview.ActiveID() != (stingray.FileID{}) {
			out = append(out, line(a.preview.ActiveID(), ""))
		}
	case "cut":
		rows := map[stingray.FileID]cutRow{}
		for _, r := range a.cut.rows {
			rows[r.id] = r
		}
		for id, on := range a.cut.exportSel {
			if !on {
				continue
			}
			r, ok := rows[id]
			build := ""
			switch {
			case !ok || s.CutBuild == "open":
			case s.CutBuild == "last":
				build = r.last
			default:
				build = r.first
			}
			out = append(out, line(id, build))
		}
	}
	if len(out) == 0 {
		return nil, errors.New("nothing to export: tick files first")
	}
	slices.Sort(out)
	return out, nil
}

// startPatchExport writes the list and starts the add-on in a console window of its own.
func (w *patchExporterWindow) start(a *guiApp, exe string) error {
	src := a.extractorConfig.Gamedir
	if src == "" {
		return errors.New("no game folder or game version archive is set")
	}
	lines, err := a.patchExportList(w.settings)
	if err != nil {
		return err
	}
	isStore := buildarchive.IsStore(src)
	stamp := time.Now().Format("20060102-150405")
	jobDir := filepath.Join(a.patchExporterDir(), "jobs", stamp)
	if err := os.MkdirAll(jobDir, 0777); err != nil {
		return err
	}
	listPath := filepath.Join(jobDir, "files.txt")
	if err := os.WriteFile(listPath, []byte(strings.Join(lines, "\n")+"\n"), 0666); err != nil {
		return err
	}
	outDir := filepath.Join(a.preferences.ExportOutputDir, "patches", stamp)
	args := []string{"export", "-source", src, "-list", listPath, "-deps", w.settings.Deps,
		"-out", outDir, "-archive", w.settings.Archive, "-status", filepath.Join(jobDir, "status.json")}
	if isStore {
		if b := a.openedBuildLabel(); b != "" && b != app.NewestBuild {
			args = append(args, "-build", b)
		}
		if w.settings.Lean {
			args = append(args, "-lean", "newest")
		}
	}
	if w.settings.Loose {
		args = append(args, "-loose")
	} else {
		args = append(args, "-patch", strconv.Itoa(w.settings.Patch))
	}
	os.WriteFile(filepath.Join(jobDir, "command.txt"), []byte(strings.Join(append([]string{exe}, args...), "\n")+"\n"), 0666)
	cmd := exec.Command(exe, args...)
	cmd.Dir = jobDir
	detach(cmd)
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait()
	w.running, w.started, w.outDir = true, time.Now(), outDir
	w.statusPath = filepath.Join(jobDir, "status.json")
	w.status = patchExporterStatus{Stage: "starting"}
	w.msg = ""
	return nil
}

func (w *patchExporterWindow) poll() {
	if !w.running || time.Since(w.statusRead) < 500*time.Millisecond {
		return
	}
	w.statusRead = time.Now()
	b, err := os.ReadFile(w.statusPath)
	if err != nil {
		if time.Since(w.started) > time.Minute {
			w.running = false
			w.msg = "The exporter did not report back; see its console window."
		}
		return
	}
	var s patchExporterStatus
	if json.Unmarshal(b, &s) == nil {
		w.status = s
		if s.Finished {
			w.running = false
		}
	}
}

func (a *guiApp) drawPatchExporterWindow() {
	if !a.isPatchExporterOpen {
		return
	}
	imgui.SetNextWindowSizeV(imutils.SVec2(620, 560), imgui.CondFirstUseEver)
	defer imgui.End()
	if !imgui.BeginV(patchExporterWindowTitle, &a.isPatchExporterOpen, 0) {
		return
	}
	w := &a.patchExporter
	if !w.loaded {
		w.load(a)
	}
	if !w.extInit {
		w.initExtension(a)
	}
	w.poll()
	if a.isHD1() {
		imgui.PushTextWrapPos()
		imgui.TextUnformatted("The patch exporter writes archives for Helldivers 2 only. Switch to it under Settings > Game.")
		imgui.PopTextWrapPos()
		return
	}
	grey := imgui.NewVec4(0.75, 0.75, 0.75, 1)
	changed := false

	addon := a.patchExporterAddonPath()
	if imgui.CollapsingHeaderBoolPtrV("Add-on", nil, imgui.TreeNodeFlagsDefaultOpen*boolFlag(addon == "")) {
		if addon != "" {
			imutils.Textcf(grey, "Add-on: %v", addon)
		} else {
			imutils.Textcf(grey, "The patch exporter is a separate download. It also runs on its own from a command line.")
		}
		w.drawExtension("Patch exporter")
	}

	imgui.SeparatorText("Files")
	radio := func(label, val string) {
		if imgui.RadioButtonBool(label, w.settings.What == val) {
			w.settings.What, changed = val, true
		}
	}
	radio(fmt.Sprintf("Files ticked for export (%d)", len(a.filesSelectedForExport)), "ticked")
	nCut := 0
	for _, on := range a.cut.exportSel {
		if on {
			nCut++
		}
	}
	radio(fmt.Sprintf("Cut content ticked for export (%d)", nCut), "cut")
	radio("The file in Preview", "preview")
	if w.settings.What == "cut" {
		imgui.Indent()
		imgui.TextUnformatted("Take each file from")
		for _, c := range [][2]string{{"first", "the first build that had it"}, {"last", "the last build that had it"}, {"open", "the build open now"}} {
			imgui.SameLine()
			if imgui.RadioButtonBool(c[1]+"##cb"+c[0], w.settings.CutBuild == c[0]) {
				w.settings.CutBuild, changed = c[0], true
			}
		}
		imgui.Unindent()
	}

	imgui.SeparatorText("What goes with them")
	for _, d := range [][3]string{
		{"none", "Only these files", "Just the files themselves."},
		{"direct", "Plus what they use", "Bones, state machine, geometry group and materials of a unit;\nbase material and textures of a material; animations of a state machine."},
		{"full", "Plus everything they use", "Follows those references all the way down (a unit's materials' textures, and so on)."},
	} {
		if imgui.RadioButtonBool(d[1]+"##deps"+d[0], w.settings.Deps == d[0]) {
			w.settings.Deps, changed = d[0], true
		}
		imutils.SetItemTooltip(d[2])
	}
	if buildarchive.IsStore(a.extractorConfig.Gamedir) {
		if imgui.Checkbox("Leave out files the newest build already has (the patch only adds)", &w.settings.Lean) {
			changed = true
		}
		imgui.SetItemTooltip("Shared files such as base shaders and dummy textures are left out when the newest\nbuild has them, so the patch never replaces the game's own copies with old ones.\nThe files you picked always go in.")
	}

	imgui.SeparatorText("Archive")
	if imgui.Checkbox("Plain archive for viewing in Filediver (no patch number)", &w.settings.Loose) {
		changed = true
	}
	imgui.SetItemTooltip("Writes <time>\\data\\9ba626afa44a3aa3 (no patch number) plus the build's type library, entity\nand armour kit tables in data\\game, so the <time> folder opens in Filediver as a game folder\nwith the visibility masks and mounts of the build the files came from.")
	imgui.SetNextItemWidth(imutils.S(180))
	if imgui.InputTextWithHint("Archive name##arch", "9ba626afa44a3aa3", &w.settings.Archive, 0, nil) {
		changed = true
	}
	if !w.settings.Loose {
		imgui.SameLine()
		imgui.SetNextItemWidth(imutils.S(100))
		p := int32(w.settings.Patch)
		if imgui.InputInt("Patch number", &p) {
			w.settings.Patch, changed = max(0, int(p)), true
		}
	}
	imutils.Textcf(grey, "Written to %v", filepath.Join(a.preferences.ExportOutputDir, "patches", "<time>"))
	imutils.Textcf(grey, "The exporter only makes files. Copying a patch into a game is up to you.")
	if changed {
		w.save(a)
	}

	imgui.Separator()
	imgui.BeginDisabledV(addon == "" || w.running)
	if imgui.Button(fnt.I.Package2 + " Export as patch") {
		if err := w.start(a, addon); err != nil {
			w.msg = err.Error()
		}
	}
	imgui.EndDisabled()
	if addon == "" {
		imgui.SameLine()
		imutils.Textcf(grey, "Download the add-on first.")
	}
	if w.msg != "" {
		imutils.TextError(errors.New(w.msg))
	}
	s := w.status
	if w.running || s.Stage != "" {
		frac := float32(0)
		if s.Total > 0 {
			frac = float32(s.Done) / float32(s.Total)
		}
		imgui.ProgressBarV(frac, imgui.NewVec2(-1, 0), fmt.Sprintf("%v %v", s.Stage, s.Message))
		if s.Error != "" {
			imutils.TextError(errors.New(s.Error))
		}
		if s.Finished && s.Error == "" {
			imgui.TextUnformatted(fmt.Sprintf("Done: %d files, %.1f MiB.", s.Files, float64(s.Bytes)/(1<<20)))
			for _, o := range s.Outputs {
				imutils.Textcf(grey, "%v", filepath.Base(o))
			}
			if imgui.Button(fnt.I.FolderOpen + " Open folder") {
				openPath(w.outDir)
			}
		}
	}
}
