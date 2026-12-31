// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

// Package planetview draws Helldivers 2's planets as the ship's hologram table shows them:
// as a globe that can be turned (with the holotable under it) and laid flat with a choice of
// map projections. It opens any planet of the game's planet table, not only the ones the
// live game offers. Filediver's Planets window and the standalone program (cmd/hd2planets)
// share it.
package planetview

import (
	"fmt"
	"image"
	"math"
	"slices"
	"strings"
	"sync"

	"github.com/AllenDang/cimgui-go/imgui"
	"github.com/go-gl/gl/v4.3-core/gl"
	"github.com/go-gl/mathgl/mgl32"
	"github.com/xypwn/filediver/app/appconfig"
	fnt "github.com/xypwn/filediver/cmd/filediver-gui/fonts"
	"github.com/xypwn/filediver/cmd/filediver-gui/imutils"
	"github.com/xypwn/filediver/cmd/filediver-gui/widgets/previews"
	"github.com/xypwn/filediver/cmd/filediver-gui/widgets/previews/common"
	"github.com/xypwn/filediver/stingray"
)

// WindowName is the title (and docking name) of the Planets window.
var WindowName = fnt.I.Globe + " Planets"

const (
	holotableUnit = "content/env_ship/bridge/bridge_galaxy_table_01"
)

// Source is the opened game data. GetResource is called from a background goroutine too.
type Source struct {
	ID             any // changes when other game data is opened
	Label          string
	GetResource    GetResourceFunc
	LookupHash     func(stingray.Hash) string
	LookupThinHash func(stingray.ThinHash) string
}

// Planets shown at the top of the list.
var favourites = []string{"SUPER EARTH", "CYBERSTAN", "MALEVELON CREEK"}

type loaded struct {
	source   any
	material string
	data     *planetData
	icons    [2]*texData
	err      error
}

// The signs of cities and of the Automatons' megafactories.
var cityIcons = [2]string{"content/ui/ship/hologram/misc/city_operation", "content/ui/ship/hologram/misc/factory_city_operation"}

// Window is the Planets window's state. Its zero value is ready to use.
type Window struct {
	catalog    *Catalog
	catalogErr error
	sorted     []*Planet // by name
	r          *renderer
	rErr       error

	planet  *Planet
	layout  *Layout
	cityOf  []int
	guesses map[uint32][]uint16
	query   string

	sourceID any
	loadedOf string // material on the GPU
	loading  string // material being read
	loadErr  error
	mu       sync.Mutex
	done     *loaded
	iconRef  imgui.TextureRef

	flat   bool // flat map instead of the globe
	galaxy bool // galaxy map instead of a planet
	gx     galaxyView

	save     saving
	viewSize imgui.Vec2

	// Globe camera: the place under it, the distance in globe radii.
	lat, lon, distance float64
	// Where the camera stands around the holotable.
	tableUp, tableAround float64
	flying               float32 // seconds left of a flight to a city
	flyFrom, flyTo       [2]float64
	spin, sunFixed       bool

	table               *previews.UnitPreviewState
	tableSource         any
	tableErr            error
	showTable           bool
	tableTop, tableWide float32

	projection     int
	parts          [2]int // wedges, turns
	mesh           *flatMesh
	meshKey        [2]int
	mapLat, mapLon float64
	zoom           float64
	panX, panY     float64

	look       surface
	drawn      any // what the picture shows, see changed
	showLabels bool
	still      bool // a picture for a script: the mouse does not count
	showRing   bool
	holder     Side    // of the shown planet, on the last day of the war's archive
	dragged    float32 // pixels moved since the mouse button went down
}

func (w *Window) init() {
	if w.r != nil || w.rErr != nil || w.catalogErr != nil {
		return
	}
	if w.catalog, w.catalogErr = LoadCatalog(); w.catalogErr != nil {
		return
	}
	if w.r, w.rErr = newRenderer(); w.rErr != nil {
		return
	}
	w.sorted = slices.Clone(w.catalog.Planets)
	slices.SortStableFunc(w.sorted, func(a, b *Planet) int {
		if (a.Name == "") != (b.Name == "") { // unnamed ones last
			return strings.Compare(b.Name, a.Name)
		}
		return strings.Compare(a.DisplayName(), b.DisplayName())
	})
	w.guesses = map[uint32][]uint16{}
	w.distance = 4.2
	w.tableUp, w.tableAround = rad(20), -math.Pi/2
	w.zoom = 1
	w.parts = [2]int{defaultWedges, defaultTurns}
	w.meshKey = [2]int{-1, 0}
	w.look = surface{Sun: 2.2, Ambient: 0.12, Relief: 1, ShowCities: true, Haze: 0.7, MarkedCell: -1, PickedCity: -1, LineScale: 1}
	w.showLabels, w.showRing = true, true
	w.save.width, w.save.names = 4096, true
	w.gx.init()
	if w.planet == nil {
		w.galaxy = true // the way in; a planet opens from there
		w.SetPlanet(w.catalog.Find(favourites[0]))
	}
}

// SetPlanet shows another planet.
func (w *Window) SetPlanet(p *Planet) {
	if p == nil || p == w.planet {
		return
	}
	w.planet = p
	w.layout = w.catalog.Layouts[p.Layout]
	w.cityOf = w.layout.cityOfCell(p.Cities)
	w.look.PickedCity, w.look.MarkedCell = -1, -1
	w.flying = 0
	w.look.Atmosphere, w.look.Mark = [3]float32{.85, .94, 1}, [3]float32{1, .72, .2}
	snap := w.gx.extras
	if snap != nil && snap.Gloom[p.Name] >= 1 { // seen on Bore Rock, which lies in the gloom
		w.look.Atmosphere = [3]float32{1, .82, .2}
	}
	w.lat, w.lon = rad(30), rad(12)
	if p.Layout == cyberstanLayout {
		w.look.Atmosphere, w.look.Mark = [3]float32{1, .35, .25}, [3]float32{1, .12, .08}
		w.lat, w.lon = rad(15), rad(15)
	} else if len(p.Cities) > 0 && p.Layout != superEarthLayout {
		w.lat, w.lon = latLon(w.cityPlace(0))
		w.lat *= 0.5
	}
	if w.guesses[p.Layout] == nil {
		w.guesses[p.Layout] = guessGrid(w.layout)
	}
	w.r.setRegions(w.layout, w.guesses[p.Layout], w.cityOf)
	towns := make([]town, len(p.Cities))
	for i := range towns {
		c := &p.Cities[i]
		t := town{place: w.cityPlace(i), name: cityName(c), color: [3]float32{.42, .66, 1}, factory: c.Factory()}
		if t.factory {
			t.color = [3]float32{1, .42, .4}
		}
		if snap != nil {
			if state, ok := snap.Cities[p.Name][c.Number]; ok {
				t.state = &state
			}
		}
		t.blocks = newSolid(cityBlocks(w.layout, w.cityOf, i, t.place, t.factory))
		towns[i] = t
	}
	w.r.setTowns(towns)
	w.holder = SideNone
	if w.gx.war != nil {
		for _, q := range w.gx.war.At(w.gx.war.Days() - 1) {
			if p.Name != "" && strings.EqualFold(q.Name, p.Name) {
				w.holder = q.Owner
			}
		}
	}
}

func rad(deg float64) float64   { return deg * math.Pi / 180 }
func degrees(r float64) float64 { return r * 180 / math.Pi }

func (w *Window) cityPlace(i int) vec3 {
	return w.layout.Cells[w.layout.CitySpots()[w.planet.Cities[i].Number]].Average
}

// load keeps the GPU's planet in step with the chosen one and the opened game data.
func (w *Window) load(src *Source) {
	if src.ID != w.sourceID {
		w.sourceID, w.loadedOf, w.loading, w.loadErr = src.ID, "", "", nil
		w.r.clearPlanet()
	}
	w.mu.Lock()
	done := w.done
	w.done = nil
	w.mu.Unlock()
	if done != nil && done.source == src.ID && done.material == w.loading {
		w.loading = ""
		w.loadedOf, w.loadErr = done.material, done.err
		w.r.clearPlanet()
		if done.err == nil {
			w.r.setPlanet(done.data)
		}
		for i, t := range done.icons {
			if t != nil {
				gl.DeleteTextures(1, &w.r.cityIcons[i])
				w.r.cityIcons[i] = t.upload()
				if i == 0 {
					w.iconRef = *imgui.NewTextureRefTextureID(imgui.TextureID(w.r.cityIcons[0]))
				}
			}
		}
	}
	if want := w.planet.Material; w.loading == "" && w.loadedOf != want {
		w.loading = want
		id, get := src.ID, src.GetResource
		needIcon := w.r.cityIcons[0] == 0
		go func() {
			l := &loaded{source: id, material: want}
			defer func() {
				if r := recover(); r != nil {
					l.data, l.err = nil, fmt.Errorf("damaged file: %v", r)
				}
				w.mu.Lock()
				w.done = l
				w.mu.Unlock()
			}()
			if needIcon {
				for i, path := range cityIcons {
					l.icons[i], _ = readTexture(get, stingray.Sum(path)) // only an ornament
				}
			}
			l.data, l.err = readPlanet(get, want)
		}()
	}
}

// viewErr is what keeps the chosen view from showing.
func (w *Window) viewErr() error {
	if w.galaxy {
		return w.gx.err
	}
	return w.loadErr
}

// Loading reports whether the shown planet is still being read.
func (w *Window) Loading() bool {
	if w.galaxy {
		return !w.gx.ready()
	}
	return w.planet == nil || (w.loadErr == nil && w.loadedOf != w.planet.Material)
}

// Err is the reason nothing can be shown, if any.
func (w *Window) Err() error {
	for _, err := range []error{w.catalogErr, w.rErr, w.viewErr()} {
		if err != nil {
			return err
		}
	}
	return nil
}

func (w *Window) loadTable(src *Source) {
	if w.table != nil && w.tableSource == src.ID {
		return
	}
	if w.tableErr != nil && w.tableSource == src.ID {
		return
	}
	if w.table != nil {
		w.table.Delete()
		w.table = nil
	}
	w.tableSource, w.tableErr = src.ID, nil
	pv, err := previews.NewUnitPreview(common.GetResourceFunc(src.GetResource),
		func(id stingray.FileID) stingray.FileID { return id },
		common.ExtractorArmorParameters{SelectedArchives: func() []stingray.Hash { return nil }},
		src.LookupHash, src.LookupThinHash, &appconfig.Config{}, new(string))
	if err != nil {
		w.tableErr = err
		return
	}
	if err := pv.LoadUnitByName(stingray.Sum(holotableUnit)); err != nil {
		pv.Delete()
		w.tableErr = err
		return
	}
	lo, hi, ok := pv.Bounds()
	if !ok {
		pv.Delete()
		w.tableErr = fmt.Errorf("the holotable shows nothing")
		return
	}
	w.table = pv
	w.tableTop, w.tableWide = hi[1], max(hi[0]-lo[0], hi[2]-lo[2])
}

// Planet axes (z north) to the viewport's (y up).
func planetToWorld(p vec3) mgl32.Vec3 {
	return mgl32.Vec3{float32(p[0]), float32(p[2]), float32(-p[1])}
}

// tableStep is how much further away the camera stands when the table is shown.
const tableStep = 1.4

const globeFOV = 30 * math.Pi / 180

// globeScene turns the globe so that the place in the middle (lat, lon) faces the camera, as
// the ship's table does. The camera itself only moves to look around the holotable.
func (w *Window) globeScene(width, height float32) *globeScene {
	s := &globeScene{surface: w.look, Radius: 1}
	table := w.showTable && w.table != nil
	out, distance := mgl32.Vec3{0, 0, 1}, float32(w.distance)
	target := mgl32.Vec3{}
	if table {
		// Sunk into the bowl and nearly as wide as the table, as on the ship.
		s.Radius = w.tableWide * 0.34
		s.Center = mgl32.Vec3{0, w.tableTop + s.Radius*0.2, 0}
		target = s.Center.Sub(mgl32.Vec3{0, s.Radius * 0.35, 0})
		out = planetToWorld(dirOf(w.tableUp, w.tableAround))
		distance *= tableStep
	} else if c := sideColors[w.holder]; w.holder != SideNone && w.showRing {
		s.Ring = [4]float32{c[0], c[1], c[2], .45}
	}
	s.Names = w.showLabels
	s.Eye = target.Add(out.Mul(distance * s.Radius))
	s.View = mgl32.LookAtV(s.Eye, target, mgl32.Vec3{0, 1, 0})
	near := (distance - 1) * s.Radius * 0.2
	s.Projection = mgl32.Perspective(globeFOV, width/height, near, s.Radius*100)

	facing := s.Eye.Sub(s.Center).Normalize()
	right := mgl32.Vec3{0, 1, 0}.Cross(facing).Normalize()
	world := mgl32.Mat3FromCols(facing, right, facing.Cross(right))
	var planet mgl32.Mat3
	sinLat, cosLat := math.Sincos(w.lat)
	sinLon, cosLon := math.Sincos(w.lon)
	for i, c := range []vec3{
		{cosLat * cosLon, cosLat * sinLon, sinLat},   // the place in the middle
		{-sinLon, cosLon, 0},                         // east of it
		{-sinLat * cosLon, -sinLat * sinLon, cosLat}, // north of it
	} {
		planet.SetCol(i, mgl32.Vec3{float32(c[0]), float32(c[1]), float32(c[2])})
	}
	s.WorldToPlanet = planet.Mul3(world.Transpose())
	if w.sunFixed {
		d := dirOf(rad(20), rad(-35))
		s.SunDir = s.WorldToPlanet.Transpose().Mul3x1(mgl32.Vec3{float32(d[0]), float32(d[1]), float32(d[2])})
	} else {
		s.SunDir = s.View.Mat3().Transpose().Mul3x1(mgl32.Vec3{-.45, .45, .77}.Normalize())
	}
	return s
}

// onScreen gives a globe place's pixel; ok is false behind the edge.
func (s *globeScene) onScreen(p vec3, lift, width, height float32) (at imgui.Vec2, ok bool) {
	n := s.WorldToPlanet.Transpose().Mul3x1(mgl32.Vec3{float32(p[0]), float32(p[1]), float32(p[2])})
	world := s.Center.Add(n.Mul(s.Radius * lift))
	if n.Dot(s.Eye.Sub(s.Center.Add(n.Mul(s.Radius))).Normalize()) < 0.12 {
		return
	}
	c := s.Projection.Mul4(s.View).Mul4x1(world.Vec4(1))
	return imgui.NewVec2((c[0]/c[3]*0.5+0.5)*width, (0.5-c[1]/c[3]*0.5)*height), true
}

// under gives the globe place under a pixel.
func (s *globeScene) under(x, y, width, height float32) (p vec3, ok bool) {
	far := s.Projection.Mul4(s.View).Inv().Mul4x1(mgl32.Vec4{x/width*2 - 1, 1 - y/height*2, 1, 1})
	dir := far.Vec3().Mul(1 / far[3]).Sub(s.Eye).Normalize()
	from := s.Eye.Sub(s.Center).Mul(1 / s.Radius)
	b := from.Dot(dir)
	h := b*b - from.Dot(from) + 1
	if h < 0 || b > 0 {
		return
	}
	hit := s.WorldToPlanet.Mul3x1(from.Add(dir.Mul(-b - float32(math.Sqrt(float64(h))))))
	return normalize(vec3{float64(hit[0]), float64(hit[1]), float64(hit[2])}), true
}

// changed reports whether the view differs from the last one drawn, so a view at rest costs
// nothing.
func (w *Window) changed(scene any, size imgui.Vec2) bool {
	now := [3]any{scene, size, w.r.changes}
	if w.drawn == any(now) {
		return false
	}
	w.drawn = now
	return true
}

func (w *Window) proj() *Projection { return &Projections[w.projection] }

func (w *Window) updateMesh() {
	key := [2]int{w.projection, 0}
	if pr := w.proj(); pr.Wedges {
		key[1] = w.parts[0]
	} else if pr.Spiral {
		key[1] = w.parts[1]
	}
	if key == w.meshKey {
		return
	}
	w.meshKey = key
	w.mesh = w.proj().build(key[1])
	w.r.setMesh(w.mesh)
}

// flatFit places the map in the view: plane units to clip space.
func (w *Window) flatFit(width, height float64) (scale float64, fit [4]float32) {
	m := w.mesh
	scale = min(width/(m.max[0]-m.min[0]), height/(m.max[1]-m.min[1])) * 0.94 * w.zoom // pixels per unit
	cx, cy := (m.min[0]+m.max[0])/2+w.panX, (m.min[1]+m.max[1])/2+w.panY
	sx, sy := 2*scale/width, 2*scale/height
	return scale, [4]float32{float32(sx), float32(sy), float32(-cx * sx), float32(-cy * sy)}
}

func turnBack(t [3]vec3, p vec3) vec3 { return vec3{dot(t[0], p), dot(t[1], p), dot(t[2], p)} }
func turnBy(t [3]vec3, p vec3) (out vec3) {
	for k := range 3 {
		out[k] = t[0][k]*p[0] + t[1][k]*p[1] + t[2][k]*p[2]
	}
	return
}

// Draw draws the window's content into the current ImGui window. src may be nil.
func (w *Window) Draw(src *Source) {
	w.init()
	if err := w.catalogErr; err != nil {
		imutils.TextError(err)
		return
	}
	if err := w.rErr; err != nil {
		imutils.TextError(err)
		return
	}
	if imgui.BeginChildStrV("##planets", imgui.NewVec2(imutils.S(230), 0), imgui.ChildFlagsBorders|imgui.ChildFlagsResizeX, 0) {
		w.drawList()
	}
	imgui.EndChild()
	imgui.SameLine()
	if imgui.BeginChildStrV("##planetview", imgui.NewVec2(0, 0), 0, 0) {
		w.drawToolbar()
		if src == nil {
			imgui.TextWrapped("Open the game folder first: the planets are drawn from the game's own textures.")
		} else {
			w.load(src)
			w.saveNow()
			if w.galaxy {
				w.drawGalaxy(src)
			} else {
				w.drawView(src)
			}
		}
	}
	imgui.EndChild()
}

func (w *Window) drawList() {
	imgui.SetNextItemWidth(-1)
	imgui.InputTextWithHint("##find", fnt.I.Search+" planet, city or type", &w.query, 0, nil)
	q := strings.ToLower(strings.TrimSpace(w.query))
	row := func(p *Planet, id string) {
		if imgui.SelectableBoolV(p.DisplayName()+"##"+id+p.TableName, p == w.planet, 0, imgui.NewVec2(0, 0)) {
			w.SetPlanet(p)
			if w.galaxy && !w.gx.goTo(p) {
				w.galaxy = false // not on the map
			}
		}
		if imgui.IsItemHovered() {
			tip := p.TypeName()
			if n := len(p.Cities); n == 1 {
				tip += ", 1 city"
			} else if n > 1 {
				tip += fmt.Sprintf(", %d cities", n)
			}
			imutils.SetItemTooltip(tip + "\n" + p.TableName)
		}
	}
	if q == "" {
		for _, name := range favourites {
			row(w.catalog.Find(name), "fav")
		}
		imgui.Separator()
	}
	if imgui.BeginChildStr("##all") {
		for _, p := range w.sorted {
			if q != "" && !w.matches(p, q) {
				continue
			}
			row(p, "")
		}
	}
	imgui.EndChild()
}

func (w *Window) matches(p *Planet, q string) bool {
	if strings.Contains(strings.ToLower(p.DisplayName()), q) || strings.Contains(p.TypeName(), q) {
		return true
	}
	for _, c := range p.Cities {
		if strings.Contains(strings.ToLower(c.Name), q) {
			return true
		}
	}
	return false
}

func (w *Window) drawToolbar() {
	if imgui.RadioButtonBool("Galaxy", w.galaxy) {
		w.galaxy = true
	}
	imgui.SameLine()
	if imgui.RadioButtonBool("Globe", !w.galaxy && !w.flat) {
		w.galaxy, w.flat = false, false
	}
	imgui.SameLine()
	if imgui.RadioButtonBool("Flat map", !w.galaxy && w.flat) {
		w.galaxy, w.flat = false, true
	}
	imgui.SameLine()
	w.drawSaveButton()
	imgui.SameLine()
	if w.galaxy {
		w.gx.drawToolbar()
		return
	}
	if imgui.Button(fnt.I.Visibility + " Show") {
		imgui.OpenPopupStr("planet options")
	}
	if imgui.BeginPopup("planet options") {
		imgui.Checkbox("Region borders", &w.look.ShowRegions)
		imgui.Checkbox("City areas", &w.look.ShowCities)
		imgui.Checkbox("City names", &w.showLabels)
		imgui.Checkbox("Latitude and longitude lines", &w.look.Graticule)
		imgui.Separator()
		imgui.Checkbox("Ring in the holder's colour", &w.showRing)
		imgui.Checkbox("Light stays with the planet", &w.sunFixed)
		imgui.SetItemTooltip("On: turn the globe to see its night side. Off: the light follows you.")
		imgui.SetNextItemWidth(imutils.S(140))
		imgui.SliderFloatV("Light", &w.look.Sun, 0.5, 4, "%.1f", 0)
		imgui.SetNextItemWidth(imutils.S(140))
		imgui.SliderFloatV("Haze", &w.look.Haze, 0, 1, "%.2f", 0)
		imgui.SetItemTooltip("0.70: as on the ship's table. 0: the bare planet.")
		imgui.SetNextItemWidth(imutils.S(140))
		imgui.SliderFloatV("Line width", &w.look.LineScale, 0.5, 3, "%.1f", 0)
		imgui.ColorEdit3V("Glow", &w.look.Atmosphere, imgui.ColorEditFlagsNoInputs|imgui.ColorEditFlagsFloat)
		imgui.SameLine()
		imgui.ColorEdit3V("Lines", &w.look.Mark, imgui.ColorEditFlagsNoInputs|imgui.ColorEditFlagsFloat)
		imgui.EndPopup()
	}
	if len(w.planet.Cities) > 0 {
		imgui.SameLine()
		imgui.SetNextItemWidth(imutils.S(190))
		label := "Go to city..."
		if i := w.look.PickedCity; i >= 0 {
			label = cityName(&w.planet.Cities[i])
		}
		if imgui.BeginCombo("##city", label) {
			for i := range w.planet.Cities {
				c := &w.planet.Cities[i]
				if imgui.SelectableBoolV(fmt.Sprintf("%s (%s)##%d", cityName(c), c.Size, i), i == w.look.PickedCity, 0, imgui.NewVec2(0, 0)) {
					w.goToCity(i)
				}
			}
			imgui.EndCombo()
		}
	}
	if !w.flat {
		imgui.SameLine()
		imgui.Checkbox("Holotable", &w.showTable)
		imgui.SameLine()
		imgui.Checkbox("Spin", &w.spin)
	} else {
		imgui.SetNextItemWidth(imutils.S(300))
		if imgui.BeginCombo("##projection", w.proj().Name) {
			for i := range Projections {
				if imgui.SelectableBoolV(Projections[i].Name, i == w.projection, 0, imgui.NewVec2(0, 0)) {
					w.projection = i
					w.zoom, w.panX, w.panY = 1, 0, 0
				}
				imutils.SetItemTooltip(Projections[i].Tip)
			}
			imgui.EndCombo()
		}
		imutils.SetItemTooltip(w.proj().Tip)
		slider := func(name string, i, lo, hi int) {
			v := int32(w.parts[i])
			imgui.SameLine()
			imgui.SetNextItemWidth(imutils.S(150))
			if imgui.SliderIntV(name, &v, int32(lo), int32(hi), "%d", imgui.SliderFlagsAlwaysClamp) {
				w.parts[i] = int(v)
			}
		}
		if w.proj().Wedges {
			slider("wedges", 0, minWedges, maxWedges)
		} else if w.proj().Spiral {
			slider("turns", 1, minTurns, maxTurns)
		}
		imgui.SameLine()
		if imgui.Button("Reset map") {
			w.mapLat, w.mapLon, w.zoom, w.panX, w.panY = 0, 0, 1, 0, 0
		}
	}
	w.drawStatus()
}

func (w *Window) drawStatus() {
	spots := ""
	if len(w.planet.Cities) > 0 {
		switch w.planet.Cities[0].Spot {
		case SpotChecked:
			spots = "city spots checked"
		case SpotFixed:
			spots = "city spots stored in the game files, not compared in game"
		default:
			spots = fnt.I.Warning + " city spots worked out from the game's own steps, which came out right on Gatria and Charon Prime"
		}
	}
	imgui.TextUnformatted(w.planet.DisplayName())
	imgui.SameLine()
	imutils.TextDisabled(w.planet.TypeName())
	if spots != "" {
		imgui.SameLine()
		imutils.TextDisabled(spots)
	}
}

func cityName(c *City) string {
	if c.Name == "" {
		return "(no name yet)"
	}
	return c.Name
}

func (w *Window) goToCity(i int) {
	w.look.PickedCity = i
	lat, lon := latLon(w.cityPlace(i))
	if w.flat {
		w.mapLat, w.mapLon, w.panX, w.panY = lat, lon, 0, 0
		return
	}
	lon = w.lon + math.Remainder(lon-w.lon, 2*math.Pi)
	w.flyFrom, w.flyTo, w.flying = [2]float64{w.lat, w.lon}, [2]float64{lat, lon}, flightTime
}

const flightTime = 0.7

func (w *Window) drawView(src *Source) {
	if err := w.loadErr; err != nil {
		imutils.TextError(err)
		return
	}
	size := imgui.ContentRegionAvail()
	if size.X < 16 || size.Y < 16 {
		return
	}
	w.viewSize = size
	pos := imgui.CursorScreenPos()
	imgui.InvisibleButtonV("##view", size, imgui.ButtonFlagsMouseButtonLeft|imgui.ButtonFlagsMouseButtonRight|imgui.ButtonFlagsMouseButtonMiddle)
	io := imgui.CurrentIO()
	mouse := io.MousePos().Sub(pos)
	drag := imgui.Vec2{}
	if imgui.IsItemActivated() {
		w.dragged = 0
	}
	if imgui.IsItemActive() {
		drag = io.MouseDelta()
		w.dragged += abs(drag.X) + abs(drag.Y)
	}
	hovered := imgui.IsItemHovered()
	wheel := float64(0)
	if hovered {
		wheel = float64(io.MouseWheel())
	}
	clicked := hovered && imgui.IsMouseReleased(imgui.MouseButtonLeft) && w.dragged < 4

	var hover vec3
	var onPlanet bool
	var place func(p vec3, lift float32) (imgui.Vec2, bool)
	if w.flat {
		hover, onPlanet, place = w.flatView(size, mouse, drag, wheel, hovered)
	} else {
		hover, onPlanet, place = w.globeView(src, size, mouse, drag, wheel, hovered, io.DeltaTime())
	}

	list := imgui.WindowDrawList()
	list.AddImageV(*imgui.NewTextureRefTextureID(imgui.TextureID(w.r.texture)), pos, pos.Add(size),
		imgui.NewVec2(0, 1), imgui.NewVec2(1, 0), 0xFFFFFFFF)

	w.look.MarkedCell = -1
	if onPlanet && !w.still && !imgui.IsItemActive() {
		cell := w.layout.CellAt(hover)
		w.look.MarkedCell = cell
		city := w.cityOf[cell]
		if clicked {
			w.look.PickedCity = city
		}
		lat, lon := latLon(hover)
		tip := fmt.Sprintf("%.0f%s  %.0f%s\nregion %d, %v", math.Abs(degrees(lat)), side(lat, "N", "S"),
			math.Abs(degrees(lon)), side(lon, "E", "W"), cell, w.layout.Cells[cell].Type)
		if city >= 0 {
			c := &w.planet.Cities[city]
			tip = cityName(c) + "\n" + c.Size + "\n" + tip
		} else if t := w.layout.Cells[cell].Type; t == CellCity || t == CellCityArea {
			tip += " spot, not in use"
		}
		imutils.SetTooltip(tip)
	}
	list.PushClipRect(pos, pos.Add(size))
	w.drawLabels(list, pos, size, place)
	if w.Loading() {
		list.AddTextVec2(pos.Add(imutils.SVec2(12, 12)), 0xFFFFFFFF, fnt.I.HourglassTop+" Reading "+w.planet.DisplayName()+"...")
	} else if w.showTable && !w.flat && w.tableErr != nil {
		list.AddTextVec2(pos.Add(imutils.SVec2(12, 12)), 0xFF8080FF, "No holotable: "+w.tableErr.Error())
	}
	list.PopClipRect()
}

func abs(x float32) float32 { return max(x, -x) }

func side(v float64, plus, minus string) string {
	if v < 0 {
		return minus
	}
	return plus
}

func (w *Window) drawLabels(list *imgui.DrawList, pos, size imgui.Vec2, place func(p vec3, lift float32) (imgui.Vec2, bool)) {
	// On the globe the signs are part of the picture.
	if !w.flat || !w.look.ShowCities || !w.showLabels || !w.r.hasPlanet() {
		return
	}
	for i := range w.planet.Cities {
		at, ok := place(w.cityPlace(i), 1)
		if !ok {
			continue
		}
		at = at.Add(pos)
		icon := min(size.X, size.Y) * 0.036
		if w.r.cityIcons[0] != 0 {
			list.AddImageV(w.iconRef, at.Add(imgui.NewVec2(-icon/2, -icon*1.9)), at.Add(imgui.NewVec2(icon/2, -icon*0.9)),
				imgui.NewVec2(0, 0), imgui.NewVec2(1, 1), 0xFFFFFFFF)
		}
		name := cityName(&w.planet.Cities[i])
		text := imgui.CalcTextSize(name)
		at = at.Add(imgui.NewVec2(-text.X/2, icon*0.9))
		color := uint32(0xFFFFFFFF)
		if i == w.look.PickedCity {
			color = 0xFF66E0FF
		}
		pad := imutils.SVec2(4, 1)
		list.AddRectFilledV(at.Sub(pad), at.Add(text).Add(pad), 0xB0181008, imutils.S(3), 0)
		list.AddTextVec2(at, color, name)
	}
}

func (w *Window) globeView(src *Source, size, mouse, drag imgui.Vec2, wheel float64, hovered bool, dt float32) (vec3, bool, func(vec3, float32) (imgui.Vec2, bool)) {
	if w.showTable {
		w.loadTable(src)
	}
	if w.flying > 0 {
		w.flying = max(0, w.flying-dt)
		t := 1 - float64(w.flying)/flightTime
		t = t * t * (3 - 2*t)
		w.lat, w.lon = w.flyFrom[0]+(w.flyTo[0]-w.flyFrom[0])*t, w.flyFrom[1]+(w.flyTo[1]-w.flyFrom[1])*t
	}
	table := w.showTable && w.table != nil
	if table && !imgui.IsMouseDown(imgui.MouseButtonLeft) && (drag.X != 0 || drag.Y != 0) { // walk around the table
		w.tableAround = math.Remainder(w.tableAround-float64(drag.X)*0.006, 2*math.Pi)
		w.tableUp = max(rad(2), min(rad(80), w.tableUp+float64(drag.Y)*0.006))
	} else if drag.X != 0 || drag.Y != 0 {
		w.flying = 0
		// The place grabbed stays under the mouse (in the middle of the globe).
		far := w.distance
		if table {
			far *= tableStep
		}
		perPixel := 2 * math.Tan(globeFOV/2) * (far - 1) / float64(size.Y)
		perPixel = min(perPixel, 0.012)
		w.lon -= float64(drag.X) * perPixel / max(0.3, math.Cos(w.lat))
		w.lat += float64(drag.Y) * perPixel
	} else if w.spin && w.flying == 0 {
		w.lon = math.Remainder(w.lon-float64(dt)*0.12, 2*math.Pi)
	}
	w.lat = max(-1.55, min(1.55, w.lat))
	w.distance = 1 + (w.distance-1)*math.Pow(0.88, wheel)
	w.distance = max(1.08, min(14, w.distance))
	if table {
		w.distance = max(1.6, w.distance) // stay outside: the camera looks between ball and table
	}

	s := w.globeScene(size.X, size.Y)
	draw := func(under func()) {
		if err := w.r.drawGlobe(int32(size.X), int32(size.Y), s, under); err != nil {
			w.rErr = err
		}
	}
	if table { // always: its textures come in one by one
		w.drawn = nil
		draw(func() { w.table.RenderInto(size, s.View, s.Projection, s.Eye) })
	} else if w.changed(*s, size) {
		draw(nil)
	}
	var hover vec3
	var ok bool
	if hovered {
		hover, ok = s.under(mouse.X, mouse.Y, size.X, size.Y)
	}
	return hover, ok, func(p vec3, lift float32) (imgui.Vec2, bool) { return s.onScreen(p, lift, size.X, size.Y) }
}

// flatLook is the surface as flat maps show it: lit from above everywhere.
func (w *Window) flatLook() surface {
	look := w.look
	look.Sun, look.Ambient = w.look.Sun*(1.6/2.2), 0
	return look
}

func (w *Window) flatView(size, mouse, drag imgui.Vec2, wheel float64, hovered bool) (vec3, bool, func(vec3, float32) (imgui.Vec2, bool)) {
	w.updateMesh()
	width, height := float64(size.X), float64(size.Y)
	scale, _ := w.flatFit(width, height)
	if drag.X != 0 || drag.Y != 0 {
		if imgui.IsMouseDown(imgui.MouseButtonLeft) { // turn the globe under the map
			w.mapLon = math.Remainder(w.mapLon-float64(drag.X)/scale, 2*math.Pi)
			w.mapLat = max(-math.Pi/2, min(math.Pi/2, w.mapLat+float64(drag.Y)/scale))
		} else {
			w.panX -= float64(drag.X) / scale
			w.panY += float64(drag.Y) / scale
		}
	}
	m := w.mesh
	toPlane := func(px imgui.Vec2) (x, y float64) {
		return (m.min[0]+m.max[0])/2 + w.panX + (float64(px.X)-width/2)/scale,
			(m.min[1]+m.max[1])/2 + w.panY - (float64(px.Y)-height/2)/scale
	}
	if wheel != 0 { // zoom around the mouse
		x0, y0 := toPlane(mouse)
		w.zoom = max(0.5, min(40, w.zoom*math.Pow(1.15, wheel)))
		scale, _ = w.flatFit(width, height)
		x1, y1 := toPlane(mouse)
		w.panX += x0 - x1
		w.panY += y0 - y1
	}
	scale, fit := w.flatFit(width, height)
	turn := w.proj().turn(w.mapLat, w.mapLon)
	look := w.flatLook()
	if w.changed(struct {
		surface
		fit  [4]float32
		turn [3]vec3
	}{look, fit, turn}, size) {
		if err := w.r.drawFlat(int32(size.X), int32(size.Y), &look, fit, turn); err != nil {
			w.rErr = err
		}
	}
	var hover vec3
	var ok bool
	if hovered {
		x, y := toPlane(mouse)
		if hover, ok = m.nearest(x, y, (m.max[0]-m.min[0])/60); ok {
			hover = turnBy(turn, hover)
		}
	}
	return hover, ok, func(p vec3, _ float32) (imgui.Vec2, bool) {
		x, y, ok := m.project(turnBack(turn, p))
		return imgui.NewVec2(float32((x-(m.min[0]+m.max[0])/2-w.panX)*scale+width/2),
			float32(height/2-(y-(m.min[1]+m.max[1])/2-w.panY)*scale)), ok
	}
}

// Shot sets up a view for a picture made by a script (hd2planets -picture).
type Shot struct {
	Planet     string
	Projection string // empty: globe
	Table      bool
	Lat, Lon   float64 // degrees; NaN keeps the planet's own view
	Distance   float64 // globe radii, 0 keeps the default
	Parts      int     // wedges or turns, 0 keeps the default
	Galaxy     bool    // the galaxy map, with Planet marked if given
	Date       string  // day of the war on the galaxy map, YYYY-MM-DD
	Zoom, Tilt float64 // galaxy map: 1 shows all of it; degrees; NaN keeps the default
	Plain      bool    // no regions, cities or names
	Graticule  bool
	Still      bool // the mouse marks nothing
}

// Apply sets the window to a shot.
func (w *Window) Apply(s Shot) error {
	w.init()
	if err := w.Err(); err != nil {
		return err
	}
	if s.Planet != "" {
		p := w.catalog.Find(s.Planet)
		if p == nil {
			return fmt.Errorf("no planet is called %q", s.Planet)
		}
		w.SetPlanet(p)
	}
	w.galaxy = s.Galaxy
	if s.Galaxy {
		if err := w.gx.apply(s, w.planet); err != nil {
			return err
		}
	}
	w.showTable, w.still = s.Table, s.Still
	if w.flat = s.Projection != ""; s.Projection == "ground" { // hd2planets -export only
		w.flat = false
	}
	if w.flat {
		found := false
		for i := range Projections {
			if strings.Contains(strings.ToLower(Projections[i].Name), strings.ToLower(s.Projection)) {
				w.projection, found = i, true
				break
			}
		}
		if !found {
			return fmt.Errorf("no projection is called %q", s.Projection)
		}
	}
	if s.Lat == s.Lat && s.Lon == s.Lon {
		w.lat, w.lon = rad(s.Lat), rad(s.Lon)
		w.mapLat, w.mapLon = w.lat, w.lon
	}
	if s.Distance > 0 {
		w.distance = s.Distance
	}
	if s.Parts > 0 {
		w.parts = [2]int{s.Parts, s.Parts}
	}
	w.look.Graticule = s.Graticule
	if s.Plain {
		w.look.ShowRegions, w.look.ShowCities = false, false
	}
	return nil
}

// Picture is the last frame without the names.
func (w *Window) Picture() *image.NRGBA { return w.r.picture() }

// Delete frees the GPU objects.
func (w *Window) Delete() {
	w.gx.delete()
	if w.r != nil {
		w.r.delete()
		w.r = nil
	}
	if w.table != nil {
		w.table.Delete()
		w.table = nil
	}
}
