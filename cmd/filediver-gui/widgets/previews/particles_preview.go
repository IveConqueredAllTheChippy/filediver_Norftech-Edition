// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package previews

import (
	"bytes"
	"cmp"
	"embed"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"math"
	"slices"
	"unsafe"

	"github.com/AllenDang/cimgui-go/imgui"
	"github.com/go-gl/gl/v4.3-core/gl"
	"github.com/go-gl/mathgl/mgl32"
	fnt "github.com/xypwn/filediver/cmd/filediver-gui/fonts"
	"github.com/xypwn/filediver/cmd/filediver-gui/glutils"
	"github.com/xypwn/filediver/cmd/filediver-gui/imutils"
	"github.com/xypwn/filediver/cmd/filediver-gui/widgets"
	"github.com/xypwn/filediver/cmd/filediver-gui/widgets/previews/common"
	"github.com/xypwn/filediver/dds"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/hd1"
	"github.com/xypwn/filediver/stingray/particles"
	"github.com/xypwn/filediver/stingray/unit/material"
	"github.com/xypwn/filediver/stingray/unit/texture"
)

//go:embed shaders/particles.vert shaders/particles.frag
var particlesShaderCode embed.FS

// uvTileSetting is the size of a tile in a particle material's texture.
var uvTileSetting = stingray.Sum("animation_frame_size").Thin()

type particleVertex struct {
	Position mgl32.Vec3
	UV       mgl32.Vec2
	Color    mgl32.Vec4
}

// particleLayer is a visualizer of the effect, with what it takes to draw it.
type particleLayer struct {
	system, visualizer int
	hidden             bool
	label              string
	link               stingray.FileID // material, or unit of a mesh
	linkName           string
	note               string // why it isn't drawn
	texture            uint32 // 0 if there is none
	additive           bool
	tiles              mgl32.Vec2 // number of tiles
}

// ParticlesPreview plays the particle effects of Helldivers 1 (FORK.md 131) and 2
// (FORK.md 181, drawn by effectRenderer).
type ParticlesPreview struct {
	view    *widgets.GLViewState
	program uint32
	vao     uint32
	vbo     uint32

	effect *particles.Effect
	player *particles.Player
	layers []particleLayer
	info   string

	paused     bool
	loop       bool
	showGrid   bool
	speed      float32
	background float32
	yaw, pitch float32
	distance   float32
	center     mgl32.Vec3
	vertices   []particleVertex

	// Helldivers 2
	fx         *effectRenderer // made when the first effect is opened
	fxLayers   []effectLayer   // one per layer
	fxErr      error
	events     []stingray.ThinHash
	lookupThin func(stingray.ThinHash) string
	exposure   float32
	bloom      bool
	ground     bool
	wind       float32
	vary       bool
	moving     float32 // speed of the effect, metres per second
	late       bool    // skip the time until something shows
	started    float32 // where the player was after that
	empty      string  // why nothing shows
	summary    effectSummary
	mod        effectModPanel
	outDir     *string // of exports
	modelOnly  bool    // showing one of its models, see showModel
}

func NewParticlesPreview() (*ParticlesPreview, error) {
	pv := &ParticlesPreview{loop: true, showGrid: true, speed: 1, background: 0.15, exposure: 1, bloom: true, vary: true}
	var err error
	if pv.view, err = widgets.NewGLView(); err != nil {
		return nil, err
	}
	if pv.program, err = glutils.CreateProgramFromSources(particlesShaderCode, "shaders/particles.vert", "shaders/particles.frag"); err != nil {
		return nil, fmt.Errorf("particle shaders: %w", err)
	}
	gl.GenVertexArrays(1, &pv.vao)
	gl.GenBuffers(1, &pv.vbo)
	gl.BindVertexArray(pv.vao)
	gl.BindBuffer(gl.ARRAY_BUFFER, pv.vbo)
	const stride = int32(unsafe.Sizeof(particleVertex{}))
	for i, attr := range []struct {
		size   int32
		offset uintptr
	}{
		{3, unsafe.Offsetof(particleVertex{}.Position)},
		{2, unsafe.Offsetof(particleVertex{}.UV)},
		{4, unsafe.Offsetof(particleVertex{}.Color)},
	} {
		gl.EnableVertexAttribArray(uint32(i))
		gl.VertexAttribPointerWithOffset(uint32(i), attr.size, gl.FLOAT, false, stride, attr.offset)
	}
	gl.BindVertexArray(0)
	gl.BindBuffer(gl.ARRAY_BUFFER, 0)
	return pv, nil
}

func (pv *ParticlesPreview) deleteTextures() {
	for i := range pv.layers {
		if pv.layers[i].texture != 0 {
			gl.DeleteTextures(1, &pv.layers[i].texture)
		}
	}
	pv.layers = nil
	pv.fxLayers = nil
	if pv.fx != nil {
		pv.fx.clear()
	}
}

func (pv *ParticlesPreview) Delete() {
	pv.deleteTextures()
	if pv.fx != nil {
		pv.fx.delete()
	}
	gl.DeleteVertexArrays(1, &pv.vao)
	gl.DeleteBuffers(1, &pv.vbo)
	gl.DeleteProgram(pv.program)
	pv.view.Delete()
}

// Load prepares an effect. materialOf returns the material file of one of the effect's slots
// (Helldivers 1).
func (pv *ParticlesPreview) Load(effect *particles.Effect, materialOf func(slot stingray.ThinHash) stingray.Hash, getResource common.GetResourceFunc, lookupHash func(stingray.Hash) string, lookupThin func(stingray.ThinHash) string) {
	pv.deleteTextures()
	pv.effect, pv.player = effect, particles.NewPlayer(effect)
	pv.paused, pv.modelOnly = false, false
	pv.lookupThin = lookupThin
	pv.mod.clear()
	if effect.HD2 {
		pv.mod.getResource, pv.mod.lookupHash = getResource, lookupHash
		pv.loadHD2(getResource, lookupHash)
		pv.frameBeam()
		pv.findStart()
		pv.ground = pv.needsGround()
		pv.frameEffect()
		return
	}
	for i := range effect.Systems {
		for k := range effect.Systems[i].Visualizers {
			vis := &effect.Systems[i].Visualizers[k]
			l := particleLayer{system: i, visualizer: k, label: fmt.Sprintf("%v: %v", i+1, vis.Type), tiles: mgl32.Vec2{1, 1}}
			switch vis.Type {
			case particles.Billboard:
				l.link = stingray.NewFileID(materialOf(vis.Material), stingray.Sum("material"))
				if err := l.loadMaterial(getResource); err != nil {
					l.note = err.Error()
				}
			case particles.Mesh:
				l.link = stingray.NewFileID(vis.Unit, stingray.Sum("unit"))
				l.note = "models aren't drawn here"
			case particles.Light:
				l.note = "lights aren't drawn here"
			}
			if l.link.Name.Value != 0 {
				l.linkName = lookupHash(l.link.Name)
			}
			pv.layers = append(pv.layers, l)
		}
	}
	life := "endless"
	if !effect.Endless() {
		life = fmt.Sprintf("%.3g s", effect.Lifetime)
	}
	pv.info = fmt.Sprintf("Duration=%v  Systems=%v", life, len(effect.Systems))
	pv.frameEffect()
}

func (l *particleLayer) loadMaterial(getResource common.GetResourceFunc) error {
	b, ok, err := getResource(l.link, stingray.DataMain)
	if err != nil {
		return err
	}
	if !ok {
		return errors.New("its material is missing")
	}
	mat, err := material.LoadMain(bytes.NewReader(b))
	if err != nil {
		return fmt.Errorf("its material: %w", err)
	}
	if size := mat.Settings[uvTileSetting]; len(size) == 2 {
		for i, s := range size {
			if s > 1./64 && s < 1 {
				l.tiles[i] = float32(math.Round(1 / float64(s)))
			}
		}
	}
	l.additive = hd1.MaterialBlend(mat) == hd1.BlendGlow
	name := mat.Textures[stingray.Sum("diffuse_map").Thin()]
	if name.Value == 0 {
		if mat.Textures[stingray.Sum("normal_map").Thin()].Value != 0 {
			return errors.New("bends the light behind it, which isn't drawn here")
		}
		return nil // drawn as a soft dot
	}
	var data []byte
	for typ := range stingray.NumDataType {
		b, _, err := getResource(stingray.NewFileID(name, stingray.Sum("texture")), typ)
		if err != nil {
			return fmt.Errorf("its texture: %w", err)
		}
		data = append(data, b...)
	}
	r := bytes.NewReader(data)
	if _, err := texture.DecodeInfo(r); err != nil {
		return fmt.Errorf("its texture: %w", err)
	}
	tex, err := dds.Decode(r, false)
	if err != nil {
		return fmt.Errorf("its texture: %w", err)
	}
	img, ok := tex.Image.(*image.NRGBA)
	if !ok || img.Stride != 4*img.Rect.Dx() {
		img = image.NewNRGBA(image.Rect(0, 0, tex.Bounds().Dx(), tex.Bounds().Dy()))
		draw.Draw(img, img.Rect, tex, tex.Bounds().Min, draw.Src)
	}
	if img.Rect.Empty() {
		return errors.New("its texture is empty")
	}
	gl.GenTextures(1, &l.texture)
	gl.BindTexture(gl.TEXTURE_2D, l.texture)
	gl.PixelStorei(gl.UNPACK_ROW_LENGTH, 0)
	gl.TexImage2D(gl.TEXTURE_2D, 0, gl.RGBA, int32(img.Rect.Dx()), int32(img.Rect.Dy()), 0, gl.RGBA, gl.UNSIGNED_BYTE, gl.Ptr(img.Pix))
	gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_MIN_FILTER, gl.LINEAR_MIPMAP_LINEAR)
	gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_MAG_FILTER, gl.LINEAR)
	gl.GenerateMipmap(gl.TEXTURE_2D)
	gl.BindTexture(gl.TEXTURE_2D, 0)
	return nil
}

// frameEffect points the camera at the part of space most of the effect happens in. Big and
// solid particles count for more than a spark that flies away.
func (pv *ParticlesPreview) frameEffect() {
	const seconds, step = 4, 1. / 15
	type sample struct{ at, weight float32 }
	var coords [3][]sample
	p := pv.samplePlayer()
	for range int(seconds / step) {
		for _, l := range pv.layers {
			if l.note != "" || l.hidden || pv.isLight(l) {
				continue
			}
			radius := pv.modelRadius(l)
			p.Sprites(l.system, l.visualizer, func(s particles.Sprite) {
				if len(coords[0]) > 100_000 || s.Color[3] <= 0.02 {
					return
				}
				r := float32(math.Sqrt(math.Abs(float64(s.Width*s.Height)))) / 2 * radius
				weight := float32(math.Sqrt(float64(r))) * s.Color[3]
				if !(weight > 0) || math.IsInf(float64(weight), 0) {
					return
				}
				for i := range coords {
					coords[i] = append(coords[i], sample{s.Position[i] - r, weight}, sample{s.Position[i] + r, weight})
				}
			})
		}
		p.Step(step)
		if p.Done() {
			break
		}
	}
	pv.yaw, pv.pitch = 0.6, 0.35
	pv.center, pv.distance = mgl32.Vec3{}, 5
	if len(coords[0]) == 0 {
		pv.frameLights()
		return
	}
	var size mgl32.Vec3
	for i := range coords {
		slices.SortFunc(coords[i], func(a, b sample) int { return cmp.Compare(a.at, b.at) })
		var total, sum float32
		for _, c := range coords[i] {
			total += c.weight
		}
		lo, hi := coords[i][0].at, coords[i][len(coords[i])-1].at
		for _, c := range coords[i] {
			if sum <= total*0.05 {
				lo = c.at
			}
			if sum <= total*0.95 {
				hi = c.at
			}
			sum += c.weight
		}
		if i == 2 && pv.ground {
			lo, hi = max(lo, 0), max(hi, 0) // nothing shows below the ground
		}
		pv.center[i], size[i] = (lo+hi)/2, hi-lo
	}
	pv.distance = mgl32.Clamp(size.Len()*0.95, 0.2, 2000)
}

func (pv *ParticlesPreview) Draw(name string) {
	imgui.PushIDStr(name)
	defer imgui.PopID()
	if pv.effect == nil {
		return
	}
	imgui.TextUnformatted(pv.info)
	icon := fnt.I.Pause
	if pv.paused {
		icon = fnt.I.PlayArrow
	}
	if imgui.Button(icon + "##pause") {
		pv.paused = !pv.paused
	}
	imgui.SetItemTooltip("Play or pause")
	imgui.SameLine()
	if imgui.Button(fnt.I.Replay) {
		pv.restart()
	}
	imgui.SetItemTooltip("Start again")
	imgui.SameLine()
	if imgui.Button(fnt.I.Home) {
		pv.frameEffect()
	}
	imgui.SetItemTooltip("Reset view")
	imgui.SameLine()
	imgui.Checkbox("Loop", &pv.loop)
	imgui.SameLine()
	imgui.Checkbox("Grid", &pv.showGrid)
	width := imutils.S(110)
	imgui.SetNextItemWidth(width)
	imgui.SliderFloatV("Speed", &pv.speed, 0.05, 2, "%.2f", 0)
	imgui.SameLine()
	imgui.SetNextItemWidth(width)
	imgui.SliderFloatV("Background", &pv.background, 0, 1, "%.2f", 0)
	if pv.effect.HD2 {
		pv.drawHD2Controls(width)
	}
	if pv.effect.HD2 && !pv.modelOnly {
		pv.drawModPanel()
	}
	if !pv.modelOnly && imgui.CollapsingHeaderTreeNodeFlagsV("Parts", 0) {
		for i := range pv.layers {
			l := &pv.layers[i]
			imgui.PushIDInt(int32(i))
			show := !l.hidden
			if imgui.Checkbox(l.label, &show) {
				l.hidden = !show
			}
			if l.linkName != "" {
				imgui.SameLine()
				widgets.GamefileLinkTextF(l.link, "%v", l.linkName)
			}
			if l.note != "" {
				imgui.SameLine()
				imutils.TextDisabled("(" + l.note + ")")
			}
			imgui.PopID()
		}
	}

	if !pv.paused {
		pv.player.Step(imgui.CurrentIO().DeltaTime() * pv.speed)
		if pv.loop && pv.player.Done() {
			pv.restart()
		}
	}
	size := imgui.ContentRegionAvail()
	size.Y = max(size.Y, imutils.S(150))
	widgets.GLView("particles", pv.view, size, pv.processInput, pv.drawGL, nil)
}

func (pv *ParticlesPreview) processInput() {
	io := imgui.CurrentIO()
	if imgui.IsItemActive() {
		md := io.MouseDelta()
		pv.yaw -= md.X * 0.01
		pv.pitch = mgl32.Clamp(pv.pitch+md.Y*0.01, -1.55, 1.55)
	}
	if imgui.IsItemHovered() {
		pv.distance = mgl32.Clamp(pv.distance*(1-0.1*io.MouseWheel()), 0.05, 5000)
	}
}

func (pv *ParticlesPreview) drawGL(_, size imgui.Vec2) {
	sinYaw, cosYaw := math.Sincos(float64(pv.yaw))
	sinPitch, cosPitch := math.Sincos(float64(pv.pitch))
	toEye := mgl32.Vec3{float32(-sinYaw * cosPitch), float32(-cosYaw * cosPitch), float32(sinPitch)}
	eye := pv.center.Add(toEye.Mul(pv.distance))
	right := mgl32.Vec3{0, 0, 1}.Cross(toEye).Normalize()
	up := toEye.Cross(right)
	viewProjection := mgl32.Perspective(mgl32.DegToRad(45), size.X/size.Y, pv.distance*0.01, pv.distance*20).
		Mul4(mgl32.LookAtV(eye, pv.center, up))

	if pv.effect.HD2 {
		pv.drawHD2(size, eye, right, up, viewProjection)
		return
	}
	gl.ClearColor(pv.background, pv.background, pv.background, 1)
	gl.Clear(gl.COLOR_BUFFER_BIT | gl.DEPTH_BUFFER_BIT)
	gl.Disable(gl.DEPTH_TEST)
	gl.Disable(gl.CULL_FACE)
	gl.Enable(gl.BLEND)
	defer func() {
		gl.BlendFunc(gl.SRC_ALPHA, gl.ONE_MINUS_SRC_ALPHA)
		gl.Disable(gl.BLEND)
		gl.BindTexture(gl.TEXTURE_2D, 0)
		gl.BindVertexArray(0)
		gl.BindBuffer(gl.ARRAY_BUFFER, 0)
		gl.UseProgram(0)
	}()
	gl.UseProgram(pv.program)
	gl.UniformMatrix4fv(gl.GetUniformLocation(pv.program, gl.Str("viewProjection\x00")), 1, false, &viewProjection[0])
	gl.ActiveTexture(gl.TEXTURE0)
	gl.Uniform1i(gl.GetUniformLocation(pv.program, gl.Str("tex\x00")), 0)
	mode := gl.GetUniformLocation(pv.program, gl.Str("mode\x00"))
	gl.BindVertexArray(pv.vao)
	gl.BindBuffer(gl.ARRAY_BUFFER, pv.vbo)
	draw := func(primitive uint32) {
		if len(pv.vertices) == 0 {
			return
		}
		gl.BufferData(gl.ARRAY_BUFFER, len(pv.vertices)*int(unsafe.Sizeof(particleVertex{})), gl.Ptr(pv.vertices), gl.STREAM_DRAW)
		gl.DrawArrays(primitive, 0, int32(len(pv.vertices)))
	}

	gl.BlendFunc(gl.SRC_ALPHA, gl.ONE_MINUS_SRC_ALPHA)
	if pv.showGrid {
		pv.gridVertices()
		gl.Uniform1i(mode, 2)
		draw(gl.LINES)
	}
	for _, additive := range []bool{false, true} {
		if additive {
			gl.BlendFunc(gl.SRC_ALPHA, gl.ONE)
		}
		for i := range pv.layers {
			l := &pv.layers[i]
			if l.additive != additive || l.hidden || l.note != "" {
				continue
			}
			pv.spriteVertices(l, eye, right, up)
			gl.BindTexture(gl.TEXTURE_2D, l.texture)
			if l.texture != 0 {
				gl.Uniform1i(mode, 0)
			} else {
				gl.Uniform1i(mode, 1)
			}
			draw(gl.TRIANGLES)
		}
	}
}

// gridVertices makes a grid on the ground whose cells are 1, 10, 100... m wide.
func (pv *ParticlesPreview) gridVertices() {
	const cells = 10
	cell := float32(math.Pow(10, math.Floor(math.Log10(float64(pv.distance)/2))))
	level := float32(0.35)
	if pv.background > 0.5 {
		level = 0.65
	}
	color := mgl32.Vec4{level, level, level, 0.4}
	pv.vertices = pv.vertices[:0]
	for i := -cells; i <= cells; i++ {
		a, b := float32(i)*cell, cells*cell
		for _, p := range [4]mgl32.Vec3{{a, -b, 0}, {a, b, 0}, {-b, a, 0}, {b, a, 0}} {
			pv.vertices = append(pv.vertices, particleVertex{Position: p, Color: color})
		}
	}
}

func (pv *ParticlesPreview) spriteVertices(l *particleLayer, eye, right, up mgl32.Vec3) {
	type quad struct {
		distance float32
		v        [4]particleVertex
	}
	var quads []quad
	pv.player.Sprites(l.system, l.visualizer, func(s particles.Sprite) {
		if s.Color[3] <= 0 || s.Width == 0 || s.Height == 0 {
			return
		}
		x, y := right, up
		switch s.Align {
		case particles.FixedAxes:
			x, y = s.AxisX, s.AxisY
		case particles.AlongAxis:
			y = s.AxisY
			if side := y.Cross(eye.Sub(s.Position)); side.Len() > 1e-6 {
				x = side.Normalize()
			}
		}
		sin64, cos64 := math.Sincos(float64(s.Rotation))
		sin, cos := float32(sin64), float32(cos64)
		uvSize, uvStart := mgl32.Vec2{1, 1}, mgl32.Vec2{}
		if s.HasFrame && l.tiles[0]*l.tiles[1] > 1 {
			columns, rows := int(l.tiles[0]), int(l.tiles[1])
			frame := ((s.Frame % (columns * rows)) + columns*rows) % (columns * rows)
			uvSize = mgl32.Vec2{1 / l.tiles[0], 1 / l.tiles[1]}
			uvStart = mgl32.Vec2{float32(frame%columns) * uvSize[0], float32(frame/columns) * uvSize[1]}
		}
		color := s.Color
		for i := range 3 {
			color[i] = max(color[i], 0)
		}
		q := quad{distance: eye.Sub(s.Position).LenSqr()}
		for i, corner := range [4]mgl32.Vec2{{0, 0}, {1, 0}, {1, 1}, {0, 1}} {
			dx, dy := (corner[0]-s.Pivot[0])*s.Width, (corner[1]-s.Pivot[1])*s.Height
			dx, dy = dx*cos-dy*sin, dx*sin+dy*cos
			q.v[i] = particleVertex{
				Position: s.Position.Add(x.Mul(dx)).Add(y.Mul(dy)),
				UV:       mgl32.Vec2{uvStart[0] + corner[0]*uvSize[0], uvStart[1] + (1-corner[1])*uvSize[1]},
				Color:    color,
			}
		}
		quads = append(quads, q)
	})
	if !l.additive { // farthest first
		slices.SortFunc(quads, func(a, b quad) int { return cmp.Compare(b.distance, a.distance) })
	}
	pv.vertices = pv.vertices[:0]
	for _, q := range quads {
		pv.vertices = append(pv.vertices, q.v[0], q.v[1], q.v[2], q.v[0], q.v[2], q.v[3])
	}
}
