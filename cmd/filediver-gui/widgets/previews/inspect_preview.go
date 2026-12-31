// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package previews

import (
	"fmt"
	"strings"

	"github.com/AllenDang/cimgui-go/imgui"
	fnt "github.com/xypwn/filediver/cmd/filediver-gui/fonts"
	"github.com/xypwn/filediver/cmd/filediver-gui/imutils"
	"github.com/xypwn/filediver/cmd/filediver-gui/textutils"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/inspect"
)

// InspectPreview shows what can be read from any file: a readable tree, the
// names and text found inside, and a hex view. It is the preview of every type
// without a preview of its own, and the fallback under any preview that fails.
type InspectPreview struct {
	report *inspect.Report
	data   [3][]byte

	tab        int // tab to select on the next frame, -1 = keep
	hexPart    int32
	hexJump    int64 // row to scroll to on the next frame, -1 = none
	hexMark    int64 // offset marked in the hex view, -1 = none
	hexGoto    string
	filter     string
	shownNames []int
	shownText  []int
	hasOffsets bool

	extra     []InspectTab // fork: views in front (data_views.go)
	openExtra bool
}

func NewInspectPreview() *InspectPreview {
	return &InspectPreview{tab: -1, hexJump: -1, hexMark: -1}
}

// Load shows a report. data is the file's main, stream and gpu data.
func (pv *InspectPreview) Load(report *inspect.Report, data [3][]byte) {
	pv.freeTabs()
	*pv = InspectPreview{report: report, data: data, tab: -1, hexJump: -1, hexMark: -1}
	for p := range data {
		if len(data[p]) > 0 {
			pv.hexPart = int32(p)
			break
		}
	}
	var walk func([]*inspect.Node) bool
	walk = func(ns []*inspect.Node) bool {
		for _, n := range ns {
			if n.Offset >= 0 || walk(n.Children) {
				return true
			}
		}
		return false
	}
	pv.hasOffsets = walk(report.Readable)
	pv.updateFilter()
}

func (pv *InspectPreview) Clear() {
	pv.freeTabs()
	*pv = InspectPreview{tab: -1, hexJump: -1, hexMark: -1}
}

func (pv *InspectPreview) Loaded() bool { return pv.report != nil }

func (pv *InspectPreview) updateFilter() {
	q := textutils.NewQuery(pv.filter)
	pv.shownNames = pv.shownNames[:0]
	pv.shownText = pv.shownText[:0]
	if pv.report == nil {
		return
	}
	for i, f := range pv.report.Names {
		if q.MatchesAny(f.Text) {
			pv.shownNames = append(pv.shownNames, i)
		}
	}
	for i, f := range pv.report.Strings {
		if q.MatchesAny(f.Text) {
			pv.shownText = append(pv.shownText, i)
		}
	}
}

const hexRowBytes = 16

// JumpTo opens the hex view at an offset of a data part.
func (pv *InspectPreview) JumpTo(part stingray.DataType, off int64) { pv.jumpTo(part, off) }

func (pv *InspectPreview) jumpTo(part stingray.DataType, off int64) {
	pv.hexPart = int32(part)
	pv.hexMark = off
	pv.hexJump = off / hexRowBytes
	pv.tab = 3
}

func tabFlags(want, idx int) imgui.TabItemFlags {
	if want == idx {
		return imgui.TabItemFlagsSetSelected
	}
	return 0
}

func (pv *InspectPreview) Draw(name string) {
	r := pv.report
	if r == nil {
		imgui.TextUnformatted("Nothing to show.")
		return
	}
	imgui.PushIDStr(name)
	defer imgui.PopID()

	head := "No viewer for " + r.Type + " yet: showing everything readable"
	if r.Decoder != "" {
		head = "Read as " + r.Decoder
	}
	imgui.TextUnformatted(head)
	imgui.SameLine()
	if imgui.SmallButton(fnt.I.ContentCopy + " Copy report") {
		var sb strings.Builder
		_ = r.WriteText(&sb)
		imgui.SetClipboardText(sb.String())
	}
	if imgui.IsItemHovered() {
		imgui.SetTooltip("Copy everything below as plain text")
	}
	for _, n := range r.Notes {
		imutils.Textcf(imgui.NewVec4(0.9, 0.75, 0.3, 1), "%v", n)
	}

	want := pv.tab
	pv.tab = -1
	if imgui.BeginTabBar("##inspect tabs") {
		pv.drawExtraTabs()
		if imgui.BeginTabItemV("Readable", nil, tabFlags(want, 0)) {
			pv.drawTree()
			imgui.EndTabItem()
		}
		if imgui.BeginTabItemV(fmt.Sprintf("Names (%v)###names", len(r.Names)), nil, tabFlags(want, 1)) {
			pv.drawFound(true)
			imgui.EndTabItem()
		}
		if imgui.BeginTabItemV(fmt.Sprintf("Text (%v)###text", len(r.Strings)), nil, tabFlags(want, 2)) {
			pv.drawFound(false)
			imgui.EndTabItem()
		}
		if imgui.BeginTabItemV("Hex###hex", nil, tabFlags(want, 3)) {
			pv.drawHex()
			imgui.EndTabItem()
		}
		imgui.EndTabBar()
	}
}

func (pv *InspectPreview) drawTree() {
	const flags = imgui.TableFlagsResizable | imgui.TableFlagsBordersInnerV | imgui.TableFlagsRowBg | imgui.TableFlagsScrollY
	cols := int32(2)
	if pv.hasOffsets {
		cols = 3
	}
	if !imgui.BeginTableV("##inspect tree", cols, flags, imgui.NewVec2(0, 0), 0) {
		return
	}
	imgui.TableSetupColumnV("Field", imgui.TableColumnFlagsWidthStretch, 2, 0)
	imgui.TableSetupColumnV("Value", imgui.TableColumnFlagsWidthStretch, 3, 0)
	if pv.hasOffsets {
		imgui.TableSetupColumnV("Offset", imgui.TableColumnFlagsWidthFixed, imutils.S(70), 0)
	}
	imgui.TableSetupScrollFreeze(0, 1)
	imgui.TableHeadersRow()
	for i, n := range pv.report.Readable {
		imgui.PushIDInt(int32(i))
		pv.drawNode(n, 0)
		imgui.PopID()
	}
	imgui.EndTable()
}

func allLeaves(nodes []*inspect.Node) bool {
	for _, c := range nodes {
		if len(c.Children) > 0 {
			return false
		}
	}
	return true
}

func (pv *InspectPreview) drawNode(n *inspect.Node, depth int) {
	imgui.TableNextRow()
	imgui.TableNextColumn()
	flags := imgui.TreeNodeFlagsSpanAllColumns
	leaf := len(n.Children) == 0
	if leaf {
		flags |= imgui.TreeNodeFlagsLeaf | imgui.TreeNodeFlagsNoTreePushOnOpen
	} else if depth == 0 && len(n.Children) <= 64 {
		flags |= imgui.TreeNodeFlagsDefaultOpen
	}
	open := imgui.TreeNodeExStrV(n.Label, flags)
	if n.Note != "" && imgui.IsItemHovered() {
		imutils.SetTooltip(n.Note)
	}
	if imgui.IsItemClickedV(imgui.MouseButtonRight) {
		imgui.SetClipboardText(strings.TrimSpace(n.Label + " " + n.Value))
	}
	imgui.TableNextColumn()
	if n.Note != "" {
		imutils.Textcf(imgui.NewVec4(0.75, 0.75, 0.6, 1), "%v", n.Value)
	} else {
		imgui.TextUnformatted(n.Value)
	}
	if pv.hasOffsets {
		imgui.TableNextColumn()
	}
	if pv.hasOffsets && n.Offset >= 0 {
		if imgui.SmallButton(fmt.Sprintf("0x%x", n.Offset)) {
			pv.jumpTo(stingray.DataMain, n.Offset)
		}
		if imgui.IsItemHovered() {
			imgui.SetTooltip("Show in the hex view")
		}
	}
	if leaf || !open {
		return
	}
	if len(n.Children) > 200 && allLeaves(n.Children) {
		// Long lists (code listings, name tables): draw only the visible rows.
		clipper := imgui.NewListClipper()
		clipper.Begin(int32(len(n.Children)))
		for clipper.Step() {
			for i := clipper.DisplayStart(); i < clipper.DisplayEnd(); i++ {
				imgui.PushIDInt(i)
				pv.drawNode(n.Children[i], depth+1)
				imgui.PopID()
			}
		}
		clipper.End()
		clipper.Destroy()
	} else {
		for i, c := range n.Children {
			imgui.PushIDInt(int32(i))
			pv.drawNode(c, depth+1)
			imgui.PopID()
		}
	}
	imgui.TreePop()
}

func (pv *InspectPreview) drawFound(names bool) {
	imgui.SetNextItemWidth(imgui.ContentRegionAvail().X)
	if imgui.InputTextWithHint("##filter", fnt.I.Search+" Filter...", &pv.filter, 0, nil) {
		pv.updateFilter()
	}
	list, rows := pv.report.Strings, pv.shownText
	if names {
		list, rows = pv.report.Names, pv.shownNames
	}
	if len(list) == 0 {
		if names {
			imgui.TextUnformatted("No known 64-bit or thin hash names inside this file.")
		} else {
			imgui.TextUnformatted("No text inside this file.")
		}
		return
	}
	const flags = imgui.TableFlagsResizable | imgui.TableFlagsBordersInnerV | imgui.TableFlagsRowBg | imgui.TableFlagsScrollY
	if !imgui.BeginTableV("##found", 3, flags, imgui.NewVec2(0, 0), 0) {
		return
	}
	imgui.TableSetupColumnV("Offset", imgui.TableColumnFlagsWidthFixed, imutils.S(90), 0)
	imgui.TableSetupColumnV("Kind", imgui.TableColumnFlagsWidthFixed, imutils.S(80), 0)
	imgui.TableSetupColumnV("Name / text (right-click to copy)", imgui.TableColumnFlagsWidthStretch, 1, 0)
	imgui.TableSetupScrollFreeze(0, 1)
	imgui.TableHeadersRow()
	clipper := imgui.NewListClipper()
	clipper.Begin(int32(len(rows)))
	for clipper.Step() {
		for i := clipper.DisplayStart(); i < clipper.DisplayEnd(); i++ {
			f := list[rows[i]]
			imgui.PushIDInt(i)
			imgui.TableNextRow()
			imgui.TableNextColumn()
			if imgui.SmallButton(fmt.Sprintf("0x%x", f.Offset)) {
				pv.jumpTo(f.Part, f.Offset)
			}
			imgui.TableNextColumn()
			kind := f.Kind
			if kind == "" {
				kind = inspect.PartName(f.Part)
			}
			imgui.TextUnformatted(kind)
			imgui.TableNextColumn()
			imgui.TextUnformatted(f.Text)
			if imgui.IsItemClickedV(imgui.MouseButtonRight) {
				imgui.SetClipboardText(f.Text)
			}
			imgui.PopID()
		}
	}
	clipper.End()
	clipper.Destroy()
	imgui.EndTable()
}

func (pv *InspectPreview) drawHex() {
	for p, label := range []string{"main", "stream", "gpu"} {
		if len(pv.data[p]) == 0 {
			continue
		}
		if p > 0 {
			imgui.SameLine()
		}
		imgui.RadioButtonIntPtr(fmt.Sprintf("%v (%v bytes)", label, len(pv.data[p])), &pv.hexPart, int32(p))
	}
	imgui.SameLine()
	imgui.SetNextItemWidth(imutils.S(110))
	if imgui.InputTextWithHint("##goto", "go to 0x...", &pv.hexGoto, imgui.InputTextFlagsEnterReturnsTrue, nil) {
		var off int64
		s := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(pv.hexGoto)), "0x")
		if _, err := fmt.Sscanf(s, "%x", &off); err == nil {
			pv.jumpTo(stingray.DataType(pv.hexPart), off)
			pv.tab = -1
		}
	}
	b := pv.data[pv.hexPart]
	if len(b) == 0 {
		imgui.TextUnformatted("This file has no data.")
		return
	}
	rows := (len(b) + hexRowBytes - 1) / hexRowBytes
	const flags = imgui.TableFlagsBordersInnerV | imgui.TableFlagsRowBg | imgui.TableFlagsScrollY
	if !imgui.BeginTableV("##hex", 3, flags, imgui.NewVec2(0, 0), 0) {
		return
	}
	imgui.TableSetupColumnV("Offset", imgui.TableColumnFlagsWidthFixed, imutils.S(80), 0)
	imgui.TableSetupColumnV("Bytes", imgui.TableColumnFlagsWidthFixed, imgui.CalcTextSize(strings.Repeat("00 ", hexRowBytes)+" ").X, 0)
	imgui.TableSetupColumnV("Text", imgui.TableColumnFlagsWidthStretch, 1, 0)
	imgui.TableSetupScrollFreeze(0, 1)
	imgui.TableHeadersRow()
	if pv.hexJump >= 0 {
		rowH := imgui.TextLineHeight() + 2*imgui.CurrentStyle().CellPadding().Y
		imgui.SetScrollYFloat(float32(max(pv.hexJump-3, 0)) * rowH)
		pv.hexJump = -1
	}
	var sb strings.Builder
	clipper := imgui.NewListClipper()
	clipper.Begin(int32(rows))
	for clipper.Step() {
		for row := clipper.DisplayStart(); row < clipper.DisplayEnd(); row++ {
			start := int(row) * hexRowBytes
			end := min(start+hexRowBytes, len(b))
			imgui.TableNextRow()
			marked := pv.hexMark >= int64(start) && pv.hexMark < int64(end)
			if marked {
				imgui.TableSetBgColor(imgui.TableBgTargetRowBg1, imgui.ColorU32Vec4(imgui.NewVec4(0.35, 0.3, 0.1, 1)))
			}
			imgui.TableNextColumn()
			imgui.TextUnformatted(fmt.Sprintf("%08x", start))
			imgui.TableNextColumn()
			sb.Reset()
			for i := start; i < start+hexRowBytes; i++ {
				if i < end {
					fmt.Fprintf(&sb, "%02x ", b[i])
				} else {
					sb.WriteString("   ")
				}
				if i == start+7 {
					sb.WriteByte(' ')
				}
			}
			imgui.TextUnformatted(sb.String())
			imgui.TableNextColumn()
			sb.Reset()
			for _, c := range b[start:end] {
				if c >= 0x20 && c <= 0x7e {
					sb.WriteByte(c)
				} else {
					sb.WriteByte('.')
				}
			}
			imgui.TextUnformatted(sb.String())
		}
	}
	clipper.End()
	clipper.Destroy()
	imgui.EndTable()
}
