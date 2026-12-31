// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package statsview

// "Ids and hashes" popup: right-click an item's name (in the list or above its stats) to
// see what identifies it in the game data: table and row, type value, id numbers, debug
// name, localization ids and the 64-bit hashes of the archive files it points at
// (entity, unit, package, icons, payloads). Values copy with a click; a host that has
// the game data open can pick a hash's file in its own file list.

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/AllenDang/cimgui-go/imgui"
	fnt "github.com/xypwn/filediver/cmd/filediver-gui/fonts"
	"github.com/xypwn/filediver/cmd/filediver-gui/imutils"
	"github.com/xypwn/filediver/gamestats"
)

const idsPopup = "Ids and hashes"

type idsState struct {
	item   *gamestats.Item
	build  string
	open   bool
	copied string // value copied last (shown for a moment as a hint)
}

// idsContextMenu opens the popup for it when the last item drawn was right-clicked.
func (w *Window) idsContextMenu(it *gamestats.Item, build string) {
	if imgui.IsItemClickedV(imgui.MouseButtonRight) {
		w.ids = idsState{item: it, build: build, open: true}
	}
}

// itemIDs returns an item's ids, adding the one its key holds when the build has none
// (bundled builds from before the ids were collected).
func itemIDs(it *gamestats.Item) (ids []gamestats.Prop, fromKey bool) {
	ids = it.IDs()
	if len(ids) > 0 {
		// names first, then file hashes (what people search for), string ids, text ids
		rank := map[string]int{gamestats.IDName: 0, gamestats.IDNumber: 0, gamestats.IDHash: 1, gamestats.IDThin: 2, gamestats.IDText: 3}
		slices.SortStableFunc(ids, func(a, b gamestats.Prop) int {
			return rank[gamestats.IDKind(&a)] - rank[gamestats.IDKind(&b)]
		})
		return ids, false
	}
	switch k := it.Key; {
	case strings.HasPrefix(k, "entity:"):
		ids = append(ids, gamestats.Prop{Section: gamestats.SectionIDs, Key: "ids." + gamestats.IDHash + ".entity",
			Label: "Entity [adhd]", Value: "0x" + strings.TrimPrefix(k, "entity:")})
	case strings.HasPrefix(k, "armour:"):
		ids = append(ids, gamestats.Prop{Section: gamestats.SectionIDs, Key: "ids." + gamestats.IDNumber + ".armor_set.id",
			Label: "Id", Value: strings.TrimPrefix(k, "armour:")})
	}
	return ids, true
}

func (w *Window) drawIDsPopup(src *Source) {
	st := &w.ids
	if st.open {
		st.open = false
		st.copied = ""
		imgui.OpenPopupStr(idsPopup)
	}
	imgui.SetNextWindowSizeV(imgui.NewVec2(imutils.S(760), 0), imgui.CondAppearing)
	if !imgui.BeginPopup(idsPopup) {
		return
	}
	defer imgui.EndPopup()
	it := st.item
	if it == nil {
		return
	}
	imgui.TextUnformatted(it.Name)
	imgui.SameLine()
	imgui.PushStyleColorVec4(imgui.ColText, statGray)
	imgui.TextUnformatted(strings.TrimSpace(it.Group+" / "+it.Sub) + "  ·  " + st.build)
	imgui.PopStyleColor()
	ids, fromKey := itemIDs(it)
	if fromKey {
		imgui.PushStyleColorVec4(imgui.ColText, statGray)
		imgui.TextWrapped("This build's bundled stats were made before ids were collected; only the id in the item's key is known. A newer build (or one read with your key) lists them all.")
		imgui.PopStyleColor()
	}
	if len(ids) == 0 {
		imgui.TextUnformatted("No ids known for this item.")
		return
	}
	if imgui.Button(fnt.I.ContentCopy + " Copy all") {
		var b strings.Builder
		fmt.Fprintf(&b, "%s\t%s\n", it.Name, st.build)
		for _, p := range ids {
			fmt.Fprintf(&b, "%s\t%s\t%s\n", p.Label, p.Value, p.Comment)
		}
		imgui.SetClipboardText(b.String())
		st.copied = "all"
	}
	imgui.SameLine()
	imgui.PushStyleColorVec4(imgui.ColText, statGray)
	if st.copied != "" {
		imgui.TextUnformatted("Copied " + st.copied)
	} else {
		imgui.TextUnformatted("Click a value to copy it; right-click a row for more.")
	}
	imgui.PopStyleColor()
	flags := imgui.TableFlagsRowBg | imgui.TableFlagsBordersInnerV | imgui.TableFlagsResizable | imgui.TableFlagsScrollY
	h := imutils.S(22) * float32(min(len(ids)+1, 24))
	if imgui.BeginTableV("##ids", 3, flags, imgui.NewVec2(0, h), 0) {
		imgui.TableSetupScrollFreeze(0, 1)
		imgui.TableSetupColumnV("What", imgui.TableColumnFlagsWidthStretch, 0.25, 0)
		imgui.TableSetupColumnV("Value", imgui.TableColumnFlagsWidthStretch, 0.3, 0)
		imgui.TableSetupColumnV("Name / text", imgui.TableColumnFlagsWidthStretch, 0.45, 0)
		imgui.TableHeadersRow()
		for i := range ids {
			p := &ids[i]
			kind := gamestats.IDKind(p)
			imgui.TableNextRow()
			imgui.TableNextColumn()
			imgui.TextUnformatted(p.Label)
			if imgui.BeginItemTooltip() {
				imgui.TextUnformatted(idKindText(kind))
				imgui.PushStyleColorVec4(imgui.ColText, statGray)
				imgui.TextUnformatted(p.Key)
				imgui.PopStyleColor()
				imgui.EndTooltip()
			}
			imgui.TableNextColumn()
			if imgui.SelectableBoolV(p.Value+"##idv"+strconv.Itoa(i), false, 0, imgui.NewVec2(0, 0)) {
				imgui.SetClipboardText(p.Value)
				st.copied = p.Value
			}
			name := p.Comment
			if kind == gamestats.IDHash && name == "" && src != nil && src.Hash64 != nil {
				if v, ok := gamestats.HashValue(p); ok {
					name = src.Hash64(v)
				}
			}
			if imgui.BeginPopupContextItemV("##idctx"+strconv.Itoa(i), imgui.PopupFlagsMouseButtonRight) {
				w.drawIDMenu(src, p, kind, name)
				imgui.EndPopup()
			}
			imgui.TableNextColumn()
			if r := []rune(name); len(r) > 80 { // long texts (fluff): one line, all of it on hover
				imgui.TextUnformatted(string(r[:80]) + "...")
				imutils.SetItemTooltip(name)
			} else {
				imutils.TextWrapped(name)
			}
			if kind == gamestats.IDHash && src != nil && src.ShowFile != nil && src.FileTypes != nil {
				if v, ok := gamestats.HashValue(p); ok {
					if types := src.FileTypes(v); len(types) > 0 {
						for _, t := range types {
							imgui.SameLine()
							if imgui.SmallButton(fnt.I.FolderOpen + " " + t + "##show" + strconv.Itoa(i) + t) {
								src.ShowFile(v, t)
							}
							imutils.SetItemTooltip("Pick this ." + t + " file in the file list")
						}
					}
				}
			}
		}
		imgui.EndTable()
	}
}

func (w *Window) drawIDMenu(src *Source, p *gamestats.Prop, kind, name string) {
	st := &w.ids
	copyText := func(label, v string) {
		if imgui.MenuItemBool(label) {
			imgui.SetClipboardText(v)
			st.copied = v
		}
	}
	copyText("Copy value", p.Value)
	if name != "" {
		copyText("Copy name / text", name)
	}
	if v, ok := gamestats.HashValue(p); ok && kind != gamestats.IDName {
		switch kind {
		case gamestats.IDHash:
			copyText("Copy as decimal", strconv.FormatUint(v, 10))
			copyText("Copy as hex without 0x", fmt.Sprintf("%016x", v))
		case gamestats.IDThin:
			copyText("Copy as decimal", strconv.FormatUint(v, 10))
		default:
			copyText("Copy as hex", fmt.Sprintf("0x%08x", v))
		}
	}
	copyText("Copy row", p.Label+"\t"+p.Value+"\t"+name)
}

func idKindText(kind string) string {
	switch kind {
	case gamestats.IDHash:
		return "64-bit resource hash: the name of a file in the game archives"
	case gamestats.IDThin:
		return "32-bit thin hash (a string id: node, animation, string or text key)"
	case gamestats.IDText:
		return "Localization id (the game's text for it is shown)"
	case gamestats.IDNumber:
		return "Id number used by the game's tables"
	case gamestats.IDName:
		return "Name or value as the table holds it"
	}
	return ""
}
