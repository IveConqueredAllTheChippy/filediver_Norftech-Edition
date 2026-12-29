// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package planetview

// The galaxy as the war table shows it: the disc, the sectors, supply lines and the small
// planet balls, with the game's own pictures and settings. How the game does it is written
// down in the fork's research notes; rings around planets, the time line and the line colours are ours.

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"unsafe"

	"github.com/go-gl/gl/v4.3-core/gl"
	"github.com/go-gl/mathgl/mgl32"
	"github.com/xypwn/filediver/cmd/filediver-gui/widgets/previews"
	"github.com/xypwn/filediver/cmd/filediver-gui/widgets/previews/common"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/unit/material"
)

const (
	hologramFolder = "content/env_ship/hologram/"
	discMaterial   = hologramFolder + "materials/hologram_galaxy_plane"
	presenceFolder = "content/ui/ship/menu/shared/galactic_presence/"
	bannerPicture  = presenceFolder + "hologram_banner"
	earthEmblem    = "content/ui/shared/faction/faction_logo_superearth"
	stationUnit    = hologramFolder + "units/hologram_democracy_station"
	destroyerUnit  = hologramFolder + "units/hologram_mission_select_player_ship"
	ballFolder     = hologramFolder + "materials/galaxy_view_planets/hologram_campaign_unit_"
)

// Pictures shared by all planets, by the shader's name for them.
var ballPictures = map[string]string{
	"common_picture":     hologramFolder + "textures/hologram_campaign_arctic_albedo",
	"superearth_picture": hologramFolder + "textures/hologram_campaign_superearth",
	"noise_picture":      "content/effects/textures_tiling/hologram_distort",
	"background_alpha":   hologramFolder + "textures/bot_sector_alpha",
}

var (
	// The gloom's; game versions from before the gloom have none.
	sporePictures = []string{"spore_noise", "perlin_noise"}
	sporePaths    = []string{"content/ui/shared/misc/spore_obfuscation", "content/ui/shared/misc/spore_perlin"}
	discTextures  = []string{"galaxy_shape", "galaxy_dust", "galaxy_stars"}
	discSettings  = []setting{
		{"dust_color", 3}, {"star_color", 3}, {"dust_fbm", 3}, {"star_opacities", 4},
		{"dust_opacity", 1}, {"galaxy_thickness", 1}, {"star_tiling_amount", 1}, {"dust_tiling_amount", 1},
		{"center_light_intensity", 1}, {"center_light_distance_mult", 1}, {"center_light_distance_falloff", 1},
		{"shadow_intensity", 1}, {"planet_shadow_distance_falloff", 2},
	}
)

// ballLook is BallLook in shaders/ball.glsl.
type ballLook [9][4]float32

const superEarthBall = "homeworld_superearth"

func ballMaterial(ball string) stingray.Hash {
	if hex, ok := strings.CutPrefix(ball, "0x"); ok { // one without a known name
		if v, err := strconv.ParseUint(hex, 16, 64); err == nil {
			return stingray.Hash{Value: v}
		}
	}
	return stingray.Sum(ballFolder + ball)
}

func readMaterial(get GetResourceFunc, name stingray.Hash) (*material.Material, error) {
	b, ok, err := get(stingray.NewFileID(name, stingray.Sum("material")), stingray.DataMain)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, errors.New("not in the game files")
	}
	return material.LoadMain(bytes.NewReader(b))
}

func readSettings(m *material.Material, list []setting) (map[string][]float32, error) {
	out := map[string][]float32{}
	for _, s := range list {
		v := m.Settings[stingray.Sum(s.name).Thin()]
		if len(v) < s.size {
			return nil, fmt.Errorf("no setting %v", s.name)
		}
		out[s.name] = v[:s.size]
	}
	return out, nil
}

func readBall(get GetResourceFunc, ball string) (l ballLook, err error) {
	m, err := readMaterial(get, ballMaterial(ball))
	if err != nil {
		return l, err
	}
	for i, slots := range [len(l)][]setting{
		{{"hologram_color", 3}, {"city_emissive_amount", 1}},
		{{"hologram_color_01", 3}, {"water_opacity", 1}},
		{{"water_color", 3}, {"water_contrast", 1}},
		{{"cloud_color", 3}, {"cloud_opacity", 1}},
		{{"sun_col", 3}, {"cloud_contrast", 1}},
		{{"city_emissive_color", 3}, {"diffuse_intensity", 1}},
		{{"color_tint", 3}, {"ambient_amount", 1}},
		{{"uv_rotate_01", 1}, {"uv_rotate_02", 1}, {"water_rotate", 1}, {"cloud_rotate", 1}},
		{{"cloud_speed_u", 1}, {"cloud_speed_v", 1}, {"use_channel_r_for_water", 1}},
	} {
		v, err := readSettings(m, slots)
		if err != nil {
			return l, err
		}
		at := 0
		for _, s := range slots {
			at += copy(l[i][at:], v[s.name])
		}
	}
	if ball == superEarthBall {
		l[8][3] = 1
	}
	return l, nil
}

// galaxyData is what the galaxy view needs of the game files.
type galaxyData struct {
	settings map[string][]float32
	textures map[string]*texData
	looks    []ballLook
	lookOf   map[string]int // by Planet.Ball
	// What stands on the map. Missing ones are left out.
	marks              map[string]*texData // by path
	station, destroyer []float32
}

func readGalaxy(get GetResourceFunc, balls []string) (*galaxyData, error) {
	d := &galaxyData{textures: map[string]*texData{}, lookOf: map[string]int{}}
	m, err := readMaterial(get, stingray.Sum(discMaterial))
	if err != nil {
		return nil, fmt.Errorf("the galaxy's material: %w", err)
	}
	if d.settings, err = readSettings(m, discSettings); err != nil {
		return nil, fmt.Errorf("the galaxy's material: %w", err)
	}
	pictures := map[string]stingray.Hash{}
	for _, n := range discTextures {
		pictures[n] = m.Textures[stingray.Sum(n).Thin()]
	}
	for n, path := range ballPictures {
		pictures[n] = stingray.Sum(path)
	}
	for n, h := range pictures {
		if d.textures[n], err = readTexture(get, h); err != nil {
			return nil, fmt.Errorf("the galaxy's picture %v: %w", n, err)
		}
	}
	for _, ball := range balls {
		if _, ok := d.lookOf[ball]; ok {
			continue
		}
		l, err := readBall(get, ball)
		if err != nil {
			return nil, fmt.Errorf("planet look %v: %w", ball, err)
		}
		d.lookOf[ball] = len(d.looks)
		d.looks = append(d.looks, l)
	}
	d.readExtras(get)
	return d, nil
}

// readExtras reads what the map can do without: an older game version has not all of it.
func (d *galaxyData) readExtras(get GetResourceFunc) {
	for i, n := range sporePictures {
		if t, err := readTexture(get, stingray.Sum(sporePaths[i])); err == nil {
			d.textures[n] = t
		}
	}
	d.marks = map[string]*texData{}
	paths := []string{bannerPicture, earthEmblem}
	if snap, err := LoadSnapshot(); err == nil {
		for _, flags := range snap.Flags {
			for _, f := range flags {
				paths = append(paths, presenceFolder+f.Icon)
			}
		}
	}
	for _, path := range paths {
		if d.marks[path] == nil {
			if t, err := readTexture(get, stingray.Sum(path)); err == nil {
				d.marks[path] = t
			}
		}
	}
	shapes, _ := previews.ReadShapes(common.GetResourceFunc(get), []stingray.Hash{stingray.Sum(stationUnit), stingray.Sum(destroyerUnit)})
	if shapes[0] != nil {
		d.station = solidOf(shapes[0])
	}
	if shapes[1] != nil {
		d.destroyer = solidOf(shapes[1])
	}
}

// Zoom of the game's table: the whole disc at zoomFar, one corner of it at zoomNear.
const (
	zoomFar  = 1.3
	zoomNear = 7.5
)

// Balls shrink on the map while it grows, so that they do not fill the view: the game's
// rule for its map items, with its numbers for planets.
func ballRadius(zoom float64) float64 {
	const size, factor = 0.045 / 2, 0.35
	return size / zoomFar * (1 + (1-factor/2)*(zoomFar/zoom-1))
}

func smooth(a, b, x float64) float64 {
	t := max(0, min(1, (x-a)/(b-a)))
	return t * t * (3 - 2*t)
}

// Colours of the sides: on sectors as they come out on the ship's table (measured on
// screenshots), brighter ones on names, flags and lines.
var (
	sectorColors = [5][3]float32{SideTerminids: {182. / 255, 122. / 255, 34. / 255}, SideAutomatons: {165. / 255, 22. / 255, 45. / 255}, SideIlluminate: {128. / 255, 52. / 255, 165. / 255}}
	sideColors   = [5][3]float32{SideNone: {.5, .5, .5}, SideSuperEarth: {.36, .75, 1}, SideTerminids: {1, .76, .1}, SideAutomatons: {1, .3, .26}, SideIlluminate: {.78, .42, 1}}
)

// Supply lines run from the colour of one end's holder to the other's.
var lineColors = [5][3]float32{SideNone: {.6, .6, .6}, SideSuperEarth: {.62, .9, 1}, SideTerminids: {1, .7, .3}, SideAutomatons: {1, .45, .33}, SideIlluminate: {.85, .5, 1}}

// Effects of the ball shader, as the game's table of galaxy effects uses them.
const (
	effectPurple = 2 // black holes that are up to something
	effectOrange = 4 // destroyed by the death laser
	effectGlitch = 5 // undiscovered rifts
)

type galaxyBall struct {
	planet      *WarPlanet
	look        int
	effect      int
	destruction float32
	hide        float32
}

// galaxyScene is one frame of the galaxy.
type galaxyScene struct {
	View, Projection mgl32.Mat4
	Eye, Up          mgl32.Vec3
	Zoom             float64
	Time             float32
	Brightness       float32
	Balls            []galaxyBall
	Sides            [sectorCount]Side
	BallSize         float32
	Sectors, Rings   bool
	Links            bool
	MarkedSector     int
	Marked           int        // planet number or -1
	Names            [5]float64 // where each side's name goes on the rim, radians clockwise from the top; NaN: nowhere
	SideNames        bool
	Gloom            bool // where gloomMap was last sent for, see setGloom
	Station, Ship    int  // planet they are at, or -1
	Flags            []galaxyFlag
}

type galaxyFlag struct {
	planet *WarPlanet
	flag   Flag
}

// radiusOf is a planet's radius on the map. The table shows those that are fought for larger.
func (s *galaxyScene) radiusOf(p *WarPlanet) float32 {
	r := s.radius()
	if p.Attacker != SideNone || p.Owner > SideSuperEarth && p.Health < 100 {
		r *= 1.35
	}
	return r
}

func (s *galaxyScene) radius() float32 { return float32(ballRadius(s.Zoom)) * s.BallSize }

// galaxyRenderer owns the GPU side of the galaxy view.
type galaxyRenderer struct {
	disc, shadow, sectors, lines, ball, clouds *program

	marks              *marker
	pictures           map[string]uint32 // of marks, by path
	station, destroyer *solid
	gloom              uint32

	settings map[string][]float32
	textures map[string]uint32
	lookOf   map[string]int
	looks    uint32
	pieces   uint32

	shadowFBO, shadowMap uint32
	ballVAO, ballVBO     uint32
	lineVAO, lineVBO     uint32
	shadowsOf            any // what the shadow map shows
}

const shadowSize = 1024

func newGalaxyRenderer() (*galaxyRenderer, error) {
	g := &galaxyRenderer{}
	for _, p := range []struct {
		to    **program
		files []string
	}{
		{&g.disc, []string{"disc.vert", "disc.frag"}},
		{&g.shadow, []string{"shadow.vert", "shadow.frag"}},
		{&g.sectors, []string{"disc.vert", "sectors.frag"}},
		{&g.lines, []string{"lines.vert", "lines.frag"}},
		{&g.ball, []string{"ball.vert", "ball.frag"}},
		{&g.clouds, []string{"disc.vert", "gloom.frag"}},
	} {
		prog, err := newProgram(p.files...)
		if err != nil {
			return nil, err
		}
		*p.to = prog
	}
	var err error
	if g.marks, err = newMarker(); err != nil {
		return nil, err
	}
	gl.GenBuffers(1, &g.looks)
	gl.GenBuffers(1, &g.ballVBO)
	gl.GenVertexArrays(1, &g.ballVAO)
	gl.BindVertexArray(g.ballVAO)
	gl.BindBuffer(gl.ARRAY_BUFFER, g.ballVBO)
	for i, size := range []int32{4, 4, 4, 4} {
		gl.EnableVertexAttribArray(uint32(i))
		gl.VertexAttribPointerWithOffset(uint32(i), size, gl.FLOAT, false, ballFloats*4, uintptr(i*16))
		gl.VertexAttribDivisor(uint32(i), 1)
	}
	gl.GenBuffers(1, &g.lineVBO)
	gl.GenVertexArrays(1, &g.lineVAO)
	gl.BindVertexArray(g.lineVAO)
	gl.BindBuffer(gl.ARRAY_BUFFER, g.lineVBO)
	at := 0
	for i, size := range []int32{2, 2, 4} {
		gl.EnableVertexAttribArray(uint32(i))
		gl.VertexAttribPointerWithOffset(uint32(i), size, gl.FLOAT, false, lineFloats*4, uintptr(at*4))
		at += int(size)
	}
	gl.BindVertexArray(0)

	m := sectorMap()
	dataTexture(&g.pieces)
	gl.PixelStorei(gl.UNPACK_ALIGNMENT, 1)
	gl.TexImage2D(gl.TEXTURE_2D, 0, gl.R8UI, sectorSlices, sectorRings, 0, gl.RED_INTEGER, gl.UNSIGNED_BYTE, gl.Ptr(&m[0][0]))
	gl.PixelStorei(gl.UNPACK_ALIGNMENT, 4)

	gl.GenTextures(1, &g.shadowMap)
	gl.BindTexture(gl.TEXTURE_2D, g.shadowMap)
	gl.TexImage2D(gl.TEXTURE_2D, 0, gl.R8, shadowSize, shadowSize, 0, gl.RED, gl.UNSIGNED_BYTE, nil)
	gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_MIN_FILTER, gl.LINEAR)
	gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_MAG_FILTER, gl.LINEAR)
	gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_S, gl.CLAMP_TO_EDGE)
	gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_T, gl.CLAMP_TO_EDGE)
	gl.BindTexture(gl.TEXTURE_2D, 0)
	gl.GenFramebuffers(1, &g.shadowFBO)
	gl.BindFramebuffer(gl.FRAMEBUFFER, g.shadowFBO)
	gl.FramebufferTexture2D(gl.FRAMEBUFFER, gl.COLOR_ATTACHMENT0, gl.TEXTURE_2D, g.shadowMap, 0)
	ok := gl.CheckFramebufferStatus(gl.FRAMEBUFFER) == gl.FRAMEBUFFER_COMPLETE
	gl.BindFramebuffer(gl.FRAMEBUFFER, 0)
	if !ok {
		return nil, errors.New("the graphics driver refused the shadow picture")
	}
	return g, nil
}

func (g *galaxyRenderer) ready() bool { return g.textures != nil }

func (g *galaxyRenderer) clear() {
	for _, id := range g.textures {
		gl.DeleteTextures(1, &id)
	}
	for _, id := range g.pictures {
		gl.DeleteTextures(1, &id)
	}
	g.station.delete()
	g.destroyer.delete()
	g.station, g.destroyer = nil, nil
	g.textures, g.pictures, g.shadowsOf = nil, nil, nil
}

// setGloom sends a gloomMap.
func (g *galaxyRenderer) setGloom(m []float32) {
	dataTexture(&g.gloom)
	gl.TexImage2D(gl.TEXTURE_2D, 0, gl.R16F, gloomSize, gloomSize, 0, gl.RED, gl.FLOAT, gl.Ptr(m))
	gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_MIN_FILTER, gl.LINEAR)
	gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_MAG_FILTER, gl.LINEAR)
	gl.BindTexture(gl.TEXTURE_2D, 0)
}

func (g *galaxyRenderer) setData(d *galaxyData) {
	g.clear()
	g.settings, g.lookOf, g.textures = d.settings, d.lookOf, map[string]uint32{}
	for n, t := range d.textures {
		g.textures[n] = t.upload()
	}
	g.pictures = map[string]uint32{}
	for path, t := range d.marks {
		g.pictures[path] = t.upload()
		gl.BindTexture(gl.TEXTURE_2D, g.pictures[path])
		gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_S, gl.CLAMP_TO_EDGE)
		gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_T, gl.CLAMP_TO_EDGE)
	}
	g.station, g.destroyer = newSolid(d.station), newSolid(d.destroyer)
	gl.BindBuffer(gl.SHADER_STORAGE_BUFFER, g.looks)
	gl.BufferData(gl.SHADER_STORAGE_BUFFER, len(d.looks)*int(unsafe.Sizeof(ballLook{})), gl.Ptr(d.looks), gl.STATIC_DRAW)
	gl.BindBuffer(gl.SHADER_STORAGE_BUFFER, 0)
}

const (
	ballFloats = 16
	lineFloats = 8
)

func setUniform(p *program, name string, v []float32) {
	switch len(v) {
	case 1:
		p.float(name, v[0])
	case 2:
		gl.Uniform2f(p.at(name), v[0], v[1])
	case 3:
		p.vec3(name, [3]float32(v))
	case 4:
		gl.Uniform4f(p.at(name), v[0], v[1], v[2], v[3])
	}
}

func (g *galaxyRenderer) bind(p *program, unit int, name string, id uint32) {
	gl.ActiveTexture(gl.TEXTURE0 + uint32(unit))
	gl.BindTexture(gl.TEXTURE_2D, id)
	p.int(name, unit)
}

// bakeShadows draws the planets' shadows; only when planets move or change size.
func (g *galaxyRenderer) bakeShadows(s *galaxyScene) {
	type key struct {
		size float32
		sum  float64
	}
	k := key{size: float32(math.Round(float64(s.radius())*1e4) / 1e4)}
	v := make([]float32, 0, len(s.Balls)*4)
	for i, b := range s.Balls {
		k.sum += (b.planet.X*3 + b.planet.Y*7 + float64(s.radiusOf(b.planet))) * float64(i+1)
		if b.hide < 1 {
			v = append(v, float32(b.planet.X), float32(b.planet.Y), s.radiusOf(b.planet), 0)
		}
	}
	if g.shadowsOf == any(k) || len(v) == 0 {
		return
	}
	g.shadowsOf = k
	var fbo int32
	var viewport [4]int32
	gl.GetIntegerv(gl.DRAW_FRAMEBUFFER_BINDING, &fbo)
	gl.GetIntegerv(gl.VIEWPORT, &viewport[0])
	gl.BindFramebuffer(gl.FRAMEBUFFER, g.shadowFBO)
	gl.Viewport(0, 0, shadowSize, shadowSize)
	gl.ClearColor(1, 1, 1, 1)
	gl.Clear(gl.COLOR_BUFFER_BIT)
	gl.Enable(gl.BLEND)
	gl.BlendEquation(gl.FUNC_ADD)
	gl.BlendFunc(gl.DST_COLOR, gl.ZERO)
	gl.UseProgram(g.shadow.id)
	setUniform(g.shadow, "planet_shadow_distance_falloff", g.settings["planet_shadow_distance_falloff"])
	gl.BindVertexArray(g.ballVAO)
	gl.BindBuffer(gl.ARRAY_BUFFER, g.ballVBO)
	gl.BufferData(gl.ARRAY_BUFFER, len(v)*4, gl.Ptr(v), gl.STREAM_DRAW)
	gl.VertexAttribPointerWithOffset(0, 4, gl.FLOAT, false, 16, 0)
	for i := uint32(1); i < 4; i++ {
		gl.DisableVertexAttribArray(i)
	}
	gl.DrawArraysInstanced(gl.TRIANGLE_STRIP, 0, 4, int32(len(v)/4))
	gl.VertexAttribPointerWithOffset(0, 4, gl.FLOAT, false, ballFloats*4, 0)
	for i := uint32(1); i < 4; i++ {
		gl.EnableVertexAttribArray(i)
	}
	gl.BindFramebuffer(gl.FRAMEBUFFER, uint32(fbo))
	gl.Viewport(viewport[0], viewport[1], viewport[2], viewport[3])
}

func (s *galaxyScene) find(number int) *galaxyBall {
	i, ok := slices.BinarySearchFunc(s.Balls, number, func(b galaxyBall, n int) int { return cmp.Compare(b.planet.Number, n) })
	if !ok {
		return nil
	}
	return &s.Balls[i]
}

// lineMesh lays strips between planets: supply lines, then attacks over them.
func (s *galaxyScene) lineMesh() []float32 {
	var out []float32
	r := float64(s.radius())
	strip := func(a, b *WarPlanet, wide float64, c, d [3]float32, alpha float32) {
		dx, dy := b.X-a.X, b.Y-a.Y
		l := math.Hypot(dx, dy)
		gap := 0.95 * r
		if l < 2*gap {
			return
		}
		dx, dy = dx/l, dy/l
		x0, y0, x1, y1 := a.X+dx*gap, a.Y+dy*gap, b.X-dx*gap, b.Y-dy*gap
		put := func(x, y, along, side float64) {
			c := c
			if along > 0 {
				c = d
			}
			out = append(out, float32(x-dy*side*wide), float32(y+dx*side*wide), float32(along), float32(side), c[0], c[1], c[2], alpha)
		}
		put(x0, y0, 0, -1)
		put(x1, y1, l, -1)
		put(x0, y0, 0, 1)
		put(x0, y0, 0, 1)
		put(x1, y1, l, -1)
		put(x1, y1, l, 1)
	}
	wide := 0.0075 / math.Sqrt(s.Zoom)
	type pair [2]int
	seen := map[pair]bool{}
	for i := range s.Balls {
		p := s.Balls[i].planet
		for _, n := range p.Links {
			q := s.find(n)
			k := pair{min(p.Number, n), max(p.Number, n)}
			if q == nil || seen[k] {
				continue
			}
			seen[k] = true
			alpha := float32(0.8)
			if !s.Links {
				if alpha = 0; p.Number != s.Marked && n != s.Marked {
					continue
				}
			}
			if p.Number == s.Marked || n == s.Marked {
				alpha = 1
			}
			strip(p, q.planet, wide, lineColors[p.Owner], lineColors[q.planet.Owner], alpha*float32(0.25+0.75*smooth(1.3, 3, s.Zoom)))
		}
	}
	for i := range s.Balls {
		p := s.Balls[i].planet
		for _, n := range p.Attacks {
			if q := s.find(n); q != nil {
				strip(p, q.planet, wide*0.8, sideColors[p.Owner], lineColors[q.planet.Owner], 1.001+float32(smooth(1.3, 3, s.Zoom)))
			}
		}
	}
	return out
}

// draw paints the galaxy into the bound framebuffer.
func (g *galaxyRenderer) draw(s *galaxyScene) {
	if !g.ready() {
		return
	}
	g.bakeShadows(s)
	viewProj := s.Projection.Mul4(s.View)
	gl.Disable(gl.DEPTH_TEST)
	gl.Enable(gl.BLEND)
	gl.BlendEquation(gl.FUNC_ADD)
	gl.BlendFuncSeparate(gl.SRC_ALPHA, gl.ONE_MINUS_SRC_ALPHA, gl.ONE, gl.ONE_MINUS_SRC_ALPHA)

	gl.BindVertexArray(g.ballVAO) // the disc's corners come from their number
	gl.UseProgram(g.disc.id)
	g.disc.mat4("view_projection", viewProj)
	g.disc.vec3("eye", s.Eye)
	g.disc.float("brightness", s.Brightness)
	for _, d := range discSettings {
		setUniform(g.disc, d.name, g.settings[d.name])
	}
	for i, n := range discTextures {
		g.bind(g.disc, i, n, g.textures[n])
	}
	g.bind(g.disc, len(discTextures), "shadows", g.shadowMap)
	gl.DrawArrays(gl.TRIANGLE_STRIP, 0, 4)

	if s.Sectors {
		p := g.sectors
		gl.UseProgram(p.id)
		p.mat4("view_projection", viewProj)
		var fills [sectorCount][4]float32
		for i, side := range s.Sides {
			if side >= SideTerminids {
				c := sectorColors[side]
				fills[i] = [4]float32{c[0], c[1], c[2], 1}
			}
		}
		gl.Uniform4fv(p.at("fills"), sectorCount, &fills[0][0])
		p.int("marked", s.MarkedSector)
		p.float("fill_strength", float32(1-0.5*smooth(3.75, zoomNear, s.Zoom)))
		p.float("border", float32(0.003/s.Zoom))
		p.float("background_tile", 98.85)
		p.float("side_glow", float32(smooth(2, 4.5, s.Zoom)))
		g.bind(p, 0, "pieces", g.pieces)
		g.bind(p, 1, "background_alpha", g.textures["background_alpha"])
		gl.DrawArrays(gl.TRIANGLE_STRIP, 0, 4)
	}

	if s.Gloom && g.textures["spore_noise"] != 0 && g.textures["perlin_noise"] != 0 {
		p := g.clouds
		gl.BindVertexArray(g.ballVAO)
		gl.UseProgram(p.id)
		p.mat4("view_projection", viewProj)
		p.float("time", s.Time)
		p.float("brightness", s.Brightness)
		g.bind(p, 0, "gloom", g.gloom)
		for i, n := range sporePictures {
			g.bind(p, i+1, n, g.textures[n])
		}
		gl.BlendFunc(gl.ONE, gl.ONE_MINUS_SRC_ALPHA)
		gl.DrawArrays(gl.TRIANGLE_STRIP, 0, 4)
		gl.BlendFuncSeparate(gl.SRC_ALPHA, gl.ONE_MINUS_SRC_ALPHA, gl.ONE, gl.ONE_MINUS_SRC_ALPHA)
	}
	if s.SideNames {
		g.marks.drawMarks(viewProj, g.sideNames(s))
		gl.BlendFuncSeparate(gl.SRC_ALPHA, gl.ONE_MINUS_SRC_ALPHA, gl.ONE, gl.ONE_MINUS_SRC_ALPHA)
	}

	if v := s.lineMesh(); len(v) > 0 {
		gl.UseProgram(g.lines.id)
		g.lines.mat4("view_projection", viewProj)
		g.lines.float("time", s.Time)
		g.lines.float("dash", float32(0.03/math.Sqrt(s.Zoom)))
		gl.BindVertexArray(g.lineVAO)
		gl.BindBuffer(gl.ARRAY_BUFFER, g.lineVBO)
		gl.BufferData(gl.ARRAY_BUFFER, len(v)*4, gl.Ptr(v), gl.STREAM_DRAW)
		gl.DrawArrays(gl.TRIANGLES, 0, int32(len(v)/lineFloats))
	}

	balls := slices.Clone(s.Balls)
	depth := func(b galaxyBall) float32 {
		return s.Eye.Sub(mgl32.Vec3{float32(b.planet.X), float32(b.planet.Y), 0}).LenSqr()
	}
	slices.SortStableFunc(balls, func(a, b galaxyBall) int { return cmp.Compare(depth(b), depth(a)) })
	v := make([]float32, 0, len(balls)*ballFloats)
	for _, b := range balls {
		r, marked := s.radiusOf(b.planet), float32(0)
		if b.planet.Number == s.Marked {
			marked = 1
		}
		// A ring in the holder's colour; where there is a fight, Super Earth's share of it.
		ring, progress, enemy := [4]float32{}, float32(1), b.planet.Owner
		if s.Rings || marked > 0 {
			c := sideColors[b.planet.Owner]
			if b.planet.Attacker != SideNone {
				enemy, progress = b.planet.Attacker, float32(b.planet.Health)/100
			} else if b.planet.Owner > SideSuperEarth && b.planet.Health < 100 {
				c, progress = sideColors[SideSuperEarth], 1-float32(b.planet.Health)/100
			}
			ring = [4]float32{c[0], c[1], c[2], .85}
			if b.effect != 0 || b.destruction > 0 {
				ring[3] *= 0.4
			}
		}
		v = append(v, float32(b.planet.X), float32(b.planet.Y), 0, r,
			float32(b.look), float32(b.effect), b.destruction, b.hide,
			ring[0], ring[1], ring[2], ring[3], progress, marked, float32(enemy), 0)
	}
	if len(v) > 0 {
		p := g.ball
		gl.BlendFunc(gl.ONE, gl.ONE_MINUS_SRC_ALPHA)
		gl.UseProgram(p.id)
		p.mat4("view_projection", viewProj)
		p.vec3("eye", s.Eye)
		p.vec3("up", s.Up)
		gl.Uniform3fv(p.at("side_colors"), int32(len(sideColors)), &sideColors[0][0])
		p.float("time", s.Time)
		p.float("brightness", s.Brightness)
		for i, n := range []string{"common_picture", "superearth_picture", "noise_picture"} {
			g.bind(p, i, n, g.textures[n])
		}
		gl.BindBufferBase(gl.SHADER_STORAGE_BUFFER, 0, g.looks)
		gl.BindVertexArray(g.ballVAO)
		gl.BindBuffer(gl.ARRAY_BUFFER, g.ballVBO)
		gl.BufferData(gl.ARRAY_BUFFER, len(v)*4, gl.Ptr(v), gl.STREAM_DRAW)
		gl.DrawArraysInstanced(gl.TRIANGLE_STRIP, 0, 4, int32(len(balls)))
		gl.BindBufferBase(gl.SHADER_STORAGE_BUFFER, 0, 0)
	}
	g.drawStanding(s, viewProj)
	gl.BindBuffer(gl.ARRAY_BUFFER, 0)
	gl.BindVertexArray(0)
	gl.Disable(gl.BLEND)
}

func (g *galaxyRenderer) delete() {
	g.clear()
	for _, p := range []*program{g.disc, g.shadow, g.sectors, g.lines, g.ball, g.clouds} {
		gl.DeleteProgram(p.id)
	}
	g.marks.delete()
	for _, id := range []*uint32{&g.pieces, &g.shadowMap, &g.gloom} {
		gl.DeleteTextures(1, id)
	}
	for _, id := range []*uint32{&g.looks, &g.ballVBO, &g.lineVBO} {
		gl.DeleteBuffers(1, id)
	}
	gl.DeleteVertexArrays(1, &g.ballVAO)
	gl.DeleteVertexArrays(1, &g.lineVAO)
	gl.DeleteFramebuffers(1, &g.shadowFBO)
}

// sideNames writes who holds the rim along the rim.
func (g *galaxyRenderer) sideNames(s *galaxyScene) []mark {
	alpha := float32(1 - smooth(1.6, 2.4, s.Zoom))
	if alpha <= 0 {
		return nil
	}
	var out []mark
	for side := SideTerminids; side <= SideIlluminate; side++ {
		middle := s.Names[side]
		if middle != middle {
			continue
		}
		w := g.marks.text(strings.ToUpper(side.String()))
		const high, pieces = 0.12, 32
		inner, outer := 0.87, 0.87+high
		way := 1.0 // clockwise
		if math.Cos(middle) < -0.2 {
			way, inner, outer = -1, outer, inner // or it would stand on its head
		}
		wide := high * float64(w.aspect) / 0.93 // radians
		at := func(a, r float64) mgl32.Vec3 {
			return mgl32.Vec3{float32(r * math.Sin(a)), float32(r * math.Cos(a)), 0.004}
		}
		c := sideColors[side]
		for _, shade := range []bool{true, false} {
			for i := range pieces {
				u0, u1 := float64(i)/pieces, float64(i+1)/pieces
				a0, a1 := middle+way*wide*(u0-0.5), middle+way*wide*(u1-0.5)
				low := at(a0, inner)
				m := mark{corner: low, right: at(a1, inner).Sub(low), up: at(a0, outer).Sub(low), lean: at(a1, outer).Sub(at(a1, inner)).Sub(at(a0, outer).Sub(low)), picture: w.picture,
					color: [4]float32{c[0], c[1], c[2], alpha}, part: [4]float32{float32(u0), 0, float32(u1), 1}}
				if shade {
					m.color = [4]float32{.12, .05, .03, alpha * 0.8}
					m.corner = m.corner.Add(mgl32.Vec3{0.004, -0.004, -0.002})
				}
				out = append(out, m)
			}
		}
	}
	return out
}

// drawStanding draws flags, the station and the destroyer over the planets.
func (g *galaxyRenderer) drawStanding(s *galaxyScene, viewProj mgl32.Mat4) {
	r := s.radius()
	side := s.Eye.Sub(mgl32.Vec3{}).Normalize() // only a fallback
	if x := s.View.Row(0).Vec3(); x.Len() > 0 {
		side = x
	}
	side = side.Normalize()
	flat := mgl32.Vec3{0, 0, 1}.Cross(side).Normalize() // on the disc, away from the viewer
	// Upright on the disc, leaning back so that it can be read from straight above.
	pole := mgl32.Vec3{0, 0, 0.6}.Add(s.Up).Normalize()
	place := func(p *WarPlanet, right, away, high float32) mgl32.Vec3 {
		return mgl32.Vec3{float32(p.X), float32(p.Y), high * r}.Add(side.Mul(right * r)).Add(flat.Mul(away * r))
	}
	white := [4]float32{1, 1, 1, 1}
	var list []mark
	shown := float32(smooth(1.6, 2.6, s.Zoom))
	if shown > 0 {
		for _, f := range s.Flags {
			c := sideColors[f.flag.Side]
			color := [4]float32{c[0]*0.75 + 0.25, c[1]*0.75 + 0.25, c[2]*0.75 + 0.25, shown}
			foot := place(f.planet, 2.7, 0.5, 0)
			list = append(list, mark{kind: markRing, value: 0.9, color: color}.centered(foot, side.Mul(1.8*r), flat.Mul(1.8*r)))
			list = append(list, mark{kind: markFill, color: color}.centered(foot.Add(pole.Mul(0.5*r)), side.Mul(0.07*r), pole.Mul(r)))
			// The banner's picture has the end of the pole in its lower right corner.
			left, right := side.Mul(1.45*r), pole.Mul(3.1*r)
			corner := foot.Add(pole.Mul(0.4 * r)).Sub(left).Add(side.Mul(0.035 * r))
			if id := g.pictures[bannerPicture]; id != 0 {
				color[3] *= 0.94
				list = append(list, mark{corner: corner, right: left, up: right, picture: id, color: color})
			}
			if id := g.pictures[presenceFolder+f.flag.Icon]; id != 0 {
				at := corner.Add(left.Mul(0.5)).Add(right.Mul(0.66))
				list = append(list, mark{picture: id, color: [4]float32{1, 1, 1, shown}}.centered(at, side.Mul(1.25*r), pole.Mul(1.25*r)))
			}
		}
	}
	size := 2.4 * r
	if b := s.find(s.Station); b != nil && g.station != nil && shown > 0 {
		at := place(b.planet, -2.6, 0.6, 0)
		list = append(list, mark{kind: markRing, value: 0.9, color: [4]float32{1, 1, 1, shown}}.centered(at, side.Mul(1.8*r), flat.Mul(1.8*r)))
		if id := g.pictures[earthEmblem]; id != 0 {
			list = append(list, mark{picture: id, color: [4]float32{1, 1, 1, shown}}.centered(at, side.Mul(1.15*r), flat.Mul(1.15*r)))
		}
	}
	g.marks.drawMarks(viewProj, list)

	gl.Enable(gl.DEPTH_TEST)
	gl.DepthFunc(gl.LEQUAL)
	if b := s.find(s.Station); b != nil {
		at := place(b.planet, -2.6*shown, 0.6*shown+1.1*shown, 1.6)
		g.marks.drawSolid(viewProj, mgl32.Translate3D(at[0], at[1], at[2]).Mul4(mgl32.HomogRotate3DZ(-math.Pi*3/4)).Mul4(mgl32.Scale3D(size, size, size)), s.Eye, g.station, [3]float32(white[:3]), false)
	}
	if b := s.find(s.Ship); b != nil {
		at := place(b.planet, 0, 2.3*shown, 1.6)
		big := 3.1 * r
		g.marks.drawSolid(viewProj, mgl32.Translate3D(at[0], at[1], at[2]).Mul4(mgl32.HomogRotate3DZ(-math.Pi/2)).Mul4(mgl32.Scale3D(big, big, big)), s.Eye, g.destroyer, [3]float32{1, .92, .3}, false)
	}
	gl.Disable(gl.DEPTH_TEST)
}
