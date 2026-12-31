// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package main

// "Changes since last build" mode for game version archives: instead of
// the files of the browsed build, the browser lists only the files that
// differ from an older build (by default the build just before it):
// added (green), removed (red) and, optionally, changed (yellow).
//
// Added and removed come from the two builds' file tables. "Changed" uses
// the version history ("Find versions in all builds") when it covers both
// builds; without it, a file counts as changed when the size of one of its
// parts differs (edits that keep every size are then missed).
//
// Clicking a row previews it: added and changed files from the browsed
// build, removed files from the older build. Preview only, nothing here
// exports.

import (
	"fmt"
	"slices"
	"strings"

	"github.com/AllenDang/cimgui-go/imgui"
	"github.com/xypwn/filediver/app"
	"github.com/xypwn/filediver/buildarchive"
	fnt "github.com/xypwn/filediver/cmd/filediver-gui/fonts"
	"github.com/xypwn/filediver/cmd/filediver-gui/imutils"
	"github.com/xypwn/filediver/stingray"
)

type diffKind uint8

const (
	diffAdded diffKind = iota
	diffRemoved
	diffChanged
)

func (k diffKind) String() string {
	switch k {
	case diffAdded:
		return "added"
	case diffRemoved:
		return "removed"
	default:
		return "changed"
	}
}

func (k diffKind) color() imgui.Vec4 {
	switch k {
	case diffAdded:
		return imgui.NewVec4(0.40, 0.85, 0.40, 1)
	case diffRemoved:
		return imgui.NewVec4(0.95, 0.40, 0.40, 1)
	default:
		return imgui.NewVec4(0.95, 0.80, 0.30, 1)
	}
}

// diffEntry is one file that differs between two builds.
type diffEntry struct {
	id       stingray.FileID
	kind     diffKind
	oldSizes [stingray.NumDataType]uint32 // zero for added files
	newSizes [stingray.NumDataType]uint32 // zero for removed files
	bySize   bool                         // changed: found by size, not by the version history
}

// partSizes are the sizes of a file's main, stream and GPU parts.
func partSizes(infos []stingray.FileInfo) (s [stingray.NumDataType]uint32) {
	if len(infos) == 0 {
		return s
	}
	for t := range s {
		s[t] = infos[0].Files[t].Size
	}
	return s
}

// diffBuilds lists the files that differ between the file tables of an
// older and a newer build. h (may be nil) is the version history, and
// oldIdx/newIdx are the builds' indexes in it; it decides which files
// present in both builds changed. Without a history covering both builds,
// files whose part sizes differ count as changed.
func diffBuilds(oldFiles, newFiles map[stingray.FileID][]stingray.FileInfo, h *app.VersionHistory, oldIdx, newIdx int) []diffEntry {
	useHistory := h != nil && oldIdx >= 0 && newIdx >= 0 && oldIdx < len(h.Builds) && newIdx < len(h.Builds)
	var out []diffEntry
	for id, ni := range newFiles {
		oi, inOld := oldFiles[id]
		if !inOld {
			out = append(out, diffEntry{id: id, kind: diffAdded, newSizes: partSizes(ni)})
			continue
		}
		oldSz, newSz := partSizes(oi), partSizes(ni)
		changed, bySize := false, false
		if useHistory {
			runs := h.Versions(id)
			o, n := app.RunIndex(runs, oldIdx), app.RunIndex(runs, newIdx)
			if o >= 0 && n >= 0 {
				changed = o != n && runs[o].ContentID != runs[n].ContentID
			} else {
				changed, bySize = oldSz != newSz, true
			}
		} else {
			changed, bySize = oldSz != newSz, true
		}
		if changed {
			out = append(out, diffEntry{id: id, kind: diffChanged, oldSizes: oldSz, newSizes: newSz, bySize: bySize})
		}
	}
	for id, oi := range oldFiles {
		if _, ok := newFiles[id]; !ok {
			out = append(out, diffEntry{id: id, kind: diffRemoved, oldSizes: partSizes(oi)})
		}
	}
	return out
}

// diffRow is a diffEntry with its names, for the list.
type diffRow struct {
	diffEntry
	name       string // "" if unknown
	typeName   string
	armor      string
	searchText string
}

type buildDiff struct {
	active bool

	against string // label of the older build; "" = the build before the browsed one

	// What rows were made for.
	madeNew, madeOld string
	madeHistory      bool
	madeGameData     *GameData

	rows   []diffRow
	oldDir *stingray.DataDir // data of the older build (removed files are read from it)

	folder     diffFolder // fork (FORK.md 108): compare with a folder instead of a build
	madeFolder bool       // rows were made against the folder
	// Status of each unit in the diff, for the model grid (removed ones
	// are rendered from oldDir).
	unitKind map[stingray.Hash]diffKind
	counts   [3]int
	types    []string

	query                         string
	typ                           string
	namedOnly                     bool
	hideAdded, hideRemoved, hideC bool
	shown                         []int
	shownGen                      uint64 // bumped when shown is made again
	totals                        exportTotalsCache
	dirty                         bool

	selected, pending int
	status            string

	// fork item 53: table columns, filters and sort (diff_table.go); base are
	// the rows the list's own search lets through, cells reads the rows.
	tab   *listTable
	base  []int
	cells cellSource
}

// diffOldBuild is the build the browsed build is compared with (nil: none).
func (a *guiApp) diffOldBuild() *buildarchive.Build {
	v := &a.versions
	if v.store == nil || v.build == nil {
		return nil
	}
	if a.diff.against != "" {
		if b, err := v.store.Find(a.diff.against); err == nil && b.Label() == a.diff.against && b != v.build {
			return b
		}
	}
	if i := v.build.Index(); i > 0 {
		return v.store.Builds[i-1]
	}
	return nil
}

// drawBuildDiffToggle draws the button that switches the browser between
// the browsed build and the list of changes since an older build. It
// reports whether the changes are to be drawn instead of the normal browser.
func (a *guiApp) drawBuildDiffToggle() bool {
	d := &a.diff
	inArchive := a.versions.store != nil && a.versions.build != nil
	if !inArchive && a.gameData == nil {
		d.active = false
		return false
	}
	label := fnt.I.Difference + " Diff from last build"
	if !inArchive {
		label = fnt.I.Difference + " Diff against a folder"
	}
	if d.active {
		label = fnt.I.ViewList + " Back to the build's files"
	} else {
		imgui.SameLine() // next to the "Cut content" button
	}
	if imgui.Button(label) {
		d.active = !d.active
		d.pending = -1
		if d.active {
			a.cut.active = false
		}
	}
	if d.active {
		imgui.SetItemTooltip("Show the files of the build picked above again")
	} else if inArchive {
		imgui.SetItemTooltip("List only the files that were added, removed or changed\n" +
			"since the build before the one picked above (another build, or any game folder,\n" +
			"can be picked there). Clicking one previews it. Preview only, for testing.")
	} else {
		imgui.SetItemTooltip("List only the files that were added, removed or changed\n" +
			"compared with another game folder or a version archive's build.\n" +
			"Clicking one previews it. Preview only, for testing.")
	}
	return d.active
}

// drawBuildDiffList draws the changes in the browser window.
func (a *guiApp) drawBuildDiffList() {
	d := &a.diff
	v := &a.versions
	a.diffLoadPending()

	var oldLabel string
	var haveHistory bool
	fdd, flabel, folderMode := a.drawDiffFolderRow()
	if d.madeFolder && (!folderMode || fdd == nil) {
		a.diffDropFolder() // the folder was cleared or changed: its rows no longer apply
	}
	if folderMode {
		// fork (FORK.md 108): against a folder
		if fdd == nil {
			return
		}
		newLabel := a.diffNewLabel()
		oldLabel = flabel
		if !d.madeFolder || d.oldDir != fdd || d.madeNew != newLabel || d.madeOld != oldLabel || d.madeGameData != a.gameData {
			if d.oldDir != nil && d.oldDir != fdd && a.modelGrid != nil {
				a.modelGrid.ClearCache()
			}
			d.oldDir = fdd
			a.diffMakeRows(diffBuilds(fdd.Files, a.gameData.DataDir.Files, nil, -1, -1))
			d.madeNew, d.madeOld, d.madeHistory, d.madeGameData, d.madeFolder = newLabel, oldLabel, false, a.gameData, true
		}
	} else if v.store == nil || v.build == nil {
		imutils.Textf("Type or pick a game folder (or a version archive) to compare the opened files with.")
		return
	} else if !a.drawBuildDiffAgainstBuild(&oldLabel, &haveHistory) {
		return
	}
	a.drawBuildDiffRows(oldLabel, haveHistory)
}

// diffDropFolder forgets rows made against a folder (FORK.md 108), so the list and the
// Model Grid stop showing them once that folder is cleared or another one is typed.
func (a *guiApp) diffDropFolder() {
	d := &a.diff
	if v := &a.versions; d.oldDir != nil && v.previewDir.Load() == d.oldDir {
		v.previewDir.Store(nil)
	}
	d.madeFolder, d.oldDir, d.madeOld, d.madeNew = false, nil, "", ""
	d.rows, d.shown = d.rows[:0], d.shown[:0]
	d.shownGen++
	if a.modelGrid != nil {
		a.modelGrid.ClearCache()
	}
}

// drawBuildDiffAgainstBuild picks the archive build to compare with and makes the rows.
// It reports false when there is nothing to list (yet).
func (a *guiApp) drawBuildDiffAgainstBuild(oldLabel *string, haveHistoryOut *bool) bool {
	d := &a.diff
	v := &a.versions

	// Build to compare with.
	old := a.diffOldBuild()
	choices := []*buildarchive.Build{nil}
	for _, b := range v.store.Builds {
		if b != v.build {
			choices = append(choices, b)
		}
	}
	cur := old
	if d.against == "" {
		cur = nil
	}
	imgui.AlignTextToFramePadding()
	imutils.Textf("Compared with")
	imgui.SameLine()
	imgui.SetNextItemWidth(-1)
	if imutils.ComboChoiceAny("##DiffAgainst", &cur, choices,
		func(x, y *buildarchive.Build) bool { return x == y },
		func(b *buildarchive.Build) string {
			if b == nil {
				if old != nil && d.against == "" {
					return "the build before (" + old.Label() + ")"
				}
				return "the build before"
			}
			if t := b.Title(); t != "" {
				return b.Label() + "  " + t
			}
			return b.Label()
		}) {
		if cur == nil {
			d.against = ""
		} else {
			d.against = cur.Label()
		}
	}
	if old == nil {
		imutils.Textf("%v is the first build of the archive: pick a build to compare with.", v.build.Label())
		return false
	}

	// (Re)make the rows when the builds, the history or the names changed.
	h := v.historyOf(v.store)
	haveHistory := h != nil && len(h.Builds) > max(old.Index(), v.build.Index())
	if d.madeFolder || d.madeNew != v.build.Label() || d.madeOld != old.Label() || d.madeHistory != haveHistory || d.madeGameData != a.gameData {
		dd, err := v.versionDir(old.Label())
		switch {
		case err != nil:
			imutils.TextError(fmt.Errorf("opening %v: %w", old.Label(), err))
			return false
		case dd == nil:
			imutils.Textf("%v Opening %v...", fnt.I.HourglassTop, old.Label())
			return false
		}
		var hist *app.VersionHistory
		if haveHistory {
			hist = h
		}
		if (d.madeFolder || d.madeOld != "" && d.madeOld != old.Label()) && a.modelGrid != nil {
			// Removed units of the earlier comparison may share hashes
			// with this one's, from another build: render them again.
			a.modelGrid.ClearCache()
		}
		d.oldDir = dd
		a.diffMakeRows(diffBuilds(dd.Files, a.gameData.DataDir.Files, hist, old.Index(), v.build.Index()))
		d.madeNew, d.madeOld, d.madeHistory, d.madeGameData, d.madeFolder = v.build.Label(), old.Label(), haveHistory, a.gameData, false
	}
	*oldLabel, *haveHistoryOut = old.Label(), haveHistory
	return true
}

// drawBuildDiffRows draws the diff's filters and list.
func (a *guiApp) drawBuildDiffRows(oldLabel string, haveHistory bool) {
	d := &a.diff

	imgui.SetNextItemWidth(imgui.ContentRegionAvail().X * 0.5)
	if imgui.InputTextWithHint("##DiffSearch", fnt.I.Search+" Filter by name or hash...", &d.query, 0, nil) {
		d.dirty = true
	}
	imgui.SetItemTooltip("Shows lines matching all words; -word to exclude")
	imgui.SameLine()
	imgui.SetNextItemWidth(imgui.ContentRegionAvail().X * 0.45)
	if drawTypeFilter("##DiffType", &d.typ, d.types) {
		d.dirty = true
	}
	imgui.SameLine()
	if imgui.Checkbox("Named only", &d.namedOnly) {
		d.dirty = true
	}
	kindBox := func(k diffKind, hide *bool) {
		show := !*hide
		imgui.PushStyleColorVec4(imgui.ColText, k.color())
		if imgui.Checkbox(fmt.Sprintf("%v %v##%v", d.counts[k], k, k), &show) {
			*hide = !show
			d.dirty = true
		}
		imgui.PopStyleColor()
	}
	kindBox(diffAdded, &d.hideAdded)
	imgui.SameLine()
	kindBox(diffRemoved, &d.hideRemoved)
	imgui.SameLine()
	kindBox(diffChanged, &d.hideC)
	if haveHistory {
		imgui.SetItemTooltip("Contents differ (from the version history)")
	} else {
		imgui.SetItemTooltip("A part's size differs. \"Find versions in all builds\" (above the preview)\n" +
			"makes this exact: then any change of contents counts.")
	}
	imgui.SameLine()
	if imgui.Button(fnt.I.ContentCopy + " Copy list") {
		imgui.SetClipboardText(d.listText(oldLabel, d.madeNew))
		d.status = fmt.Sprintf("%v Copied %v lines (tab separated)", fnt.I.ContentCopy, len(d.shown))
	}
	imgui.SetItemTooltip("Copy the lines shown (status, name, hash, type) to the clipboard")
	imgui.SameLine()
	if imgui.Button(fnt.I.FileExport + " Select shown for export") {
		for _, i := range d.shown {
			if r := &d.rows[i]; r.kind != diffRemoved {
				a.filesSelectedForExport[r.id] = struct{}{}
			}
		}
		a.allSelectedForExport = a.calcAllSelectedForExport()
	}
	imgui.SetItemTooltip("Tick every added and changed file shown for export (removed files are only in the older build)")
	imgui.SameLine()
	if imgui.Button("Deselect shown") {
		for _, i := range d.shown {
			delete(a.filesSelectedForExport, d.rows[i].id)
		}
		a.allSelectedForExport = a.calcAllSelectedForExport()
	}
	tab := a.diffTable()
	d.cells = a.diffCells()
	if d.dirty || tab.changed || tab.sortChanged {
		d.filter()
	}

	if d.status != "" {
		imutils.Textf("%v", d.status)
	}
	drawExportTotals(a.diffExportTotals(), "for export among this diff's files (also rows not shown)")
	if tab.anyFilter() {
		imgui.SameLine()
		if imgui.SmallButton("Clear column filters") {
			tab.clearFilters()
		}
	}

	size := imgui.ContentRegionAvail()
	size.Y -= imgui.TextLineHeightWithSpacing()
	if tab.begin(size, d.cells, func() []int { return d.base }) {
		clipper := imgui.NewListClipper()
		defer clipper.Destroy()
		clipper.Begin(int32(len(d.shown)))
		scrollIdx := tab.scrollIndex(d.shown)
		if scrollIdx >= 0 {
			clipper.IncludeItemByIndex(int32(scrollIdx))
		}
		for clipper.Step() {
			for i := clipper.DisplayStart(); i < clipper.DisplayEnd(); i++ {
				ri := d.shown[i]
				r := &d.rows[ri]
				imgui.PushIDInt(int32(ri))
				imgui.TableNextRow()
				imgui.TableNextColumn()
				if r.kind == diffRemoved {
					imgui.BeginDisabled()
					off := false
					imgui.Checkbox("##exp", &off)
					imgui.EndDisabled()
					if imgui.IsItemHoveredV(imgui.HoveredFlagsAllowWhenDisabled) {
						imutils.SetTooltip("Removed files are only in " + d.madeOld + ": pick that build above to export it")
					}
				} else {
					_, on := a.filesSelectedForExport[r.id]
					if imgui.Checkbox("##exp", &on) {
						a.toggleExport(r.id)
					}
					imutils.SetItemTooltip("Select for export (from " + d.madeNew + ")")
				}
				imgui.PushStyleColorVec4(imgui.ColText, r.kind.color())
				imgui.TableSetColumnIndex(dcStatus)
				sign := map[diffKind]string{diffAdded: "+ ", diffRemoved: "- ", diffChanged: "~ "}[r.kind]
				if imgui.SelectableBoolV(sign+r.kind.String(), ri == d.selected || ri == d.pending,
					imgui.SelectableFlagsSpanAllColumns, imgui.NewVec2(0, 0)) {
					d.pending = ri
					d.status = ""
				}
				if int(i) == scrollIdx {
					imgui.SetScrollHereY()
					tab.scrollToRow = -1
				}
				if imgui.IsItemClickedV(imgui.MouseButtonRight) {
					imgui.SetClipboardText(r.id.Name.String())
				}
				hovered := imgui.IsItemHovered()
				for c := dcName; c < len(diffListCols); c++ {
					if !imgui.TableSetColumnIndex(int32(c)) {
						continue
					}
					switch c {
					case dcName:
						label := d.cells.text(ri, dcName)
						if r.armor != "" {
							label += "  (" + r.armor + ")"
						}
						imgui.TextUnformatted(label)
					case dcSize:
						imgui.TextUnformatted(r.sizeText())
					case dcExportSize:
						imgui.TextUnformatted(a.exportCellText(r.typeName, r.rawSize()))
					case dcOldSize:
						if r.kind != diffAdded {
							imgui.TextUnformatted(humanBytes(sumSizes(r.oldSizes)))
						}
					case dcChange:
						imgui.TextUnformatted(signedBytes(a.diffNum(r, dcChange)))
					default:
						imgui.TextUnformatted(d.cells.text(ri, c))
					}
				}
				imgui.PopStyleColor()
				if hovered {
					var t strings.Builder
					if r.name != "" {
						fmt.Fprintf(&t, "Name: %v\n", r.name)
					}
					fmt.Fprintf(&t, "Hash: %v\nType: %v\n", r.id.Name, r.typeName)
					if r.armor != "" {
						fmt.Fprintf(&t, "Armor piece: %v\n", r.armor)
					}
					switch r.kind {
					case diffAdded:
						fmt.Fprintf(&t, "New in %v (not in %v)\n", d.madeNew, d.madeOld)
					case diffRemoved:
						fmt.Fprintf(&t, "In %v, gone from %v\n", d.madeOld, d.madeNew)
					case diffChanged:
						if r.bySize {
							fmt.Fprintf(&t, "Changed size from %v to %v\n", d.madeOld, d.madeNew)
						} else {
							fmt.Fprintf(&t, "Changed contents from %v to %v\n", d.madeOld, d.madeNew)
						}
					}
					fmt.Fprintf(&t, "Sizes (main/stream/GPU): %v\n", r.sizeDetail())
					from := d.madeNew
					if r.kind == diffRemoved {
						from = d.madeOld
					}
					fmt.Fprintf(&t, "%v Left-click to preview from %v\n", fnt.I.Preview, from)
					if r.kind == diffChanged {
						fmt.Fprintf(&t, "  (the versions slider above the preview shows the older one)\n")
					}
					fmt.Fprintf(&t, "%v Right-click to copy the name hash", fnt.I.ContentCopy)
					imutils.SetTooltip(t.String())
				}
				imgui.PopID()
			}
		}
		imgui.EndTable()
	}
	imutils.Textf("Showing %v/%v changes from %v to %v", len(d.shown), len(d.rows), d.madeOld, d.madeNew)
}

// diffMakeRows names the entries and sorts them for the list.
func (a *guiApp) diffMakeRows(entries []diffEntry) {
	d := &a.diff
	unitType := stingray.Sum("unit")
	d.rows = d.rows[:0]
	d.counts = [3]int{}
	d.unitKind = map[stingray.Hash]diffKind{}
	types := map[string]bool{}
	for _, e := range entries {
		r := diffRow{diffEntry: e}
		if n, ok := a.gameData.Hashes[e.id.Name]; ok {
			r.name = n
		}
		r.typeName = a.gameData.LookupHash(e.id.Type)
		if e.id.Type == unitType {
			r.armor = a.gameData.ArmorPartLabels[e.id.Name]
		}
		r.searchText = strings.ToLower(r.name + " " + e.id.Name.String() + " " + r.typeName + " " + r.armor + " " + e.kind.String())
		types[r.typeName] = true
		d.counts[e.kind]++
		if e.id.Type == unitType {
			d.unitKind[e.id.Name] = e.kind
		}
		d.rows = append(d.rows, r)
	}
	// By status, then named files first, then by type and name or hash.
	slices.SortFunc(d.rows, func(x, y diffRow) int {
		if x.kind != y.kind {
			return int(x.kind) - int(y.kind)
		}
		if (x.name == "") != (y.name == "") {
			if x.name != "" {
				return -1
			}
			return 1
		}
		if c := strings.Compare(x.typeName, y.typeName); c != 0 {
			return c
		}
		if c := strings.Compare(x.name, y.name); c != 0 {
			return c
		}
		return x.id.Name.Cmp(y.id.Name)
	})
	d.types = typeChoices(types)
	if !types[d.typ] {
		d.typ = ""
	}
	d.selected, d.pending, d.status = -1, -1, ""
	d.dirty = true
}

func (d *buildDiff) filter() {
	d.dirty = false
	d.shown = d.shown[:0]
	defer d.applyTable()
	q := parseQuery(d.query)
	hidden := [3]bool{d.hideAdded, d.hideRemoved, d.hideC}
	for i, r := range d.rows {
		if hidden[r.kind] || (d.typ != "" && r.typeName != d.typ) || (d.namedOnly && r.name == "") {
			continue
		}
		if !q.match(r.searchText) {
			continue
		}
		d.shown = append(d.shown, i)
	}
}

// applyTable applies the table's column filters and sort to shown.
func (d *buildDiff) applyTable() {
	d.shownGen++
	d.shown = d.tab.apply(d.shown, &d.base, d.cells)
}

// listText is the shown rows as tab separated text.
func (d *buildDiff) listText(oldLabel, newLabel string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# changes from %v to %v\nstatus\tname\thash\ttype\n", oldLabel, newLabel)
	for _, i := range d.shown {
		r := &d.rows[i]
		fmt.Fprintf(&b, "%v\t%v\t%v\t%v\n", r.kind, r.name, r.id.Name, r.typeName)
	}
	return b.String()
}

func sumSizes(s [stingray.NumDataType]uint32) int64 {
	var n int64
	for _, x := range s {
		n += int64(x)
	}
	return n
}

func (r *diffRow) sizeText() string {
	switch r.kind {
	case diffAdded:
		return humanBytes(sumSizes(r.newSizes))
	case diffRemoved:
		return humanBytes(sumSizes(r.oldSizes))
	default:
		return humanBytes(sumSizes(r.oldSizes)) + " > " + humanBytes(sumSizes(r.newSizes))
	}
}

func (r *diffRow) sizeDetail() string {
	f := func(s [stingray.NumDataType]uint32) string {
		parts := make([]string, len(s))
		for i, x := range s {
			parts[i] = fmt.Sprint(x)
		}
		return strings.Join(parts, "/")
	}
	switch r.kind {
	case diffAdded:
		return f(r.newSizes)
	case diffRemoved:
		return f(r.oldSizes)
	default:
		return f(r.oldSizes) + " > " + f(r.newSizes)
	}
}

// diffLoadPending previews the clicked row: removed files from the older
// build, the others from the browsed build.
func (a *guiApp) diffLoadPending() {
	d := &a.diff
	v := &a.versions
	if d.pending < 0 || d.pending >= len(d.rows) || a.preview == nil || a.gameData == nil {
		return
	}
	r := d.rows[d.pending]
	if d.madeFolder {
		// fork (FORK.md 108): removed files from the folder, the others from the opened data
		d.selected, d.pending = d.pending, -1
		if r.kind == diffRemoved && d.oldDir != nil {
			d.status = fmt.Sprintf("%v Previewing from %v", fnt.I.Preview, d.madeOld)
			a.diffPreviewFromFolder(r.id, d.oldDir)
		} else {
			d.status = fmt.Sprintf("%v Previewing from %v", fnt.I.Preview, d.madeNew)
			a.diffPreviewFromFolder(r.id, nil)
		}
		return
	}
	if v.store == nil {
		return
	}
	var dd *stingray.DataDir
	var b *buildarchive.Build
	if r.kind == diffRemoved {
		var wait bool
		var fail string
		b, dd, wait, fail = a.buildDirFor(d.madeOld)
		if fail != "" {
			d.status = fail
			d.pending = -1
			return
		}
		if wait {
			d.status = fmt.Sprintf("%v Opening %v...", fnt.I.HourglassTop, b.Label())
			return
		}
		d.status = fmt.Sprintf("%v Previewing from %v", fnt.I.Preview, b.Label())
	} else {
		d.status = fmt.Sprintf("%v Previewing from %v", fnt.I.Preview, d.madeNew)
	}
	d.selected, d.pending = d.pending, -1
	a.previewFromBuild(r.id, b, dd)
}

// diffReady reports whether the diff list is open and made for the
// browsed build (so the model grid can show its rows).
func (a *guiApp) diffReady() bool {
	d := &a.diff
	v := &a.versions
	if d.madeFolder {
		return d.active && a.gameData != nil && d.madeGameData == a.gameData && d.oldDir != nil &&
			d.madeNew == a.diffNewLabel()
	}
	return d.active && v.build != nil && a.gameData != nil && d.madeGameData == a.gameData &&
		d.madeNew == v.build.Label() && d.oldDir != nil
}

// diffGridIDs are the units among the rows the diff list shows, in its order.
func (a *guiApp) diffGridIDs(out []stingray.Hash) []stingray.Hash {
	d := &a.diff
	a.diffGridSync()
	for _, i := range d.shown {
		if r := &d.rows[i]; r.id.Type == unitTypeHash {
			out = append(out, r.id.Name)
		}
	}
	return out
}

// diffGridSync makes the diff's shown rows again if its switches changed
// (the grid can show the diff while the diff list is not drawn).
func (a *guiApp) diffGridSync() {
	d := &a.diff
	d.cells = a.diffCells()
	if d.dirty {
		d.filter()
	}
}

// diffGridClicked selects (and previews) the diff row of a unit clicked in
// the model grid.
func (a *guiApp) diffGridClicked(id stingray.Hash) {
	d := &a.diff
	for _, i := range d.shown {
		if r := &d.rows[i]; r.id.Type == unitTypeHash && r.id.Name == id {
			d.pending = i
			d.status = ""
			a.diffTable().scrollToRow = i // fork item 53: show it in the list
			return
		}
	}
}

// diffGridBeforeRender points the model grid at the older build while it
// renders a unit that the browsed build no longer has.
func (a *guiApp) diffGridBeforeRender(id stingray.Hash) {
	a.gridReadOld = nil
	if k, ok := a.diffUnitKind(id); ok && k == diffRemoved {
		a.gridReadOld = a.diff.oldDir
	}
}

// diffUnitKind is the diff status of a unit, while the grid shows the diff.
func (a *guiApp) diffUnitKind(id stingray.Hash) (diffKind, bool) {
	if !a.diffReady() {
		return 0, false
	}
	k, ok := a.diff.unitKind[id]
	return k, ok
}

// diffGridLabelColor colours model grid labels by diff status.
func (a *guiApp) diffGridLabelColor(id stingray.Hash) (imgui.Vec4, bool) {
	if k, ok := a.diffUnitKind(id); ok {
		return k.color(), true
	}
	return imgui.Vec4{}, false
}

// diffGridTooltip is the model grid tooltip line for a unit's diff status.
func (a *guiApp) diffGridTooltip(id stingray.Hash) string {
	k, ok := a.diffUnitKind(id)
	if !ok {
		return ""
	}
	switch k {
	case diffAdded:
		return fmt.Sprintf("Added in %v (not in %v)", a.diff.madeNew, a.diff.madeOld)
	case diffRemoved:
		return fmt.Sprintf("Removed: in %v, gone from %v (shown from %v)", a.diff.madeOld, a.diff.madeNew, a.diff.madeOld)
	default:
		return fmt.Sprintf("Changed from %v to %v (shown as in %v)", a.diff.madeOld, a.diff.madeNew, a.diff.madeNew)
	}
}
