// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package main

// Draws the Browser's folder tree (fork item 48). Model: nav_tree.go.

import (
	"fmt"
	"maps"
	"strings"

	"github.com/AllenDang/cimgui-go/imgui"
	fnt "github.com/xypwn/filediver/cmd/filediver-gui/fonts"
	"github.com/xypwn/filediver/cmd/filediver-gui/imutils"
	"github.com/xypwn/filediver/stingray"
)

// navTreeAutoOpen: a search leaving at most this many files opens every folder.
const navTreeAutoOpen = 500

const unnamedFolderTip = "The game stores most of its files under a number (a hash), not a name.\n" +
	"Nobody has found the real names of these files yet, so they are sorted here by file type.\n" +
	"They work like any other file: click one to preview it, tick it to export it.\n" +
	"When a name is found (Name Guesser, addnames), the file moves to its real folder."

// navTreeState is the tree's view state kept between frames.
type navTreeState struct {
	*navTree
	lastActive   stingray.FileID
	focused      bool   // the tree had keyboard focus last frame
	scrollFolder string // folder row to scroll to and focus this frame ("" none)
	scrollFile   bool   // scroll to the active file this frame
	// The open folders from before a search opened everything (nil when none).
	savedExpanded map[string]bool
}

func (a *guiApp) navTreeNames() navNames {
	gd := a.gameData
	return navNames{
		name: func(h stingray.Hash) (string, bool) {
			s, ok := gd.Hashes[h]
			return s, ok
		},
		typeName: gd.LookupHash,
	}
}

// navTreeSync builds the tree again when the Browser's results, the known names or the
// browsed build changed.
func (a *guiApp) navTreeSync() *navTreeState {
	if a.navTree == nil {
		a.navTree = &navTreeState{navTree: newNavTree()}
	}
	t := a.navTree
	gd := a.gameData
	if t.root != nil && t.builtGen == gd.SearchGen && t.builtNames == len(gd.Hashes) && t.builtBuild == any(gd) {
		return t
	}
	searchChanged := t.root == nil || t.builtGen != gd.SearchGen || t.builtBuild != any(gd)
	t.build(gd.SortedSearchResultFileIDs, a.navTreeNames())
	t.builtGen, t.builtNames, t.builtBuild = gd.SearchGen, len(gd.Hashes), any(gd)
	n := len(gd.SortedSearchResultFileIDs)
	if searchChanged {
		if n <= navTreeAutoOpen && n < len(gd.DataDir.Files) {
			// Few results: open everything, but only for this search; the
			// user's own open folders come back when the search ends.
			if t.savedExpanded == nil {
				t.savedExpanded = maps.Clone(t.expanded)
			}
			t.expandAll()
		} else if t.savedExpanded != nil {
			t.expanded, t.savedExpanded = t.savedExpanded, nil
			t.dirty = true
		}
	}
	if _, ok := t.byPath[t.currentPath]; !ok {
		t.currentPath, t.folderFocus = "", false
	}
	t.scrollFile = true
	return t
}

// navFolderLabel is a folder's name as shown.
func (a *guiApp) navFolderLabel(n *navNode) string {
	switch n.kind {
	case navUnnamed:
		return fnt.I.HelpCenter + " " + n.name
	case navUnnamedType:
		name := n.name
		if hint, ok := unnamedTypeHint[name]; ok {
			name += "  (" + hint + ")"
		}
		return fnt.I.Folder + " " + name
	}
	return fnt.I.Folder + " " + n.name
}

// navFileLabel is a file's name in the tree: the last part of its path, or its hash.
func (a *guiApp) navFileLabel(id stingray.FileID) string {
	if p, ok := a.gameData.Hashes[id.Name]; ok {
		if i := strings.LastIndexByte(p, '/'); i >= 0 && i+1 < len(p) {
			return p[i+1:]
		}
		return p
	}
	return id.Name.String()
}

// pickFolder makes path the focused folder and scrolls to it.
func (t *navTreeState) pickFolder(a *guiApp, path string) {
	n, ok := t.byPath[path]
	if !ok || n == t.root {
		return
	}
	for p := n.parent; p != nil && p != t.root; p = p.parent {
		t.setExpanded(p.path, true)
	}
	t.currentPath, t.folderFocus = path, true
	t.scrollFolder = path
	a.selectBrowserFolder(path)
}

// handleKeys: Left closes a folder or goes up to the folder above, Right opens a folder
// or goes into it, Enter opens or closes. Up/Down are imgui's own keyboard moves.
func (t *navTreeState) handleKeys(a *guiApp, active *stingray.FileID) {
	if !t.focused || imgui.CurrentIO().WantTextInput() || imgui.CurrentIO().KeyAlt() || imgui.CurrentIO().KeyCtrl() {
		return
	}
	left := imgui.IsKeyPressedBool(imgui.KeyLeftArrow)
	right := imgui.IsKeyPressedBool(imgui.KeyRightArrow)
	enter := imgui.IsKeyPressedBool(imgui.KeyEnter) || imgui.IsKeyPressedBool(imgui.KeyKeypadEnter)
	if !left && !right && !enter {
		return
	}
	if !t.folderFocus {
		if left {
			if dir, ok := t.parentOf[*active]; ok && dir != t.root {
				t.pickFolder(a, dir.path)
			}
		}
		return
	}
	n, ok := t.byPath[t.currentPath]
	if !ok {
		return
	}
	open := t.expanded[n.path]
	switch {
	case enter:
		t.setExpanded(n.path, !open)
	case left && open:
		t.setExpanded(n.path, false)
	case left && n.parent != nil && n.parent != t.root:
		t.pickFolder(a, n.parent.path)
	case right && !open:
		t.setExpanded(n.path, true)
	case right && len(n.folders) > 0:
		t.pickFolder(a, n.folders[0].path)
	case right && len(n.files) > 0:
		*active = n.files[0]
		t.folderFocus = false
		t.scrollFile = true
	}
}

// drawNavBreadcrumb draws "Folder > sub > sub" for the focused folder or the active
// file's folder; each part jumps to that folder.
func (t *navTreeState) drawNavBreadcrumb(a *guiApp, active stingray.FileID) {
	var at *navNode
	if t.folderFocus {
		at = t.byPath[t.currentPath]
	} else {
		at = t.parentOf[active]
	}
	if imgui.SmallButton(fnt.I.UnfoldLess + "##collapseall") {
		for _, f := range t.root.folders {
			t.setExpandedBelow(f, false)
		}
		t.currentPath, t.folderFocus = "", false
	}
	imgui.SetItemTooltip("Close every folder")
	imgui.SameLine()
	if at == nil || at == t.root {
		imgui.TextDisabled("All files")
		return
	}
	imgui.PushStyleVarVec2(imgui.StyleVarItemSpacing, imgui.NewVec2(2, imgui.CurrentStyle().ItemSpacing().Y))
	for i, n := range at.breadcrumb() {
		if i > 0 {
			imgui.SameLine()
			imgui.TextDisabled(fnt.I.ChevronRight)
			imgui.SameLine()
		}
		name := n.name
		if n.kind == navUnnamed {
			name = "Unnamed files"
		}
		if imgui.SmallButton(name + "##crumb" + n.path) {
			t.pickFolder(a, n.path)
		}
		imgui.SetItemTooltip(fmt.Sprintf("Go to this folder (%d files)", n.count))
	}
	imgui.PopStyleVar()
}

// drawBrowserTree draws the Browser's results as folders.
func (a *guiApp) drawBrowserTree(newActiveFileID *stingray.FileID) {
	t := a.navTreeSync()
	if *newActiveFileID != t.lastActive {
		// Picked elsewhere (history, Model Grid, a link): the file is the focus now.
		t.lastActive = *newActiveFileID
		t.folderFocus = false
		t.scrollFile = true
	}
	if a.scrollToSelectedFile {
		t.scrollFile = true
	}
	t.handleKeys(a, newActiveFileID)
	if t.scrollFile && !t.folderFocus {
		t.reveal(*newActiveFileID)
	}
	t.drawNavBreadcrumb(a, *newActiveFileID)

	browserTableSize(1)
	if !imgui.BeginTableV("##Game Files Tree", browserTreeColumns, browserTableFlags, imgui.NewVec2(0, 0), 0) {
		return
	}
	setupBrowserTableColumns()
	rows := t.visibleRows()
	if len(rows) == 0 {
		imgui.TableNextColumn()
		imgui.TableNextColumn()
		imgui.TextDisabled("No files match the filter.")
	}
	scrollRow := -1
	switch {
	case t.scrollFolder != "":
		scrollRow = t.rowOfFolder(t.scrollFolder)
	case t.scrollFile && !t.folderFocus:
		scrollRow = t.rowOfFile(*newActiveFileID)
	}
	indentW := imgui.CurrentStyle().IndentSpacing() * 0.75
	clipper := imgui.NewListClipper()
	defer clipper.Destroy()
	clipper.Begin(int32(len(rows)))
	if scrollRow >= 0 {
		clipper.IncludeItemByIndex(int32(scrollRow))
	}
	var toggle *navNode
	for clipper.Step() {
		for row := clipper.DisplayStart(); row < clipper.DisplayEnd(); row++ {
			r := rows[row]
			indent := float32(r.depth) * indentW
			if !r.folder {
				active := r.file == *newActiveFileID && !t.folderFocus
				picked := a.drawBrowserFileRow(row, r.file, a.navFileLabel(r.file), indent+imgui.FrameHeight(), active, btSize, btExportSize)
				if picked {
					*newActiveFileID = r.file
					t.lastActive = r.file
					t.folderFocus = false
				}
				if int(row) == scrollRow {
					imgui.SetScrollHereY()
				}
				continue
			}
			n := r.node
			imgui.PushIDStr(n.path)
			imgui.TableNextRowV(0, imgui.FrameHeight()) // as tall as the file rows (checkbox)
			imgui.TableNextColumn()
			imgui.TableNextColumn()
			imgui.AlignTextToFramePadding()
			if indent > 0 {
				imgui.IndentV(indent)
			}
			arrow := fnt.I.ChevronRight
			if t.expanded[n.path] {
				arrow = fnt.I.ExpandMore
			}
			if int(row) == scrollRow && t.scrollFolder != "" {
				imgui.SetKeyboardFocusHere()
			}
			picked := imgui.SelectableBoolV(arrow+" "+a.navFolderLabel(n),
				t.folderFocus && t.currentPath == n.path,
				imgui.SelectableFlagsSpanAllColumns|imgui.SelectableFlags(imgui.SelectableFlagsSelectOnNav),
				imgui.NewVec2(0, 0))
			if indent > 0 {
				imgui.UnindentV(indent)
			}
			if picked {
				t.currentPath, t.folderFocus = n.path, true
				a.selectBrowserFolder(n.path)
				if imgui.IsItemHovered() && imgui.IsMouseReleased(imgui.MouseButtonLeft) {
					toggle = n
				}
			}
			if int(row) == scrollRow {
				imgui.SetScrollHereYV(0.3)
			}
			switch n.kind {
			case navUnnamed:
				imutils.SetItemTooltip(unnamedFolderTip)
			case navUnnamedType:
				imutils.SetItemTooltip(fmt.Sprintf("Files of type %q whose names nobody knows yet.\nRight-click for more.", n.name))
			default:
				imgui.SetItemTooltip("Click to open or close. Right-click for more.")
			}
			a.drawNavFolderMenu(t, n)
			imgui.TableNextColumn()
			imgui.AlignTextToFramePadding()
			if n.count == 1 {
				imgui.TextDisabled("1 file")
			} else {
				imgui.TextDisabled(fmt.Sprintf("%d files", n.count))
			}
			imgui.PopID()
		}
	}
	t.focused = imgui.IsWindowFocused()
	imgui.EndTable()
	if toggle != nil {
		t.setExpanded(toggle.path, !t.expanded[toggle.path])
	}
	t.scrollFolder = ""
	t.scrollFile = false
}

// drawNavFolderMenu is a folder's right-click menu.
func (a *guiApp) drawNavFolderMenu(t *navTreeState, n *navNode) {
	if !imgui.BeginPopupContextItem() {
		return
	}
	t.currentPath, t.folderFocus = n.path, true
	if imgui.MenuItemBool(fnt.I.UnfoldMore + " Open all folders inside") {
		t.setExpandedBelow(n, true)
	}
	if imgui.MenuItemBool(fnt.I.UnfoldLess + " Close all folders inside") {
		t.setExpandedBelow(n, false)
	}
	imgui.Separator()
	if imgui.MenuItemBool(fmt.Sprintf("%v Select all %d files inside for export", fnt.I.FileExport, n.count)) {
		n.eachFile(func(id stingray.FileID) { a.filesSelectedForExport[id] = struct{}{} })
		a.allSelectedForExport = a.calcAllSelectedForExport()
	}
	if imgui.MenuItemBool(fnt.I.Close + " Deselect all files inside for export") {
		n.eachFile(func(id stingray.FileID) { delete(a.filesSelectedForExport, id) })
		a.allSelectedForExport = a.calcAllSelectedForExport()
	}
	if q := n.filterText(); q != "" {
		imgui.Separator()
		if imgui.MenuItemBool(fnt.I.Search + " Show only this folder") {
			a.gameFileSearchQuery = q
			a.gameData.UpdateSearchQuery(a.gameFileSearchQuery, a.selectedGameFileTypes, a.selectedArchives)
			a.allSelectedForExport = a.calcAllSelectedForExport()
		}
		imgui.SetItemTooltip("Puts the folder path in the search box. Clear the search box to see everything again.")
		if imgui.MenuItemBool(fnt.I.ContentCopy + " Copy folder path") {
			imgui.SetClipboardText(n.path)
		}
	}
	imgui.EndPopup()
}
