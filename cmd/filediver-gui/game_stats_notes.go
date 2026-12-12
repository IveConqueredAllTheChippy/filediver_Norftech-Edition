// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package main

// Game Stats "Print patch notes": writes every stat that changed between the compare
// build and the shown build to a file, the way the wiki's balance notes read, as
// Markdown or as a self-contained HTML page.

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/AllenDang/cimgui-go/imgui"
	"github.com/ncruces/zenity"
	fnt "github.com/xypwn/filediver/cmd/filediver-gui/fonts"
	"github.com/xypwn/filediver/cmd/filediver-gui/imutils"
	"github.com/xypwn/filediver/gamestats"
)

const notesPopup = "Print patch notes"

// patchNotesState is the popup's state (kept in gameStatsWindow, guarded by its mu).
type patchNotesState struct {
	open     bool
	each     bool // one section per patch between the two builds
	newStats bool
	busy     bool
	msg      string
	path     string // last file written
}

// drawPatchNotesButton draws the button that opens the popup; ci is the compare build.
func (a *guiApp) drawPatchNotesButton(ci int) {
	w := &a.gameStats
	imgui.BeginDisabledV(ci < 0 || w.notes.busy)
	if imgui.Button(fnt.I.Print + " Print patch notes...") {
		w.notes.open = true
	}
	imgui.EndDisabled()
	if ci < 0 {
		if imgui.IsItemHoveredV(imgui.HoveredFlagsAllowWhenDisabled) {
			imgui.SetTooltip("Pick a build to compare with (previous build or a picked one) first.")
		}
	} else {
		imgui.SetItemTooltip("Write every stat that changed from the compare build to the shown build\nto a Markdown or HTML file, like the wiki's patch notes.")
	}
}

func (a *guiApp) drawPatchNotesPopup(ci int) {
	w := &a.gameStats
	n := &w.notes
	if n.open {
		n.open = false
		imgui.OpenPopupStr(notesPopup)
	}
	imgui.SetNextWindowSizeV(imgui.NewVec2(imutils.S(520), 0), imgui.CondAppearing)
	if !imgui.BeginPopup(notesPopup) {
		return
	}
	defer imgui.EndPopup()
	if ci < 0 {
		imgui.TextUnformatted("Pick a build to compare with first.")
		return
	}
	from, to := ci, w.sel
	if from > to {
		from, to = to, from
	}
	imutils.Textf("Stat changes from %s to %s", w.label(from), w.label(to))
	imgui.Separator()

	imgui.TextUnformatted("Format:")
	imgui.SameLine()
	if imgui.RadioButtonBool("Markdown (.md)", !a.preferences.PatchNotesHTML) && a.preferences.PatchNotesHTML {
		a.preferences.PatchNotesHTML = false
		a.preferences.Save(a.preferencesPath)
	}
	imgui.SetItemTooltip("Plain text with headings and lists; reads well in Obsidian, VS Code, GitHub or Discord.")
	imgui.SameLine()
	if imgui.RadioButtonBool("Web page (.html)", a.preferences.PatchNotesHTML) && !a.preferences.PatchNotesHTML {
		a.preferences.PatchNotesHTML = true
		a.preferences.Save(a.preferencesPath)
	}
	imgui.SetItemTooltip("One file that opens in any browser: coloured better/worse marks, a filter box,\nlight and dark mode. Nothing to install to read it.")

	if to-from > 1 {
		imgui.Checkbox("One section per patch in between", &n.each)
		imgui.SetItemTooltip(fmt.Sprintf("Off: one list, %s against %s.\nOn: each of the %d builds in between against the build before it, newest first\n(builds where nothing changed are left out).", w.label(to), w.label(from), to-from))
	}
	imgui.Checkbox("Stats new to an item", &n.newStats)
	imgui.SetItemTooltip("Also list stats an existing item did not have before. Mostly fields a patch\nadded to a table (a new setting on every weapon), not balance changes.")
	if w.showUnnamed {
		imgui.TextDisabled("Unnamed fields are on: their changes are listed too.")
	} else {
		imgui.TextDisabled("Unnamed fields are left out (as in the window).")
	}
	imgui.Spacing()

	imgui.BeginDisabledV(n.busy)
	if imgui.Button(fnt.I.Save + " Save...") {
		a.savePatchNotes(from, to)
	}
	imgui.EndDisabled()
	if n.busy {
		imgui.SameLine()
		imgui.TextUnformatted(fnt.I.HourglassEmpty + " Writing...")
	}
	if n.msg != "" {
		imgui.TextWrapped(n.msg)
	}
	if n.path != "" && !n.busy {
		if imgui.Button(fnt.I.OpenInNew + " Open file") {
			openPath(n.path)
		}
		imgui.SameLine()
		if imgui.Button(fnt.I.FolderOpen + " Open folder") {
			openPath(filepath.Dir(n.path))
		}
	}
}

// savePatchNotes asks where to save and writes the notes in the background.
func (a *guiApp) savePatchNotes(from, to int) {
	w := &a.gameStats
	n := &w.notes
	html := a.preferences.PatchNotesHTML
	ext := ".md"
	if html {
		ext = ".html"
	}
	name := "patch-notes_" + fileSafe(w.label(from)) + "_to_" + fileSafe(w.label(to)) + ext
	dir := a.preferences.PatchNotesDir
	if dir == "" {
		dir = a.preferences.ExportOutputDir
	}
	if dir != "" {
		name = filepath.Join(dir, name)
	}
	filter := zenity.FileFilters{{Name: "Markdown", Patterns: []string{"*.md"}}}
	if html {
		filter = zenity.FileFilters{{Name: "Web page", Patterns: []string{"*.html"}}}
	}
	// The dialog blocks: the window's lock is released while it is open.
	w.mu.Unlock()
	path, err := zenity.SelectFileSave(zenity.Title("Save patch notes"), zenity.Filename(name), zenity.ConfirmOverwrite(), filter)
	w.mu.Lock()
	if err != nil || w.hist == nil {
		return // cancelled, or the history is being reloaded
	}
	if filepath.Ext(path) == "" {
		path += ext
	}
	a.preferences.PatchNotesDir = filepath.Dir(path)
	a.preferences.Save(a.preferencesPath)

	// Everything the writer needs, so it does not touch the window's caches.
	hist, live, named, each, newStats := w.hist, w.live, !w.showUnnamed, n.each && to-from > 1, n.newStats
	labels := map[int]string{from: w.label(from), to: w.label(to)}
	n.busy, n.msg, n.path = true, "", ""
	go func() {
		cat := func(i int) *gamestats.Catalogue {
			var c *gamestats.Catalogue
			if i < len(hist.Builds) {
				c = hist.Catalogue(i)
			} else if live != nil {
				c = live
			}
			if named {
				c = c.Named()
			}
			return c
		}
		var patches []*gamestats.Patch
		if each {
			patches = gamestats.PatchRange(from, to, newStats, cat)
		} else {
			patches = []*gamestats.Patch{gamestats.PatchNotesOpts(cat(to), cat(from), newStats)}
		}
		var buf bytes.Buffer
		title := gamestats.PatchNotesTitle(labels[from], labels[to])
		if html {
			err = gamestats.WriteHTML(&buf, title, patches)
		} else {
			err = gamestats.WriteMarkdown(&buf, title, patches)
		}
		if err == nil {
			err = os.WriteFile(path, buf.Bytes(), 0o644)
		}
		changes := 0
		for _, p := range patches {
			changes += p.Stats
		}
		w.mu.Lock()
		defer w.mu.Unlock()
		n.busy = false
		if err != nil {
			n.msg = "Saving failed: " + err.Error()
			return
		}
		n.path = path
		n.msg = fmt.Sprintf("Saved %s (%d stat changes", path, changes)
		if each {
			n.msg += fmt.Sprintf(" in %d patches", len(patches))
		}
		n.msg += ")."
	}()
}

// fileSafe makes a build label usable in a file name.
func fileSafe(s string) string {
	s = strings.TrimSuffix(s, " (read with key)")
	return strings.Map(func(r rune) rune {
		if strings.ContainsRune(`<>:"/\|?* `, r) || r < 32 {
			return '_'
		}
		return r
	}, s)
}
