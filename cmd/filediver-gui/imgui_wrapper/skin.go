// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package imgui_wrapper

/*
typedef struct ImGuiContext ImGuiContext;
typedef struct ImGuiWindow ImGuiWindow;
typedef struct { int Size; int Capacity; ImGuiWindow **Data; } ImVector_ImGuiWindowPtr;
ImVector_ImGuiWindowPtr wrap_ImGuiContext_GetWindows(ImGuiContext *self);
*/
import "C"
import (
	"errors"
	"fmt"
	"os"
	"unsafe"

	"github.com/AllenDang/cimgui-go/imgui"
	"golang.org/x/image/font/sfnt"

	fnt "github.com/xypwn/filediver/cmd/filediver-gui/fonts"
)

// Look is how the interface is drawn: a skin, plus the user's changes to it (FORK.md 190).
// The zero value is Filediver's own look.
type Look struct {
	Skin     string     // Skin.ID, "" = Filediver's own look; unknown IDs count as ""
	Accent   [3]float32 // accent colour instead of the skin's own, all 0 = the skin's own
	NoFrames bool       // leave out the skin's corner marks and menu ruler
	FontFile string     // TTF/OTF for the interface text, "" = the built-in one
}

// Skin is a selectable set of colours and shapes. All of them are drawn here,
// from numbers: a skin holds no pictures or fonts.
type Skin struct {
	ID, Name, About string
	base            imgui.Vec4 // darkest surface; the other surfaces are mixed from base and text
	text            imgui.Vec4
	accent          imgui.Vec4
}

func rgb(hex uint32) imgui.Vec4 {
	return imgui.NewVec4(float32(hex>>16&0xff)/255, float32(hex>>8&0xff)/255, float32(hex&0xff)/255, 1)
}

var skins = []Skin{
	{Name: "Filediver", About: "Filediver's own look"},
	{
		ID: "field-console", Name: "Field Console",
		About: "Square panels in dark olive with signal orange, like a radio set in a field kit",
		base:  rgb(0x12150f), text: rgb(0xe6e8dc), accent: rgb(0xe8782a),
	},
	{
		ID: "night-watch", Name: "Night Watch",
		About: "Square panels in blue-black with sea green, for dark rooms",
		base:  rgb(0x0c1218), text: rgb(0xd8e4e8), accent: rgb(0x35b59c),
	},
}

// Skins returns the skins to choose from; the first one is Filediver's own look.
func Skins() []Skin { return skins }

// SkinByID returns Filediver's own look for an ID it does not know.
func SkinByID(id string) Skin {
	for _, s := range skins {
		if s.ID == id {
			return s
		}
	}
	return skins[0]
}

// accent returns the skin's accent colour, or the one the user chose.
func (l Look) accent() imgui.Vec4 {
	if l.Accent != ([3]float32{}) {
		return imgui.NewVec4(l.Accent[0], l.Accent[1], l.Accent[2], 1)
	}
	return SkinByID(l.Skin).accent
}

// SkinAccent returns the skin's own accent colour.
func (s Skin) SkinAccent() [3]float32 { return [3]float32{s.accent.X, s.accent.Y, s.accent.Z} }

func mixColor(a, b imgui.Vec4, t float32) imgui.Vec4 {
	return imgui.NewVec4(a.X+(b.X-a.X)*t, a.Y+(b.Y-a.Y)*t, a.Z+(b.Z-a.Z)*t, 1)
}

func withAlpha(c imgui.Vec4, a float32) imgui.Vec4 {
	c.W = a
	return c
}

// skinColors returns the colours a skin changes. Colours it leaves out stay as in the dark style.
func skinColors(s Skin, accent imgui.Vec4) map[imgui.Col]imgui.Vec4 {
	surface := func(t float32) imgui.Vec4 { return mixColor(s.base, s.text, t) }
	// Text has to stay readable on accent-coloured areas, so they are the accent mixed into the base.
	tint := func(t float32) imgui.Vec4 { return mixColor(s.base, accent, t) }
	return map[imgui.Col]imgui.Vec4{
		imgui.ColText:                      s.text,
		imgui.ColTextDisabled:              surface(0.52),
		imgui.ColWindowBg:                  surface(0.03),
		imgui.ColChildBg:                   withAlpha(s.base, 0),
		imgui.ColPopupBg:                   withAlpha(surface(0.05), 0.98),
		imgui.ColBorder:                    surface(0.22),
		imgui.ColFrameBg:                   surface(0.11),
		imgui.ColFrameBgHovered:            tint(0.28),
		imgui.ColFrameBgActive:             tint(0.38),
		imgui.ColTitleBg:                   s.base,
		imgui.ColTitleBgActive:             surface(0.08),
		imgui.ColTitleBgCollapsed:          s.base,
		imgui.ColMenuBarBg:                 surface(0.07),
		imgui.ColScrollbarBg:               withAlpha(s.base, 0.6),
		imgui.ColScrollbarGrab:             surface(0.26),
		imgui.ColScrollbarGrabHovered:      surface(0.36),
		imgui.ColScrollbarGrabActive:       accent,
		imgui.ColCheckMark:                 accent,
		imgui.ColCheckboxSelectedBg:        tint(0.22),
		imgui.ColSliderGrab:                mixColor(accent, s.base, 0.2),
		imgui.ColSliderGrabActive:          accent,
		imgui.ColButton:                    surface(0.17),
		imgui.ColButtonHovered:             tint(0.42),
		imgui.ColButtonActive:              tint(0.55),
		imgui.ColHeader:                    tint(0.30),
		imgui.ColHeaderHovered:             tint(0.42),
		imgui.ColHeaderActive:              tint(0.52),
		imgui.ColSeparator:                 surface(0.22),
		imgui.ColSeparatorHovered:          tint(0.7),
		imgui.ColSeparatorActive:           accent,
		imgui.ColResizeGrip:                surface(0.22),
		imgui.ColResizeGripHovered:         tint(0.7),
		imgui.ColResizeGripActive:          accent,
		imgui.ColInputTextCursor:           accent,
		imgui.ColTab:                       surface(0.06),
		imgui.ColTabHovered:                tint(0.42),
		imgui.ColTabSelected:               surface(0.16),
		imgui.ColTabSelectedOverline:       accent,
		imgui.ColTabDimmed:                 s.base,
		imgui.ColTabDimmedSelected:         surface(0.11),
		imgui.ColTabDimmedSelectedOverline: surface(0.35),
		imgui.ColDockingPreview:            withAlpha(accent, 0.5),
		imgui.ColDockingEmptyBg:            s.base,
		imgui.ColPlotLines:                 surface(0.65),
		imgui.ColPlotLinesHovered:          accent,
		imgui.ColPlotHistogram:             tint(0.6),
		imgui.ColPlotHistogramHovered:      accent,
		imgui.ColTableHeaderBg:             surface(0.12),
		imgui.ColTableBorderStrong:         surface(0.26),
		imgui.ColTableBorderLight:          surface(0.16),
		imgui.ColTableRowBgAlt:             withAlpha(s.text, 0.035),
		imgui.ColTextLink:                  mixColor(accent, s.text, 0.25),
		imgui.ColTextSelectedBg:            withAlpha(accent, 0.4),
		imgui.ColTreeLines:                 surface(0.26),
		imgui.ColDragDropTarget:            accent,
		imgui.ColDragDropTargetBg:          withAlpha(accent, 0.12),
		imgui.ColUnsavedMarker:             accent,
		imgui.ColNavCursor:                 accent,
		imgui.ColNavWindowingDimBg:         withAlpha(s.base, 0.6),
		imgui.ColModalWindowDimBg:          withAlpha(s.base, 0.6),
	}
}

// applyLook changes style (before it is scaled) to the look. Filediver's own look changes nothing.
func applyLook(style *imgui.Style, look Look) {
	s := SkinByID(look.Skin)
	if s.ID == "" {
		return
	}
	colors := style.Colors()
	for i, c := range skinColors(s, look.accent()) {
		colors[i] = c
	}
	style.SetColors(&colors)

	style.SetFrameRounding(0)
	style.SetWindowRounding(0)
	style.SetChildRounding(0)
	style.SetPopupRounding(0)
	style.SetGrabRounding(0)
	style.SetScrollbarRounding(0)
	style.SetTabRounding(0)
	style.SetFrameBorderSize(1) // empty checkboxes are hard to see without it
	style.SetTabBarOverlineSize(2)
	style.SetSeparatorTextBorderSize(1)
}

// allWindows returns ImGui's windows, back to front. The generated Context.Windows cannot be used:
// it takes the address of the list for a window, but keeps the length of the whole list.
func allWindows() []*imgui.Window {
	v := C.wrap_ImGuiContext_GetWindows(reinterpretCast[*C.ImGuiContext](imgui.CurrentContext().CData))
	list := unsafe.Slice(v.Data, int(v.Size))
	windows := make([]*imgui.Window, len(list))
	for i := range list {
		windows[i] = imgui.NewWindowFromC(list[i])
	}
	return windows
}

// drawFrames adds the skin's corner marks to every panel, and a ruler under the main menu.
// Runs after all windows were drawn, so the marks sit on top.
func drawFrames(look Look, scale float32) {
	if SkinByID(look.Skin).ID == "" || look.NoFrames {
		return
	}
	accent := look.accent()
	mark := imgui.ColorConvertFloat4ToU32(withAlpha(accent, 0.85))
	tick := imgui.ColorConvertFloat4ToU32(withAlpha(accent, 0.45))
	thick := max(2, float32(int(2*scale)))
	inset := max(1, float32(int(scale))) // the window border

	for _, w := range allWindows() {
		if !w.Active() || w.Hidden() || w.IsFallbackWindow() {
			continue
		}
		flags := w.Flags()
		docked := w.DockIsActive()
		if flags&imgui.WindowFlagsTooltip != 0 || (flags&imgui.WindowFlagsChildWindow != 0 && !docked) {
			continue
		}
		p, size := w.Pos(), w.Size()
		end := imgui.NewVec2(p.X+size.X, p.Y+size.Y)
		dl := w.DrawList()
		rect := func(x0, y0, x1, y1 float32, col uint32) {
			dl.AddRectFilled(imgui.NewVec2(x0, y0), imgui.NewVec2(x1, y1), col)
		}
		if flags&imgui.WindowFlagsNoTitleBar != 0 && !docked {
			if flags&imgui.WindowFlagsMenuBar == 0 {
				continue // menus, combo lists and the windows that hold docked panels
			}
			// Ruler on the lower edge of the menu bar: a line, with a longer mark every fifth step.
			bottom := p.Y + imgui.FrameHeight() - inset
			dl.PushClipRectV(p, end, false)
			rect(p.X+inset, bottom-thick, end.X-inset, bottom, mark)
			step := 12 * scale
			for i, x := 0, end.X-step; x > p.X+size.X*0.6; i, x = i+1, x-step {
				h := 3 * scale
				if i%5 == 0 {
					h = 7 * scale
				}
				rect(x, bottom-thick-h, x+max(1, scale), bottom-thick, tick)
			}
			dl.PopClipRect()
			continue
		}
		// Marks in two opposite corners, small enough to stay inside the window's padding.
		l := min(14*scale, size.X/4, size.Y/4)
		dl.PushClipRectV(p, end, false)
		p, end = imgui.NewVec2(p.X+inset, p.Y+inset), imgui.NewVec2(end.X-inset, end.Y-inset)
		rect(p.X, p.Y, p.X+l, p.Y+thick, mark)
		rect(p.X, p.Y, p.X+thick, p.Y+l, mark)
		rect(end.X-l, end.Y-thick, end.X, end.Y, mark)
		rect(end.X-thick, end.Y-l, end.X, end.Y, mark)
		dl.PopClipRect()
	}
}

const maxFontFileSize = 64 << 20

// ReadFontFile reads a TTF or OTF file and checks that it can be used for the interface text.
// ImGui stops the program on a font it cannot read, so nothing unchecked may reach it.
func ReadFontFile(path string) ([]byte, error) {
	st, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() {
		return nil, fmt.Errorf("%v is not a file", path)
	}
	if st.Size() > maxFontFileSize {
		return nil, fmt.Errorf("%v is too big for a font", path)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if err := checkFont(b); err != nil {
		return nil, fmt.Errorf("%v: %w", path, err)
	}
	return b, nil
}

func checkFont(b []byte) error {
	f, err := sfnt.Parse(b)
	if err != nil {
		return fmt.Errorf("not a usable TTF or OTF font: %w", err)
	}
	var buf sfnt.Buffer
	for r := rune('!'); r <= '~'; r++ {
		i, err := f.GlyphIndex(&buf, r)
		if err != nil {
			return fmt.Errorf("not a usable font: %w", err)
		}
		if i == 0 {
			return fmt.Errorf("the font has no %q", r)
		}
		if _, err := f.LoadGlyph(&buf, i, 64*16, nil); err != nil {
			return fmt.Errorf("not a usable font: %q: %w", r, err)
		}
	}
	return nil
}

// setTextFont makes the font in file the interface's text font, "" = the built-in one.
// Characters the font lacks come from the built-in one. On an error the built-in font is used.
func setTextFont(file string) error {
	RemoveFont("text-fallback")
	var err error
	if file != "" {
		var b []byte
		if b, err = ReadFontFile(file); err == nil {
			AddFont("default", FontSpec{Order: -999, TtfData: b})
			AddFont("text-fallback", FontSpec{Order: -998, TtfData: fnt.TextFont, MergeWithIds: []string{"default"}})
			return nil
		}
		err = errors.Join(errors.New("the interface font could not be used, the built-in one is shown"), err)
	}
	AddFont("default", FontSpec{Order: -999, TtfData: fnt.TextFont})
	return err
}
