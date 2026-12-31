// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package main

// "Used in" window (fork item 85): for the file picked in the Browser, every
// file that uses it (a level or prefab placing a unit, a unit using a
// material, a material using a texture, a state machine playing an animation),
// each one expandable to its own users, so a marker unit leads to the prefabs
// and levels that place it. Also the archives that hold the file, the seeded
// video -> voice line -> subtitle -> Wwise event links, and a "search every
// file" fallback for references no reader knows. The index lives in package
// stingray/usedin and is saved per build in the user cache folder.

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"github.com/AllenDang/cimgui-go/imgui"
	"github.com/xypwn/filediver/app"
	fnt "github.com/xypwn/filediver/cmd/filediver-gui/fonts"
	"github.com/xypwn/filediver/cmd/filediver-gui/imutils"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/usedin"
)

const usedInWindowName = "Used in"

var usedInWindowTitle = fnt.I.AccountTree + " " + usedInWindowName

type usedInWindow struct {
	dir *stingray.DataDir // build the index belongs to

	idx      *usedin.Index
	building bool
	done     atomic.Int64
	total    atomic.Int64
	cancel   context.CancelFunc
	result   chan usedInBuilt
	err      error
	took     time.Duration
	fromDisk bool

	pinned   bool              // keep the shown file (do not follow the Browser)
	back     []stingray.FileID // files shown before a click in this window (Back button)
	seenSeq  uint64
	copied   string  // last text copied from the window
	copiedAt float64 // imgui.Time() of the copy
	target   stingray.FileID

	// raw search of every file
	scanFor      stingray.FileID
	scanning     bool
	scanDone     atomic.Int64
	scanTotal    atomic.Int64
	scanCancel   context.CancelFunc
	scanResult   chan usedInScanned
	scanHits     []usedin.ScanHit
	scanErr      error
	scanFinished bool
}

type usedInBuilt struct {
	idx      *usedin.Index
	err      error
	took     time.Duration
	fromDisk bool
}

type usedInScanned struct {
	for_ stingray.FileID
	hits []usedin.ScanHit
	err  error
}

// usedInCacheLimit is how much the saved indexes may take up together; the oldest go first.
const usedInCacheLimit = 200 << 20

func usedInCachePath(fp uint64) string {
	d, err := os.UserCacheDir()
	if err != nil {
		return ""
	}
	return filepath.Join(d, "filediver", "used-in", fmt.Sprintf("index-%016x.gob", fp))
}

// startUsedInIndex loads the saved index of the open build, or builds it in the background.
func (a *guiApp) startUsedInIndex(rebuild bool) {
	w := &a.usedIn
	dir := a.gameData.DataDir
	lean := a.gameData.ArchivedBuild != nil && a.gameData.ArchivedBuild.IsLean() // a lean download (FORK.md 89)
	w.dir = dir
	w.idx, w.err = nil, nil
	w.building = true
	w.done.Store(0)
	w.total.Store(0)
	ctx, cancel := context.WithCancel(a.ctx)
	w.cancel = cancel
	ch := make(chan usedInBuilt, 1)
	w.result = ch
	ids := make([]stingray.FileID, 0, len(dir.Files))
	for id := range dir.Files {
		ids = append(ids, id)
	}
	go func() {
		start := time.Now()
		fp := usedin.Fingerprint(dir)
		path := usedInCachePath(fp)
		if !rebuild && path != "" {
			if f, err := os.Open(path); err == nil {
				idx, err := usedin.Load(f)
				f.Close()
				if err == nil && idx.Fingerprint == fp {
					ch <- usedInBuilt{idx: idx, took: time.Since(start), fromDisk: true}
					return
				}
			}
		}
		idx, err := usedin.Build(ctx, ids, func(id stingray.FileID) ([]byte, error) {
			return dir.Read(id, stingray.DataMain)
		}, func(d, t int) {
			w.done.Store(int64(d))
			w.total.Store(int64(t))
		})
		if err == nil {
			idx.Fingerprint = fp
			// an index with unreadable files (a lean download: parts not in the store yet) is
			// not saved, so later downloads of the same build get a fresh index; files that
			// were read but not parsed, or unreadable files of a full build, don't change
			// between runs and don't stop the save
			if path != "" && (idx.Unreadable == 0 || !lean) && os.MkdirAll(filepath.Dir(path), 0o755) == nil {
				if f, err := os.Create(path + ".tmp"); err == nil {
					serr := idx.Save(f)
					f.Close()
					if serr == nil {
						os.Rename(path+".tmp", path)
						// fork (FORK.md 201): one index per build adds up
						app.PruneFiles(filepath.Dir(path), ".gob", usedInCacheLimit, filepath.Base(path))
					} else {
						os.Remove(path + ".tmp")
					}
				}
			}
		}
		ch <- usedInBuilt{idx: idx, err: err, took: time.Since(start)}
	}()
}

func (a *guiApp) pollUsedIn() {
	w := &a.usedIn
	if w.building {
		select {
		case r := <-w.result:
			w.building = false
			w.idx, w.err, w.took, w.fromDisk = r.idx, r.err, r.took, r.fromDisk
		default:
		}
	}
	if w.scanning {
		select {
		case r := <-w.scanResult:
			w.scanning = false
			w.scanFinished = r.err == nil
			w.scanFor, w.scanHits, w.scanErr = r.for_, r.hits, r.err
		default:
		}
	}
}

func (a *guiApp) startUsedInScan(target stingray.FileID) {
	w := &a.usedIn
	if w.scanCancel != nil {
		w.scanCancel()
	}
	dir := a.gameData.DataDir
	ctx, cancel := context.WithCancel(a.ctx)
	w.scanCancel = cancel
	w.scanning, w.scanFinished = true, false
	w.scanFor, w.scanHits, w.scanErr = target, nil, nil
	w.scanDone.Store(0)
	w.scanTotal.Store(0)
	ch := make(chan usedInScanned, 1)
	w.scanResult = ch
	ids := make([]stingray.FileID, 0, len(dir.Files))
	for id := range dir.Files {
		ids = append(ids, id)
	}
	size := func(id stingray.FileID) int {
		if infos := dir.Files[id]; len(infos) > 0 {
			return int(infos[0].Files[stingray.DataMain].Size)
		}
		return 0
	}
	go func() {
		hits, err := usedin.Scan(ctx, ids, func(id stingray.FileID) ([]byte, error) {
			return dir.Read(id, stingray.DataMain)
		}, size, 64<<20, target.Name.Value, target, func(d, t int) {
			w.scanDone.Store(int64(d))
			w.scanTotal.Store(int64(t))
		})
		ch <- usedInScanned{for_: target, hits: hits, err: err}
	}()
}

// usedInFileLabel is a file's name and type for a row.
func (a *guiApp) usedInFileLabel(id stingray.FileID) string {
	return a.gameData.LookupHash(id.Name) + "." + a.gameData.LookupHash(id.Type)
}

// usedInLink draws a clickable file name; a click picks the file in the Browser.
func (a *guiApp) usedInLink(id stingray.FileID, label string) {
	exists := len(a.gameData.DataDir.Files[id]) > 0
	if !exists {
		imutils.TextDisabled(label)
		a.usedInCopyOnRightClick(id)
		if imgui.IsItemHovered() {
			imutils.SetTooltip(a.usedInTooltip(id, "Not in this build"))
		}
		return
	}
	if imgui.TextLink(label + "##" + id.Name.String() + id.Type.String()) {
		a.usedInGo(id)
	}
	a.usedInCopyOnRightClick(id)
	if imgui.IsItemHovered() {
		imutils.SetTooltip(a.usedInTooltip(id, "Click: show it here and pick it in the Browser"))
	}
}

// usedInGo shows id in the window and picks it in the Browser (Back returns).
func (a *guiApp) usedInGo(id stingray.FileID) {
	w := &a.usedIn
	if w.target != (stingray.FileID{}) && w.target != id {
		w.back = append(w.back, w.target)
	}
	w.target = id
	a.selectBrowserFile(id, true)
	a.scrollToSelectedFile = true
	w.seenSeq = a.browserSel.seq
}

// usedInCopyOnRightClick copies the last item's file name (path, or hash if unnamed) on a
// right-click, its hash on Shift+right-click, like the Browser rows.
func (a *guiApp) usedInCopyOnRightClick(id stingray.FileID) {
	hovered := imgui.IsItemHovered()
	if !imgui.IsItemClickedV(imgui.MouseButtonRight) && !(hovered && imgui.Shortcut(imgui.KeyChord(imgui.ModCtrl|imgui.KeyC))) {
		return
	}
	text := a.gameData.LookupHash(id.Name)
	if _, named := a.gameData.Hashes[id.Name]; named {
		text += "." + a.gameData.LookupHash(id.Type)
	}
	if imgui.CurrentIO().KeyShift() {
		text = id.Name.String()
	}
	imgui.SetClipboardText(text)
	a.usedIn.copied, a.usedIn.copiedAt = text, imgui.Time()
}

func (a *guiApp) usedInTooltip(id stingray.FileID, first string) string {
	if a.usedIn.copied != "" && imgui.Time()-a.usedIn.copiedAt < 1.5 {
		return fnt.I.Check + " Copied '" + a.usedIn.copied + "'"
	}
	var b strings.Builder
	if first != "" {
		b.WriteString(first + "\n")
	}
	fmt.Fprintf(&b, "%v Right-click or Ctrl+C: copy the name\n%v Shift+right-click: copy the hash (%v)\nType: %v",
		fnt.I.ContentCopy, fnt.I.ContentCopy, id.Name, a.gameData.LookupHash(id.Type))
	return b.String()
}

// drawUsedInButton is a small button (Metadata window) that opens the window for the previewed file.
func (a *guiApp) drawUsedInButton(sameLine bool) {
	if sameLine {
		imgui.SameLine()
	}
	if imgui.SmallButton(fnt.I.AccountTree + " Used in") {
		a.isUsedInOpen = true
		a.usedIn.pinned = false
		a.usedIn.seenSeq = a.browserSel.seq - 1 // take the current file
		imgui.SetWindowFocusStr(usedInWindowTitle)
	}
	imgui.SetItemTooltip("List every file that uses this one (levels, prefabs, units, materials...)")
}

// usedInDropOldBuild runs every frame, with the window open or not: when another build
// was opened it cancels the old build's index and scan and clears the window's state
// (startUsedInIndex gives a new result channel, so a late result of the old one is never
// read). The window indexes the new build when it is next drawn.
func (a *guiApp) usedInDropOldBuild() {
	w := &a.usedIn
	if w.dir == nil || (a.gameData != nil && w.dir == a.gameData.DataDir) {
		return // nothing indexed yet, or still the same build
	}
	// no game data (a new build is loading) or another build
	if w.cancel != nil {
		w.cancel()
	}
	if w.scanCancel != nil {
		w.scanCancel()
	}
	w.dir, w.idx, w.err, w.building, w.result = nil, nil, nil, false, nil
	w.scanning, w.scanResult = false, nil
	w.scanFor, w.scanHits, w.scanErr, w.scanFinished = stingray.FileID{}, nil, nil, false
	w.back, w.target, w.pinned = nil, stingray.FileID{}, false
}

func (a *guiApp) drawUsedInWindow() {
	a.usedInDropOldBuild()
	if !a.isUsedInOpen {
		return
	}
	imgui.SetNextWindowSizeV(imutils.SVec2(560, 520), imgui.CondFirstUseEver)
	defer imgui.End()
	if !imgui.BeginV(usedInWindowTitle, &a.isUsedInOpen, 0) {
		return
	}
	w := &a.usedIn
	if a.gameData == nil || a.gameData.DataDir == nil {
		imgui.TextUnformatted("Loading game data...")
		return
	}
	if w.dir != a.gameData.DataDir {
		a.startUsedInIndex(false)
	}
	a.pollUsedIn()
	if !w.pinned && (w.seenSeq != a.browserSel.seq || w.target == (stingray.FileID{})) {
		w.seenSeq = a.browserSel.seq
		if a.preview != nil {
			w.target = a.preview.ActiveID()
		} else {
			w.target = a.browserSel.id
		}
	}

	grey := imgui.NewVec4(0.7, 0.7, 0.7, 1)
	follow := !w.pinned
	if imgui.Checkbox("Follow the Browser", &follow) {
		w.pinned = !follow
	}
	imgui.SetItemTooltip("Show the file picked in the Browser. Off: keep showing this one.")
	imgui.SameLine()
	switch {
	case w.building:
		d, t := w.done.Load(), w.total.Load()
		frac := float32(0)
		if t > 0 {
			frac = float32(d) / float32(t)
		}
		imgui.ProgressBarV(frac, imgui.NewVec2(imutils.S(220), 0), fmt.Sprintf("Indexing %d / %d", d, t))
		imgui.SameLine()
		if imgui.SmallButton(fnt.I.Cancel + " Stop") {
			w.cancel()
		}
	case w.err != nil:
		imutils.Textcf(imgui.NewVec4(1, 0.5, 0.4, 1), "Index: %v", w.err)
		imgui.SameLine()
		if imgui.SmallButton(fnt.I.Refresh + " Try again") {
			a.startUsedInIndex(true)
		}
	case w.idx != nil:
		how := "built"
		if w.fromDisk {
			how = "loaded"
		}
		imutils.Textcf(grey, "Index %s in %.1fs: %d files read, %d links", how, w.took.Seconds(), w.idx.Read, w.idx.Edges())
		imgui.SetItemTooltip(fmt.Sprintf("Units, materials, state machines, levels, prefabs, SpeedTree plants and packages are read.\n%d could not be read.", w.idx.Failed))
		imgui.SameLine()
		if imgui.SmallButton(fnt.I.Refresh) {
			a.startUsedInIndex(true)
		}
		imgui.SetItemTooltip("Build the index again")
	}
	imgui.Separator()

	id := w.target
	if id == (stingray.FileID{}) {
		imgui.TextUnformatted("Pick a file in the Browser.")
		return
	}
	if len(w.back) > 0 {
		backLabel := a.usedInFileLabel(w.back[len(w.back)-1]) // before a click pops it
		if imgui.SmallButton(fnt.I.ArrowBack + " Back") {
			prev := w.back[len(w.back)-1]
			w.back = w.back[:len(w.back)-1]
			w.target = prev
			a.selectBrowserFile(prev, true)
			a.scrollToSelectedFile = true
			w.seenSeq = a.browserSel.seq
			id = prev
		}
		imutils.SetItemTooltip("Show " + backLabel + " again")
		imgui.SameLine()
	}
	imgui.PushTextWrapPos()
	imgui.TextUnformatted(a.usedInFileLabel(id))
	imgui.PopTextWrapPos()
	a.usedInCopyOnRightClick(id)
	if imgui.IsItemHovered() {
		imutils.SetTooltip(a.usedInTooltip(id, ""))
	}
	imutils.Textcf(grey, "%v", id.Name)

	if imgui.BeginChildStrV("##usedin", imgui.NewVec2(0, 0), 0, 0) {
		a.drawUsedInUsers(id)
		a.drawUsedInVideoLinks(id)
		a.drawUsedInArchives(id)
		a.drawUsedInScan(id)
	}
	imgui.EndChild()
}

func (a *guiApp) drawUsedInUsers(id stingray.FileID) {
	w := &a.usedIn
	users := w.idx.UsersOf(id)
	title := fmt.Sprintf("Used by (%d)###usedby", len(users))
	if w.idx == nil {
		title = "Used by (index not ready)###usedby"
	}
	if !imgui.CollapsingHeaderTreeNodeFlagsV(title, imgui.TreeNodeFlagsDefaultOpen) {
		return
	}
	if w.idx == nil {
		return
	}
	if len(users) == 0 {
		imgui.TextDisabled("No unit, material, state machine, level, prefab, plant or package names this file.")
		imgui.TextDisabled("\"Search every file\" below also finds names in other data (entities, settings...).")
		return
	}
	a.drawUsedInTree(id, users, 0, map[stingray.FileID]bool{id: true})
}

// drawUsedInTree draws users as tree nodes; opening one lists its own users.
func (a *guiApp) drawUsedInTree(id stingray.FileID, users []usedin.Use, depth int, path map[stingray.FileID]bool) {
	const maxRows = 400
	for i, u := range users {
		if i == maxRows {
			imgui.TextDisabled(fmt.Sprintf("... %d more", len(users)-maxRows))
			break
		}
		imgui.PushIDStr(fmt.Sprintf("%d_%v_%v_%d", depth, u.By.Name, u.By.Type, u.Kind))
		sub := a.usedIn.idx.UsersOf(u.By)
		// the node is only its arrow: a full-width node took the clicks meant for the name link
		flags := imgui.TreeNodeFlagsOpenOnArrow | imgui.TreeNodeFlagsOpenOnDoubleClick
		if len(sub) == 0 || path[u.By] || depth >= 12 {
			flags |= imgui.TreeNodeFlagsLeaf | imgui.TreeNodeFlagsNoTreePushOnOpen
		}
		open := imgui.TreeNodeExStrV("", flags)
		imgui.SameLine()
		imutils.TextDisabled(u.Kind.String())
		imgui.SameLine()
		a.usedInLink(u.By, a.usedInFileLabel(u.By))
		var extra []string
		if u.Count > 1 {
			extra = append(extra, fmt.Sprintf("x%d", u.Count))
		}
		if u.Detail != 0 {
			name := a.gameData.LookupHash(stingray.Hash{Value: u.Detail})
			if u.Kind == usedin.KindAnimation {
				extra = append(extra, "state "+name)
			} else {
				extra = append(extra, "as "+name)
			}
		}
		if len(sub) > 0 && !path[u.By] {
			extra = append(extra, fmt.Sprintf("(%d users)", len(sub)))
		}
		if len(extra) > 0 {
			imgui.SameLine()
			imutils.TextDisabled(strings.Join(extra, "  "))
		}
		if open && flags&imgui.TreeNodeFlagsNoTreePushOnOpen == 0 {
			path[u.By] = true
			a.drawUsedInTree(u.By, sub, depth+1, path)
			delete(path, u.By)
			imgui.TreePop()
		}
		imgui.PopID()
	}
}

func (a *guiApp) drawUsedInVideoLinks(id stingray.FileID) {
	links := usedin.VideoLinksOf(id)
	if len(links) == 0 {
		return
	}
	if !imgui.CollapsingHeaderTreeNodeFlagsV(fmt.Sprintf("Video, voice line and sound links (%d)###vlinks", len(links)), imgui.TreeNodeFlagsDefaultOpen) {
		return
	}
	imgui.TextDisabled("From the VideoFlowSettings table of build 8.0.1 (research seed).")
	isBank := id.Type == stingray.Sum("wwise_bank")
	for i, l := range links {
		imgui.PushIDInt(int32(i))
		imgui.Separator()
		if isBank || l.VideoName.Value == 0 {
			if l.VideoName.Value != 0 {
				vid := a.usedInVideoID(l.VideoName)
				imgui.TextUnformatted("Video:")
				imgui.SameLine()
				a.usedInLink(vid, l.Video)
			} else {
				imutils.Textf("Video: unnamed, table id %s", l.Video)
			}
		}
		if l.VideoLen > 0 {
			imutils.Textf("Video length: %.3f s   (segment %s)", l.VideoLen, l.Segment)
		}
		if l.Line != 0 {
			imutils.Textf("Voice line: %d", l.Line)
			if s := a.gameData.LookupString(l.Line); s != "" && s != fmt.Sprint(l.Line) {
				imgui.Indent()
				imgui.PushTextWrapPos()
				imutils.TextDisabled(usedInSubtitlePreview(s))
				imgui.PopTextWrapPos()
				imgui.Unindent()
			}
		}
		if l.Bank != "" && !isBank {
			imgui.TextUnformatted("Sound bank:")
			imgui.SameLine()
			a.usedInLink(stingray.FileID{Name: l.BankName, Type: stingray.Sum("wwise_bank")}, l.Bank)
		}
		if len(l.Events) > 0 {
			var ev []string
			for j, e := range l.Events {
				s := fmt.Sprintf("0x%08x", e)
				if j < len(l.EventLens) {
					s += fmt.Sprintf(" (%.3f s)", l.EventLens[j])
				}
				ev = append(ev, s)
			}
			imutils.Textf("Wwise event: %s", strings.Join(ev, ", "))
		} else if l.Source == 0 {
			imgui.TextDisabled("No sound found for this video.")
		}
		if l.Source != 0 {
			imgui.TextDisabled(fmt.Sprintf("Wwise source %d", l.Source))
		}
		imgui.PopID()
	}
}

// usedInVideoID finds the video file of a name (bk2 in current builds, bik in old ones).
func (a *guiApp) usedInVideoID(name stingray.Hash) stingray.FileID {
	for _, t := range []string{"bk2", "bik"} {
		id := stingray.FileID{Name: name, Type: stingray.Sum(t)}
		if len(a.gameData.DataDir.Files[id]) > 0 {
			return id
		}
	}
	return stingray.FileID{Name: name, Type: stingray.Sum("bk2")}
}

// usedInSubtitlePreview turns "{0.4->1.3}Line one.{1.5->4.5}Line two" into readable lines.
func usedInSubtitlePreview(s string) string {
	var b strings.Builder
	for _, part := range strings.Split(s, "{") {
		if part == "" {
			continue
		}
		if i := strings.IndexByte(part, '}'); i >= 0 {
			fmt.Fprintf(&b, "[%s] %s\n", part[:i], strings.TrimSpace(part[i+1:]))
		} else {
			b.WriteString(part + "\n")
		}
		if b.Len() > 1200 {
			b.WriteString("...")
			break
		}
	}
	return strings.TrimSpace(b.String())
}

func (a *guiApp) drawUsedInArchives(id stingray.FileID) {
	infos := a.gameData.DataDir.Files[id]
	if len(infos) == 0 {
		return
	}
	seen := map[stingray.Hash]bool{}
	var archives []stingray.Hash
	for _, f := range infos {
		if !seen[f.ArchiveID] {
			seen[f.ArchiveID] = true
			archives = append(archives, f.ArchiveID)
		}
	}
	if !imgui.CollapsingHeaderTreeNodeFlagsV(fmt.Sprintf("In archives (%d)###inarch", len(archives)), 0) {
		return
	}
	imgui.TextDisabled("An archive id is the hash of its package name.")
	for _, ar := range archives {
		name := a.gameData.LookupHash(ar)
		imutils.Textf("%v  %v files", name, len(a.gameData.DataDir.Archives[ar]))
	}
}

func (a *guiApp) drawUsedInScan(id stingray.FileID) {
	w := &a.usedIn
	if !imgui.CollapsingHeaderTreeNodeFlagsV("Search every file###scan", 0) {
		return
	}
	imgui.PushTextWrapPos()
	imgui.TextDisabled("Reads every file (not textures, videos, audio, meshes, bones, animations, strings) and lists those whose data holds this file's 64-bit name hash. Finds what no reader knows, such as entity data naming a marker unit. Takes a minute or two.")
	imgui.PopTextWrapPos()
	if w.scanning {
		d, t := w.scanDone.Load(), w.scanTotal.Load()
		frac := float32(0)
		if t > 0 {
			frac = float32(d) / float32(t)
		}
		imgui.ProgressBarV(frac, imgui.NewVec2(imutils.S(260), 0), fmt.Sprintf("%d / %d", d, t))
		imgui.SameLine()
		if imgui.SmallButton(fnt.I.Cancel + " Stop##scan") {
			w.scanCancel()
		}
		imutils.TextDisabled("Searching for " + a.usedInFileLabel(w.scanFor))
		return
	}
	if imgui.Button(fnt.I.Search + " Search every file for this name") {
		a.startUsedInScan(id)
		return
	}
	if w.scanErr != nil {
		imutils.Textf("Search: %v", w.scanErr)
	}
	if !w.scanFinished || w.scanFor != id {
		return
	}
	imutils.Textf("%d files hold the name hash:", len(w.scanHits))
	users := map[stingray.FileID]bool{}
	for _, u := range w.idx.UsersOf(id) {
		users[u.By] = true
	}
	for i, h := range w.scanHits {
		imgui.PushIDInt(int32(i))
		a.usedInLink(h.ID, a.usedInFileLabel(h.ID))
		imgui.SameLine()
		var offs []string
		for _, o := range h.Offsets {
			offs = append(offs, fmt.Sprintf("0x%x", o))
		}
		note := fmt.Sprintf("x%d at %s", h.Count, strings.Join(offs, " "))
		if h.Count > len(h.Offsets) {
			note += " ..."
		}
		if !users[h.ID] {
			note += "  (new: not in the index)"
		}
		imutils.TextDisabled(note)
		imgui.PopID()
	}
}
