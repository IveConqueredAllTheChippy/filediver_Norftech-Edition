// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package main

// "Cut content" mode for game version archives: instead of the files of
// the browsed build, the browser lists the files of a cut-content list
// (cut-content.tsv: every file gone from the newest build, with the build
// it first appeared in). Clicking one previews it from its first build,
// so the files it uses (materials, textures, ...) come from that build too.
//
// Testing tool: preview only, nothing here exports.

import (
	"bufio"
	_ "embed"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/AllenDang/cimgui-go/imgui"
	fnt "github.com/xypwn/filediver/cmd/filediver-gui/fonts"
	"github.com/xypwn/filediver/cmd/filediver-gui/imutils"
	"github.com/xypwn/filediver/stingray"
)

const cutContentFileName = "cut-content.tsv"

// builtinCutContent is the path label of the cut-content list built into
// filediver (made from the archived builds up to 2026-11-11). A
// cut-content.tsv found in one of [guiApp.cutContentCandidates] is used
// instead, so a newer list can be dropped in after a game patch.
const builtinCutContent = "built-in list (builds up to 2026-11-11)"

//go:embed data/cut-content.tsv
var embeddedCutContent string

// cutRow is one line of cut-content.tsv.
type cutRow struct {
	id         stingray.FileID
	typeName   string
	first      string // label of the first build that has the file
	last       string // label of the last build that has the file
	builds     int
	note       string
	archive    string
	size       int64
	name       string // "" if unknown
	searchText string // lower-case name, hash and type, for the filter
}

type cutContent struct {
	active bool

	// Kit and slot of armour piece units (GameData.ArmorPartLabels).
	armorLabels map[stingray.Hash]string

	path    string // the list in use ("" until one is loaded)
	loadErr error
	rows    []cutRow
	types   []string // type names in the list, for the type filter

	query     string
	typ       string // "" = all types
	namedOnly bool
	shown     []int // indexes into rows that pass the filter
	dirty     bool  // shown needs to be recomputed

	selected int // row shown in the preview (-1: none)
	pending  int // row waiting for its build to open (-1: none)
	status   string
}

// loadCutContent reads a cut-content.tsv file, or the built-in list when
// path is [builtinCutContent].
func loadCutContent(path string) ([]cutRow, error) {
	if path == builtinCutContent {
		return parseCutContent(strings.NewReader(embeddedCutContent), path)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return parseCutContent(f, path)
}

// parseCutContent reads a cut-content list; path is only used in errors.
func parseCutContent(f io.Reader, path string) ([]cutRow, error) {
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	var rows []cutRow
	col := map[string]int{}
	line := 0
	for sc.Scan() {
		line++
		fields := strings.Split(strings.TrimRight(sc.Text(), "\r"), "\t")
		if line == 1 {
			for i, h := range fields {
				col[strings.TrimSpace(h)] = i
			}
			for _, need := range []string{"hash", "type", "first build"} {
				if _, ok := col[need]; !ok {
					return nil, fmt.Errorf("%v: no %q column in the first line", path, need)
				}
			}
			continue
		}
		get := func(name string) string {
			if i, ok := col[name]; ok && i < len(fields) {
				return fields[i]
			}
			return ""
		}
		if strings.TrimSpace(sc.Text()) == "" {
			continue
		}
		name, err := stingray.ParseHash(get("hash"))
		if err != nil {
			return nil, fmt.Errorf("%v line %v: %w", path, line, err)
		}
		typeName := get("type")
		typ := stingray.Sum(typeName)
		if len(typeName) == 16 {
			if h, err := stingray.ParseHash(typeName); err == nil {
				typ = h // unknown type, written as its hash
			}
		}
		r := cutRow{
			id:       stingray.FileID{Name: name, Type: typ},
			typeName: typeName,
			first:    get("first build"),
			last:     get("last build"),
			note:     get("note"),
			archive:  get("archive (first build)"),
			name:     get("name"),
		}
		r.builds, _ = strconv.Atoi(get("builds"))
		r.size, _ = strconv.ParseInt(get("size (first build)"), 10, 64)
		r.searchText = strings.ToLower(r.name + " " + get("hash") + " " + typeName)
		rows = append(rows, r)
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	// Named files first, then by type and name or hash.
	slices.SortStableFunc(rows, func(a, b cutRow) int {
		if (a.name == "") != (b.name == "") {
			if a.name != "" {
				return -1
			}
			return 1
		}
		if c := strings.Compare(a.typeName, b.typeName); c != 0 {
			return c
		}
		if c := strings.Compare(a.name, b.name); c != 0 {
			return c
		}
		return stingray.Hash.Cmp(a.id.Name, b.id.Name)
	})
	return rows, nil
}

// cutContentCandidates are the places a cut-content list is looked for.
func (a *guiApp) cutContentCandidates() []string {
	var dirs []string
	if s := a.versions.store; s != nil {
		dirs = append(dirs, s.Dir, filepath.Join(s.Dir, "cut-content"))
	}
	if exe, err := os.Executable(); err == nil {
		d := filepath.Dir(exe)
		dirs = append(dirs, d, filepath.Join(d, "cut-content"), filepath.Join(filepath.Dir(d), "cut-content"))
	}
	var paths []string
	for _, d := range dirs {
		paths = append(paths, filepath.Join(d, cutContentFileName))
	}
	return paths
}

func (c *cutContent) load(path string) {
	rows, err := loadCutContent(path)
	if err != nil {
		c.loadErr = err
		return
	}
	c.path, c.rows, c.loadErr = path, rows, nil
	types := map[string]bool{}
	for _, r := range rows {
		types[r.typeName] = true
	}
	c.types = []string{""}
	for t := range types {
		c.types = append(c.types, t)
	}
	slices.Sort(c.types[1:])
	c.selected, c.pending = -1, -1
	c.dirty = true
}

func (c *cutContent) filter() {
	c.dirty = false
	c.shown = c.shown[:0]
	var include, exclude []string
	for _, w := range strings.Fields(strings.ToLower(c.query)) {
		if rest, ok := strings.CutPrefix(w, "-"); ok {
			if rest != "" {
				exclude = append(exclude, rest)
			}
		} else {
			include = append(include, w)
		}
	}
rows:
	for i, r := range c.rows {
		text := r.searchText
		if l := c.armorLabel(r); l != "" {
			text += " " + strings.ToLower(l)
		}
		if c.typ != "" && r.typeName != c.typ {
			continue
		}
		if c.namedOnly && r.name == "" {
			continue
		}
		for _, w := range include {
			if !strings.Contains(text, w) {
				continue rows
			}
		}
		for _, w := range exclude {
			if strings.Contains(text, w) {
				continue rows
			}
		}
		c.shown = append(c.shown, i)
	}
}

// drawCutContentToggle draws the button that switches the browser between
// the browsed build and the cut-content list. It reports whether the
// cut-content list is to be drawn instead of the normal browser.
func (a *guiApp) drawCutContentToggle() bool {
	c := &a.cut
	if a.versions.store == nil {
		c.active = false
		return false
	}
	if a.gameData != nil && !sameMap(c.armorLabels, a.gameData.ArmorPartLabels) {
		c.armorLabels = a.gameData.ArmorPartLabels
		c.dirty = true
	}
	label := fnt.I.ContentCut + " Cut content"
	if c.active {
		label = fnt.I.ViewList + " Back to the build's files"
	}
	if imgui.Button(label) {
		c.active = !c.active
		if c.active && c.rows == nil && c.loadErr == nil {
			path := builtinCutContent
			for _, p := range a.cutContentCandidates() {
				if _, err := os.Stat(p); err == nil {
					path = p
					break
				}
			}
			c.load(path)
			a.cutFillNames()
		}
		if !c.active {
			c.pending = -1
		}
	}
	if c.active {
		imgui.SetItemTooltip("Show the files of the build picked above again")
	} else {
		imgui.SetItemTooltip("List only files that are gone from the newest build (from " + cutContentFileName + ").\n" +
			"Clicking one previews it from the first build it was in.\nPreview only, for testing.")
	}
	return c.active
}

// drawCutContentList draws the cut-content list in the browser window.
func (a *guiApp) drawCutContentList() {
	c := &a.cut
	a.cutLoadPending()

	if c.rows == nil {
		imutils.Textf("No cut-content list loaded.")
		imgui.TextWrapped("A " + cutContentFileName + " in the archive folder or next to filediver-gui.exe " +
			"(or in a cut-content folder in either) is used instead of the built-in list. Or pick the file:")
		for _, p := range a.cutContentCandidates() {
			imutils.Textf("  %v", p)
		}
		if c.loadErr != nil {
			imutils.TextError(c.loadErr)
		}
		path := c.path
		if imutils.FilePicker("Cut-content list", &path, false) {
			c.load(path)
			a.cutFillNames()
		}
		return
	}

	imgui.SetNextItemWidth(imgui.ContentRegionAvail().X * 0.55)
	if imgui.InputTextWithHint("##CutSearch", fnt.I.Search+" Filter by name or hash...", &c.query, 0, nil) {
		c.dirty = true
	}
	imgui.SetItemTooltip("Shows lines matching all words; -word to exclude")
	imgui.SameLine()
	imgui.SetNextItemWidth(imgui.ContentRegionAvail().X * 0.5)
	if imutils.ComboChoiceAny("##CutType", &c.typ, c.types,
		func(x, y string) bool { return x == y },
		func(t string) string {
			if t == "" {
				return "All types"
			}
			return t
		}) {
		c.dirty = true
	}
	imgui.SameLine()
	if imgui.Checkbox("Named only", &c.namedOnly) {
		c.dirty = true
	}
	if c.dirty {
		c.filter()
	}

	if c.status != "" {
		imutils.Textf("%v", c.status)
	}

	size := imgui.ContentRegionAvail()
	size.Y -= imgui.TextLineHeightWithSpacing()
	const tableFlags = imgui.TableFlagsResizable | imgui.TableFlagsBorders | imgui.TableFlagsScrollY | imgui.TableFlagsRowBg
	if imgui.BeginTableV("##CutContent", 5, tableFlags, size, 0) {
		imgui.TableSetupColumnV("Name", imgui.TableColumnFlagsWidthStretch, 4, 0)
		imgui.TableSetupColumnV("Type", imgui.TableColumnFlagsWidthStretch, 1, 0)
		imgui.TableSetupColumnV("First build", imgui.TableColumnFlagsWidthStretch, 1.2, 0)
		imgui.TableSetupColumnV("Last build", imgui.TableColumnFlagsWidthStretch, 1.2, 0)
		imgui.TableSetupColumnV("Builds", imgui.TableColumnFlagsWidthStretch, 0.5, 0)
		imgui.TableSetupScrollFreeze(0, 1)
		imgui.TableHeadersRow()
		clipper := imgui.NewListClipper()
		clipper.Begin(int32(len(c.shown)))
		for clipper.Step() {
			for i := clipper.DisplayStart(); i < clipper.DisplayEnd(); i++ {
				ri := c.shown[i]
				r := &c.rows[ri]
				imgui.PushIDInt(int32(ri))
				imgui.TableNextColumn()
				label := r.name
				if label == "" {
					label = r.id.Name.String()
				}
				armor := c.armorLabel(*r)
				if armor != "" {
					label += "  (" + armor + ")"
				}
				if imgui.SelectableBoolV(label, ri == c.selected || ri == c.pending,
					imgui.SelectableFlagsSpanAllColumns, imgui.NewVec2(0, 0)) {
					c.pending = ri
					c.status = ""
				}
				if imgui.IsItemClickedV(imgui.MouseButtonRight) {
					imgui.SetClipboardText(r.id.Name.String())
				}
				if imgui.IsItemHovered() {
					var t strings.Builder
					if r.name != "" {
						fmt.Fprintf(&t, "Name: %v\n", r.name)
					}
					fmt.Fprintf(&t, "Hash: %v\nType: %v\n", r.id.Name, r.typeName)
					if armor != "" {
						fmt.Fprintf(&t, "Armor piece: %v\n", armor)
					}
					fmt.Fprintf(&t, "In %v builds, %v to %v\n", r.builds, r.first, r.last)
					if r.archive != "" {
						fmt.Fprintf(&t, "Archive in first build: %v (%v bytes)\n", r.archive, r.size)
					}
					if r.note != "" {
						fmt.Fprintf(&t, "Note: %v\n", r.note)
					}
					fmt.Fprintf(&t, "%v Left-click to preview from %v\n", fnt.I.Preview, r.first)
					fmt.Fprintf(&t, "%v Right-click to copy the name hash", fnt.I.ContentCopy)
					imgui.SetTooltip(t.String())
				}
				imgui.TableNextColumn()
				imgui.TextUnformatted(r.typeName)
				imgui.TableNextColumn()
				imgui.TextUnformatted(r.first)
				imgui.TableNextColumn()
				imgui.TextUnformatted(r.last)
				imgui.TableNextColumn()
				imgui.TextUnformatted(strconv.Itoa(r.builds))
				imgui.PopID()
			}
		}
		imgui.EndTable()
	}
	imutils.Textf("Showing %v/%v cut files from %v", len(c.shown), len(c.rows), filepath.Base(c.path))
}

// cutFillNames names unnamed rows from filediver's name lists, so names
// found after the list was made show up too.
func (a *guiApp) cutFillNames() {
	c := &a.cut
	if a.gameData == nil {
		return
	}
	for i := range c.rows {
		r := &c.rows[i]
		if r.name != "" {
			continue
		}
		if n, ok := a.gameData.Hashes[r.id.Name]; ok {
			r.name = n
			r.searchText = strings.ToLower(n) + " " + r.searchText
		}
	}
	c.dirty = true
}

// cutLoadPending previews the clicked row once its first build is open.
func (a *guiApp) cutLoadPending() {
	c := &a.cut
	v := &a.versions
	if c.pending < 0 || c.pending >= len(c.rows) || a.preview == nil || a.gameData == nil || v.store == nil {
		return
	}
	r := c.rows[c.pending]
	b, err := v.store.Find(r.first)
	if err != nil || b.Label() != r.first {
		c.status = fmt.Sprintf("%v Build %q is not in this archive.", fnt.I.Error, r.first)
		c.pending = -1
		return
	}
	var dd *stingray.DataDir
	if b != v.build {
		dd, err = v.versionDir(b.Label())
		if err != nil {
			c.status = fmt.Sprintf("%v Opening %v: %v", fnt.I.Error, b.Label(), err)
			c.pending = -1
			return
		}
		if dd == nil {
			c.status = fmt.Sprintf("%v Opening %v...", fnt.I.HourglassTop, b.Label())
			return
		}
	}
	c.status = fmt.Sprintf("%v Previewing from %v", fnt.I.Preview, b.Label())
	c.selected, c.pending = c.pending, -1
	// Set up the versions slider as if this build had been picked there,
	// so it shows and keeps this build.
	v.fileID = r.id
	if dd == nil {
		v.selected, v.wantedLabel = -1, ""
		v.previewDir.Store(nil)
	} else {
		v.selected, v.wantedLabel = b.Index(), b.Label()
		v.previewDir.Store(dd)
	}
	a.preview.LoadFile(a.ctx, r.id, a.preferences.PreviewVideoVerticalResolution, a.gameData.ColorGrading, a.gameData.EntityVarMapping)
}

func (c *cutContent) armorLabel(r cutRow) string {
	if r.typeName != "unit" {
		return ""
	}
	return c.armorLabels[r.id.Name]
}

// sameMap reports whether x and y are the same map (not just equal).
func sameMap[K comparable, V any](x, y map[K]V) bool {
	return reflect.ValueOf(x).UnsafePointer() == reflect.ValueOf(y).UnsafePointer()
}
