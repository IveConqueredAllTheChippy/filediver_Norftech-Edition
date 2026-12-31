// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package main

// Kit Assembler window (was "Armor Set"): starting from any part (the unit open in Preview,
// or a search), lists the assemblies it belongs to and assembles them in Preview.
//   - Armour kits: the whole set a piece belongs to (armor + helmet, both body types, every
//     piece), its name, description, rarity and passive; selects its files for export.
//   - Mounted parts: entities that carry other entities on named nodes (vehicles and their
//     guns, combat walker arms, the GATER turret, ...), see kit_assemblies.go.

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/AllenDang/cimgui-go/imgui"
	fnt "github.com/xypwn/filediver/cmd/filediver-gui/fonts"
	"github.com/xypwn/filediver/cmd/filediver-gui/imutils"
	"github.com/xypwn/filediver/cmd/filediver-gui/widgets"
	"github.com/xypwn/filediver/cmd/filediver-gui/widgets/previews"
	datalib "github.com/xypwn/filediver/datalibrary"
	"github.com/xypwn/filediver/stingray"
)

var kitAssemblerWindowName = fnt.I.Handyman + " Kit Assembler"

type armorPiece struct {
	unit stingray.Hash
	data datalib.UnitData
	kit  stingray.Hash // kit archive
}

type armorKitGroup struct { // one assembly: a kit and its partners (datalib.KitPartners)
	setID uint32
	kit   datalib.ArmorSet   // the kit the group was made from; Assemble starts from it
	kits  []datalib.ArmorSet // armor, helmet (cape): at most one of each
	name  string
}

type kitAssemblerWindow struct {
	built     bool
	builtFor  *GameData                         // indexes are rebuilt when another build is opened
	byPiece   map[stingray.Hash][]stingray.Hash // piece unit -> kit archives using it
	useCount  map[stingray.Hash]int             // piece unit -> number of kits using it
	kitByName []datalib.ArmorSet                // sorted for search

	followPreview bool
	query         string
	queryLower    string
	matches       []armorKitGroup // sets matching the current piece / query
	matchFrom     string
	selectedSet   int // index into matches
	replaceExport bool
	hideCape      bool                   // FORK.md 97: "Show cape" off
	capeKit       stingray.Hash          // FORK.md 98: archive of the cape kit picked for the cape's colours (zero: the set's own)
	capeKits      []datalib.ArmorSet     // FORK.md 98: cape kits of the build, by name
	hd1Perks      map[stingray.Hash]bool // FORK.md 128: perks shown on Helldivers 1 kits
	skinTone      int                    // FORK.md 138: skin tone picked for bare skin, 0 = the default
	skinUnits     map[stingray.Hash]bool // FORK.md 138: whether a piece shows bare skin (read once per build)
	mix           kitMix                 // FORK.md 99: Mix and match tab
	status        string
	lastActive    stingray.FileID

	// mounted-part assemblies
	mounted     mountAssemblies
	asmMatches  []int // indices into mounted.list
	asmSelected int
	asmStatus   string
	asmEdit     asmEdit // choices for the selected assembly
	selectTab   int     // 1: armour, 2: mounted parts (select once)

	// another archived build to read mounted parts and single units from (kit_assembler_builds.go)
	srcLabel     string // "" = the browsed build
	src          *asmSource
	unitHits     []stingray.Hash // single units matching the search
	unitHitsMore int

	searchPending bool // search w.query once the indexes are built (Model Grid tile click)
	// sharedSets (Model Grid kit tile click): a kit id search also lists every set that
	// shares a piece with the kit, so the set dropdown shows as for a shared piece
	sharedSets bool
}

func (w *kitAssemblerWindow) setAsmMatches(idx []int) {
	slices.Sort(idx)
	w.asmMatches = slices.Compact(idx)
	w.asmSelected = 0
	w.asmStatus = ""
}

// pickTab selects the tab that has results (armour first).
func (w *kitAssemblerWindow) pickTab() {
	switch {
	case len(w.matches) > 0:
		w.selectTab = 1
	case len(w.asmMatches) > 0:
		w.selectTab = 2
	}
}

func (w *kitAssemblerWindow) build(gd *GameData) {
	w.byPiece = map[stingray.Hash][]stingray.Hash{}
	w.useCount = map[stingray.Hash]int{}
	w.kitByName = w.kitByName[:0]
	for archive, set := range gd.ArmorSets {
		for unit := range set.UnitMetadata {
			w.byPiece[unit] = append(w.byPiece[unit], archive)
			w.useCount[unit]++
		}
		w.kitByName = append(w.kitByName, set)
	}
	slices.SortFunc(w.kitByName, func(a, b datalib.ArmorSet) int {
		if c := strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)); c != 0 {
			return c
		}
		return a.Archive.Cmp(b.Archive)
	})
	w.capeKits = w.capeKits[:0] // FORK.md 98
	for _, set := range w.kitByName {
		if set.Type == datalib.KitCape {
			w.capeKits = append(w.capeKits, set)
		}
	}
	w.built = true
	w.followPreview = true
	w.replaceExport = true
}

// group collects the kits assembled with this kit: the kits sharing its set id, or in a
// family set id (B-01 Tactical's starter set holds 38 kits) the kits of its own colourway
// (datalib.KitPartners; FORK.md 82). Cape kits (set id 0) stand alone.
func (w *kitAssemblerWindow) group(gd *GameData, kit datalib.ArmorSet) armorKitGroup {
	g := armorKitGroup{setID: kit.SetId, kit: kit, kits: datalib.KitPartners(gd.ArmorSets, kit)}
	g.name = g.kits[0].Name
	for _, k := range g.kits {
		if len(k.Name) > len(g.name) {
			g.name = k.Name
		}
	}
	return g
}

func (w *kitAssemblerWindow) setMatches(gd *GameData, archives []stingray.Hash, from string) {
	seen := map[string]bool{}
	w.matches = w.matches[:0]
	for _, a := range archives {
		kit, ok := gd.ArmorSets[a]
		if !ok {
			continue
		}
		key := datalib.KitGroupKey(gd.ArmorSets, kit) // one entry per assembly
		if seen[key] {
			continue
		}
		seen[key] = true
		w.matches = append(w.matches, w.group(gd, kit))
	}
	slices.SortFunc(w.matches, func(a, b armorKitGroup) int { return strings.Compare(a.name, b.name) })
	w.matchFrom = from
	w.selectedSet = 0
}

// search matches a name fragment, a kit/set id, a piece/kit-archive hash, or a unit path.
func (w *kitAssemblerWindow) search(gd *GameData) {
	q := strings.TrimSpace(w.query)
	w.queryLower = strings.ToLower(q)
	if q == "" {
		w.matches = w.matches[:0]
		w.matchFrom = ""
		w.setAsmMatches(nil)
		w.unitHits = nil
		return
	}
	var archives []stingray.Hash
	if h, err := stingray.ParseHash(strings.TrimPrefix(strings.ToLower(q), "0x")); err == nil && len(strings.TrimPrefix(strings.ToLower(q), "0x")) == 16 {
		if _, ok := gd.ArmorSets[h]; ok {
			archives = append(archives, h)
		}
		archives = append(archives, w.byPiece[h]...)
	} else if n, err := strconv.ParseUint(q, 10, 32); err == nil {
		var keep stingray.Hash // the clicked kit, to select its assembly in the dropdown
		for a, kit := range gd.ArmorSets {
			if uint64(kit.Id.Value) == n || uint64(kit.SetId) == n {
				archives = append(archives, a)
				if uint64(kit.Id.Value) == n {
					keep = a
				}
			}
		}
		if w.sharedSets {
			w.sharedSets = false
			own := len(archives)
			for _, a := range archives[:own] {
				for unit := range gd.ArmorSets[a].UnitMetadata {
					archives = append(archives, w.byPiece[unit]...)
				}
			}
			w.setMatches(gd, archives, "kit "+q+" and the sets sharing its pieces")
			for i, g := range w.matches {
				if slices.ContainsFunc(g.kits, func(k datalib.ArmorSet) bool { return k.Archive == keep }) {
					w.selectedSet = i
				}
			}
			w.setAsmMatches(w.mounted.search(gd, q))
			w.searchUnits(gd, q)
			w.pickTab()
			return
		}
	} else if strings.Contains(q, "/") {
		archives = append(archives, w.byPiece[stingray.Sum(q)]...)
	} else {
		for _, kit := range w.kitByName {
			if strings.Contains(strings.ToLower(kit.Name), w.queryLower) || strings.Contains(strings.ToLower(kit.Description), w.queryLower) {
				archives = append(archives, kit.Archive)
			}
		}
	}
	w.setMatches(gd, archives, "search")
	w.setAsmMatches(w.mounted.search(gd, q))
	w.searchUnits(gd, q)
	switch {
	case w.otherBuild(): // the armour tab shows the browsed build's kits
		w.selectTab = 2
	case len(w.matches) == 0 && len(w.unitHits) > 0:
		w.selectTab = 2
	default:
		w.pickTab()
	}
}

func (w *kitAssemblerWindow) pieces(g armorKitGroup) []armorPiece {
	out := make([]armorPiece, 0)
	for _, kit := range g.kits {
		for unit, data := range kit.UnitMetadata {
			out = append(out, armorPiece{unit: unit, data: data, kit: kit.Archive})
		}
	}
	slices.SortFunc(out, func(a, b armorPiece) int {
		if a.data.BodyType != b.data.BodyType {
			return int(a.data.BodyType) - int(b.data.BodyType)
		}
		if a.data.Slot != b.data.Slot {
			return int(a.data.Slot) - int(b.data.Slot)
		}
		if a.data.Type != b.data.Type {
			return int(a.data.Type) - int(b.data.Type)
		}
		return a.unit.Cmp(b.unit)
	})
	return out
}

// setFiles lists every game file a set is made of: the piece units plus the LUT/decal textures
// the table names for them. Materials and textures of the units are pulled in by the unit
// exporter itself.
func (w *kitAssemblerWindow) setFiles(gd *GameData, g armorKitGroup) (files []stingray.FileID, missing int) {
	texType := stingray.Sum("texture")
	seen := map[stingray.FileID]bool{}
	add := func(name stingray.Hash, typ stingray.Hash) {
		if name.Value == 0 {
			return
		}
		id := stingray.NewFileID(name, typ)
		if seen[id] {
			return
		}
		seen[id] = true
		if _, ok := gd.DataDir.Files[id]; !ok {
			missing++
			return
		}
		files = append(files, id)
	}
	for _, p := range w.pieces(g) {
		add(p.unit, unitTypeHash)
		for _, t := range []stingray.Hash{p.data.MaterialLut, p.data.PatternLut, p.data.CapeLut, p.data.CapeGradient, p.data.CapeNac, p.data.DecalScalarFields, p.data.BaseData, p.data.DecalSheet} {
			add(t, texType)
		}
		for _, c := range p.data.CamoflagePieces {
			add(c.MaterialLut, texType)
		}
	}
	return
}

func (a *guiApp) drawKitAssemblerWindow() {
	if !a.isKitAssemblerOpen {
		return
	}
	defer imgui.End()
	if !imgui.BeginV(kitAssemblerWindowName, &a.isKitAssemblerOpen, 0) {
		return
	}
	if a.gameData == nil || a.preview == nil {
		imgui.TextUnformatted("Loading game data...")
		return
	}
	gd := a.gameData
	w := &a.kitAssembler
	if w.builtFor != gd {
		w.builtFor = gd
		w.skinUnits = map[stingray.Hash]bool{}
		w.built, w.mounted.built = false, false
		w.srcLabel, w.src, w.unitHits = "", nil, nil
	}
	if !w.built {
		w.build(gd)
	}
	srcReady := a.drawAsmSourcePicker(gd, w)
	if srcReady && !w.mounted.built {
		w.buildMounted(gd)
		if strings.TrimSpace(w.query) != "" && !w.followPreview {
			w.setAsmMatches(w.mounted.search(gd, w.query))
			w.searchUnits(gd, w.query)
		}
	}
	if !srcReady {
		return
	}
	if w.searchPending {
		w.searchPending = false
		w.search(gd)
	}

	// ---- input: the piece in Preview, or a search
	imutils.Textf("%v kits, from %v", len(gd.ArmorSets), gd.ArmorSetsSource)
	if !a.isHD1() && imgui.IsItemHovered() {
		imgui.SetTooltip("Release builds ship their tables in plain form and are read directly.\nLater builds seal them: filediver carries the kit data of the sealed builds it knows (2024-03 .. 2026-12-08).\nFor a newer build, set FILEDIVER_HD2_KEYFILE to a key file of your own (.hd2key) before starting filediver;\notherwise the live table embedded in filediver is used, plus kits put together from their packages.")
	}
	imgui.Checkbox("Follow Preview", &w.followPreview)
	imgui.SetItemTooltip("Look up whatever unit is open in Preview (click a part in the Browser or the Model Grid)")
	imgui.SameLine()
	imgui.SetNextItemWidth(-imgui.CalcTextSize("Search").X - 2*imgui.CurrentStyle().FramePadding().X)
	if imgui.InputTextWithHint("##armorsearch", "name, kit/set id, entity or unit path, piece/archive/unit hash", &w.query, imgui.InputTextFlagsEnterReturnsTrue, nil) {
		w.followPreview = false
		w.search(gd)
	}
	imgui.SameLine()
	if imgui.Button("Search") {
		w.followPreview = false
		w.search(gd)
	}
	active := a.preview.ActiveID()
	if w.followPreview && active != w.lastActive {
		w.lastActive = active
		if active.Type == unitTypeHash {
			w.unitHits = nil
			w.setMatches(gd, w.byPiece[active.Name], "piece "+gd.LookupHash(active.Name))
			w.setAsmMatches(slices.Clone(w.mounted.byUnit[active.Name]))
			w.pickTab()
		} else if active.Type == previews.ArmorSetTypeHash || active.Type == previews.AssemblyTypeHash {
			// our own assembly: keep what is shown
		} else {
			w.matches = w.matches[:0]
			w.matchFrom = ""
			w.setAsmMatches(nil)
		}
	}

	if !imgui.BeginTabBar("##kittabs") {
		return
	}
	tabFlags := func(n int) imgui.TabItemFlags {
		if w.selectTab == n {
			return imgui.TabItemFlagsSetSelected
		}
		return 0
	}
	armourOpen := imgui.BeginTabItemV(fmt.Sprintf("Armour kits (%v)###armourtab", len(w.matches)), nil, tabFlags(1))
	if armourOpen {
		a.drawArmourKitsTab(gd, w, active)
		imgui.EndTabItem()
	}
	mountedOpen := imgui.BeginTabItemV(fmt.Sprintf("Mounted parts and units (%v)###mountedtab", len(w.asmMatches)+len(w.unitHits)), nil, tabFlags(2))
	if mountedOpen {
		a.drawMountedTab(gd, w, active)
		imgui.EndTabItem()
	}
	if imgui.BeginTabItemV("Mix and match###mixtab", nil, tabFlags(3)) { // FORK.md 99
		a.drawMixTab(gd, w)
		imgui.EndTabItem()
	}
	w.selectTab = 0
	imgui.EndTabBar()
}

func (a *guiApp) drawArmourKitsTab(gd *GameData, w *kitAssemblerWindow, active stingray.FileID) {

	if len(w.matches) == 0 {
		imgui.PushTextWrapPos()
		switch {
		case w.matchFrom != "":
			imutils.Textf("%v: not part of any armor kit in this game build's table.", w.matchFrom)
			if active.Type == unitTypeHash {
				imgui.TextUnformatted("Archives holding this unit (its siblings are the other units in them):")
				for _, fi := range gd.DataDir.Files[active] {
					imutils.Textf("  %v (%v files)", gd.LookupHash(fi.ArchiveID), len(gd.DataDir.Archives[fi.ArchiveID]))
				}
			}
		case w.followPreview:
			imgui.TextUnformatted("Open an armor piece in Preview (Browser search e.g. \"armor\", or the Model Grid), or search above.")
		default:
			imgui.TextUnformatted("Type a set name (e.g. ravager), a kit or set id, a piece hash, or a unit path, then Enter.")
		}
		imgui.PopTextWrapPos()
		return
	}

	// ---- which set (a shared mesh belongs to several)
	if len(w.matches) > 1 {
		if strings.HasPrefix(w.matchFrom, "kit ") {
			imutils.Textf("%v sets: the kit you clicked and the sets sharing a piece with it:", len(w.matches))
		} else {
			imutils.Textf("%v sets use this (shared mesh; the unique pieces below tell sets apart):", len(w.matches))
		}
		names := make([]string, len(w.matches))
		count := map[string]int{}
		for i, g := range w.matches {
			names[i] = fmt.Sprintf("%v  (set %v)", g.name, g.setID)
			count[names[i]]++
		}
		for i, g := range w.matches {
			if count[names[i]] > 1 { // colourways of a family set: tell them apart by kit id
				names[i] = fmt.Sprintf("%v  (set %v, kit %v)", g.name, g.setID, g.kit.Id.Value)
			}
		}
		if w.selectedSet >= len(names) {
			w.selectedSet = 0
		}
		imgui.SetNextItemWidth(-1)
		if imgui.BeginCombo("##setpick", names[w.selectedSet]) {
			for i, n := range names {
				if imgui.SelectableBool(n) {
					w.selectedSet = i
				}
			}
			imgui.EndCombo()
		}
	}
	g := w.matches[w.selectedSet]

	// ---- header: kits of the set
	imgui.Separator()
	for _, kit := range g.kits {
		imgui.PushIDStr(kit.Archive.String())
		imutils.Textf("%v %v", kit.Type.String(), kit.Name)
		imgui.SameLine()
		if a.isHD1() { // fork (FORK.md 128): no rarities and kit archives
			imutils.TextDisabled(fmt.Sprintf("kit %v", kit.Id.Value))
			imgui.PopID()
			continue
		}
		imutils.TextDisabled(fmt.Sprintf("kit %v  rarity %v", kit.Id.Value, kit.Rarity.String()))
		if kit.Passive != nil && kit.Passive.Name != "" {
			imgui.SameLine()
			imutils.TextDisabled(" passive " + kit.Passive.Name)
			if imgui.IsItemHovered() {
				imutils.SetTooltip(strings.Join(kit.Passive.ResolveDescription(), "\n"))
			}
		}
		imgui.SameLine()
		imgui.TextDisabled(" archive ")
		imgui.SameLine()
		imutils.CopyableTextfV(imutils.CopyableTextOptions{
			TooltipCopied: fnt.I.Check + " Copied", TooltipHovered: fnt.I.ContentCopy + " Click to copy the archive hash",
			ClipboardText: kit.Archive.String()}, "%v", kit.Archive.String())
		imgui.PopID()
	}
	if g.kits[0].Description != "" {
		imgui.PushTextWrapPos()
		imutils.TextDisabled(g.kits[0].Description)
		imgui.PopTextWrapPos()
	}

	// ---- actions
	if imgui.Button(fnt.I.Preview + " Assemble in Preview") {
		kit := g.kit
		if a.preview.ShowArmorSet(kit.Id.Value, kit.Archive) {
			w.lastActive = a.preview.ActiveID()
			w.status = "Assembled " + g.name + " in Preview (Object Hierarchy shows the Any / Stocky / Slim groups)"
		} else {
			w.status = "Could not assemble this set"
		}
	}
	imgui.SetItemTooltip("Load every piece of the set (armor + helmet, all body types) in Preview with the set's own colours")
	imgui.SameLine()
	a.drawCapeToggle(w)
	imgui.SameLine()
	if imgui.Button("Mix from this set") { // FORK.md 99
		w.mix.fromGroup(g)
		w.selectTab = 3
	}
	imgui.SetItemTooltip("Take this set's armour and helmet into the Mix and match tab, to swap pieces from other sets")
	a.drawCapePicker(gd, w) // fills the line: the export button goes on the next one
	a.drawSkinTonePicker(w, g.kits)
	if imgui.Button(fnt.I.FileExport + " Select set files for export") {
		if a.isHD1() {
			g = w.hd1ExportGroup(gd, g) // FORK.md 128
		}
		files, missing := w.setFiles(gd, g)
		files = append(files, w.capeFiles(gd, files)...) // FORK.md 98
		if w.replaceExport {
			clear(a.filesSelectedForExport)
		}
		for _, id := range files {
			a.filesSelectedForExport[id] = struct{}{}
		}
		w.status = fmt.Sprintf("%v files selected for export", len(files))
		if missing > 0 {
			w.status += fmt.Sprintf(" (%v named in the table are not in this game build)", missing)
		}
		w.status += ". Use the Export window to write them."
	}
	imgui.SetItemTooltip("Tick the set's units and LUT/decal textures in the Browser's export selection. Units bring their materials and textures along when exported.")
	imgui.SameLine()
	imgui.Checkbox("replace current selection", &w.replaceExport)
	if w.status != "" {
		imgui.PushTextWrapPos()
		imgui.TextUnformatted(w.status)
		imgui.PopTextWrapPos()
	}

	// ---- pieces
	imgui.Separator()
	pcs := w.pieces(g)
	imutils.Textf("%v pieces", len(pcs))
	flags := imgui.TableFlagsBorders | imgui.TableFlagsRowBg | imgui.TableFlagsScrollY | imgui.TableFlagsSizingStretchProp | imgui.TableFlagsResizable
	if imgui.BeginTableV("##pieces", 6, flags, imgui.NewVec2(0, 0), 0) {
		imgui.TableSetupScrollFreeze(0, 1)
		imgui.TableSetupColumn("Body")
		imgui.TableSetupColumn("Slot")
		imgui.TableSetupColumn("Kind")
		imgui.TableSetupColumn("Weight")
		imgui.TableSetupColumn("Unit")
		imgui.TableSetupColumn("Used by")
		imgui.TableHeadersRow()
		for i, p := range pcs {
			imgui.PushIDInt(int32(i))
			imgui.TableNextRow()
			imgui.TableNextColumn()
			imgui.TextUnformatted(p.data.BodyType.String())
			imgui.TableNextColumn()
			imgui.TextUnformatted(p.data.Slot.String())
			imgui.TableNextColumn()
			imgui.TextUnformatted(p.data.Type.String())
			imgui.TableNextColumn()
			if a.isHD1() {
				imgui.TextDisabled("-")
			} else {
				imgui.TextUnformatted(p.data.Weight.String())
			}
			imgui.TableNextColumn()
			id := stingray.NewFileID(p.unit, unitTypeHash)
			if _, ok := gd.DataDir.Files[id]; ok {
				widgets.GamefileLinkTextF(id, "%v", gd.LookupHash(p.unit))
			} else {
				imutils.TextDisabled(gd.LookupHash(p.unit) + " (not in this build)")
			}
			imgui.TableNextColumn()
			if n := w.useCount[p.unit]; n <= 1 {
				imgui.TextUnformatted("unique")
			} else {
				imutils.Textf("%v kits", n)
				if imgui.IsItemHovered() {
					var tt strings.Builder
					for _, arc := range w.byPiece[p.unit] {
						k := gd.ArmorSets[arc]
						fmt.Fprintf(&tt, "%v %v\n", k.Type.String(), k.Name)
					}
					imutils.SetTooltip(strings.TrimSpace(tt.String()))
				}
			}
			imgui.PopID()
		}
		imgui.EndTable()
	}
}
