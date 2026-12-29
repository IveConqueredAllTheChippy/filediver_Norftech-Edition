// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package planetview

import (
	"embed"
	"errors"
	"fmt"
	"image"
	"io/fs"
	"math"

	"github.com/go-gl/gl/v4.3-core/gl"
	"github.com/go-gl/mathgl/mgl32"
	"github.com/xypwn/filediver/cmd/filediver-gui/glutils"
	"github.com/xypwn/filediver/cmd/filediver-gui/widgets/previews/materials"
)

//go:embed shaders
var shaderFS embed.FS

// shaderSources is shaderFS and, behind it, the unit preview's shaders, which hold the parts
// that both draw planets with (planet_surface.glsl, planet_ball.glsl, screencolor.glsl).
type shaderSources struct{}

func (shaderSources) Open(name string) (fs.File, error) {
	f, err := shaderFS.Open(name)
	if errors.Is(err, fs.ErrNotExist) {
		return materials.ShaderSources.Open(name)
	}
	return f, err
}

// program is a shader program with its uniform places.
type program struct {
	id  uint32
	loc map[string]int32
}

func newProgram(files ...string) (*program, error) {
	for i := range files {
		files[i] = "shaders/" + files[i]
	}
	id, err := glutils.CreateProgramFromSources(shaderSources{}, files...)
	if err != nil {
		return nil, fmt.Errorf("%v: %w", files, err)
	}
	return &program{id: id, loc: map[string]int32{}}, nil
}

func (p *program) at(name string) int32 {
	l, ok := p.loc[name]
	if !ok {
		l = gl.GetUniformLocation(p.id, gl.Str(name+"\x00"))
		p.loc[name] = l
	}
	return l
}

func (p *program) int(name string, v int) { gl.Uniform1i(p.at(name), int32(v)) }
func (p *program) float(name string, v float32) {
	gl.Uniform1f(p.at(name), v)
}
func (p *program) vec3(name string, v [3]float32) { gl.Uniform3f(p.at(name), v[0], v[1], v[2]) }
func (p *program) bool(name string, v bool) {
	i := 0
	if v {
		i = 1
	}
	p.int(name, i)
}
func (p *program) mat3(name string, v mgl32.Mat3) {
	gl.UniformMatrix3fv(p.at(name), 1, false, &v[0])
}
func (p *program) mat4(name string, v mgl32.Mat4) {
	gl.UniformMatrix4fv(p.at(name), 1, false, &v[0])
}

// Linear light behind the globe.
var backgroundColor = [3]float32{.004, .008, .016}

func screenColor(c [3]float32) (out [3]float32) {
	for i, x := range c {
		if x <= 0.0031308 {
			out[i] = x * 12.92
		} else {
			out[i] = float32(1.055*math.Pow(float64(x), 1/2.4) - 0.055)
		}
	}
	return
}

// surface is the look of the planet and its marks, shared by the globe and the flat maps.
type surface struct {
	Atmosphere, Mark                   [3]float32 // linear
	Sun, Ambient, Relief               float32
	ShowRegions, ShowCities, Graticule bool
	MarkedCell, PickedCity             int // -1: none
	LineScale                          float32
	Haze                               float32 // how milky the hologram is, 0 to 1
}

// globeScene is one frame of the globe.
type globeScene struct {
	surface
	View, Projection mgl32.Mat4
	Eye, Center      mgl32.Vec3
	Radius           float32
	WorldToPlanet    mgl32.Mat3
	SunDir           mgl32.Vec3 // world
	Names            bool       // of cities
	Ring             [4]float32 // screen colour of the ring around it; alpha 0: none
}

// renderer owns the GPU side: programs, the shown planet's textures and the target picture.
type renderer struct {
	globe, glow, back, flat, bake *program
	emptyVAO                      uint32

	changes  int // counts planets, regions and meshes sent
	settings map[string][]float32
	textures map[string]uint32
	cells    uint32
	guess    uint32

	noSeas    bool                // the planet has no continents picture
	seas      map[uint32]*texData // polarSeas by layout
	seasOf    uint32              // layout whose seas are in textures["continents"]
	layout    *Layout
	marks     *marker
	towns     []town
	cityIcons [2]uint32 // city, factory

	meshVAO, meshVBO, meshIBO uint32
	meshCount                 int32

	transparent             bool // empty background, for saved flat maps
	width, height           int32
	msFBO, msColor, msDepth uint32
	fbo, texture            uint32
}

func newRenderer() (*renderer, error) {
	r := &renderer{}
	for _, p := range []struct {
		to    **program
		files []string
	}{
		{&r.globe, []string{"screen.vert", "globe.frag"}},
		{&r.glow, []string{"screen.vert", "glow.frag"}},
		{&r.back, []string{"screen.vert", "back.frag"}},
		{&r.flat, []string{"flat.vert", "flat.frag"}},
		{&r.bake, []string{"screen.vert", "bake.frag"}},
	} {
		prog, err := newProgram(p.files...)
		if err != nil {
			return nil, err
		}
		*p.to = prog
	}
	var err error
	if r.marks, err = newMarker(); err != nil {
		return nil, err
	}
	gl.GenVertexArrays(1, &r.emptyVAO)
	gl.GenVertexArrays(1, &r.meshVAO)
	gl.GenBuffers(1, &r.meshVBO)
	gl.GenBuffers(1, &r.meshIBO)
	gl.GenFramebuffers(1, &r.msFBO)
	gl.GenRenderbuffers(1, &r.msColor)
	gl.GenRenderbuffers(1, &r.msDepth)
	gl.GenFramebuffers(1, &r.fbo)
	gl.GenTextures(1, &r.texture)
	return r, nil
}

func (r *renderer) hasPlanet() bool { return r.textures != nil && r.cells != 0 }

func (r *renderer) clearPlanet() {
	r.changes++
	for _, id := range r.textures {
		gl.DeleteTextures(1, &id)
	}
	r.textures = nil
}

func (r *renderer) setPlanet(d *planetData) {
	r.clearPlanet()
	r.settings = d.settings
	r.textures = map[string]uint32{}
	for name, t := range d.textures {
		r.textures[name] = t.upload()
	}
	r.noSeas, r.seasOf = d.noSeas, 0
	r.putSeas()
}

func dataTexture(id *uint32) {
	if *id == 0 {
		gl.GenTextures(1, id)
	}
	gl.BindTexture(gl.TEXTURE_2D, *id)
	for _, p := range [][2]int32{
		{gl.TEXTURE_MIN_FILTER, gl.NEAREST}, {gl.TEXTURE_MAG_FILTER, gl.NEAREST},
		{gl.TEXTURE_WRAP_S, gl.CLAMP_TO_EDGE}, {gl.TEXTURE_WRAP_T, gl.CLAMP_TO_EDGE},
	} {
		gl.TexParameteri(gl.TEXTURE_2D, uint32(p[0]), p[1])
	}
}

func (r *renderer) setRegions(l *Layout, guess []uint16, cityOf []int) {
	r.changes++
	r.layout = l
	r.putSeas()
	table := cellTable(l, cityOf)
	dataTexture(&r.cells)
	gl.TexImage2D(gl.TEXTURE_2D, 0, gl.RGBA32F, int32(len(l.Cells)), cellRows, 0, gl.RGBA, gl.FLOAT, gl.Ptr(table))
	dataTexture(&r.guess)
	gl.PixelStorei(gl.UNPACK_ALIGNMENT, 2)
	gl.TexImage2D(gl.TEXTURE_2D, 0, gl.R16UI, guessWidth, guessHeight, 0, gl.RED_INTEGER, gl.UNSIGNED_SHORT, gl.Ptr(guess))
	gl.PixelStorei(gl.UNPACK_ALIGNMENT, 4)
	gl.BindTexture(gl.TEXTURE_2D, 0)
}

func (r *renderer) setMesh(m *flatMesh) {
	r.changes++
	gl.BindVertexArray(r.meshVAO)
	gl.BindBuffer(gl.ARRAY_BUFFER, r.meshVBO)
	gl.BufferData(gl.ARRAY_BUFFER, len(m.vertices)*4, gl.Ptr(m.vertices), gl.STATIC_DRAW)
	gl.BindBuffer(gl.ELEMENT_ARRAY_BUFFER, r.meshIBO)
	gl.BufferData(gl.ELEMENT_ARRAY_BUFFER, len(m.indices)*4, gl.Ptr(m.indices), gl.STATIC_DRAW)
	gl.EnableVertexAttribArray(0)
	gl.VertexAttribPointerWithOffset(0, 2, gl.FLOAT, false, flatVertexFloats*4, 0)
	gl.EnableVertexAttribArray(1)
	gl.VertexAttribPointerWithOffset(1, 3, gl.FLOAT, false, flatVertexFloats*4, 8)
	gl.BindVertexArray(0)
	r.meshCount = int32(len(m.indices))
}

func (r *renderer) resize(w, h int32) error {
	if w == r.width && h == r.height {
		return nil
	}
	var most int32
	gl.GetIntegerv(gl.MAX_SAMPLES, &most)
	samples := min(4, most)
	gl.BindRenderbuffer(gl.RENDERBUFFER, r.msColor)
	gl.RenderbufferStorageMultisample(gl.RENDERBUFFER, samples, gl.RGBA8, w, h)
	gl.BindRenderbuffer(gl.RENDERBUFFER, r.msDepth)
	gl.RenderbufferStorageMultisample(gl.RENDERBUFFER, samples, gl.DEPTH24_STENCIL8, w, h)
	gl.BindRenderbuffer(gl.RENDERBUFFER, 0)
	gl.BindFramebuffer(gl.FRAMEBUFFER, r.msFBO)
	gl.FramebufferRenderbuffer(gl.FRAMEBUFFER, gl.COLOR_ATTACHMENT0, gl.RENDERBUFFER, r.msColor)
	gl.FramebufferRenderbuffer(gl.FRAMEBUFFER, gl.DEPTH_STENCIL_ATTACHMENT, gl.RENDERBUFFER, r.msDepth)
	ok := gl.CheckFramebufferStatus(gl.FRAMEBUFFER) == gl.FRAMEBUFFER_COMPLETE

	gl.BindTexture(gl.TEXTURE_2D, r.texture)
	gl.TexImage2D(gl.TEXTURE_2D, 0, gl.RGBA8, w, h, 0, gl.RGBA, gl.UNSIGNED_BYTE, nil)
	gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_MIN_FILTER, gl.LINEAR)
	gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_MAG_FILTER, gl.LINEAR)
	gl.BindTexture(gl.TEXTURE_2D, 0)
	gl.BindFramebuffer(gl.FRAMEBUFFER, r.fbo)
	gl.FramebufferTexture2D(gl.FRAMEBUFFER, gl.COLOR_ATTACHMENT0, gl.TEXTURE_2D, r.texture, 0)
	ok = ok && gl.CheckFramebufferStatus(gl.FRAMEBUFFER) == gl.FRAMEBUFFER_COMPLETE
	gl.BindFramebuffer(gl.FRAMEBUFFER, 0)
	if !ok {
		return errors.New("the graphics driver refused the picture buffer")
	}
	r.width, r.height = w, h
	return nil
}

// frame draws into the target picture (r.texture, w x h pixels).
func (r *renderer) frame(w, h int32, draw func()) error {
	if err := r.resize(w, h); err != nil {
		return err
	}
	var viewport [4]int32
	gl.GetIntegerv(gl.VIEWPORT, &viewport[0])
	defer gl.Viewport(viewport[0], viewport[1], viewport[2], viewport[3])
	defer gl.BindFramebuffer(gl.FRAMEBUFFER, 0)
	gl.BindFramebuffer(gl.FRAMEBUFFER, r.msFBO)
	gl.Viewport(0, 0, w, h)
	gl.Disable(gl.SCISSOR_TEST)
	gl.Disable(gl.CULL_FACE)
	gl.ColorMask(true, true, true, true)
	gl.DepthMask(true)
	back := screenColor(backgroundColor)
	if r.transparent {
		gl.ClearColor(0, 0, 0, 0)
	} else {
		gl.ClearColor(back[0], back[1], back[2], 1)
	}
	gl.Clear(gl.COLOR_BUFFER_BIT | gl.DEPTH_BUFFER_BIT)
	draw()
	gl.BindVertexArray(0)
	gl.UseProgram(0)
	gl.ActiveTexture(gl.TEXTURE0)
	gl.Disable(gl.DEPTH_TEST)
	gl.DepthFunc(gl.LESS)
	gl.DepthMask(true)
	gl.BindFramebuffer(gl.READ_FRAMEBUFFER, r.msFBO)
	gl.BindFramebuffer(gl.DRAW_FRAMEBUFFER, r.fbo)
	gl.BlitFramebuffer(0, 0, w, h, 0, 0, w, h, gl.COLOR_BUFFER_BIT, gl.NEAREST)
	return nil
}

func (r *renderer) useSurface(p *program, s *surface) {
	gl.UseProgram(p.id)
	unit := 0
	bind := func(name string, id uint32) {
		gl.ActiveTexture(gl.TEXTURE0 + uint32(unit))
		gl.BindTexture(gl.TEXTURE_2D, id)
		p.int(name, unit)
		unit++
	}
	for _, name := range planetTextures {
		bind(name, r.textures[name])
	}
	bind("cells", r.cells)
	bind("cell_guess", r.guess)
	for _, d := range planetSettings {
		if v := r.settings[d.name]; d.size == 3 {
			p.vec3(d.name, [3]float32(v))
		} else {
			p.float(d.name, v[0])
		}
	}
	p.vec3("atmosphere", s.Atmosphere)
	p.vec3("mark_color", s.Mark)
	p.float("sun_strength", s.Sun)
	p.float("ambient", s.Ambient)
	p.float("relief", s.Relief)
	p.bool("show_regions", s.ShowRegions)
	p.bool("show_cities", s.ShowCities)
	p.bool("show_graticule", s.Graticule)
	p.int("marked_cell", s.MarkedCell)
	p.int("picked_city", s.PickedCity)
	p.float("line_scale", s.LineScale)
	p.bool("signs", p == r.globe)
}

// drawGlobe draws the globe. under draws a scene (the holotable) into the bound framebuffer
// first; nil: none.
func (r *renderer) drawGlobe(w, h int32, s *globeScene, under func()) error {
	return r.frame(w, h, func() {
		viewProj := s.Projection.Mul4(s.View)
		inverse := viewProj.Inv()
		if under != nil {
			under()
		}
		gl.Enable(gl.DEPTH_TEST)
		gl.DepthFunc(gl.LEQUAL)
		gl.BindVertexArray(r.emptyVAO)
		if under != nil { // replaces the preview's own background
			gl.Disable(gl.BLEND)
			gl.UseProgram(r.back.id)
			r.back.vec3("back", screenColor(backgroundColor))
			gl.DrawArrays(gl.TRIANGLES, 0, 3)
		}
		camera := func(p *program) {
			p.mat4("view_projection", viewProj)
			p.mat4("inverse_view_projection", inverse)
			p.vec3("eye", s.Eye)
			p.vec3("center", s.Center)
			p.float("radius", s.Radius)
			p.vec3("sun", s.SunDir)
		}
		gl.Enable(gl.BLEND)
		gl.BlendEquation(gl.FUNC_ADD)
		gl.BlendFunc(gl.ONE, gl.ONE)
		gl.DepthMask(false)
		gl.UseProgram(r.glow.id)
		camera(r.glow)
		r.glow.vec3("atmosphere", s.Atmosphere)
		r.glow.vec3("background", backgroundColor)
		gl.DrawArrays(gl.TRIANGLES, 0, 3)

		gl.DepthMask(true)
		if r.hasPlanet() {
			gl.BlendFunc(gl.ONE, gl.ONE_MINUS_SRC_ALPHA)
			r.useSurface(r.globe, &s.surface)
			camera(r.globe)
			r.globe.mat3("world_to_planet", s.WorldToPlanet)
			r.globe.float("haze", s.Haze)
			gl.DrawArrays(gl.TRIANGLES, 0, 3)
			if s.ShowCities {
				r.drawTowns(s, viewProj)
			}
			if s.Ring[3] > 0 {
				r.drawRing(s, viewProj)
			}
		}
		gl.Disable(gl.BLEND)
	})
}

func (r *renderer) drawFlat(w, h int32, s *surface, fit [4]float32, turn [3]vec3) error {
	return r.frame(w, h, func() {
		if !r.hasPlanet() || r.meshCount == 0 {
			return
		}
		gl.Disable(gl.DEPTH_TEST)
		gl.Disable(gl.BLEND)
		r.useSurface(r.flat, s)
		gl.Uniform4f(r.flat.at("fit"), fit[0], fit[1], fit[2], fit[3])
		var m mgl32.Mat3
		for c := range 3 {
			for k := range 3 {
				m[c*3+k] = float32(turn[c][k])
			}
		}
		r.flat.mat3("turn", m)
		gl.BindVertexArray(r.meshVAO)
		gl.DrawElements(gl.TRIANGLES, r.meshCount, gl.UNSIGNED_INT, nil)
	})
}

// picture reads the target picture back.
func (r *renderer) picture() *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, int(r.width), int(r.height)))
	row := make([]byte, len(img.Pix))
	gl.BindTexture(gl.TEXTURE_2D, r.texture)
	gl.PixelStorei(gl.PACK_ALIGNMENT, 4)
	gl.GetTexImage(gl.TEXTURE_2D, 0, gl.RGBA, gl.UNSIGNED_BYTE, gl.Ptr(row))
	gl.BindTexture(gl.TEXTURE_2D, 0)
	for y := range img.Rect.Dy() {
		copy(img.Pix[y*img.Stride:(y+1)*img.Stride], row[(img.Rect.Dy()-1-y)*img.Stride:])
	}
	for i := 0; i < len(img.Pix); i += 4 {
		p := img.Pix[i : i+4]
		if a := int(p[3]); r.transparent && a < 255 && a > 0 { // an edge, mixed with nothing
			for c := range 3 {
				p[c] = byte(min(255, int(p[c])*255/a))
			}
		} else if !r.transparent {
			p[3] = 255
		}
	}
	return img
}

func (r *renderer) delete() {
	r.clearPlanet()
	r.setTowns(nil)
	r.marks.delete()
	for _, id := range []*uint32{&r.cells, &r.guess, &r.texture, &r.cityIcons[0], &r.cityIcons[1]} {
		gl.DeleteTextures(1, id)
	}
	for _, p := range []*program{r.globe, r.glow, r.back, r.flat, r.bake} {
		gl.DeleteProgram(p.id)
	}
	gl.DeleteVertexArrays(1, &r.emptyVAO)
	gl.DeleteVertexArrays(1, &r.meshVAO)
	gl.DeleteBuffers(1, &r.meshVBO)
	gl.DeleteBuffers(1, &r.meshIBO)
	gl.DeleteFramebuffers(1, &r.msFBO)
	gl.DeleteFramebuffers(1, &r.fbo)
	gl.DeleteRenderbuffers(1, &r.msColor)
	gl.DeleteRenderbuffers(1, &r.msDepth)
}
