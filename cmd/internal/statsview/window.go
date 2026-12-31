// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package statsview

// Game Stats window: the game's settings tables shown as a catalogue of
// stratagems, weapons, throwables and backpacks with their stats, for any
// build. Past builds come from the stats history bundled with filediver (plain
// text, no key and no build archive needed); a build newer than the bundle is
// read from the opened game data with the user's table key. A build slider and
// a compare build show what changed between patches, and each stat's history
// across every bundled build.

import (
	"errors"
	"fmt"
	"image"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/AllenDang/cimgui-go/imgui"
	"github.com/adrg/xdg"
	"github.com/ncruces/zenity"
	fnt "github.com/xypwn/filediver/cmd/filediver-gui/fonts"
	"github.com/xypwn/filediver/cmd/filediver-gui/imutils"
	"github.com/xypwn/filediver/dltables"
	"github.com/xypwn/filediver/gamestats"
	"github.com/xypwn/filediver/hashes"
	"github.com/xypwn/filediver/tablekey"
)

var WindowName = fnt.I.QueryStats + " Game Stats"

// What the window lists, compared with the compare build.
const (
	changesOnly     = iota // changed items, only their changed stats (all stats of new items)
	changesAndStats        // changed items, all their stats
	changesStats           // every item and stat
)

const (
	cmpPrevious = iota
	cmpNone
	cmpPicked
)

var (
	statChanged = imgui.NewVec4(0.95, 0.75, 0.25, 1)
	statAdded   = imgui.NewVec4(0.40, 0.85, 0.45, 1)
	statRemoved = imgui.NewVec4(0.95, 0.40, 0.40, 1)
	statGray    = imgui.NewVec4(0.6, 0.6, 0.6, 1)
)

// Source is a build opened from game data (a game folder, or a build of a version
// archive) that the window can read with the user's table key when the bundled
// history does not have it.
type Source struct {
	ID    any    // changes when other game data is opened (compared with ==)
	Label string // archive build label, or "game folder"
	Date  string // a game folder's own build date (YYYY-MM-DD), or ""
	FS    fs.FS  // the data folder
	// Name lookups: 64-bit resource hashes, 32-bit thin hashes, localization ids.
	Hash64 func(uint64) string
	Hash32 func(uint32) string
	Text   func(uint32) string
	// Optional: reads a picture (texture or material name hash) at most size pixels large, nil
	// if there is none. Called on other goroutines.
	Picture func(name uint64, size int) *image.NRGBA
	// Optional, for a host with a file list: the types of the opened data's files with a
	// name hash, and picking one of them there ("Ids and hashes" popup).
	FileTypes func(uint64) []string
	ShowFile  func(name uint64, typ string)
}

// Prefs are the preferences the window reads and changes; the host keeps them.
// Nil pointers are allowed (the setting is then only kept for this run).
type Prefs struct {
	TableKeyFile   *string // only the path of the user's key file, never the key
	PatchNotesHTML *bool
	PatchNotesDir  *string
	DefaultDir     string       // first folder for patch notes when PatchNotesDir is empty
	Save           func() error // may be nil
}

func (p *Prefs) init() {
	if p.TableKeyFile == nil {
		p.TableKeyFile = new(string)
	}
	if p.PatchNotesHTML == nil {
		p.PatchNotesHTML = new(bool)
	}
	if p.PatchNotesDir == nil {
		p.PatchNotesDir = new(string)
	}
}

func (p *Prefs) save() error {
	if p.Save == nil {
		return nil
	}
	return p.Save()
}

// Window is the Game Stats view. The host draws it inside its own window with Draw.
type Window struct {
	// Prefs is set by the host before the first Draw.
	Prefs Prefs
	// FollowLabel names the "follow" checkbox (what the opened build follows).
	FollowLabel, FollowTip string

	mu       sync.Mutex
	started  bool
	hist     *gamestats.History
	histErr  error
	live     *gamestats.Catalogue // the opened build, read with the key (not in the bundle)
	liveErr  error
	keyMsg   string // result of choosing a table key file
	liveBusy bool
	liveFor  any // Source.ID the live entry was read for

	sel         int // build index: 0..len(hist.Builds)-1, len = live
	cmpMode     int32
	cmpPick     int32
	cmpPickSet  bool // cmpPick was given its default (launch)
	follow      bool
	changes     int32 // changesStats, changesAndStats or changesOnly
	expandOnce  bool  // open the item tree's nodes on the next frame (filter changed)
	lastFilter  string
	showUnnamed bool
	query       string
	selItem     string

	cats     map[int]*gamestats.Catalogue // by build index, unnamed stats dropped unless showUnnamed
	catsAll  bool                         // showUnnamed the cache was made with
	diff     *gamestats.Diff
	diffKey  [3]int
	followAt string // last followed label

	histProp *gamestats.HistProp // open history popup
	openHist bool

	// builds the user added with their own key (gamestats.SaveCatalogue)
	userAdded  []string
	userErr    error
	saveLabel  string // label to save a game folder's build under
	saveLabelF any
	saveMsg    string

	notes patchNotesState // "Print patch notes" popup
	ids   idsState        // "Ids and hashes" popup

	pics    pictures // item pictures of the opened game data (card.go)
	infos   map[*gamestats.Item]itemInfo
	infoFor any
}

// gameStatsUserDir holds the builds a key owner added to their stats history.
func UserDir() string { return filepath.Join(xdg.DataHome, "filediver", "stats-builds") }

func (w *Window) loadHistory() {
	w.started = true
	w.follow = true
	w.changes = changesStats
	w.sel = -1
	go func() {
		h, err := gamestats.EmbeddedHistory()
		var added []string
		var userErr error
		if err == nil {
			// builds newer than the bundle that the user added with their key
			added, userErr = h.AddCatalogues(UserDir())
		}
		w.mu.Lock()
		w.hist, w.histErr, w.userAdded, w.userErr = h, err, added, userErr
		w.liveFor, w.live, w.liveErr, w.cats, w.diff = nil, nil, nil, nil, nil
		w.mu.Unlock()
	}()
}

// readLive reads the opened build's tables with the user's key, in the background.
func (w *Window) readLive(src *Source, label string) {
	w.liveFor, w.liveBusy, w.live, w.liveErr = src.ID, true, nil, nil
	fsys := src.FS
	text := src.Text
	h64, h32 := src.Hash64, src.Hash32
	if h64 == nil {
		h64 = func(uint64) string { return "" }
	}
	if h32 == nil {
		h32 = func(uint32) string { return "" }
	}
	go func() {
		c, err := func() (*gamestats.Catalogue, error) {
			keys, err := tablekey.FromEnvOptional()
			if err != nil {
				return nil, fmt.Errorf("%w: %w", errStatsKey, err)
			}
			names, err := dltables.EmbeddedNames()
			if err != nil {
				return nil, err
			}
			res := dltables.Resolver{
				Hash64: h64,
				Hash32: h32,
			}
			b, err := dltables.OpenBuild(fsys, keys, names, dltables.TypeNameList(hashes.DLTypeNames), res)
			if err != nil {
				if errors.Is(err, tablekey.ErrSealed) {
					return nil, fmt.Errorf("this build's tables are sealed: choose your table key file (.hd2key) below: %w", tablekey.ErrSealed)
				}
				return nil, err
			}
			c, err := gamestats.Read(b, label, text, h64)
			if err != nil {
				return nil, err
			}
			// Carry the history's names over a layout change in the live build.
			w.mu.Lock()
			h := w.hist
			w.mu.Unlock()
			if h != nil && len(h.Builds) > 0 {
				gamestats.RelinkCatalogue(h.Catalogue(len(h.Builds)-1), c)
			}
			return c, nil
		}()
		w.mu.Lock()
		w.live, w.liveErr, w.liveBusy, w.cats = c, err, false, nil
		w.mu.Unlock()
	}()
}

func (w *Window) numBuilds() int {
	n := len(w.hist.Builds)
	if w.live != nil {
		n++
	}
	return n
}

func (w *Window) label(i int) string {
	if i < len(w.hist.Builds) {
		return w.hist.Builds[i]
	}
	if w.live != nil {
		return w.live.Build + " (read with key)"
	}
	return "?"
}

func (w *Window) catalogue(i int) *gamestats.Catalogue {
	if i < 0 {
		return nil
	}
	if w.cats == nil || w.catsAll != w.showUnnamed {
		w.cats = map[int]*gamestats.Catalogue{}
		w.catsAll = w.showUnnamed
	}
	c, ok := w.cats[i]
	if !ok {
		if len(w.cats) > 8 {
			clear(w.cats)
		}
		if i >= len(w.hist.Builds) {
			c = w.live
		} else {
			c = w.hist.Catalogue(i)
		}
		if !w.showUnnamed {
			c = c.Named()
		}
		w.cats[i] = c
	}
	return c
}

func (w *Window) compareIndex() int {
	switch w.cmpMode {
	case cmpPrevious:
		return w.sel - 1
	case cmpPicked:
		return int(w.cmpPick)
	}
	return -1
}

// Draw draws the window's contents. src is the opened game data (nil: none),
// opened the label of the build the host shows (followed when "follow" is on).
func (w *Window) Draw(src *Source, opened string) {
	w.Prefs.init()
	if !w.started {
		w.loadHistory()
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.histErr != nil {
		imutils.Textf("Could not read the bundled stats history: %v", w.histErr)
		return
	}
	if w.hist == nil {
		imgui.TextUnformatted("Loading the bundled stats history...")
		return
	}

	w.pics.update(src)

	// The opened game data: browsed build, or a live game folder (not in the bundle).
	if src != nil && w.liveFor != src.ID && !w.liveBusy {
		if w.hist.Index(src.Label) < 0 && !w.folderSaved(src) {
			w.readLive(src, src.Label)
		} else {
			w.liveFor, w.live, w.liveErr = src.ID, nil, nil
		}
	}
	if w.sel < 0 || w.sel >= w.numBuilds() {
		w.sel = len(w.hist.Builds) - 1
		if w.live != nil {
			w.sel = len(w.hist.Builds)
		}
	}
	if w.follow && opened != "" && opened != w.followAt {
		w.followAt = opened
		if i := w.hist.Index(opened); i >= 0 {
			w.sel = i
		} else if w.live != nil && w.live.Build == opened {
			w.sel = len(w.hist.Builds)
		}
	}

	// Build slider and compare.
	n := int32(w.numBuilds())
	sel := int32(w.sel)
	imgui.SetNextItemWidth(-imutils.S(240))
	if imgui.SliderIntV("##statsbuild", &sel, 0, n-1, w.label(int(sel)), 0) {
		w.sel = int(sel)
		w.follow = false
	}
	if w.FollowLabel != "" {
		imgui.SameLine()
		if imgui.Checkbox(w.FollowLabel, &w.follow) {
			w.followAt = ""
		}
		if w.FollowTip != "" {
			imutils.SetItemTooltip(w.FollowTip)
		}
	}

	imgui.TextUnformatted("Compare with:")
	imgui.SameLine()
	imgui.RadioButtonIntPtr("previous build", &w.cmpMode, cmpPrevious)
	imgui.SameLine()
	imgui.RadioButtonIntPtr("none", &w.cmpMode, cmpNone)
	imgui.SameLine()
	imgui.RadioButtonIntPtr("build:", &w.cmpMode, cmpPicked)
	imgui.SameLine()
	imgui.SetNextItemWidth(180)
	if !w.cmpPickSet || w.cmpPick < 0 || w.cmpPick >= n {
		w.cmpPickSet = true
		w.cmpPick = 0
		// the first released build (launch), not the pre-release build before it
		for i := range int(n) {
			if !strings.Contains(w.label(i), "pre-release") {
				w.cmpPick = int32(i)
				break
			}
		}
	}
	if imgui.BeginCombo("##cmppick", w.label(int(w.cmpPick))) {
		for i := range int(n) {
			if imgui.SelectableBoolV(w.label(i), int(w.cmpPick) == i, 0, imgui.NewVec2(0, 0)) {
				w.cmpPick = int32(i)
				w.cmpMode = cmpPicked
			}
		}
		imgui.EndCombo()
	}

	imgui.TextUnformatted("Changes:")
	imgui.SameLine()
	imgui.RadioButtonIntPtr("changes only", &w.changes, changesOnly)
	imgui.SetItemTooltip("Only items that changed, and only their changed stats (new items show all of theirs).")
	imgui.SameLine()
	imgui.RadioButtonIntPtr("changes and stats", &w.changes, changesAndStats)
	imgui.SetItemTooltip("Only items that changed, with all their stats; the changed ones are highlighted.")
	imgui.SameLine()
	imgui.RadioButtonIntPtr("stats only", &w.changes, changesStats)
	imgui.SetItemTooltip("Every item and stat; changes are still highlighted.")
	imgui.SameLine()
	imgui.Checkbox("Unnamed fields", &w.showUnnamed)
	imgui.SetItemTooltip("Also show fields whose names are unknown (shown as \"Field <offset>\").\nTheir keys follow the field's position, so they show up as changed\nwhenever a patch moves fields around.")

	switch {
	case w.liveBusy:
		imgui.TextUnformatted(fnt.I.HourglassEmpty + " Reading the opened build's tables...")
	case w.liveErr != nil:
		imutils.Textf("Opened build is newer than the bundled stats; reading it failed: %v", w.liveErr)
		if errors.Is(w.liveErr, tablekey.ErrSealed) || errors.Is(w.liveErr, errStatsKey) {
			w.drawTableKeyPicker()
		}
	case w.live != nil:
		if w.drawAddLiveBuild(src) {
			return
		}
	}
	if w.userErr != nil {
		imutils.Textf("Some of your added builds could not be read: %v", w.userErr)
	}

	cur := w.catalogue(w.sel)
	ci := w.compareIndex()
	if ci >= w.numBuilds() || ci == w.sel {
		ci = -1
	}
	key := [3]int{w.sel, ci, 0}
	if w.showUnnamed {
		key[2] = 1
	}
	if w.live != nil {
		key[2] += 2 // the live entry can appear after the diff was made
	}
	if w.diff == nil || w.diffKey != key {
		w.diff = gamestats.Compare(cur, w.catalogue(ci))
		w.diffKey = key
	}
	if cur == nil {
		imgui.TextUnformatted("No stats for this build.")
		return
	}

	imgui.SetNextItemWidth(-imutils.S(190))
	imgui.InputTextWithHint("##statsquery", fnt.I.Search+" Filter items or stats", &w.query, 0, nil)
	imgui.SameLine()
	w.drawPatchNotesButton(ci)
	q := strings.ToLower(strings.TrimSpace(w.query))
	if f := fmt.Sprint(q, "\x00", w.changes); f != w.lastFilter {
		w.lastFilter = f
		w.expandOnce = q != "" || w.changes != changesStats
	}

	avail := imgui.ContentRegionAvail()
	if imgui.BeginChildStrV("##statsitems", imgui.NewVec2(avail.X*0.3, 0), imgui.ChildFlagsBorders|imgui.ChildFlagsResizeX, 0) {
		w.drawItemList(src, cur, q)
	}
	imgui.EndChild()
	imgui.SameLine()
	if imgui.BeginChildStrV("##statsprops", imgui.NewVec2(0, 0), imgui.ChildFlagsBorders, 0) {
		w.drawItem(src, cur, ci, q)
	}
	imgui.EndChild()
	w.drawHistoryPopup()
	w.drawIDsPopup(src)
	w.drawPatchNotesPopup(ci)
}

func changeColor(c gamestats.Change) (imgui.Vec4, string, bool) {
	switch c {
	case gamestats.Changed:
		return statChanged, " " + fnt.I.Difference, true
	case gamestats.Added:
		return statAdded, " " + fnt.I.Add, true
	case gamestats.Removed:
		return statRemoved, " " + fnt.I.Remove, true
	}
	return imgui.Vec4{}, "", false
}

func itemMatches(it *gamestats.Item, q string) bool {
	if q == "" {
		return true
	}
	if strings.Contains(strings.ToLower(it.Name), q) || strings.Contains(strings.ToLower(it.Sub), q) {
		return true
	}
	for i := range it.Props {
		if strings.Contains(strings.ToLower(it.Props[i].Label), q) {
			return true
		}
	}
	return idMatches(it, q)
}

// idMatches reports whether one of an item's ids or hashes (or their names) holds q, so a
// hash or id pasted into the filter finds the item.
func idMatches(it *gamestats.Item, q string) bool {
	q = strings.TrimPrefix(q, "0x")
	if len(q) < 3 {
		return false
	}
	pathLike := strings.ContainsAny(q, "/_.")
	ids, _ := itemIDs(it)
	for i := range ids {
		// names only for path-like queries ("hellpod/", "_turret"): plain words would
		// also find every item whose payload or icon path holds them
		if strings.Contains(strings.ToLower(ids[i].Value), q) || (pathLike && strings.Contains(strings.ToLower(ids[i].Comment), q)) {
			return true
		}
	}
	return false
}

// changeOf returns how an item compares with the compare build.
func (w *Window) changeOf(it *gamestats.Item) gamestats.Change { return w.diff.Items[it.Key] }

func (w *Window) drawItemList(src *Source, cur *gamestats.Catalogue, q string) {
	items := make([]*gamestats.Item, 0, len(cur.Items)+len(w.diff.Removed))
	for _, it := range append(slices.Clip(cur.Items), w.diff.Removed...) {
		if w.changes != changesStats && w.changeOf(it) == gamestats.Same {
			continue
		}
		if itemMatches(it, q) || strings.Contains(strings.ToLower(w.info(src, it).name), q) {
			items = append(items, it)
		}
	}
	gamestats.SortItems(items)
	// Groups and sub-groups holding changes get the change colour, so a collapsed one still shows them.
	changed := map[string]bool{}
	for _, it := range items {
		if w.changeOf(it) != gamestats.Same {
			changed[it.Group] = true
			changed[it.Group+"\x1f"+it.Sub] = true
		}
	}
	expand := w.expandOnce
	w.expandOnce = false
	node := func(label, id string, flags imgui.TreeNodeFlags) bool {
		if expand {
			imgui.SetNextItemOpen(true)
		}
		if changed[id] {
			imgui.PushStyleColorVec4(imgui.ColText, statChanged)
			defer imgui.PopStyleColor()
		}
		return imgui.TreeNodeExStrV(label+"##"+id, flags)
	}
	group, sub := "\x00", "\x00"
	groupOpen, subPushed, subShown := false, false, true
	for _, it := range items {
		if it.Group != group {
			if subPushed {
				imgui.TreePop()
			}
			if groupOpen {
				imgui.TreePop()
			}
			group, sub = it.Group, "\x00"
			subPushed, subShown = false, true
			groupOpen = node(it.Group, it.Group, imgui.TreeNodeFlagsDefaultOpen)
		}
		if !groupOpen {
			continue
		}
		if it.Sub != sub {
			if subPushed {
				imgui.TreePop()
			}
			sub = it.Sub
			subPushed, subShown = false, true
			if sub != "" {
				subPushed = node(sub, group+"\x1f"+sub, 0)
				subShown = subPushed
			}
		}
		if !subShown {
			continue
		}
		w.drawListIcon(src, it)
		col, mark, colored := changeColor(w.changeOf(it))
		if colored {
			imgui.PushStyleColorVec4(imgui.ColText, col)
		}
		name := w.info(src, it).name
		if name == "" {
			name = it.Key
		}
		if imgui.SelectableBoolV(name+mark+"##"+it.Key, w.selItem == it.Key, 0, imgui.NewVec2(0, 0)) {
			w.selItem = it.Key
		}
		w.idsContextMenu(it, cur.Build)
		if colored {
			imgui.PopStyleColor()
		}
	}
	if subPushed {
		imgui.TreePop()
	}
	if groupOpen {
		imgui.TreePop()
	}
}

func (w *Window) drawItem(src *Source, cur *gamestats.Catalogue, ci int, q string) {
	var it *gamestats.Item
	for _, x := range cur.Items {
		if x.Key == w.selItem {
			it = x
		}
	}
	removed := false
	if it == nil {
		for _, x := range w.diff.Removed {
			if x.Key == w.selItem {
				it, removed = x, true
			}
		}
	}
	if it == nil {
		imgui.TextUnformatted("Pick an item on the left.")
		imgui.Spacing()
		imgui.TextWrapped("Right-click an item's name for its ids and hashes (and paste a hash or id into the filter to find its item). Stats come from the game's settings tables. Builds up to the newest bundled one are read from the bundled history; a newer opened build is read with your own table key file (chosen here, or FILEDIVER_HD2_KEYFILE). Names marked ? were carried over from an older table layout and may be off.")
		return
	}
	w.drawCard(src, it, func(name string) {
		imgui.TextUnformatted(name)
		w.idsContextMenu(it, cur.Build)
		imgui.SetItemTooltip("Right-click: ids and hashes")
		imgui.SameLine()
		imgui.PushStyleColorVec4(imgui.ColText, statGray)
		imgui.TextUnformatted(strings.TrimSpace(it.Group + " / " + it.Sub))
		imgui.PopStyleColor()
		imgui.SameLine()
		if imgui.SmallButton("# Ids and hashes") {
			w.ids = idsState{item: it, build: cur.Build, open: true}
		}
		imgui.SetItemTooltip("Table, row, id numbers, debug name, text ids and the hashes of the\narchive files this item points at. Also: right-click its name.")
	})
	if removed {
		imgui.TextColored(statRemoved, "Not in this build; values below are from the compared build.")
	} else if w.diff.Items[it.Key] == gamestats.Added && ci >= 0 {
		imgui.TextColored(statAdded, "New since the compared build.")
	}

	comparing := ci >= 0 && !removed
	section := "\x00"
	open := false
	tableOpen := false
	endTable := func() {
		if tableOpen {
			imgui.EndTable()
			tableOpen = false
		}
	}
	props := it.Props
	byID := q != "" && idMatches(it, q) // found by an id: show all its stats
	for i := range props {
		p := &props[i]
		if gamestats.IsID(p) {
			continue // in the "Ids and hashes" popup
		}
		old, changed, isNew := "", false, false
		if comparing {
			old, changed, isNew = w.diff.Old(it.Key, p)
		}
		if w.changes == changesOnly && comparing && !changed && w.changeOf(it) != gamestats.Added {
			continue
		}
		if q != "" && !byID && !strings.Contains(strings.ToLower(p.Label), q) && !strings.Contains(strings.ToLower(it.Name), q) {
			continue
		}
		if p.Section != section {
			endTable()
			section = p.Section
			flags := imgui.TreeNodeFlags(0)
			if section == gamestats.KeyStats || section == "Default attachments" || q != "" || w.changes == changesOnly {
				flags = imgui.TreeNodeFlagsDefaultOpen
			}
			open = imgui.CollapsingHeaderTreeNodeFlagsV(section+"##"+it.Key, flags)
			if open {
				cols := int32(2)
				if comparing {
					cols = 3
				}
				tableOpen = imgui.BeginTableV("##t"+section, cols, imgui.TableFlagsRowBg|imgui.TableFlagsBordersInnerV|imgui.TableFlagsResizable, imgui.NewVec2(0, 0), 0)
				if tableOpen {
					imgui.TableSetupColumnV("Stat", imgui.TableColumnFlagsWidthStretch, 0.5, 0)
					imgui.TableSetupColumnV("Value", imgui.TableColumnFlagsWidthStretch, 0.25, 0)
					if comparing {
						imgui.TableSetupColumnV("Before", imgui.TableColumnFlagsWidthStretch, 0.25, 0)
					}
				}
			}
		}
		if !open || !tableOpen {
			continue
		}
		imgui.TableNextRow()
		if changed {
			c := statChanged
			if isNew {
				c = statAdded
			}
			c.W = 0.18
			imgui.TableSetBgColorV(imgui.TableBgTargetRowBg1, imgui.ColorU32Vec4(c), -1)
		}
		imgui.TableNextColumn()
		lbl := p.Label
		if p.Guessed {
			lbl += " ?"
		}
		if imgui.SelectableBoolV(lbl+"##"+p.Key, false, imgui.SelectableFlagsSpanAllColumns, imgui.NewVec2(0, 0)) {
			if hp := w.hist.Find(it.Key, p.Section, p.Key); hp != nil {
				w.histProp, w.openHist = hp, true
			}
		}
		if imgui.BeginItemTooltip() {
			if p.Comment != "" {
				imgui.TextUnformatted(p.Comment)
			}
			imgui.PushStyleColorVec4(imgui.ColText, statGray)
			imgui.TextUnformatted(p.Key)
			if p.Guessed {
				imgui.TextUnformatted("Name carried over from an older table layout; it may be off.")
			}
			imgui.TextUnformatted("Click for this stat's history across builds.")
			imgui.PopStyleColor()
			imgui.EndTooltip()
		}
		imgui.TableNextColumn()
		imgui.TextUnformatted(statText(p.Value))
		if changed && !isNew {
			if up, verdict, ok := gamestats.Trend(it.Group, p, old); ok {
				icon, col := fnt.I.ArrowDownward, statGray
				if up {
					icon = fnt.I.ArrowUpward
				}
				switch verdict {
				case 1:
					col = statAdded
				case -1:
					col = statRemoved
				}
				imgui.SameLine()
				imutils.TextColored(col, icon)
				if imgui.BeginItemTooltip() {
					switch verdict {
					case 1:
						imgui.TextUnformatted("Better for the player than before")
					case -1:
						imgui.TextUnformatted("Worse for the player than before")
					default:
						imgui.TextUnformatted("Changed; not known whether that is better or worse")
					}
					if _, why := gamestats.PolarityOf(p.Key, p.Label); why != "" {
						imgui.PushStyleColorVec4(imgui.ColText, statGray)
						imgui.TextUnformatted("Why: " + why)
						imgui.PopStyleColor()
					}
					imgui.EndTooltip()
				}
			}
		}
		if comparing {
			imgui.TableNextColumn()
			switch {
			case isNew:
				imgui.TextColored(statAdded, "(new)")
			case changed:
				imgui.TextUnformatted(statText(old))
			}
		}
	}
	endTable()
	if comparing {
		if gone := w.diff.RemovedProps[it.Key]; len(gone) > 0 {
			if imgui.CollapsingHeaderTreeNodeFlagsV(fmt.Sprintf("Removed since the compared build (%d)##rm%s", len(gone), it.Key), 0) {
				for _, p := range gone {
					imgui.TextUnformatted(p.Section + " › " + p.Label + ": " + statText(p.Value))
				}
			}
		}
	}
}

// drawAddLiveBuild offers to keep the build read with the user's key in their own stats
// history, so it stays in the build slider and history popups after a restart (and a
// key owner can follow a game patch without a new filediver). Only the stats are saved,
// never a table or the key. It returns true when the history is being reloaded.
func (w *Window) drawAddLiveBuild(src *Source) bool {
	label := w.live.Build
	fromFolder := label == "game folder"
	if fromFolder && w.saveLabelF != src.ID {
		// a game folder has no archive label: use the build's own date
		w.saveLabelF, w.saveLabel = src.ID, src.Date
	}
	last := ""
	if n := len(w.hist.Builds); n > 0 {
		last = w.hist.Builds[n-1]
	}
	imgui.TextUnformatted(fnt.I.Key + " This build was read with your key; it is not in the stats history yet.")
	imgui.SameLine()
	if fromFolder {
		imgui.SetNextItemWidth(imutils.S(110))
		imgui.InputTextWithHint("##statssavelabel", "YYYY-MM-DD", &w.saveLabel, 0, nil)
		imgui.SetItemTooltip("Name of this build in the history (it sorts by this name, so use its date).")
		imgui.SameLine()
		label = strings.TrimSpace(w.saveLabel)
	}
	taken := w.hist.Index(label) >= 0
	ok := label != "" && label > last && !taken
	imgui.BeginDisabledV(!ok)
	clicked := imgui.Button(fnt.I.Add + " Add to my stats history")
	imgui.EndDisabled()
	tip := "Saves this build's stats (plain values, no tables, no key) to\n" + UserDir() +
		"\nand adds it to the build slider, compare and history of every stat, now and on later starts.\n" +
		"For a new game patch: archive or open the new build, then press this."
	if taken {
		tip += fmt.Sprintf("\n\n%v is in the history already: pick another name.", label)
	} else if !ok {
		tip += fmt.Sprintf("\n\nNeeds a name that sorts after the newest build in the history (%v).", last)
	}
	imutils.SetItemTooltip(tip)
	if w.saveMsg != "" {
		imgui.SameLine()
		imutils.TextDisabled(w.saveMsg)
	}
	if !clicked {
		return false
	}
	c := *w.live
	c.Build = label
	path, err := gamestats.SaveCatalogue(UserDir(), &c)
	if err != nil {
		w.saveMsg = "Saving failed: " + err.Error()
		return false
	}
	w.saveMsg = "Saved " + filepath.Base(path)
	w.hist = nil // the window shows "Loading" until the history is read again
	w.loadHistory()
	return true
}

// folderSaved reports whether a game folder's build is in the stats history
// already: by the name it was saved under, or by its own build date.
func (w *Window) folderSaved(src *Source) bool {
	if src.Label != "game folder" {
		return false
	}
	if w.saveLabelF == src.ID && w.hist.Index(strings.TrimSpace(w.saveLabel)) >= 0 {
		return true
	}
	return src.Date != "" && w.hist.Index(src.Date) >= 0
}

func (w *Window) drawHistoryPopup() {
	if w.openHist {
		w.openHist = false
		imgui.OpenPopupStr("Stat history")
	}
	imgui.SetNextWindowSizeV(imgui.NewVec2(520, 0), imgui.CondAppearing)
	if !imgui.BeginPopup("Stat history") {
		return
	}
	defer imgui.EndPopup()
	hp := w.histProp
	if hp == nil {
		return
	}
	imutils.Textf("%s › %s", hp.Section, hp.Label)
	if hp.Comment != "" {
		imgui.PushStyleColorVec4(imgui.ColText, statGray)
		imutils.TextWrapped(hp.Comment)
		imgui.PopStyleColor()
	}
	imgui.Separator()
	if imgui.BeginTableV("##hist", 2, imgui.TableFlagsRowBg|imgui.TableFlagsBordersInnerV, imgui.NewVec2(0, 0), 0) {
		imgui.TableSetupColumnV("From build", imgui.TableColumnFlagsWidthFixed, 200, 0)
		imgui.TableSetupColumnV("Value", imgui.TableColumnFlagsWidthStretch, 0, 0)
		imgui.TableHeadersRow()
		for _, r := range hp.Runs {
			imgui.TableNextRow()
			imgui.TableNextColumn()
			if r.From == w.sel {
				imgui.TableSetBgColorV(imgui.TableBgTargetRowBg1, imgui.ColorU32Vec4(imgui.NewVec4(0.3, 0.5, 0.9, 0.25)), -1)
			}
			lbl := "?"
			if r.From < len(w.hist.Builds) {
				lbl = w.hist.Builds[r.From]
			}
			if imgui.SelectableBoolV(lbl+"##run"+fmt.Sprint(r.From), false, imgui.SelectableFlagsSpanAllColumns, imgui.NewVec2(0, 0)) {
				w.sel = r.From
				w.follow = false
			}
			imgui.TableNextColumn()
			if r.Absent {
				imgui.TextColored(statGray, "(not present)")
			} else {
				imgui.TextUnformatted(statText(r.Value))
			}
		}
		imgui.EndTable()
	}
}

// statText shows a value with the arrows of stratagem codes drawn from the icon font (the
// text font has no arrow glyphs).
var codeArrows = strings.NewReplacer("↑", fnt.I.ArrowUpward, "↓", fnt.I.ArrowDownward,
	"←", fnt.I.ArrowBack, "→", fnt.I.ArrowForward)

func statText(v string) string { return codeArrows.Replace(v) }

// errStatsKey marks a table key file that could not be read.
var errStatsKey = errors.New("the table key file could not be read")

// drawTableKeyPicker lets the user point filediver at their own table key file.
// Only the path is kept (in the preferences); the key is read when a table is opened.
func (w *Window) drawTableKeyPicker() {
	imgui.TextUnformatted(fnt.I.Key + " Table key file:")
	imgui.SameLine()
	cur := os.Getenv(tablekey.EnvVar)
	if cur == "" {
		imgui.TextDisabled("none")
	} else {
		imgui.TextUnformatted(cur)
	}
	imgui.SameLine()
	if imgui.Button(fnt.I.FolderOpen + " Choose key file...##statskey") {
		p, err := zenity.SelectFile(zenity.Title("Table key file"), zenity.FileFilters{{Name: "Key files", Patterns: []string{"*.hd2key", "*.lua", "*.txt"}}, {Name: "All files", Patterns: []string{"*"}}})
		if err == nil {
			if _, kerr := tablekey.Load(p); kerr != nil {
				w.keyMsg = "Not usable: " + kerr.Error()
			} else {
				w.keyMsg = ""
				os.Setenv(tablekey.EnvVar, p)
				*w.Prefs.TableKeyFile = p
				if err := w.Prefs.save(); err != nil {
					w.keyMsg = "Key file OK, but saving the preferences failed: " + err.Error()
				}
				w.liveFor = nil // read the opened build again with the key
			}
		}
	}
	imgui.SetItemTooltip("Your own key file for the sealed settings tables.\nOnly its path is remembered (in the preferences); the key is never copied.\nThe FILEDIVER_HD2_KEYFILE environment variable, if set when filediver starts, is used instead.")
	if w.keyMsg != "" {
		imutils.Textf("%v", w.keyMsg)
	}
}
