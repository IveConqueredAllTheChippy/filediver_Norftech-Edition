// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package main

// Tools > Open a mod (FORK.md 290): lays somebody's mod over the game's files,
// with its options, so its models, textures and sounds can be looked at and
// exported like the game's own. The mod is only read.

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/AllenDang/cimgui-go/imgui"
	"github.com/ncruces/zenity"
	fnt "github.com/xypwn/filediver/cmd/filediver-gui/fonts"
	"github.com/xypwn/filediver/cmd/filediver-gui/imutils"
	"github.com/xypwn/filediver/modkit"
	"github.com/xypwn/filediver/stingray"
)

var modWindowTitle = fnt.I.Layers + " Open a mod"

// modWindow is what the window works on. The fields under mu are written by
// the goroutines that pick and open a mod.
type modWindow struct {
	mu       sync.Mutex
	busy     bool
	what     string
	done     int
	total    int
	opened   *modkit.Mod // just opened, not yet taken over by the window
	err      error
	mod      *modkit.Mod
	picks    []modkit.Pick
	contents string // of the mod with these picks, in words

	shown   *modkit.View // lies over the game's files, or will after loading
	pending bool         // shown was changed: load again with the next frame
}

func isModFile(p string) bool {
	l := strings.ToLower(filepath.Base(p))
	switch filepath.Ext(l) {
	case ".zip", ".7z", ".rar":
		return true
	}
	return strings.Contains(l, ".patch_")
}

// openDropped takes a mod that was dropped on the window.
func (a *guiApp) openDropped(paths []string) {
	for _, p := range paths {
		if isModFile(p) {
			a.isModWindowOpen = true
			a.mods.open(func() (string, error) { return p, nil })
			return
		}
	}
}

// open opens the mod that pick names, in the background.
func (w *modWindow) open(pick func() (string, error)) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.busy {
		return
	}
	w.busy, w.err, w.what, w.done, w.total = true, nil, "", 0, 0
	go func() {
		p, err := pick()
		var m *modkit.Mod
		if err == nil {
			m, err = modkit.Open(p, modkit.OpenOptions{Progress: func(what string, done, total int) {
				w.mu.Lock()
				w.what, w.done, w.total = what, done, total
				w.mu.Unlock()
			}})
		}
		w.mu.Lock()
		defer w.mu.Unlock()
		w.busy = false
		if errors.Is(err, zenity.ErrCanceled) {
			return
		}
		w.opened, w.err = m, err
	}()
}

// take makes the mod that was just opened the one in the window.
func (w *modWindow) take() {
	w.mu.Lock()
	m := w.opened
	w.opened = nil
	w.mu.Unlock()
	if m == nil {
		return
	}
	if w.mod != nil && (w.shown == nil || w.shown.Mod != w.mod) {
		w.mod.Close()
	}
	w.mod, w.picks = m, m.Default()
	w.count()
}

// count says in words what is in the mod with the options as they are.
func (w *modWindow) count() {
	n := map[string]int{}
	for _, id := range w.mod.View(w.picks).IDs() {
		switch id.Type {
		case stingray.Sum("unit"):
			n["models"]++
		case stingray.Sum("texture"):
			n["textures"]++
		case stingray.Sum("material"):
			n["materials"]++
		case stingray.Sum("wwise_bank"), stingray.Sum("wwise_stream"):
			n["sound files"]++
		case stingray.Sum("animation"):
			n["animations"]++
		default:
			n["other files"]++
		}
	}
	names := slices.SortedFunc(maps.Keys(n), func(a, b string) int {
		return cmp.Or(cmp.Compare(btoi(a == "other files"), btoi(b == "other files")), cmp.Compare(n[b], n[a]), cmp.Compare(a, b))
	})
	var parts []string
	for _, s := range names {
		one := s
		if n[s] == 1 {
			one = strings.TrimSuffix(s, "s")
		}
		parts = append(parts, fmt.Sprintf("%d %s", n[s], one))
	}
	w.contents = cmp.Or(strings.Join(parts, ", "), "nothing: every option is off")
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}

// show lays a mod over the game's files, or takes it off (nil), with the next
// frame.
func (w *modWindow) show(v *modkit.View) {
	if old := w.shown; old != nil && old.Mod != w.mod && (v == nil || v.Mod != old.Mod) {
		old.Mod.Close()
	}
	w.shown, w.pending = v, true
}

// close deletes what was unpacked, when the program ends.
func (w *modWindow) close() {
	if w.shown != nil {
		w.shown.Mod.Close()
	}
	if w.mod != nil && (w.shown == nil || w.shown.Mod != w.mod) {
		w.mod.Close()
	}
}

// applyPendingMod starts loading the game's files again after a mod was laid
// over them or taken off. Like applyPendingBuildSwitch it is called before
// anything of a frame is drawn.
func (a *guiApp) applyPendingMod() {
	if !a.mods.pending || !a.gameDataLoad.finished() {
		return
	}
	a.mods.pending = false
	a.gameDataLoad.Mod = a.mods.shown
	a.gameData = nil
	a.gameDataLoad.GoLoadGameData(a.ctx, a.extractorConfig.Gamedir, a.extractorConfig.Build, a.cacheDir)
}

func (a *guiApp) drawModWindow() {
	w := &a.mods
	w.take()
	if !a.isModWindowOpen {
		return
	}
	imgui.SetNextWindowSizeV(imutils.SVec2(520, 460), imgui.CondFirstUseEver)
	defer imgui.End()
	if !imgui.BeginV(modWindowTitle, &a.isModWindowOpen, 0) {
		return
	}
	imgui.PushTextWrapPos()
	defer imgui.PopTextWrapPos()
	imgui.TextUnformatted("See a mod the way the game would: its models, textures and sounds take the place of the game's own in the Browser, ready to look at and to export. The mod and the game are only read.")
	imgui.Spacing()

	w.mu.Lock()
	busy, what, done, total, err := w.busy, w.what, w.done, w.total, w.err
	w.mu.Unlock()
	imgui.BeginDisabledV(busy)
	if imgui.Button(fnt.I.FolderZip + " Choose a mod...") {
		w.open(func() (string, error) {
			return zenity.SelectFile(zenity.Title("Choose a mod"), zenity.FileFilters{
				{Name: "Mods (.zip, .7z, .rar)", Patterns: []string{"*.zip", "*.7z", "*.rar"}, CaseFold: true},
				{Name: "All files", Patterns: []string{"*"}}})
		})
	}
	imgui.SetItemTooltip("You can also drop the file on this window.")
	imgui.SameLine()
	if imgui.Button(fnt.I.FolderOpen + " Unpacked mod...") {
		w.open(func() (string, error) {
			return zenity.SelectFile(zenity.Title("Choose the folder of a mod"), zenity.Directory())
		})
	}
	imgui.EndDisabled()
	if busy && what != "" {
		if total > 0 {
			imgui.ProgressBarV(float32(done)/float32(total), imgui.NewVec2(-1, 0), what)
		} else {
			imgui.TextUnformatted(what)
		}
	}
	if err != nil {
		imutils.TextError(err)
	}
	if w.mod != nil {
		a.drawModOptions()
	}
}

func (a *guiApp) drawModOptions() {
	w := &a.mods
	m := w.mod
	imgui.SeparatorText(m.Name)
	var facts []string
	if m.Author != "" {
		facts = append(facts, "by "+m.Author)
	}
	if m.Version != "" {
		facts = append(facts, "version "+m.Version)
	}
	if len(facts) > 0 {
		imgui.TextUnformatted(strings.Join(facts, ", "))
	}
	if p := m.Page(); p != "" {
		imgui.TextLinkOpenURLV(p, p)
	}
	for _, p := range m.Problems {
		imutils.Textcf(imgui.NewVec4(0.9, 0.7, 0.2, 1), "%v", p)
	}
	changed := false
	for i, o := range m.Options {
		p := &w.picks[i]
		imgui.PushIDInt(int32(i))
		changed = imgui.Checkbox(o.Name, &p.On) || changed
		if o.About != "" {
			imutils.SetItemTooltip(o.About)
		}
		if len(o.Choices) > 0 && p.On {
			imgui.Indent()
			imgui.SetNextItemWidth(-1)
			if imgui.BeginCombo("##choice", o.Choices[p.Choice].Name) {
				for c, choice := range o.Choices {
					if imgui.SelectableBoolV(fmt.Sprintf("%v##%d", choice.Name, c), c == p.Choice, 0, imgui.NewVec2(0, 0)) {
						p.Choice, changed = c, true
					}
				}
				imgui.EndCombo()
			}
			imgui.Unindent()
		}
		imgui.PopID()
	}
	if changed {
		w.count()
	}
	imgui.Spacing()
	imutils.Textf("In it: %v", w.contents)
	imgui.Spacing()

	ready := a.gameDataLoad.finished()
	hd1 := a.isHD1()
	same := w.shown != nil && w.shown.Mod == m && slices.Equal(w.shown.Picks, w.picks)
	imgui.BeginDisabledV(!ready || hd1 || same)
	label := " Show it in the Browser"
	if w.shown != nil && w.shown.Mod == m {
		label = " Show it with these options"
	}
	if imgui.Button(fnt.I.Layers + label) {
		w.show(m.View(slices.Clone(w.picks)))
	}
	imgui.EndDisabled()
	if hd1 {
		imgui.TextUnformatted("This works with Helldivers 2. Switch in Settings > Game.")
	}
	if same && ready {
		imgui.SameLine()
		imgui.TextUnformatted("It is in the Browser now.")
	}
	imgui.Spacing()
	imutils.Textf("What you export from it is the work of %v. For yourself, have fun with it. Before you share it anywhere, please ask, and name them.", m.Who())
	imgui.TextUnformatted("To change a mod and save it again, use the Norftech tools for it, for example the Vehicle Animator.")
}

// drawModBar is the line above the file list while a mod is open.
func (a *guiApp) drawModBar() {
	gd := a.gameData
	if gd == nil || gd.Mod == nil {
		return
	}
	imutils.Textf("%v Mod: %v", fnt.I.Layers, gd.Mod.Mod.Name)
	if c := gd.Mod.Mod.Chosen(gd.Mod.Picks); c != "" {
		imutils.SetItemTooltip(c)
	}
	if imgui.SmallButton("Options##mod") {
		a.isModWindowOpen = true
	}
	imgui.SameLine()
	if imgui.SmallButton(fnt.I.Close + " Take it off##mod") {
		a.mods.show(nil)
	}
	imgui.SetItemTooltip("Go back to the game's own files.")
	n := len(gd.DataDir.Archives[gd.ModArchive])
	if imgui.Checkbox(fmt.Sprintf("Only the mod's files (%d)##mod", n), &gd.OnlyMod) {
		gd.UpdateSearchQuery(a.gameFileSearchQuery, a.selectedGameFileTypes, a.selectedArchives)
		a.allSelectedForExport = a.calcAllSelectedForExport()
		a.scrollToSelectedFile = true
	}
}
