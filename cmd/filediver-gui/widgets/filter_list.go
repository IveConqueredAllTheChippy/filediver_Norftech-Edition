package widgets

import (
	"fmt"
	"math"
	"strings"

	"github.com/AllenDang/cimgui-go/imgui"
	fnt "github.com/xypwn/filediver/cmd/filediver-gui/fonts"
	"github.com/xypwn/filediver/cmd/filediver-gui/imutils"
	"github.com/xypwn/filediver/cmd/filediver-gui/textutils"
)

// FilterListButton draws a filter's button; pressing it opens the filter as a
// drop-down under the button (fork: no separate window). windowOpen is set
// while the drop-down is open. Draw the drop-down right after with
// [FilterListWindow] using the same title.
func FilterListButton[T comparable](title string, windowOpen *bool, sel map[T]struct{}) bool {
	var label strings.Builder
	label.WriteString(fnt.I.FilterList)
	label.WriteString(" ")
	label.WriteString(title)
	if len(sel) > 0 {
		fmt.Fprintf(&label, " (%v)", len(sel))
	}
	label.WriteString(" ")
	label.WriteString(fnt.I.ArrowDropDown)
	pressed := imgui.Button(label.String() + "##" + title)
	if pressed {
		imgui.OpenPopupStr(filterPopupID(title)) // opens at the mouse, under the button
	}
	*windowOpen = imgui.IsPopupOpenStr(filterPopupID(title))
	if len(sel) > 0 {
		imutils.SetItemTooltip(fmt.Sprintf("%v filter: %v ticked. Click to change", title, len(sel)))
	} else {
		imutils.SetItemTooltip("Filter by " + strings.ToLower(title))
	}
	return pressed
}

func filterPopupID(title string) string { return "##filterlist " + title }

type FilterListSection[T comparable] struct {
	Title string // empty string for no title
	Items []T
}

// FilterListWindow shows a searchable list
// of items with checkboxes and a "deselect all"
// button, as the drop-down of the [FilterListButton]
// with the same title (fork: it was a separate window).
// You may use NextWindowXXX before this function.
// Returns true if a selection was changed.
// Searches through searchText for each item.
// drawItem should draw an item using selected
// as selection state and modifying selected
// if the selection state was changed.
func FilterListWindow[T comparable](title string, windowOpen *bool, searchHint string, queryBuf *string, sections []FilterListSection[T], sel *map[T]struct{}, searchText func(x T) string, drawItem func(x T, selected *bool)) bool {
	if !imgui.BeginPopup(filterPopupID(title)) {
		imgui.CurrentContext().NextWindowData().SetHasFlags(0)
		*windowOpen = false
		return false
	}
	defer imgui.EndPopup()
	*windowOpen = true

	changed := false

	imgui.BeginDisabledV(len(*sel) == 0)
	if imgui.Button("Deselect all") {
		for k := range *sel {
			delete(*sel, k)
		}
		changed = true
	}
	imgui.Separator()
	imgui.EndDisabled()

	type match struct {
		item   T
		drawFn func(x T, selected *bool)
	}
	var matches []match

	imgui.SetNextItemWidth(-math.SmallestNonzeroFloat32)
	imgui.InputTextWithHint("##search", fnt.I.Search+" "+searchHint, queryBuf, 0, nil)

	queryMatcher := textutils.NewQuery(*queryBuf)

	defer imgui.EndChild()
	if !imgui.BeginChildStr("##list") {
		return false
	}

	for _, sec := range sections {
		matches = matches[:0]
		for _, item := range sec.Items {
			if queryMatcher.MatchesAny(searchText(item)) {
				matches = append(matches, match{item, drawItem})
			}
		}

		if sec.Title != "" && len(matches) > 0 {
			imgui.TextUnformatted(sec.Title)
		}
		for i, item := range matches {
			_, checked := (*sel)[item.item]
			prevChecked := checked
			imgui.PushIDInt(int32(i))
			drawItem(item.item, &checked)
			imgui.PopID()
			if checked != prevChecked {
				if checked {
					(*sel)[item.item] = struct{}{}
				} else {
					delete(*sel, item.item)
				}
				changed = true
			}
		}
	}
	return changed
}
