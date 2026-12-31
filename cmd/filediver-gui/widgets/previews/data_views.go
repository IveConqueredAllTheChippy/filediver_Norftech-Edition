// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package previews

// Views for fonts, texture atlases, camera shakes, table files and collision shapes
// (FORK.md 216-217). They are extra tabs in front of the inspect view, so the readable tree,
// names, text and hex stay one click away.

import (
	"errors"
	"fmt"
	"image"
	"math"
	"path"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/AllenDang/cimgui-go/imgui"
	fnt "github.com/xypwn/filediver/cmd/filediver-gui/fonts"
	"github.com/xypwn/filediver/cmd/filediver-gui/imutils"
	"github.com/xypwn/filediver/cmd/filediver-gui/textutils"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/camera_shake"
	"github.com/xypwn/filediver/stingray/font"
	"github.com/xypwn/filediver/stingray/picture"
	"github.com/xypwn/filediver/stingray/tables"
	"github.com/xypwn/filediver/stingray/texture_atlas"
)

// InspectTab is a view of its own in front of the inspect view's tabs.
type InspectTab struct {
	Title string
	Draw  func()
	Free  func() // may be nil
}

// AddTabs puts views in front of the others and opens the first.
func (pv *InspectPreview) AddTabs(tabs ...InspectTab) {
	pv.extra = append(pv.extra, tabs...)
	pv.openExtra = len(pv.extra) > 0
}

func (pv *InspectPreview) freeTabs() {
	for _, t := range pv.extra {
		if t.Free != nil {
			t.Free()
		}
	}
	pv.extra = nil
}

func (pv *InspectPreview) drawExtraTabs() {
	for i, t := range pv.extra {
		flags := imgui.TabItemFlagsNone
		if i == 0 && pv.openExtra {
			flags = imgui.TabItemFlagsSetSelected
		}
		if imgui.BeginTabItemV(fmt.Sprintf("%v###extra%v", t.Title, i), nil, flags) {
			t.Draw()
			imgui.EndTabItem()
		}
	}
	pv.openExtra = false
}

// addDataViews adds the views that fit the file. A view that cannot be made says why on its
// tab; the rest of the inspect view shows what can be read anyway.
func (pv *AutoPreview) addDataViews(id stingray.FileID, main []byte) {
	read := func(id stingray.FileID, typ stingray.DataType) ([]byte, error) {
		b, ok, err := pv.getResourceGenerator(false)(id, typ)
		if err == nil && !ok {
			err = errors.New("no such file")
		}
		return b, err
	}
	failed := func(title string, err error) InspectTab {
		return InspectTab{Title: title, Draw: func() { imutils.TextError(err) }}
	}
	in := pv.previews.inspect
	switch typ := pv.lookupHash(id.Type); {
	case typ == "physics":
		if pv.previews.unit.LoadPhysics(id.Name) {
			in.AddTabs(InspectTab{Title: "Collision", Draw: func() {
				pv.previews.unit.drawCollisionOptions()
				pv.previews.unit.Draw("collision")
			}, Free: func() {
				if pv.previews.unit.collision.only {
					pv.previews.unit.Clear()
				}
			}})
		}
	case typ == "camera_shake":
		if s, err := camera_shake.Load(main); err != nil {
			in.AddTabs(failed("Shake", err))
		} else {
			in.AddTabs(newShakeView(s))
		}
	case typ == "font":
		f, err := font.Load(main)
		if f == nil {
			in.AddTabs(failed("Letters", err))
		} else if len(f.Glyphs) > 0 {
			in.AddTabs(newFontView(read, id.Name, pv.hashes[id.Name], pv.lookupHash, f)...)
		}
	case typ == "texture_atlas":
		if pics, err := texture_atlas.Load(main); err != nil {
			in.AddTabs(failed("Pictures", err))
		} else if len(pics) > 0 {
			in.AddTabs(newAtlasView(read, pics, pv.lookupHash)...)
		}
	case tables.Has(typ):
		list, err := tables.Read(typ, main, tables.Names{Hash: pv.lookupHash, Thin: pv.lookupThinHash})
		if err != nil {
			return // the inspect view notes what it could not read
		}
		for _, t := range list {
			in.AddTabs(newTableView(t))
		}
	}
}

// tableView is a table that can be searched and sorted. Rows are only made when they are
// needed: the level tags have over 200,000.
type tableView struct {
	t        tables.Table
	filter   string
	shown    []int32 // nil: all rows in order
	cells    [][]string
	sortCol  int
	sortDesc bool
	scrollUp bool
}

func newTableView(t tables.Table) InspectTab {
	v := &tableView{t: t, sortCol: -1}
	title := strings.ReplaceAll(t.Name, "-", " ")
	return InspectTab{Title: strings.ToUpper(title[:1]) + title[1:], Draw: v.draw}
}

func (v *tableView) row(i int) []string {
	if v.cells != nil {
		return v.cells[i]
	}
	return v.t.Row(i)
}

func (v *tableView) update() {
	v.shown, v.scrollUp = nil, true
	if strings.TrimSpace(v.filter) == "" && v.sortCol < 0 {
		return
	}
	if v.cells == nil {
		cells := make([][]string, v.t.N)
		for i := range cells {
			cells[i] = v.t.Row(i)
		}
		v.cells = cells
	}
	q := textutils.NewQuery(v.filter)
	v.shown = make([]int32, 0, v.t.N)
	for i, r := range v.cells {
		if strings.TrimSpace(v.filter) == "" || q.MatchesAny(r...) {
			v.shown = append(v.shown, int32(i))
		}
	}
	if v.sortCol >= 0 {
		sortRows(v.shown, v.cells, v.sortCol, v.sortDesc)
	}
}

// sortRows sorts row numbers by a column: numbers by value and before text, empty cells last.
func sortRows(rows []int32, cells [][]string, col int, desc bool) {
	type key struct {
		class int // 0 number, 1 text, 2 empty
		num   float64
		text  string
	}
	keys := make(map[int32]key, len(rows))
	for _, r := range rows {
		s := cells[r][col]
		k := key{class: 1, text: strings.ToLower(s)}
		if s == "" {
			k.class = 2
		} else if f, err := strconv.ParseFloat(s, 64); err == nil && !math.IsNaN(f) {
			k = key{num: f}
		}
		keys[r] = k
	}
	slices.SortStableFunc(rows, func(a, b int32) int {
		x, y := keys[a], keys[b]
		if x.class == 2 || y.class == 2 {
			return x.class/2 - y.class/2
		}
		c := x.class - y.class
		if c == 0 && x.num != y.num {
			c = 1
			if x.num < y.num {
				c = -1
			}
		}
		if c == 0 {
			c = strings.Compare(x.text, y.text)
		}
		if desc {
			c = -c
		}
		return c
	})
}

func (v *tableView) draw() {
	imgui.TextUnformatted(v.t.Title)
	imgui.SetNextItemWidth(imgui.ContentRegionAvail().X - imutils.S(130))
	if imgui.InputTextWithHint("##filter", fnt.I.Search+" Filter...", &v.filter, 0, nil) {
		v.update()
	}
	n := v.t.N
	if v.shown != nil {
		n = len(v.shown)
	}
	imgui.SameLine()
	imutils.Textf("%v rows", n)

	const flags = imgui.TableFlagsResizable | imgui.TableFlagsBordersInnerV | imgui.TableFlagsRowBg | imgui.TableFlagsScrollY |
		imgui.TableFlagsScrollX | imgui.TableFlagsSortable | imgui.TableFlagsSortTristate | imgui.TableFlagsHideable
	if !imgui.BeginTableV("##table", int32(len(v.t.Columns)), flags, imgui.NewVec2(0, 0), 0) {
		return
	}
	defer imgui.EndTable()
	for i, c := range v.t.Columns {
		imgui.TableSetupColumnV(c, imgui.TableColumnFlagsWidthFixed, v.width(i), imgui.ID(i))
	}
	imgui.TableSetupScrollFreeze(0, 1)
	if specs := imgui.TableGetSortSpecs(); specs != nil && specs.SpecsDirty() {
		col, desc := -1, false
		if specs.SpecsCount() > 0 {
			col, desc = int(specs.Specs().ColumnUserID()), specs.Specs().SortDirection() == imgui.SortDirectionDescending
		}
		if col != v.sortCol || desc != v.sortDesc {
			v.sortCol, v.sortDesc = col, desc
			v.update()
		}
		specs.SetSpecsDirty(false)
	}
	imgui.TableHeadersRow()
	if v.scrollUp {
		imgui.SetScrollYFloat(0)
		v.scrollUp = false
	}
	clipper := imgui.NewListClipper()
	clipper.Begin(int32(n))
	for clipper.Step() {
		for i := clipper.DisplayStart(); i < clipper.DisplayEnd(); i++ {
			at := int(i)
			if v.shown != nil {
				at = int(v.shown[i])
			}
			row := v.row(at)
			imgui.TableNextRow()
			for c, s := range row {
				imgui.TableNextColumn()
				imgui.TextUnformatted(s)
				if s != "" && imgui.IsItemClickedV(imgui.MouseButtonRight) {
					if imgui.CurrentIO().KeyShift() {
						s = strings.Join(row, "\t")
					}
					imgui.SetClipboardText(s)
				}
				if c == 0 {
					imgui.SetItemTooltip("Right-click a cell to copy it, with Shift the whole row")
				}
			}
		}
	}
	clipper.End()
	clipper.Destroy()
}

// width guesses a column's width from the first rows.
func (v *tableView) width(col int) float32 {
	longest := len(v.t.Columns[col]) + 3
	for i := range min(v.t.N, 30) {
		longest = max(longest, len(v.row(i)[col]))
	}
	return min(float32(longest)*imgui.FontSize()*0.55, imutils.S(420))
}

// fontView shows a font's letters and writes with them.
type fontView struct {
	f      *font.Font
	pic    *ImagePreview
	glyphs map[rune]font.Glyph
	kern   map[[2]rune]float32
	text   string
	scale  float32
}

func newFontView(read picture.ReadFunc, id stingray.Hash, name string, lookup func(stingray.Hash) string, f *font.Font) []InspectTab {
	v := &fontView{f: f, glyphs: map[rune]font.Glyph{}, kern: map[[2]rune]float32{}, scale: 1}
	for _, g := range f.Glyphs {
		v.glyphs[g.Rune] = g
	}
	for _, k := range f.Kerning {
		v.kern[[2]rune{k.Left, k.Right}] = k.Distance
	}
	v.text = v.sample()
	list := newTableView(tables.Table{Name: "characters", Title: "Every character of the font and its place in the picture",
		Columns: []string{"character", "code", "x", "y", "width", "height", "x offset", "y offset", "advance"}, N: len(f.Glyphs),
		Row: func(i int) []string {
			g := f.Glyphs[i]
			n := func(v float32) string { return strconv.FormatFloat(float64(v), 'g', 5, 32) }
			return []string{string(g.Rune), fmt.Sprintf("U+%04X", g.Rune), n(g.X), n(g.Y), n(g.Width), n(g.Height), n(g.XOff), n(g.YOff), n(g.Advance)}
		}})
	h, err := picture.FontTexture(read, id, name, f)
	var img *image.NRGBA
	if err == nil {
		img, err = picture.Texture(read, h)
	}
	if err != nil {
		return []InspectTab{{Title: "Letters", Draw: func() { imutils.TextError(err) }}, list}
	}
	img, _ = picture.Letters(img, lookup(h))
	v.pic = NewImagePreview()
	v.pic.Flags = LinearFilteringButton
	v.pic.LoadImages([]image.Image{img})
	info := fmt.Sprintf("%v letters, size %v, picture %v x %v: %v", len(f.Glyphs), f.Size, f.Width, f.Height, lookup(h))
	v.pic.DrawInfo = func() { imgui.TextUnformatted(info) }
	return []InspectTab{
		{Title: "Try it", Draw: v.draw, Free: v.pic.Delete},
		{Title: "Letters", Draw: func() { v.pic.Draw("letters") }},
		list,
	}
}

// sample is a first text the font has letters for.
func (v *fontView) sample() string {
	for _, s := range []string{"The quick brown fox jumps over the lazy dog\nTHE QUICK BROWN FOX JUMPS OVER THE LAZY DOG\n0123456789", "0123456789"} {
		ok := true
		for _, r := range s {
			_, has := v.glyphs[r]
			ok = ok && (has || r == '\n' || r == ' ')
		}
		if ok {
			return s
		}
	}
	var out []rune
	for _, g := range v.f.Glyphs {
		if g.Width > 0 && len(out) < 60 {
			out = append(out, g.Rune)
			if len(out)%20 == 0 {
				out = append(out, '\n')
			}
		}
	}
	return string(out)
}

// placedGlyph is a letter's corner on the page, in font pixels.
type placedGlyph struct {
	g    font.Glyph
	x, y float32
}

// layout sets a text line by line; missing counts characters the font does not have.
func (v *fontView) layout(text string) (out []placedGlyph, w, h float32, missing int) {
	base := v.f.Base()
	line := max(v.f.LineHeight, v.f.Size, 1)
	var x, y float32
	var last rune
	for _, r := range text {
		if r == '\n' {
			x, last = 0, 0
			y += line
			continue
		}
		g, ok := v.glyphs[r]
		if !ok {
			if r == ' ' {
				x += v.f.Size / 4
			} else {
				missing++
			}
			continue
		}
		x += v.kern[[2]rune{last, r}]
		out = append(out, placedGlyph{g, x + g.XOff, y + base + g.YOff})
		x += g.Advance
		w = max(w, x)
		last = r
	}
	return out, w, y + line, missing
}

func (v *fontView) draw() {
	imgui.InputTextMultiline("##text", &v.text, imgui.NewVec2(imgui.ContentRegionAvail().X, imgui.TextLineHeight()*4), 0, nil)
	imgui.SetNextItemWidth(imutils.S(200))
	imgui.SliderFloatV("Size", &v.scale, 0.1, 8, "%.2f x", imgui.SliderFlagsLogarithmic)
	placed, w, h, missing := v.layout(v.text)
	if missing > 0 {
		imgui.SameLine()
		imutils.Textcf(imgui.NewVec4(0.9, 0.75, 0.3, 1), "The font lacks %v of these characters", missing)
	}
	if imgui.BeginChildStrV("##page", imgui.NewVec2(0, 0), 0, imgui.WindowFlagsHorizontalScrollbar) {
		pos := imgui.CursorScreenPos()
		pic := v.pic.Images[0]
		dl := imgui.WindowDrawList()
		for _, p := range placed {
			lo := imgui.NewVec2(pos.X+p.x*v.scale, pos.Y+p.y*v.scale)
			hi := imgui.NewVec2(lo.X+p.g.Width*v.scale, lo.Y+p.g.Height*v.scale)
			dl.AddImageV(pic.textureRef, lo, hi,
				imgui.NewVec2(p.g.X/pic.size.X, p.g.Y/pic.size.Y),
				imgui.NewVec2((p.g.X+p.g.Width)/pic.size.X, (p.g.Y+p.g.Height)/pic.size.Y), 0xffffffff)
		}
		imgui.Dummy(imgui.NewVec2(w*v.scale, h*v.scale))
	}
	imgui.EndChild()
}

// atlasView shows the small pictures of a texture atlas.
type atlasView struct {
	pics   []texture_atlas.Picture
	names  []string
	sheets *ImagePreview // one per texture
	sheet  map[stingray.Hash]int
	filter string
	shown  []int
	size   float32
}

func newAtlasView(read picture.ReadFunc, pics []texture_atlas.Picture, lookup func(stingray.Hash) string) []InspectTab {
	v := &atlasView{pics: pics, sheet: map[stingray.Hash]int{}, size: 96, sheets: NewImagePreview()}
	var textures []stingray.Hash
	for i, p := range pics {
		v.names = append(v.names, lookup(p.Name))
		v.shown = append(v.shown, i)
		if _, ok := v.sheet[p.Atlas]; !ok {
			v.sheet[p.Atlas] = len(textures)
			textures = append(textures, p.Atlas)
		}
	}
	imgs := make([]image.Image, len(textures)) // nil: not read
	info := make([]string, len(textures))
	var wg sync.WaitGroup
	for i, h := range textures {
		wg.Add(1)
		go func() {
			defer wg.Done()
			img, err := picture.Texture(read, h)
			if err != nil {
				info[i] = fmt.Sprintf("Sheet %v of %v: %v did not read: %v", i+1, len(textures), lookup(h), err)
				return
			}
			imgs[i] = img
			info[i] = fmt.Sprintf("Sheet %v of %v: %v, %v x %v", i+1, len(textures), lookup(h), img.Rect.Dx(), img.Rect.Dy())
		}()
	}
	wg.Wait()
	v.sheets.Flags = LinearFilteringButton | IgnoreAlphaButton
	if len(textures) > 1 {
		v.sheets.Flags |= MultipleImages
	}
	v.sheets.LoadImages(imgs)
	for i := range v.sheets.Images {
		v.sheets.Images[i].DrawInfo = func() { imgui.TextUnformatted(info[i]) }
	}
	return []InspectTab{
		{Title: fmt.Sprintf("Pictures (%v)", len(pics)), Draw: v.draw, Free: v.sheets.Delete},
		{Title: fmt.Sprintf("Sheets (%v)", len(textures)), Draw: func() { v.sheets.Draw("sheets") }},
	}
}

func (v *atlasView) draw() {
	imgui.SetNextItemWidth(imgui.ContentRegionAvail().X - imutils.S(170))
	if imgui.InputTextWithHint("##filter", fnt.I.Search+" Filter...", &v.filter, 0, nil) {
		q := textutils.NewQuery(v.filter)
		v.shown = v.shown[:0]
		for i, n := range v.names {
			if strings.TrimSpace(v.filter) == "" || q.MatchesAny(n) {
				v.shown = append(v.shown, i)
			}
		}
	}
	imgui.SameLine()
	imgui.SetNextItemWidth(imutils.S(100))
	imgui.SliderFloatV("Size", &v.size, 32, 256, "%.0f", 0)
	if !imgui.BeginChildStrV("##grid", imgui.NewVec2(0, 0), 0, 0) {
		imgui.EndChild()
		return
	}
	cell := imutils.S(v.size)
	gap := imutils.S(8)
	label := imgui.TextLineHeight()
	cols := max(1, int(imgui.ContentRegionAvail().X/(cell+gap)))
	back, white := imgui.ColorU32Vec4(imgui.NewVec4(0.2, 0.2, 0.22, 1)), uint32(0xffffffff)
	clipper := imgui.NewListClipper()
	clipper.BeginV(int32((len(v.shown)+cols-1)/cols), cell+label+gap)
	for clipper.Step() {
		for row := clipper.DisplayStart(); row < clipper.DisplayEnd(); row++ {
			start := imgui.CursorScreenPos()
			for c := range cols {
				k := int(row)*cols + c
				if k >= len(v.shown) {
					break
				}
				i := v.shown[k]
				lo := imgui.NewVec2(start.X+float32(c)*(cell+gap), start.Y)
				hi := imgui.NewVec2(lo.X+cell, lo.Y+cell)
				dl := imgui.WindowDrawList()
				dl.AddRectFilled(lo, hi, back)
				v.drawPicture(i, lo, cell, white)
				name := path.Base(v.names[i])
				dl.PushClipRectV(lo, imgui.NewVec2(hi.X, hi.Y+label), true)
				dl.AddTextVec2(imgui.NewVec2(lo.X, hi.Y), imgui.ColorU32Vec4(imgui.NewVec4(0.8, 0.8, 0.8, 1)), name)
				dl.PopClipRect()
				imgui.SetCursorScreenPos(lo)
				imgui.PushIDInt(int32(i))
				if imgui.InvisibleButton("##pic", imgui.NewVec2(cell, cell+label)) {
					imgui.SetClipboardText(v.names[i])
				}
				if imgui.IsItemHovered() && imgui.BeginTooltip() {
					p := v.pics[i]
					imutils.Textf("%v\n%v x %v, click to copy the name\nPlain red, green and blue: the game puts its own colours there", v.names[i], p.Width, p.Height)
					big := imutils.S(300)
					at := imgui.CursorScreenPos()
					imgui.WindowDrawList().AddRectFilled(at, imgui.NewVec2(at.X+big, at.Y+big), back)
					v.drawPicture(i, at, big, white)
					imgui.Dummy(imgui.NewVec2(big, big))
					imgui.EndTooltip()
				}
				imgui.PopID()
			}
			imgui.SetCursorScreenPos(start)
			imgui.Dummy(imgui.NewVec2(1, cell+label+gap-imgui.CurrentStyle().ItemSpacing().Y))
		}
	}
	clipper.End()
	clipper.Destroy()
	imgui.EndChild()
}

// drawPicture fits one picture into a square.
func (v *atlasView) drawPicture(i int, at imgui.Vec2, size float32, col uint32) {
	p := v.pics[i]
	sheet := v.sheets.Images[v.sheet[p.Atlas]]
	if sheet.size == (imgui.Vec2{}) || p.Width <= 0 || p.Height <= 0 {
		return
	}
	s := size / float32(max(p.Width, p.Height))
	w, h := float32(p.Width)*s, float32(p.Height)*s
	lo := imgui.NewVec2(at.X+(size-w)/2, at.Y+(size-h)/2)
	imgui.WindowDrawList().AddImageV(sheet.textureRef, lo, imgui.NewVec2(lo.X+w, lo.Y+h),
		imgui.NewVec2(p.U, p.V), imgui.NewVec2(p.U+p.DU, p.V+p.DV), col)
}

// shakeView explains a camera shake, plots it and plays it on a drawn room.
type shakeView struct {
	s     *camera_shake.Shake
	words []string
	time  float32
	end   float32 // plotted seconds
	play  bool
}

func newShakeView(s *camera_shake.Shake) InspectTab {
	v := &shakeView{s: s, words: s.Describe(), end: s.Duration(), play: true}
	if s.Endless != 0 || !(v.end > 0) || v.end > 60 {
		v.end = 5
	}
	return InspectTab{Title: "Shake", Draw: v.draw}
}

var shakeColors = [6]imgui.Vec4{{X: 1, Y: 0.45, Z: 0.4, W: 1}, {X: 0.45, Y: 0.85, Z: 0.45, W: 1}, {X: 0.45, Y: 0.65, Z: 1, W: 1},
	{X: 1, Y: 0.75, Z: 0.3, W: 1}, {X: 0.3, Y: 0.85, Z: 0.85, W: 1}, {X: 0.85, Y: 0.55, Z: 1, W: 1}}

// at gives the six channels at a time: degrees and centimetres.
func (v *shakeView) at(t float32) (out [6]float32) {
	level := v.s.Level(t)
	for i, c := range v.s.Channels {
		if !c.Used() {
			continue
		}
		scale := float32(180 / math.Pi)
		if i >= 3 {
			scale = 100
		}
		out[i] = c.At(t) * level * scale
	}
	return out
}

func (v *shakeView) draw() {
	imgui.PushTextWrapPos()
	for _, s := range v.words {
		imgui.Bullet()
		imgui.TextUnformatted(s)
	}
	imgui.PopTextWrapPos()
	if v.play {
		v.time += imgui.CurrentIO().DeltaTime()
		if v.time > v.end+0.7 { // a short pause between rounds
			v.time = 0
		}
	}
	icon := fnt.I.PlayArrow
	if v.play {
		icon = fnt.I.Pause
	}
	if imgui.Button(icon) {
		v.play = !v.play
	}
	imgui.SameLine()
	shown := min(v.time, v.end)
	imgui.SetNextItemWidth(imgui.ContentRegionAvail().X - imutils.S(10))
	if imgui.SliderFloatV("##time", &shown, 0, v.end, "%.2f s", 0) {
		v.time, v.play = shown, false
	}
	avail := imgui.ContentRegionAvail()
	line := imgui.TextLineHeightWithSpacing()
	h := max(imutils.S(60), (avail.Y-3*line)/3)
	v.plot("Turning, in degrees", 0, imgui.NewVec2(avail.X, h))
	v.plot("Moving, in centimetres", 3, imgui.NewVec2(avail.X, h))
	imgui.TextUnformatted("What it does to the view (a wall 3 m away)")
	v.room(imgui.NewVec2(avail.X, h))
}

func (v *shakeView) plot(title string, first int, size imgui.Vec2) {
	imgui.TextUnformatted(title)
	for i := first; i < first+3; i++ {
		if v.s.Channels[i].Used() {
			imgui.SameLine()
			imutils.TextColored(shakeColors[i], camera_shake.ChannelNames[i])
		}
	}
	pos := imgui.CursorScreenPos()
	dl := imgui.WindowDrawList()
	dl.AddRectFilled(pos, pos.Add(size), imgui.ColorU32Vec4(imgui.NewVec4(0.1, 0.1, 0.11, 1)))
	n := max(2, min(1200, int(size.X)))
	points := make([][6]float32, n)
	var top float32
	for k := range points {
		points[k] = v.at(v.end * float32(k) / float32(n-1))
		for i := first; i < first+3; i++ {
			if a := float32(math.Abs(float64(points[k][i]))); a > top {
				top = a
			}
		}
	}
	mid := pos.Y + size.Y/2
	gray := imgui.ColorU32Vec4(imgui.NewVec4(0.4, 0.4, 0.4, 1))
	dl.AddLine(imgui.NewVec2(pos.X, mid), imgui.NewVec2(pos.X+size.X, mid), gray)
	if top > 0 {
		dl.PushClipRectV(pos, pos.Add(size), true)
		y := func(f float32) float32 { return mid - f/top*size.Y*0.46 }
		for i := first; i < first+3; i++ {
			if !v.s.Channels[i].Used() {
				continue
			}
			col := imgui.ColorU32Vec4(shakeColors[i])
			for k := 1; k < n; k++ {
				dl.AddLine(imgui.NewVec2(pos.X+size.X*float32(k-1)/float32(n-1), y(points[k-1][i])),
					imgui.NewVec2(pos.X+size.X*float32(k)/float32(n-1), y(points[k][i])), col)
			}
		}
		x := pos.X + size.X*min(v.time, v.end)/v.end
		dl.AddLine(imgui.NewVec2(x, pos.Y), imgui.NewVec2(x, pos.Y+size.Y), 0xffffffff)
		dl.AddTextVec2(imgui.NewVec2(pos.X+4, pos.Y+2), gray, strconv.FormatFloat(float64(top), 'g', 3, 32))
		dl.PopClipRect()
	}
	imgui.Dummy(size)
}

// room draws a grid on a wall as the shaken camera sees it.
func (v *shakeView) room(size imgui.Vec2) {
	var c [6]float32
	if v.time <= v.end {
		c = v.at(v.time)
	}
	pos := imgui.CursorScreenPos()
	dl := imgui.WindowDrawList()
	dl.PushClipRectV(pos, pos.Add(size), true)
	dl.AddRectFilled(pos, pos.Add(size), imgui.ColorU32Vec4(imgui.NewVec4(0.1, 0.1, 0.11, 1)))
	const distance = 3
	focal := size.Y / 2 / float32(math.Tan(math.Pi/6)) // 60 degrees high
	rad := func(d float32) float64 { return float64(d) * math.Pi / 180 }
	sinR, cosR := math.Sincos(rad(c[2]))
	project := func(x, y float64) (imgui.Vec2, bool) {
		// the wall point from the moved camera, then turned by yaw, pitch and roll
		x, y, z := x-float64(c[3])/100, y-float64(c[5])/100, distance-float64(c[4])/100
		s, k := math.Sincos(rad(c[0]))
		x, z = x*k+z*s, z*k-x*s
		s, k = math.Sincos(rad(c[1]))
		y, z = y*k-z*s, z*k+y*s
		if z < 0.05 {
			return imgui.Vec2{}, false
		}
		x, y = x*cosR+y*sinR, y*cosR-x*sinR
		return imgui.NewVec2(pos.X+size.X/2+float32(x/z)*focal, pos.Y+size.Y/2-float32(y/z)*focal), true
	}
	line := func(x0, y0, x1, y1 float64, col uint32) {
		a, okA := project(x0, y0)
		b, okB := project(x1, y1)
		if okA && okB {
			dl.AddLineArgs(a, b, col, 1.5)
		}
	}
	grid, cross := imgui.ColorU32Vec4(imgui.NewVec4(0.35, 0.45, 0.55, 1)), imgui.ColorU32Vec4(imgui.NewVec4(1, 0.8, 0.2, 1))
	for i := -12; i <= 12; i++ {
		g := float64(i) / 2
		line(g, -2, g, 2, grid)
		if i >= -4 && i <= 4 {
			line(-6, g, 6, g, grid)
		}
	}
	line(-0.25, 0, 0.25, 0, cross)
	line(0, -0.25, 0, 0.25, cross)
	dl.PopClipRect()
	imgui.Dummy(size)
}
