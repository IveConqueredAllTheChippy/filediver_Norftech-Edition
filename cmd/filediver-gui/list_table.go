// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package main

// Excel-like list tables (fork item 53), shared by the Browser list, the
// build diff list and the cut content list:
//   - click a column header to sort by it (again to reverse);
//   - right-click a header to show or hide columns, or size them to fit;
//   - double-click a column's right border to fit it to its contents;
//   - drag a header to move the column;
//   - the funnel button in a header filters that column: a tick list of its
//     values for columns with few values (Type, Status, Archive, builds),
//     a "contains" box for text (Name, Hash), and at least / at most for
//     sizes and counts. A lit funnel marks a filtered column.
//
// The table only keeps the column setup, the filters and the sort; each list
// draws its own rows and calls passes and sortRows when it makes its list.

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/AllenDang/cimgui-go/imgui"
	fnt "github.com/xypwn/filediver/cmd/filediver-gui/fonts"
	"github.com/xypwn/filediver/cmd/filediver-gui/imutils"
)

type colKind uint8

const (
	colText   colKind = iota // free text: "contains" filter
	colValues                // few distinct values: tick list
	colBytes                 // byte size: at least / at most
	colNumber                // count: at least / at most
	colNone                  // no filter (checkbox column)
)

type listCol struct {
	name  string
	kind  colKind
	flags imgui.TableColumnFlags
	width float32 // initial width in unscaled pixels
	tip   string  // header tooltip
}

// colFilter is one column's filter.
type colFilter struct {
	text     string          // colText: all words, -word excludes
	excluded map[string]bool // colValues: values unticked
	min, max string          // colBytes/colNumber, as typed
	minV     int64
	maxV     int64
	hasMin   bool
	hasMax   bool
}

func (f *colFilter) active() bool {
	return strings.TrimSpace(f.text) != "" || len(f.excluded) > 0 || f.hasMin || f.hasMax
}

// cellSource gives a table's cell values: text for display, filtering and
// sorting, and the number of numeric columns.
type cellSource struct {
	text func(row, col int) string
	num  func(row, col int) int64
}

type listTable struct {
	id      string
	cols    []listCol
	filters []colFilter
	queries []queryTerms // parsed colText filters

	sortCol  int // -1: the list's own order
	sortDesc bool

	// changed is set when a filter changed, sortChanged when the sort did:
	// the list makes its rows again (and clears them).
	changed     bool
	sortChanged bool

	// filter popup state
	popupCol    int
	popupSearch string
	popupValues []valueCount
	popupFor    int // base generation the values were counted for
	baseGen     int // bumped by the list when its own rows change

	// scrollToRow is a row (index into the list's rows, not its shown
	// list) to bring into view in the next draw, or -1.
	scrollToRow int
}

type valueCount struct {
	value string
	n     int
}

func newListTable(id string, cols []listCol) *listTable {
	return &listTable{id: id, cols: cols, filters: make([]colFilter, len(cols)),
		queries: make([]queryTerms, len(cols)), sortCol: -1, popupCol: -1, scrollToRow: -1}
}

func (t *listTable) anyFilter() bool {
	for i := range t.filters {
		if t.filters[i].active() {
			return true
		}
	}
	return false
}

func (t *listTable) clearFilters() {
	for i := range t.filters {
		t.filters[i] = colFilter{}
		t.queries[i] = queryTerms{}
	}
	t.changed = true
}

// passes reports whether row passes every column filter (except skip, -1 for none).
func (t *listTable) passes(row int, src cellSource, skip int) bool {
	for c := range t.filters {
		if c == skip {
			continue
		}
		f := &t.filters[c]
		if !f.active() {
			continue
		}
		switch t.cols[c].kind {
		case colText:
			if !t.queries[c].match(strings.ToLower(src.text(row, c))) {
				return false
			}
		case colValues:
			if f.excluded[src.text(row, c)] {
				return false
			}
		case colBytes, colNumber:
			v := src.num(row, c)
			if (f.hasMin && v < f.minV) || (f.hasMax && v > f.maxV) {
				return false
			}
		}
	}
	return true
}

// apply keeps base as a copy of shown (the rows the list's own search lets
// through), then drops the rows the column filters hide and sorts the rest.
// It returns the new shown (shown's own array). t may be nil, and nothing but
// the copy is done when the cells are not set yet.
func (t *listTable) apply(shown []int, base *[]int, cells cellSource) []int {
	*base = append((*base)[:0], shown...)
	if t == nil || cells.text == nil {
		return shown
	}
	t.changed, t.sortChanged = false, false
	t.baseGen++
	n := 0
	for _, i := range shown {
		if t.passes(i, cells, -1) {
			shown[n] = i
			n++
		}
	}
	shown = shown[:n]
	t.sortRows(shown, cells)
	return shown
}

// sortRows sorts rows (stable) by the sorted column; nothing to do when the
// list's own order is wanted. The keys are read once per row (the Browser can
// have 300k rows).
func (t *listTable) sortRows(rows []int, src cellSource) {
	if t.sortCol < 0 || t.sortCol >= len(t.cols) || len(rows) < 2 {
		return
	}
	c := t.sortCol
	n := slices.Max(rows) + 1
	sign := 1
	if t.sortDesc {
		sign = -1
	}
	switch t.cols[c].kind {
	case colBytes, colNumber:
		keys := make([]int64, n)
		for _, r := range rows {
			keys[r] = src.num(r, c)
		}
		slices.SortStableFunc(rows, func(x, y int) int { return sign * cmp.Compare(keys[x], keys[y]) })
	default:
		keys := make([]string, n)
		for _, r := range rows {
			keys[r] = strings.ToLower(src.text(r, c))
		}
		slices.SortStableFunc(rows, func(x, y int) int {
			a, b := keys[x], keys[y]
			if (a == "") != (b == "") { // empty values (no name, ...) last either way
				if a == "" {
					return 1
				}
				return -1
			}
			return sign * strings.Compare(a, b)
		})
	}
}

const listTableFlags = imgui.TableFlagsResizable | imgui.TableFlagsReorderable | imgui.TableFlagsHideable |
	imgui.TableFlagsSortable | imgui.TableFlagsSortTristate | imgui.TableFlagsBorders | imgui.TableFlagsRowBg |
	imgui.TableFlagsScrollX | imgui.TableFlagsScrollY | imgui.TableFlagsSizingFixedFit

// begin starts the table (size: imgui.BeginTable's outer size) and draws the
// header row with the filter buttons. base gives the rows the list's own
// search lets through (for the filter popup's value counts). It returns false
// when the table is not drawn (then do not call imgui.EndTable).
func (t *listTable) begin(size imgui.Vec2, src cellSource, base func() []int) bool {
	if !imgui.BeginTableV(t.id, int32(len(t.cols)), listTableFlags, size, 0) {
		return false
	}
	for i, c := range t.cols {
		flags := c.flags
		if c.kind == colNone {
			flags |= imgui.TableColumnFlagsNoSort | imgui.TableColumnFlagsNoResize | imgui.TableColumnFlagsNoHide
		}
		if c.kind == colBytes || c.kind == colNumber {
			flags |= imgui.TableColumnFlagsPreferSortDescending
		}
		w := c.width * imutils.GlobalScale
		if c.kind == colNone {
			w = imgui.FrameHeight()
		}
		imgui.TableSetupColumnV(c.name, flags, w, imgui.ID(i))
	}
	imgui.TableSetupScrollFreeze(1, 1)

	if specs := imgui.TableGetSortSpecs(); specs != nil && specs.SpecsDirty() {
		col, desc := -1, false
		if specs.SpecsCount() > 0 {
			s := specs.Specs()
			col = int(s.ColumnUserID())
			desc = s.SortDirection() == imgui.SortDirectionDescending
		}
		if col != t.sortCol || desc != t.sortDesc {
			t.sortCol, t.sortDesc = col, desc
			t.sortChanged = true
		}
		specs.SetSpecsDirty(false)
	}

	imgui.TableNextRowV(imgui.TableRowFlagsHeaders, 0)
	for i, c := range t.cols {
		if !imgui.TableSetColumnIndex(int32(i)) {
			continue
		}
		imgui.PushIDInt(int32(i))
		if c.kind != colNone {
			on := t.filters[i].active()
			if on {
				imgui.PushStyleColorVec4(imgui.ColText, imgui.NewVec4(1, 0.8, 0.2, 1))
			}
			icon := fnt.I.FilterAlt
			if !on {
				imgui.PushStyleColorVec4(imgui.ColButton, imgui.NewVec4(0, 0, 0, 0))
			}
			if imgui.SmallButton(icon + "##flt") {
				imgui.OpenPopupStr("##colfilter")
				t.popupCol, t.popupSearch, t.popupFor = i, "", -1
			}
			if !on {
				imgui.PopStyleColor()
			}
			if on {
				imgui.PopStyleColor()
				imutils.SetItemTooltip("Filtered: " + t.filterSummary(i) + "\nClick to change")
			} else {
				imgui.SetItemTooltip("Filter this column")
			}
			imgui.SameLineV(0, imgui.CurrentStyle().ItemInnerSpacing().X)
			if imgui.BeginPopup("##colfilter") {
				t.drawFilterPopup(i, src, base)
				imgui.EndPopup()
			}
		}
		imgui.TableHeader(imgui.TableGetColumnNameIntV(int32(i)))
		if c.tip != "" {
			imutils.SetItemTooltip(c.tip + "\nClick to sort, right-click for columns, double-click the border to fit")
		}
		imgui.PopID()
	}
	return true
}

func (t *listTable) filterSummary(c int) string {
	f := &t.filters[c]
	switch t.cols[c].kind {
	case colText:
		return "contains \"" + strings.TrimSpace(f.text) + "\""
	case colValues:
		return fmt.Sprintf("%v value(s) hidden", len(f.excluded))
	default:
		var p []string
		if f.hasMin {
			p = append(p, "at least "+f.min)
		}
		if f.hasMax {
			p = append(p, "at most "+f.max)
		}
		return strings.Join(p, ", ")
	}
}

// drawFilterPopup draws the Excel-style filter of column c.
func (t *listTable) drawFilterPopup(c int, src cellSource, base func() []int) {
	f := &t.filters[c]
	col := t.cols[c]
	imutils.Textf("%v %v", fnt.I.FilterAlt, col.name)
	imgui.SameLine()
	if imgui.SmallButton(fnt.I.ArrowUpward + " Sort A-Z / small first") {
		t.setSort(c, false)
	}
	imgui.SameLine()
	if imgui.SmallButton(fnt.I.ArrowDownward + " Z-A / big first") {
		t.setSort(c, true)
	}
	imgui.Separator()
	switch col.kind {
	case colText:
		imgui.SetNextItemWidth(imutils.S(320))
		if imgui.IsWindowAppearing() {
			imgui.SetKeyboardFocusHere()
		}
		if imgui.InputTextWithHint("##contains", fnt.I.Search+" Contains...", &f.text, 0, nil) {
			t.queries[c] = parseQuery(f.text)
			t.changed = true
		}
		imgui.TextDisabled("All words must be in it; -word leaves lines with that word out.")
	case colValues:
		t.drawValueList(c, src, base)
	case colBytes, colNumber:
		hint := "e.g. 100"
		if col.kind == colBytes {
			hint = "e.g. 10 MB, 500 KB"
		}
		edit := func(label string, s *string, v *int64, has *bool) {
			imgui.SetNextItemWidth(imutils.S(160))
			if imgui.InputTextWithHint(label, hint, s, 0, nil) {
				n, ok := parseAmount(*s, col.kind == colBytes)
				*has = ok
				if ok {
					*v = n
				}
				t.changed = true
			}
			if strings.TrimSpace(*s) != "" && !*has {
				imgui.SameLine()
				imgui.TextDisabled("(not a number)")
			}
		}
		edit("At least", &f.min, &f.minV, &f.hasMin)
		edit("At most", &f.max, &f.maxV, &f.hasMax)
	}
	imgui.Separator()
	imgui.BeginDisabledV(!f.active())
	if imgui.Button(fnt.I.FilterAltOff + " Clear this filter") {
		t.filters[c] = colFilter{}
		t.queries[c] = queryTerms{}
		t.changed = true
	}
	imgui.EndDisabled()
	imgui.SameLine()
	imgui.BeginDisabledV(!t.anyFilter())
	if imgui.Button("Clear all column filters") {
		t.clearFilters()
	}
	imgui.EndDisabled()
}

func (t *listTable) setSort(c int, desc bool) {
	t.sortCol, t.sortDesc = c, desc
	t.sortChanged = true
	dir := imgui.SortDirectionAscending
	if desc {
		dir = imgui.SortDirectionDescending
	}
	imgui.InternalTableSetColumnSortDirection(int32(c), dir, false) // header arrow
}

// drawValueList is the tick list of a column's values, counted over the rows
// that pass the list's own search and the other columns' filters (as Excel does).
func (t *listTable) drawValueList(c int, src cellSource, base func() []int) {
	f := &t.filters[c]
	if t.popupFor != t.baseGen || t.changed {
		counts := map[string]int{}
		for _, r := range base() {
			if t.passes(r, src, c) {
				counts[src.text(r, c)]++
			}
		}
		for v := range f.excluded { // keep hidden values listed even when no row has them now
			if _, ok := counts[v]; !ok {
				counts[v] = 0
			}
		}
		t.popupValues = t.popupValues[:0]
		for v, n := range counts {
			t.popupValues = append(t.popupValues, valueCount{v, n})
		}
		slices.SortFunc(t.popupValues, func(x, y valueCount) int {
			return strings.Compare(strings.ToLower(x.value), strings.ToLower(y.value))
		})
		t.popupFor = t.baseGen
	}
	imgui.SetNextItemWidth(imutils.S(320))
	if imgui.IsWindowAppearing() {
		imgui.SetKeyboardFocusHere()
	}
	imgui.InputTextWithHint("##valsearch", fnt.I.Search+" Search values...", &t.popupSearch, 0, nil)
	q := parseQuery(t.popupSearch)
	var shown []int
	for i, vc := range t.popupValues {
		if q.match(strings.ToLower(vc.value)) {
			shown = append(shown, i)
		}
	}
	// (Select all) works on the values the search shows, like Excel.
	all := true
	for _, i := range shown {
		if f.excluded[t.popupValues[i].value] {
			all = false
			break
		}
	}
	label := "(Select all)"
	if t.popupSearch != "" {
		label = "(Select all search results)"
	}
	if imgui.Checkbox(label, &all) {
		if f.excluded == nil {
			f.excluded = map[string]bool{}
		}
		for _, i := range shown {
			v := t.popupValues[i].value
			if all {
				delete(f.excluded, v)
			} else {
				f.excluded[v] = true
			}
		}
		if len(f.excluded) == 0 {
			f.excluded = nil
		}
		t.changed = true
	}
	h := min(float32(len(shown))*imgui.FrameHeightWithSpacing()+imgui.CurrentStyle().WindowPadding().Y*2, imutils.S(360))
	if imgui.BeginChildStrV("##vals", imgui.NewVec2(imutils.S(320), max(h, imgui.FrameHeight())), imgui.ChildFlagsBorders, 0) {
		clipper := imgui.NewListClipper()
		defer clipper.Destroy()
		clipper.Begin(int32(len(shown)))
		for clipper.Step() {
			for k := clipper.DisplayStart(); k < clipper.DisplayEnd(); k++ {
				vc := t.popupValues[shown[k]]
				on := !f.excluded[vc.value]
				name := vc.value
				if name == "" {
					name = "(empty)"
				}
				imgui.PushIDInt(k)
				if imgui.Checkbox(fmt.Sprintf("%v  (%v)", name, vc.n), &on) {
					if f.excluded == nil {
						f.excluded = map[string]bool{}
					}
					if on {
						delete(f.excluded, vc.value)
					} else {
						f.excluded[vc.value] = true
					}
					if len(f.excluded) == 0 {
						f.excluded = nil
					}
					t.changed = true
				}
				// Right-click: only this value (Excel's "select only").
				if imgui.IsItemClickedV(imgui.MouseButtonRight) {
					f.excluded = map[string]bool{}
					for _, o := range t.popupValues {
						if o.value != vc.value {
							f.excluded[o.value] = true
						}
					}
					t.changed = true
				}
				imgui.SetItemTooltip("Right-click: only this value")
				imgui.PopID()
			}
		}
	}
	imgui.EndChild()
}

// scrollIndex is the position in shown of the row to bring into view
// (scrollToRow, an index in the list's full rows), or -1 when there is none
// or it is not shown (then the request is dropped). Call it when setting up
// the clipper and include that position.
func (t *listTable) scrollIndex(shown []int) int {
	if t.scrollToRow < 0 {
		return -1
	}
	i := slices.Index(shown, t.scrollToRow)
	if i < 0 {
		t.scrollToRow = -1
	}
	return i
}

// parseAmount reads "123", "1.5 MB", "500k", "2 GiB" (bytes: K/M/G are 1024-based,
// as the sizes shown); counts take a plain number.
func parseAmount(s string, bytes bool) (int64, bool) {
	s = strings.TrimSpace(strings.ToLower(s))
	if s == "" {
		return 0, false
	}
	mult := 1.0
	if bytes {
		units := []struct {
			suffix string
			m      float64
		}{
			{"gib", 1 << 30}, {"gb", 1 << 30}, {"g", 1 << 30},
			{"mib", 1 << 20}, {"mb", 1 << 20}, {"m", 1 << 20},
			{"kib", 1 << 10}, {"kb", 1 << 10}, {"k", 1 << 10},
			{"b", 1},
		}
		for _, u := range units {
			if rest, ok := strings.CutSuffix(s, u.suffix); ok {
				s, mult = strings.TrimSpace(rest), u.m
				break
			}
		}
	}
	v, err := strconv.ParseFloat(strings.ReplaceAll(s, ",", ""), 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, false
	}
	return int64(v * mult), true
}
