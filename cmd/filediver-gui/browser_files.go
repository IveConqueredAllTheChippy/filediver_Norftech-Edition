package main

// Browser file rows shared by the flat list and the folder tree (fork item 48), and the
// one place where the Browser's picked file changes (selectBrowserFile). The row and list
// code moved here from main.go's drawBrowserWindow (upstream code, same licence as main.go).

import (
	"fmt"
	"strings"

	"github.com/AllenDang/cimgui-go/imgui"
	fnt "github.com/xypwn/filediver/cmd/filediver-gui/fonts"
	"github.com/xypwn/filediver/cmd/filediver-gui/imutils"
	"github.com/xypwn/filediver/cmd/filediver-gui/widgets/previews"
	"github.com/xypwn/filediver/stingray"
)

// Values of Preferences.BrowserView. Empty means the folder tree (the default).
const (
	browserViewTree = "folders"
	browserViewList = "list"
)

// browserSelection is what the Browser has picked, for other windows to follow.
// seq goes up by one every time the picked file changes through the Browser (a click,
// the arrow keys, the history buttons, or a jump from another window such as the Model
// Grid), so a window can remember the last seq it saw and react once per change.
type browserSelection struct {
	id  stingray.FileID
	seq uint64
	// folder is the path of the folder last picked in the folder tree ("" for none,
	// unnamedFolderKey or unnamedFolderKey+"/"+type for the catch-all folder), and
	// folderSeq goes up when it changes. A window could use it to show one folder.
	folder    string
	folderSeq uint64
}

// selectBrowserFile is the single hook for a new Browser selection: history, preview,
// and browserSel (which other windows follow).
func (a *guiApp) selectBrowserFile(id stingray.FileID, pushHistory bool) {
	if a.preview == nil {
		return
	}
	if id.Type == previews.MissionTypeHash { // not a file (fork, FORK.md 260)
		a.missionAgain(id)
		return
	}
	if pushHistory {
		a.historyPush(a.preview.ActiveID(), id)
	}
	a.preview.LoadFile(a.ctx, id, a.preferences.PreviewVideoVerticalResolution, a.gameData.ColorGrading, a.gameData.EntityVarMapping)
	a.browserSel.id = id
	a.browserSel.seq++
}

// selectBrowserFolder records the folder picked in the tree.
func (a *guiApp) selectBrowserFolder(path string) {
	if a.browserSel.folder == path {
		return
	}
	a.browserSel.folder = path
	a.browserSel.folderSeq++
}

// drawBrowserViewToggle draws the Folders / List switch at the right end of the line.
func (a *guiApp) drawBrowserViewToggle() {
	folders := fnt.I.AccountTree + " Folders"
	list := fnt.I.ViewList + " List"
	style := imgui.CurrentStyle()
	w := imgui.CalcTextSize(folders).X + imgui.CalcTextSize(list).X + 4*style.FramePadding().X + style.ItemSpacing().X
	imgui.SameLine()
	if avail := imgui.ContentRegionAvail().X; avail < w {
		// Narrow Browser: icons only (the tooltips still say what they are).
		folders, list = fnt.I.AccountTree+"##folders", fnt.I.ViewList+"##list"
		w = imgui.CalcTextSize(fnt.I.AccountTree).X + imgui.CalcTextSize(fnt.I.ViewList).X + 4*style.FramePadding().X + style.ItemSpacing().X
	}
	if x := imgui.ContentRegionAvail().X - w; x > 0 {
		imgui.SetCursorPosX(imgui.CursorPosX() + x)
	}
	set := func(label, view, tip string) {
		on := a.preferences.BrowserView == view || (view == browserViewTree && a.preferences.BrowserView == "")
		if on {
			imgui.PushStyleColorVec4(imgui.ColButton, *imgui.StyleColorVec4(imgui.ColButtonActive))
		}
		if imgui.Button(label) && !on {
			a.preferences.BrowserView = view
			a.scrollToSelectedFile = true
			if err := a.preferences.Save(a.preferencesPath); err != nil {
				a.logger.Errorf("Saving preferences: %v", err)
			}
		}
		if on {
			imgui.PopStyleColor()
		}
		imutils.SetItemTooltip(tip)
	}
	set(folders, browserViewTree, "Show files in folders, like Windows Explorer")
	imgui.SameLine()
	set(list, browserViewList, "Show every file in one long list (the original view)")
}

// browserTableSize sizes the next table to fill the window, leaving extra lines below.
func browserTableSize(linesBelow int) {
	size := imgui.ContentRegionAvail()
	size.Y -= float32(linesBelow) * imgui.TextLineHeightWithSpacing()
	imgui.SetNextWindowSize(size)
}

// Folder tree table (fork item 53: fixed-width columns, so a double-click on a
// column border fits it, plus the size columns; the list has its own table).
const browserTableFlags = imgui.TableFlagsResizable | imgui.TableFlagsReorderable | imgui.TableFlagsHideable |
	imgui.TableFlagsBorders | imgui.TableFlagsScrollX | imgui.TableFlagsScrollY | imgui.TableFlagsRowBg | imgui.TableFlagsSizingFixedFit

// Folder tree columns after the export checkbox, name and type (the list
// has its own, bcExport...).
const (
	btSize = iota + 3
	btExportSize
	browserTreeColumns
)

func setupBrowserTableColumns() {
	imgui.TableSetupColumnV(fnt.I.FileExport, imgui.TableColumnFlagsWidthFixed|imgui.TableColumnFlagsNoResize|imgui.TableColumnFlagsNoHide, imgui.FrameHeight(), 0)
	imgui.TableSetupColumnV("Name", imgui.TableColumnFlagsWidthFixed|imgui.TableColumnFlagsNoHide, imutils.S(460), 0)
	imgui.TableSetupColumnV("Type", imgui.TableColumnFlagsWidthFixed, imutils.S(110), 0)
	imgui.TableSetupColumnV("Size", imgui.TableColumnFlagsWidthFixed, imutils.S(80), 0)
	imgui.TableSetupColumnV("Export size", imgui.TableColumnFlagsWidthFixed, imutils.S(90), 0)
	imgui.TableSetupScrollFreeze(1, 1)
	imgui.TableHeadersRow()
}

// toggleExport selects or deselects id for export.
func (a *guiApp) toggleExport(id stingray.FileID) {
	if _, export := a.filesSelectedForExport[id]; export {
		delete(a.filesSelectedForExport, id)
	} else {
		a.filesSelectedForExport[id] = struct{}{}
	}
	a.allSelectedForExport = a.calcAllSelectedForExport()
}

// drawBrowserFileRow draws the first cells of one file row: export checkbox, name and
// type (the first three columns of both tables), then game data size and export size
// in the columns sizeCol and exportCol (the table's own indexes). label is the name
// cell's text (the armour label is added here), indent moves it right (tree depth),
// active marks the picked file. It returns true when the row was picked with the mouse
// or keys.
func (a *guiApp) drawBrowserFileRow(row int32, id stingray.FileID, label string, indent float32, active bool, sizeCol, exportCol int) bool {
	imgui.PushIDStr(id.Name.String() + id.Type.String())
	defer imgui.PopID()

	// Kind of hacky way to not add to checkbox's tooltip
	ttExport := false

	imgui.TableNextRow() // fork: rows no longer end in the last column
	imgui.TableNextColumn()
	imgui.PushItemFlag(imgui.ItemFlagsNoNav, true)
	_, export := a.filesSelectedForExport[id]
	if imgui.Checkbox("", &export) {
		a.toggleExport(id)
	}
	imgui.PopItemFlag()
	if imgui.IsItemHovered() {
		ttExport = true
		if export {
			imgui.SetTooltip("Deselect for export")
		} else {
			imgui.SetTooltip("Select for export")
		}
	}

	imgui.TableNextColumn()
	armorLabel, isArmorPart := a.gameData.ArmorPartLabels[id.Name]
	isArmorPart = isArmorPart && id.Type == stingray.Sum("unit")
	if isArmorPart {
		label += "  (" + armorLabel + ")"
	}
	if indent > 0 {
		imgui.IndentV(indent)
	}
	picked := imgui.SelectableBoolV(
		label,
		active,
		imgui.SelectableFlagsSpanAllColumns|imgui.SelectableFlags(imgui.SelectableFlagsSelectOnNav),
		imgui.NewVec2(0, 0),
	)
	if indent > 0 {
		imgui.UnindentV(indent)
	}
	copiedHash := false
	copiedPath := false
	if active {
		if imgui.Shortcut(imgui.KeyChord(imgui.ModCtrl | imgui.KeyC)) {
			copiedHash = true
		}
		if imgui.Shortcut(imgui.KeyChord(imgui.ModCtrl | imgui.ModShift | imgui.KeyC)) {
			copiedPath = true
		}
		if imgui.Shortcut(imgui.KeyChord(imgui.KeySpace)) {
			a.toggleExport(id)
		}
	}
	if imgui.IsItemClickedV(imgui.MouseButtonRight) {
		io := imgui.CurrentIO()
		if io.KeyShift() {
			copiedPath = true
		} else {
			copiedHash = true
		}
	}
	if copiedHash || copiedPath {
		var text string
		if copiedPath {
			text = a.gameData.LookupHash(id.Name)
		} else {
			text = id.Name.String()
		}
		a.lastBrowserItemCopiedIndex = row
		a.lastBrowserItemCopiedText = text
		a.lastBrowserItemCopiedTime = imgui.Time()
		imgui.SetClipboardText(text)
	}
	if !ttExport && imgui.IsItemHovered() {
		var text strings.Builder
		if a.lastBrowserItemCopiedIndex == row &&
			imgui.Time()-a.lastBrowserItemCopiedTime < 1 {
			fmt.Fprintf(&text, "%v Copied '%v'\n", fnt.I.Check, a.lastBrowserItemCopiedText)
		} else {
			copyShiftStr := ""
			if name, ok := a.gameData.Hashes[id.Name]; ok {
				fmt.Fprintf(&text, "Name: %v, hash=%v\n", name, id.Name)
				copyShiftStr = " (+Shift to copy path instead of hash)"
			} else {
				fmt.Fprintf(&text, "Name: hash=%v (no name known yet)\n", id.Name)
			}
			fmt.Fprintf(&text, "Type: %v, hash=%v\n", a.gameData.LookupHash(id.Type), id.Type)
			if isArmorPart {
				fmt.Fprintf(&text, "Armor piece: %v\n", armorLabel)
			}
			fmt.Fprintf(&text, "%v Select to preview\n", fnt.I.Preview)
			fmt.Fprintf(&text, "%v Right-click or Ctrl+C to copy name hash to clipboard%s\n", fnt.I.ContentCopy, copyShiftStr)
			fmt.Fprintf(&text, "%v Down/up arrow keys to select next/previous\n", fnt.I.UnfoldMore)
			fmt.Fprintf(&text, "%v Use the checkbox or space key to select/deselect for export\n", fnt.I.FileExport)
		}
		imutils.SetTooltip(text.String())
	}
	imgui.TableNextColumn()
	typ := a.gameData.LookupHash(id.Type)
	imgui.TextUnformatted(typ)
	// fork item 53: sizes (list and tree)
	raw := sumSizes(fileParts(a.gameData.DataDir, id))
	if imgui.TableSetColumnIndex(int32(sizeCol)) {
		imgui.TextUnformatted(humanBytes(raw))
	}
	if imgui.TableSetColumnIndex(int32(exportCol)) {
		imgui.TextUnformatted(a.exportCellText(typ, raw))
	}
	return picked
}
