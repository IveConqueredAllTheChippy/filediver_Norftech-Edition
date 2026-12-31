// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package planetview

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strings"
	"sync"

	"github.com/AllenDang/cimgui-go/imgui"
	"github.com/go-gl/mathgl/mgl32"
	fnt "github.com/xypwn/filediver/cmd/filediver-gui/fonts"
	"github.com/xypwn/filediver/cmd/filediver-gui/imutils"
)

// galaxyView is the galaxy page of the window: camera, day and choices.
type galaxyView struct {
	war *War
	r   *galaxyRenderer
	err error // nothing can be shown

	source  any // game data read or being read
	loading bool
	mu      sync.Mutex
	done    *galaxyLoaded

	day     int
	shown   int // day the scene holds, -1: none
	playing bool
	ahead   float32 // part of a day played
	scene   galaxyScene
	names   [sectorCount]string

	x, y, zoom     float64 // middle of the view on the disc
	tilt, turn     float64
	flying         float32
	flyFrom, flyTo [3]float64 // x, y, zoom
	moved          float32
	dragging       bool
	held           [2]float64 // place under the mouse when a drag began

	labels, sectorNames bool

	// Gloom, flags and the station are known for one day only.
	extras              *Snapshot
	gloom, flags, ships bool
}

type galaxyLoaded struct {
	source any
	data   *galaxyData
	err    error
}

func (g *galaxyView) init() {
	if g.war, g.err = LoadWar(); g.err != nil {
		return
	}
	if g.r, g.err = newGalaxyRenderer(); g.err != nil {
		return
	}
	g.day, g.shown = g.war.Days()-1, -1
	g.zoom, g.tilt = zoomFar, rad(32)
	g.labels, g.sectorNames = true, false
	if g.extras, g.err = LoadSnapshot(); g.err != nil {
		return
	}
	g.gloom, g.flags, g.ships = true, true, true
	g.scene = galaxyScene{Sectors: true, SideNames: true, Links: true, BallSize: 1, Brightness: 1, Marked: -1, MarkedSector: -1, Station: -1, Ship: -1}
}

func (g *galaxyView) ready() bool { return g.r != nil && g.r.ready() }

func (g *galaxyView) delete() {
	if g.r != nil {
		g.r.delete()
		g.r = nil
	}
}

func (g *galaxyView) apply(s Shot, p *Planet) error {
	if g.err != nil {
		return g.err
	}
	if s.Date != "" {
		if s.Date < g.war.Date(0) || s.Date > g.war.Date(g.war.Days()-1) {
			return fmt.Errorf("no record of the war on %v, only from %v to %v", s.Date, g.war.Date(0), g.war.Date(g.war.Days()-1))
		}
		g.day = g.war.DayOf(s.Date)
	}
	if s.Planet != "" && !g.goTo(p) {
		return fmt.Errorf("%v is not on the galaxy map on %v", p.DisplayName(), g.war.Date(g.day))
	}
	if g.flying > 0 {
		g.x, g.y, g.zoom, g.flying = g.flyTo[0], g.flyTo[1], g.flyTo[2], 0
	}
	if s.Zoom == s.Zoom && s.Zoom > 0 {
		g.zoom = max(zoomFar*0.7, min(maxZoom, s.Zoom*zoomFar))
	}
	if s.Tilt == s.Tilt {
		g.tilt = rad(max(0, min(75, s.Tilt)))
	}
	if s.Plain {
		g.labels, g.scene.Rings, g.scene.Links, g.scene.SideNames = false, false, false, false
	}
	return nil
}

// goTo marks a planet and flies there. False: it is not on the map on this day.
func (g *galaxyView) goTo(p *Planet) bool {
	if g.war == nil || p == nil {
		return false
	}
	for _, q := range g.war.At(g.day) {
		if strings.EqualFold(q.Name, p.Name) && p.Name != "" {
			g.scene.Marked = q.Number
			g.fly(q.X, q.Y, max(g.zoom, 4))
			return true
		}
	}
	return false
}

func (g *galaxyView) fly(x, y, zoom float64) {
	g.flyFrom, g.flyTo, g.flying = [3]float64{g.x, g.y, g.zoom}, [3]float64{x, y, zoom}, flightTime
}

const maxZoom = 30

// load reads the game's pictures and settings once per opened game.
func (g *galaxyView) load(src *Source, c *Catalog) {
	g.mu.Lock()
	done := g.done
	g.done = nil
	g.mu.Unlock()
	if done != nil {
		g.loading = false
		if done.source == src.ID {
			if g.err = done.err; g.err == nil {
				g.r.setData(done.data)
				g.shown = -1
			}
		}
	}
	if g.loading || g.source == src.ID {
		return
	}
	g.source, g.loading, g.err = src.ID, true, nil
	g.r.clear()
	balls := []string{"planet_forest_moor_base"} // for planets the list does not know
	for _, p := range c.Planets {
		balls = append(balls, p.Ball)
	}
	id, get := src.ID, src.GetResource
	go func() {
		l := &galaxyLoaded{source: id}
		defer func() {
			if r := recover(); r != nil {
				l.data, l.err = nil, fmt.Errorf("damaged file: %v", r)
			}
			g.mu.Lock()
			g.done = l
			g.mu.Unlock()
		}()
		l.data, l.err = readGalaxy(get, balls)
	}()
}

// update puts the chosen day into the scene.
func (g *galaxyView) update(c *Catalog) {
	if g.shown == g.day || !g.r.ready() {
		return
	}
	g.shown = g.day
	date := g.war.Date(g.day)
	planets := g.war.At(g.day)
	s := &g.scene
	s.Balls = s.Balls[:0]
	for _, p := range planets {
		b := galaxyBall{planet: p}
		if q := c.Find(p.Name); q != nil {
			b.look = g.r.lookOf[q.Ball]
		}
		if f := g.war.FateOf(p.Name, date); f != nil {
			switch f.Kind {
			case FateBlackHole:
				b.effect = effectPurple
			case FateDeathLaser:
				b.effect = effectOrange
			case FateDestroyed:
				b.destruction, b.hide = 1, 0.3
			case FateVoid:
				b.effect = effectGlitch
			}
		}
		s.Balls = append(s.Balls, b)
	}
	s.Sides = sectorSides(planets)
	s.Names = rimNames(&s.Sides)
	g.putExtras(planets, date)
	if s.Marked >= 0 && s.find(s.Marked) == nil {
		s.Marked = -1
	}
	count := map[string][sectorCount]int{}
	for _, p := range planets {
		if i := SectorAt(p.X, p.Y); i >= 0 {
			n := count[p.Sector]
			n[i]++
			count[p.Sector] = n
		}
	}
	for i := range g.names {
		best := 0
		g.names[i] = ""
		for name, n := range count {
			if n[i] > best || n[i] == best && best > 0 && name < g.names[i] {
				best, g.names[i] = n[i], name
			}
		}
	}
}

// putExtras puts the gloom, the flags and the station into the scene, on the day they are
// known for.
func (g *galaxyView) putExtras(planets []*WarPlanet, date string) {
	s := &g.scene
	s.Flags, s.Station, s.Gloom = s.Flags[:0], -1, false
	if !g.extrasOn(date) {
		return
	}
	for _, p := range planets {
		if g.flags && len(g.extras.Flags[p.Name]) > 0 {
			s.Flags = append(s.Flags, galaxyFlag{p, g.extras.Flags[p.Name][0]})
		}
		if g.ships && p.Name == g.extras.Station {
			s.Station = p.Number
		}
	}
	if s.Gloom = g.gloom; s.Gloom {
		g.r.setGloom(gloomMap(planets, g.extras.Gloom))
	}
}

func (g *galaxyView) extrasOn(date string) bool { return date == g.extras.Date }

// rimNames finds the middle of the longest stretch of the rim each side holds, in radians
// clockwise from the top, or NaN.
func rimNames(sides *[sectorCount]Side) (out [5]float64) {
	rim := sectorMap()[sectorRings-1]
	for side := range out {
		best, from := 0, 0
		for start := range rim {
			n := 0
			for n < sectorSlices && sides[rim[(start+n)%sectorSlices]] == Side(side) {
				n++
			}
			if n > best {
				best, from = n, start
			}
		}
		if out[side] = math.NaN(); best >= 2 {
			out[side] = (float64(from) + float64(best)/2) / sectorSlices * 2 * math.Pi
		}
	}
	return
}

func (g *galaxyView) drawToolbar() {
	if g.err != nil || g.war == nil {
		imgui.NewLine()
		return
	}
	if imgui.Button(fnt.I.Visibility + " Show") {
		imgui.OpenPopupStr("galaxy options")
	}
	if imgui.BeginPopup("galaxy options") {
		imgui.Checkbox("Sectors", &g.scene.Sectors)
		imgui.Checkbox("Sector names", &g.sectorNames)
		imgui.Checkbox("Supply lines", &g.scene.Links)
		imgui.Checkbox("Names of the sides", &g.scene.SideNames)
		changed := imgui.Checkbox("Gloom", &g.gloom)
		changed = imgui.Checkbox("Flags of special forces", &g.flags) || changed
		changed = imgui.Checkbox("Your destroyer and the Democracy Space Station", &g.ships) || changed
		if changed {
			g.shown = -1
		}
		imutils.TextDisabled("Gloom, flags and station: known for " + g.extras.Date + " only")
		imgui.Checkbox("Rings: who holds it, how far the fight is", &g.scene.Rings)
		imgui.Checkbox("Planet names", &g.labels)
		imgui.Separator()
		imgui.SetNextItemWidth(imutils.S(140))
		imgui.SliderFloatV("Planet size", &g.scene.BallSize, 0.5, 3, "%.1f", 0)
		imgui.SetNextItemWidth(imutils.S(140))
		imgui.SliderFloatV("Brightness", &g.scene.Brightness, 0.5, 3, "%.1f", 0)
		imgui.EndPopup()
	}
	imgui.SameLine()
	if imgui.Button("Whole galaxy") {
		g.fly(0, 0, zoomFar)
		g.tilt, g.turn = rad(32), 0
	}
	imgui.SameLine()
	imgui.SetNextItemWidth(imutils.S(230))
	if imgui.BeginCombo("##moments", "Go to a moment...") {
		moment := func(date, what, planet string) {
			if imgui.SelectableBool(date + "  " + what) {
				g.day, g.playing = g.war.DayOf(date), false
				for _, p := range g.war.At(g.day) {
					if planet != "" && strings.EqualFold(p.Name, planet) {
						g.scene.Marked = p.Number
						g.fly(p.X, p.Y, 3)
					}
				}
			}
		}
		moment(g.war.Date(0), "first day on record", "")
		for _, f := range g.war.Fates {
			moment(f.From, f.Planet+": "+f.Note, f.Planet)
		}
		moment(g.war.Date(g.war.Days()-1), "last day on record", "")
		imgui.EndCombo()
	}

	last := g.war.Days() - 1
	icon := fnt.I.PlayArrow
	if g.playing {
		icon = fnt.I.Pause
	}
	if imgui.Button(icon + "##play") {
		g.playing = !g.playing
		if g.playing && g.day == last {
			g.day = 0
		}
	}
	imgui.SetItemTooltip("Play the war, ten days a second")
	imgui.SameLine()
	if imgui.Button(fnt.I.ChevronLeft + "##back") {
		g.day, g.playing = max(0, g.day-1), false
	}
	imgui.SameLine()
	if imgui.Button(fnt.I.ChevronRight + "##on") {
		g.day, g.playing = min(last, g.day+1), false
	}
	imgui.SameLine()
	imgui.SetNextItemWidth(-1)
	day := int32(g.day)
	if imgui.SliderIntV("##day", &day, 0, int32(last), g.war.Date(g.day), imgui.SliderFlagsAlwaysClamp|imgui.SliderFlagsNoInput) {
		g.day, g.playing = int(day), false
	}
	if g.playing {
		if g.ahead += imgui.CurrentIO().DeltaTime() * 10; g.ahead >= 1 {
			g.day = min(last, g.day+int(g.ahead))
			g.ahead -= float32(int(g.ahead))
		}
		g.playing = g.day < last
	}
	g.drawStatus()
}

func (g *galaxyView) drawStatus() {
	var held [5]int
	fights := 0
	for _, b := range g.scene.Balls {
		held[b.planet.Owner]++
		if b.planet.Attacker != SideNone {
			fights++
		}
	}
	text := ""
	for s := SideSuperEarth; s <= SideIlluminate; s++ {
		c := sideColors[s]
		imgui.PushStyleColorVec4(imgui.ColText, imgui.NewVec4(c[0], c[1], c[2], 1))
		imgui.TextUnformatted(fmt.Sprintf("%v %d", s, held[s]))
		imgui.PopStyleColor()
		imgui.SameLine()
	}
	if fights == 1 {
		text = "1 defence, "
	} else if fights > 1 {
		text = fmt.Sprintf("%d defences, ", fights)
	}
	imutils.TextDisabled(text + "from the community's archive")
}

// camera is the view of the disc. Zooming moves it closer.
func (g *galaxyView) camera(width, height float32) {
	s := &g.scene
	fit := 1.13 / math.Tan(globeFOV/2) / min(1, float64(width/height))
	d := fit * zoomFar / g.zoom
	st, ct := math.Sincos(g.tilt)
	sa, ca := math.Sincos(g.turn)
	back := mgl32.Vec3{float32(-sa), float32(-ca), 0} // on the disc, towards the viewer
	target := mgl32.Vec3{float32(g.x), float32(g.y), 0}
	s.Eye = target.Add(back.Mul(float32(d * st))).Add(mgl32.Vec3{0, 0, float32(d * ct)})
	s.Up = back.Mul(float32(-ct)).Add(mgl32.Vec3{0, 0, float32(st)})
	s.View = mgl32.LookAtV(s.Eye, target, s.Up)
	s.Projection = mgl32.Perspective(globeFOV, width/height, float32(d*0.02), float32(d*20))
	s.Zoom = g.zoom
}

// under is the place on the disc under a point of the view.
func (s *galaxyScene) under(px, py, width, height float32) (x, y float64, ok bool) {
	inv := s.Projection.Mul4(s.View).Inv()
	p := inv.Mul4x1(mgl32.Vec4{2*px/width - 1, 1 - 2*py/height, 1, 1})
	dir := p.Vec3().Mul(1 / p[3]).Sub(s.Eye)
	if dir[2] >= -1e-6 {
		return 0, 0, false
	}
	at := s.Eye.Add(dir.Mul(-s.Eye[2] / dir[2]))
	return float64(at[0]), float64(at[1]), true
}

// onScreen is where a place on the disc is in the view, and how many pixels a map unit has there.
func (s *galaxyScene) onScreen(x, y float64, width, height float32) (at imgui.Vec2, scale float32) {
	p := s.Projection.Mul4(s.View).Mul4x1(mgl32.Vec4{float32(x), float32(y), 0, 1})
	if p[3] <= 0 {
		return imgui.NewVec2(-1e6, -1e6), 1
	}
	return imgui.NewVec2((p[0]/p[3]+1)/2*width, (1-p[1]/p[3])/2*height), s.Projection[5] * height / 2 / p[3]
}

func (w *Window) drawGalaxy(src *Source) {
	g := &w.gx
	if g.err == nil {
		g.load(src, w.catalog)
	}
	if g.err != nil {
		imutils.TextError(g.err)
		return
	}
	g.update(w.catalog)
	g.scene.Ship = -1
	if g.ships && w.planet != nil { // the destroyer waits at the planet that is open
		for i := range g.scene.Balls {
			if b := &g.scene.Balls[i]; strings.EqualFold(b.planet.Name, w.planet.Name) {
				g.scene.Ship = b.planet.Number
			}
		}
	}
	size := imgui.ContentRegionAvail()
	if size.X < 16 || size.Y < 16 {
		return
	}
	w.viewSize = size
	pos := imgui.CursorScreenPos()
	imgui.InvisibleButtonV("##galaxy", size, imgui.ButtonFlagsMouseButtonLeft|imgui.ButtonFlagsMouseButtonRight|imgui.ButtonFlagsMouseButtonMiddle)
	io := imgui.CurrentIO()
	mouse := io.MousePos().Sub(pos)
	hovered := imgui.IsItemHovered() && !w.still
	s := &g.scene

	if g.flying > 0 {
		g.flying = max(0, g.flying-io.DeltaTime())
		t := smooth(0, 1, 1-float64(g.flying)/flightTime)
		g.x = g.flyFrom[0] + (g.flyTo[0]-g.flyFrom[0])*t
		g.y = g.flyFrom[1] + (g.flyTo[1]-g.flyFrom[1])*t
		g.zoom = g.flyFrom[2] * math.Pow(g.flyTo[2]/g.flyFrom[2], t)
	}
	g.camera(size.X, size.Y)
	if imgui.IsItemActivated() {
		g.moved = 0
		g.held[0], g.held[1], g.dragging = s.under(mouse.X, mouse.Y, size.X, size.Y)
	}
	if imgui.IsItemActive() {
		drag := io.MouseDelta()
		g.moved += abs(drag.X) + abs(drag.Y)
		if imgui.IsMouseDown(imgui.MouseButtonLeft) {
			if x, y, ok := s.under(mouse.X, mouse.Y, size.X, size.Y); ok && g.dragging && g.moved >= 4 {
				g.x += g.held[0] - x
				g.y += g.held[1] - y
				g.flying = 0
			}
		} else {
			g.turn = math.Remainder(g.turn+float64(drag.X)*0.006, 2*math.Pi)
			g.tilt = max(0, min(rad(75), g.tilt-float64(drag.Y)*0.006))
		}
	}
	if wheel := float64(io.MouseWheel()); hovered && wheel != 0 {
		x0, y0, ok0 := s.under(mouse.X, mouse.Y, size.X, size.Y)
		g.zoom = max(zoomFar*0.7, min(maxZoom, g.zoom*math.Pow(1.15, wheel)))
		g.flying = 0
		g.camera(size.X, size.Y)
		if x1, y1, ok1 := s.under(mouse.X, mouse.Y, size.X, size.Y); ok0 && ok1 {
			g.x += x0 - x1
			g.y += y0 - y1
		}
	}
	if l := math.Hypot(g.x, g.y); l > 1.1 {
		g.x, g.y = g.x/l*1.1, g.y/l*1.1
	}
	g.camera(size.X, size.Y)

	// What is under the mouse.
	var over *galaxyBall
	s.MarkedSector = -1
	if hovered {
		nearest := float32(1e9)
		for i := range s.Balls {
			b := &s.Balls[i]
			at, scale := s.onScreen(b.planet.X, b.planet.Y, size.X, size.Y)
			d := float32(math.Hypot(float64(at.X-mouse.X), float64(at.Y-mouse.Y)))
			if d < max(s.radiusOf(b.planet)*scale*1.4, imutils.S(7)) && d < nearest {
				nearest, over = d, b
			}
		}
		if x, y, ok := s.under(mouse.X, mouse.Y, size.X, size.Y); ok {
			s.MarkedSector = SectorAt(x, y)
		}
	}
	if hovered && g.moved < 4 {
		if imgui.IsMouseDoubleClicked(imgui.MouseButtonLeft) && over != nil {
			if p := w.catalog.Find(over.planet.Name); p != nil {
				w.SetPlanet(p)
				w.galaxy = false
			}
		} else if imgui.IsMouseReleased(imgui.MouseButtonLeft) {
			s.Marked = -1
			if over != nil {
				s.Marked = over.planet.Number
				if p := w.catalog.Find(over.planet.Name); p != nil {
					w.SetPlanet(p)
				}
			}
		}
	}

	s.Time += io.DeltaTime()
	if w.still {
		s.Time = 1.2
	}
	w.drawn = nil
	if err := w.r.frame(int32(size.X), int32(size.Y), func() { g.r.draw(s) }); err != nil {
		w.rErr = err
		return
	}
	list := imgui.WindowDrawList()
	list.AddImageV(*imgui.NewTextureRefTextureID(imgui.TextureID(w.r.texture)), pos, pos.Add(size),
		imgui.NewVec2(0, 1), imgui.NewVec2(1, 0), 0xFFFFFFFF)
	list.PushClipRect(pos, pos.Add(size))
	if !g.r.ready() {
		list.AddTextVec2(pos.Add(imutils.SVec2(12, 12)), 0xFFFFFFFF, fnt.I.HourglassTop+" Reading the galaxy...")
	} else {
		g.drawLabels(list, pos, size, over)
	}
	list.PopClipRect()
	if over != nil && !imgui.IsItemActive() {
		imutils.SetTooltip(g.describe(over))
	}
}

func (g *galaxyView) describe(b *galaxyBall) string {
	p := b.planet
	t := p.Name + "\n" + p.Sector + " sector\nheld by " + p.Owner.String()
	if p.Attacker != SideNone {
		t += fmt.Sprintf("\nattacked by %v, defence %d%%", p.Attacker, p.Health)
	} else if p.Health < 100 && p.Owner != SideSuperEarth {
		t += fmt.Sprintf(", %d%% liberated", 100-p.Health)
	}
	for _, n := range p.Attacks {
		if q := g.scene.find(n); q != nil {
			t += "\nattacks " + q.planet.Name
		}
	}
	if f := g.war.FateOf(p.Name, g.war.Date(g.day)); f != nil {
		t += "\n" + string(f.Kind) + " since " + f.From + ": " + f.Note
	}
	if g.extrasOn(g.war.Date(g.day)) {
		for _, f := range g.extras.Flags[p.Name] {
			t += "\n" + f.Name
		}
		if g.extras.Gloom[p.Name] > 0 {
			t += "\nin the Gloom"
		}
		if g.extras.Station == p.Name {
			t += "\nDemocracy Space Station"
		}
	}
	return t + "\n\nDouble click: open the planet"
}

func (g *galaxyView) drawLabels(list *imgui.DrawList, pos, size imgui.Vec2, over *galaxyBall) {
	g.placeLabels(size, over, imgui.CalcTextSize, imutils.S(1), func(l galaxyLabel) {
		at, pad := pos.Add(l.at).Sub(imgui.NewVec2(l.size.X/2, 0)), imutils.SVec2(3, 1)
		list.AddRectFilledV(at.Sub(pad), at.Add(l.size).Add(pad), 0x70140C04, imutils.S(3), 0)
		list.AddTextVec2(at, l.color, l.text)
		if l.bar >= 0 { // how far the fight is, as under the names on the ship's table
			lo := pos.Add(l.at).Add(imgui.NewVec2(-imutils.S(26), l.size.Y+imutils.S(2)))
			hi := lo.Add(imutils.SVec2(52, 6))
			split := lo.X + (hi.X-lo.X)*l.bar
			list.AddRectFilledV(lo, hi, 0xFF100C08, 0, 0)
			in := imutils.SVec2(1.5, 1.5)
			list.AddRectFilledV(lo.Add(in), imgui.NewVec2(max(split, lo.X+in.X), hi.Y-in.Y), packed(sideColors[SideSuperEarth]), 0, 0)
			list.AddRectFilledV(imgui.NewVec2(max(split, lo.X+in.X), lo.Y+in.Y), hi.Sub(in), l.enemy, 0, 0)
		}
	})
}

type galaxyLabel struct {
	at, size imgui.Vec2 // top middle
	text     string
	color    uint32
	bar      float32 // part of the fight won, or -1
	enemy    uint32
}

func packed(c [3]float32) uint32 {
	return 0xFF000000 | uint32(c[2]*255)<<16 | uint32(c[1]*255)<<8 | uint32(c[0]*255)
}

// placeLabels picks the names there is room for, the important ones first.
func (g *galaxyView) placeLabels(size imgui.Vec2, over *galaxyBall, measure func(string) imgui.Vec2, unit float32, emit func(galaxyLabel)) {
	s := &g.scene
	type box struct{ lo, hi imgui.Vec2 }
	var taken []box
	bar, enemy := float32(-1), uint32(0)
	put := func(at imgui.Vec2, text string, color uint32, must bool) {
		t := measure(text)
		left, pad := at.Sub(imgui.NewVec2(t.X/2, 0)), imgui.NewVec2(3*unit, unit)
		b := box{left.Sub(pad), left.Add(t).Add(pad)}
		if b.hi.X < 0 || b.lo.X > size.X || b.hi.Y < 0 || b.lo.Y > size.Y {
			return
		}
		if !must && slices.ContainsFunc(taken, func(o box) bool {
			return b.lo.X < o.hi.X && o.lo.X < b.hi.X && b.lo.Y < o.hi.Y && o.lo.Y < b.hi.Y
		}) {
			return
		}
		taken = append(taken, b)
		emit(galaxyLabel{at, t, text, color, bar, enemy})
	}
	if g.sectorNames || s.MarkedSector >= 0 {
		var sum [sectorCount][3]float64
		for ring, slices := range sectorMap() {
			for slice, id := range slices {
				a := (float64(slice) + 0.5) / sectorSlices * 2 * math.Pi
				r := (float64(ring) + 0.5) / sectorRings
				sum[id][0] += r * math.Sin(a) * r
				sum[id][1] += r * math.Cos(a) * r
				sum[id][2] += r
			}
		}
		for id, v := range sum {
			if name := g.names[id]; name != "" && (g.sectorNames || id == s.MarkedSector && s.Zoom > 1.8) {
				at, _ := s.onScreen(v[0]/v[2], v[1]/v[2], size.X, size.Y)
				put(at, name, 0xA0E0D0B0, false)
			}
		}
	}
	if !g.labels && over == nil && s.Marked < 0 {
		return
	}
	// The important ones first, so that they win where names would overlap.
	weight := func(b *galaxyBall) int {
		switch p := b.planet; {
		case b == over || p.Number == s.Marked:
			return 5
		case p.X == 0 && p.Y == 0:
			return 4
		case p.Attacker != SideNone || b.effect != 0 || b.destruction > 0:
			return 3
		case p.Owner != SideSuperEarth && p.Health < 100:
			return 2
		case p.Owner != SideSuperEarth:
			return 1
		}
		return 0
	}
	balls := make([]*galaxyBall, 0, len(s.Balls))
	for i := range s.Balls {
		balls = append(balls, &s.Balls[i])
	}
	slices.SortStableFunc(balls, func(a, b *galaxyBall) int { return cmp.Compare(weight(b), weight(a)) })
	for _, b := range balls {
		n := weight(b)
		if !g.labels && n < 5 || n < 2 && s.Zoom < 2.2 || n < 1 && s.Zoom < 3 {
			continue
		}
		at, scale := s.onScreen(b.planet.X, b.planet.Y, size.X, size.Y)
		p := b.planet
		color := uint32(0xFFFFFFFF)
		if p.Owner > SideSuperEarth {
			color = packed(sideColors[p.Owner])
		} else if n == 0 {
			color = 0xB0FFFFFF
		}
		if n == 5 && p.Owner <= SideSuperEarth {
			color = 0xFF66E0FF
		}
		bar = -1
		if p.Attacker != SideNone {
			bar, enemy = float32(p.Health)/100, packed(sideColors[p.Attacker])
		} else if p.Owner > SideSuperEarth && p.Health < 100 {
			bar, enemy = 1-float32(p.Health)/100, packed(sideColors[p.Owner])
		}
		put(at.Add(imgui.NewVec2(0, s.radiusOf(b.planet)*scale*1.6+2*unit)), b.planet.Name, color, n == 5)
	}
}
