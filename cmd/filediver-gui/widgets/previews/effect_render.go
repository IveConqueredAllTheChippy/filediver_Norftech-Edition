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
	"github.com/xypwn/filediver/cmd/filediver-gui/glutils"
	"github.com/xypwn/filediver/cmd/filediver-gui/widgets/previews/common"
	"github.com/xypwn/filediver/dds"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/particles"
	"github.com/xypwn/filediver/stingray/unit"
	"github.com/xypwn/filediver/stingray/unit/texture"
)

// Drawing of Helldivers 2's particle effects (FORK.md 181): sprites, models, decals and
// lights, in a picture that holds more light than a screen shows.

//go:embed shaders/effect.vert shaders/effect.frag shaders/effect_post.vert shaders/effect_post.frag
var effectShaderCode embed.FS

const maxEffectLights = 16 // as in shaders/effect.frag

type effectVertex struct {
	Position mgl32.Vec3
	UV       mgl32.Vec2
	Color    mgl32.Vec4
	Life     mgl32.Vec4 // 0 to 1, tile, seconds, number
	Side, Up mgl32.Vec3
}

type effectModel struct {
	vao, vbo, ibo uint32
	numIndices    int32
	radius        float32    // around the origin
	low, high     mgl32.Vec3 // corners of its box
}

func (m *effectModel) delete() {
	gl.DeleteVertexArrays(1, &m.vao)
	gl.DeleteBuffers(1, &m.vbo)
	gl.DeleteBuffers(1, &m.ibo)
}

// effectLayer is one visualizer of an effect, ready to draw.
type effectLayer struct {
	look     *effectLook
	textures [4]uint32
	model    *effectModel
	still    *particles.Sprite // drawn instead of the effect's particles
}

type effectRenderer struct {
	program, post uint32
	uniforms      map[string]int32
	vao, vbo      uint32
	emptyVAO      uint32
	fbo           uint32
	color, depth  uint32
	behind        uint32 // copy of color for heat haze
	size          [2]int32
	textures      map[stingray.Hash]uint32
	models        map[[2]uint64]*effectModel

	vertices []effectVertex
	quads    []effectQuad
}

type effectQuad struct {
	distance float32
	order    int // of the layers that must not mix
	layer    int
	model    bool
	v        [4]effectVertex
	matrix   mgl32.Mat4 // of a model
}

func newEffectRenderer() (*effectRenderer, error) {
	r := &effectRenderer{textures: map[stingray.Hash]uint32{}, models: map[[2]uint64]*effectModel{}, uniforms: map[string]int32{}}
	var err error
	if r.program, err = glutils.CreateProgramFromSources(effectShaderCode, "shaders/effect.vert", "shaders/effect.frag"); err != nil {
		return nil, fmt.Errorf("effect shaders: %w", err)
	}
	if r.post, err = glutils.CreateProgramFromSources(effectShaderCode, "shaders/effect_post.vert", "shaders/effect_post.frag"); err != nil {
		return nil, fmt.Errorf("effect shaders: %w", err)
	}
	gl.GenVertexArrays(1, &r.emptyVAO)
	gl.GenVertexArrays(1, &r.vao)
	gl.GenBuffers(1, &r.vbo)
	effectAttributes(r.vao, r.vbo)
	gl.GenFramebuffers(1, &r.fbo)
	gl.GenTextures(1, &r.color)
	gl.GenTextures(1, &r.behind)
	gl.GenRenderbuffers(1, &r.depth)
	return r, nil
}

func effectAttributes(vao, vbo uint32) {
	gl.BindVertexArray(vao)
	gl.BindBuffer(gl.ARRAY_BUFFER, vbo)
	const stride = int32(unsafe.Sizeof(effectVertex{}))
	for i, attr := range []struct {
		size   int32
		offset uintptr
	}{
		{3, unsafe.Offsetof(effectVertex{}.Position)},
		{2, unsafe.Offsetof(effectVertex{}.UV)},
		{4, unsafe.Offsetof(effectVertex{}.Color)},
		{4, unsafe.Offsetof(effectVertex{}.Life)},
		{3, unsafe.Offsetof(effectVertex{}.Side)},
		{3, unsafe.Offsetof(effectVertex{}.Up)},
	} {
		gl.EnableVertexAttribArray(uint32(i))
		gl.VertexAttribPointerWithOffset(uint32(i), attr.size, gl.FLOAT, false, stride, attr.offset)
	}
	gl.BindVertexArray(0)
	gl.BindBuffer(gl.ARRAY_BUFFER, 0)
}

// clear forgets the textures and models of the last effect.
func (r *effectRenderer) clear() {
	for _, t := range r.textures {
		gl.DeleteTextures(1, &t)
	}
	for _, m := range r.models {
		if m != nil {
			m.delete()
		}
	}
	clear(r.textures)
	clear(r.models)
}

func (r *effectRenderer) delete() {
	r.clear()
	gl.DeleteProgram(r.program)
	gl.DeleteProgram(r.post)
	gl.DeleteVertexArrays(1, &r.vao)
	gl.DeleteVertexArrays(1, &r.emptyVAO)
	gl.DeleteBuffers(1, &r.vbo)
	gl.DeleteFramebuffers(1, &r.fbo)
	gl.DeleteTextures(1, &r.color)
	gl.DeleteTextures(1, &r.behind)
	gl.DeleteRenderbuffers(1, &r.depth)
}

// loadLayer readies a visualizer of the effect. The error says why it can't be drawn.
func (r *effectRenderer) loadLayer(vis *particles.Visualizer, getResource common.GetResourceFunc, lookupHash func(stingray.Hash) string) (effectLayer, error) {
	var l effectLayer
	var err error
	if vis.UnitMaterial.Value == 0 && vis.Type == particles.Mesh {
		l.look = &effectLook{kind: effectSolid, opaque: true, atlas: mgl32.Vec2{1, 1}, values: map[string][4]float32{
			"tint": white4, "cutoff": {-1}, "alphaCurve": {1, 1}, "lifeCurve": {1}, "softness": {1}, "shine": {0.2, 0.7}, "normals": {1, 1}}}
	} else if l.look, err = loadEffectLook(vis.UnitMaterial, getResource, lookupHash); err != nil {
		return l, err
	}
	if vis.Type == particles.Decal && l.look.kind == effectSolid {
		l.look.kind = effectDecal
	}
	if vis.Type == particles.Mesh {
		if l.look.kind == effectDecal {
			l.look.kind, l.look.opaque = effectSolid, true
			l.look.values["cutoff"] = [4]float32{-1}
			l.look.values["emission"] = [4]float32{}
		}
		if l.model, err = r.loadModel(vis.Unit, vis.UnitMesh, getResource); err != nil {
			return l, err
		}
	}
	var texErr error
	for i, h := range l.look.textures {
		if h.Value == 0 {
			continue
		}
		if l.textures[i], err = r.loadTexture(h, l.look.atlas[0]*l.look.atlas[1] > 1 || l.look.kind == effectVertexAnimation, getResource); err != nil && texErr == nil {
			texErr = fmt.Errorf("a texture (%v): %w", lookupHash(h), err)
		}
	}
	shape := 0 // the texture that holds the outline; without it, a sprite is a square
	if l.look.kind == effectFire {
		shape = 1
	}
	if texErr != nil && (l.textures == ([4]uint32{}) || vis.Type != particles.Mesh && l.look.textures[shape].Value != 0 && l.textures[shape] == 0) {
		return l, texErr
	}
	return l, nil
}

func (r *effectRenderer) loadTexture(name stingray.Hash, clamped bool, getResource common.GetResourceFunc) (uint32, error) {
	if t, ok := r.textures[name]; ok {
		if t == 0 {
			return 0, errors.New("can't be read")
		}
		return t, nil
	}
	r.textures[name] = 0
	img, err := loadEffectImage(name, getResource)
	if err != nil {
		return 0, err
	}
	var t uint32
	gl.GenTextures(1, &t)
	gl.BindTexture(gl.TEXTURE_2D, t)
	defer gl.BindTexture(gl.TEXTURE_2D, 0)
	gl.PixelStorei(gl.UNPACK_ROW_LENGTH, 0)
	gl.PixelStorei(gl.UNPACK_ALIGNMENT, 4)
	switch img := img.(type) {
	case *image.NRGBA64: // the byte order of Go's 16 bit images is not the processor's
		pix := make([]uint16, len(img.Pix)/2)
		for i := range pix {
			pix[i] = uint16(img.Pix[2*i])<<8 | uint16(img.Pix[2*i+1])
		}
		gl.TexImage2D(gl.TEXTURE_2D, 0, gl.RGBA16, int32(img.Rect.Dx()), int32(img.Rect.Dy()), 0, gl.RGBA, gl.UNSIGNED_SHORT, gl.Ptr(pix))
	case *image.NRGBA:
		gl.TexImage2D(gl.TEXTURE_2D, 0, gl.RGBA, int32(img.Rect.Dx()), int32(img.Rect.Dy()), 0, gl.RGBA, gl.UNSIGNED_BYTE, gl.Ptr(img.Pix))
	}
	gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_MIN_FILTER, gl.LINEAR_MIPMAP_LINEAR)
	gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_MAG_FILTER, gl.LINEAR)
	gl.GenerateMipmap(gl.TEXTURE_2D)
	r.textures[name] = t
	return t, nil
}

func loadEffectImage(name stingray.Hash, getResource common.GetResourceFunc) (image.Image, error) {
	var data []byte
	for typ := range stingray.NumDataType {
		b, _, err := getResource(stingray.NewFileID(name, stingray.Sum("texture")), typ)
		if err != nil {
			return nil, err
		}
		data = append(data, b...)
	}
	if len(data) == 0 {
		return nil, errors.New("is missing")
	}
	b := bytes.NewReader(data)
	if _, err := texture.DecodeInfo(b); err != nil {
		return nil, err
	}
	tex, err := dds.Decode(b, false)
	if err != nil {
		return nil, err
	}
	if tex.Bounds().Empty() {
		return nil, errors.New("is empty")
	}
	switch img := tex.Image.(type) {
	case *image.NRGBA:
		if img.Stride == 4*img.Rect.Dx() {
			return img, nil
		}
	case *image.NRGBA64:
		if img.Stride == 8*img.Rect.Dx() {
			return img, nil
		}
	}
	img := image.NewNRGBA(image.Rect(0, 0, tex.Bounds().Dx(), tex.Bounds().Dy()))
	draw.Draw(img, img.Rect, tex, tex.Bounds().Min, draw.Src)
	return img, nil
}

func (r *effectRenderer) loadModel(name stingray.Hash, mesh stingray.ThinHash, getResource common.GetResourceFunc) (*effectModel, error) {
	key := [2]uint64{name.Value, uint64(mesh.Value)}
	if m, ok := r.models[key]; ok {
		if m == nil {
			return nil, errors.New("its model can't be read")
		}
		return m, nil
	}
	r.models[key] = nil
	vertices, indices, err := loadEffectModel(name, mesh, getResource)
	if err != nil {
		return nil, fmt.Errorf("its model: %w", err)
	}
	m := &effectModel{numIndices: int32(len(indices)), low: vertices[0].Position, high: vertices[0].Position}
	for i := range vertices {
		for k, x := range vertices[i].Position {
			m.low[k], m.high[k] = min(m.low[k], x), max(m.high[k], x)
		}
		m.radius = max(m.radius, vertices[i].Position.Len())
	}
	gl.GenVertexArrays(1, &m.vao)
	gl.GenBuffers(1, &m.vbo)
	gl.GenBuffers(1, &m.ibo)
	effectAttributes(m.vao, m.vbo)
	gl.BindVertexArray(m.vao)
	gl.BindBuffer(gl.ARRAY_BUFFER, m.vbo)
	gl.BufferData(gl.ARRAY_BUFFER, len(vertices)*int(unsafe.Sizeof(effectVertex{})), gl.Ptr(vertices), gl.STATIC_DRAW)
	gl.BindBuffer(gl.ELEMENT_ARRAY_BUFFER, m.ibo)
	gl.BufferData(gl.ELEMENT_ARRAY_BUFFER, len(indices)*4, gl.Ptr(indices), gl.STATIC_DRAW)
	gl.BindVertexArray(0)
	gl.BindBuffer(gl.ARRAY_BUFFER, 0)
	gl.BindBuffer(gl.ELEMENT_ARRAY_BUFFER, 0)
	r.models[key] = m
	return m, nil
}

// loadEffectModel reads one mesh of a unit. Normals go into Side.
func loadEffectModel(name stingray.Hash, mesh stingray.ThinHash, getResource common.GetResourceFunc) ([]effectVertex, []uint32, error) {
	id := stingray.NewFileID(name, stingray.Sum("unit"))
	b, ok, err := getResource(id, stingray.DataMain)
	if err != nil {
		return nil, nil, err
	}
	if !ok {
		return nil, nil, errors.New("is missing")
	}
	info, err := unit.LoadInfo(bytes.NewReader(b))
	if err != nil {
		return nil, nil, err
	}
	meshInfos, layouts := info.MeshInfos, info.MeshLayouts
	var gpu []byte
	if info.GeometryGroup.Value != 0 && info.GeometryGroup.Value != devGeometryGroup {
		meshInfos, layouts, gpu, err = geometryGroupMeshInfos(getResource, info, id, true)
	} else {
		gpu, _, err = getResource(id, stingray.DataGPU)
	}
	if err != nil {
		return nil, nil, err
	}
	pick, most := -1, uint32(0)
	for i, mi := range meshInfos {
		var n uint32
		for _, g := range mi.Groups {
			n += g.NumIndices
		}
		if n == 0 {
			continue
		}
		at := mi.Header.TransformIdx
		if mi.Header.MeshName == mesh || int(at) < len(info.Bones) && info.Bones[at].NameHash == mesh {
			pick = i
			break
		}
		if n > most {
			pick, most = i, n
		}
	}
	if pick < 0 {
		return nil, nil, errors.New("has no mesh")
	}
	meshes, err := unit.LoadMeshes(bytes.NewReader(gpu), info, meshInfos, layouts, nil, []uint32{uint32(pick)})
	if err != nil {
		return nil, nil, err
	}
	m, ok := meshes[uint32(pick)]
	if !ok || len(m.Positions) == 0 {
		return nil, nil, errors.New("has no mesh")
	}
	turn := mgl32.Ident3()
	if at := m.Info.Header.TransformIdx; int(at) < len(info.Bones) {
		turn = info.Bones[at].Matrix.Mat3()
	}
	vertices := make([]effectVertex, len(m.Positions))
	for i, p := range m.Positions {
		v := &vertices[i]
		v.Position = turn.Mul3x1(p)
		if i < len(m.Normals) {
			v.Side = turn.Mul3x1(m.Normals[i])
		}
		if len(m.UVCoords) > 0 && i < len(m.UVCoords[0]) {
			v.UV = m.UVCoords[0][i]
		}
	}
	var indices []uint32
	for _, list := range m.Indices {
		for _, i := range list {
			if int(i) < len(vertices) {
				indices = append(indices, i)
			} else {
				return nil, nil, errors.New("is damaged")
			}
		}
	}
	if len(indices) == 0 {
		return nil, nil, errors.New("has no mesh")
	}
	return vertices, indices, nil
}

type effectScene struct {
	eye, right, up mgl32.Vec3
	viewProjection mgl32.Mat4
	size           imgui.Vec2
	background     float32
	exposure       float32
	bloom          float32
	ground         bool
	seconds        float32
	cell           float32 // of the grid; 0 for none
	reach          float32 // how far the ground goes
	center         mgl32.Vec3
}

func (r *effectRenderer) uniform(name string) int32 {
	at, ok := r.uniforms[name]
	if !ok {
		at = gl.GetUniformLocation(r.program, gl.Str(name+"\x00"))
		r.uniforms[name] = at
	}
	return at
}

func (r *effectRenderer) resize(w, h int32) error {
	if r.size == [2]int32{w, h} {
		return nil
	}
	r.size = [2]int32{w, h}
	for _, t := range []uint32{r.color, r.behind} {
		gl.BindTexture(gl.TEXTURE_2D, t)
		gl.TexImage2D(gl.TEXTURE_2D, 0, gl.RGBA16F, w, h, 0, gl.RGBA, gl.FLOAT, nil)
		gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_MIN_FILTER, gl.LINEAR_MIPMAP_LINEAR)
		gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_MAG_FILTER, gl.LINEAR)
		gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_S, gl.CLAMP_TO_EDGE)
		gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_T, gl.CLAMP_TO_EDGE)
		gl.GenerateMipmap(gl.TEXTURE_2D)
	}
	gl.BindTexture(gl.TEXTURE_2D, 0)
	gl.BindRenderbuffer(gl.RENDERBUFFER, r.depth)
	gl.RenderbufferStorage(gl.RENDERBUFFER, gl.DEPTH_COMPONENT32F, w, h)
	gl.BindRenderbuffer(gl.RENDERBUFFER, 0)
	gl.BindFramebuffer(gl.FRAMEBUFFER, r.fbo)
	gl.FramebufferTexture2D(gl.FRAMEBUFFER, gl.COLOR_ATTACHMENT0, gl.TEXTURE_2D, r.color, 0)
	gl.FramebufferRenderbuffer(gl.FRAMEBUFFER, gl.DEPTH_ATTACHMENT, gl.RENDERBUFFER, r.depth)
	if gl.CheckFramebufferStatus(gl.FRAMEBUFFER) != gl.FRAMEBUFFER_COMPLETE {
		return errors.New("framebuffer is incomplete")
	}
	return nil
}

// draw draws the player's effect into the framebuffer that is bound.
func (r *effectRenderer) draw(p *particles.Player, layers []effectLayer, hidden func(layer int) bool, at func(layer int) (system, visualizer int), sc effectScene) error {
	var target int32
	gl.GetIntegerv(gl.DRAW_FRAMEBUFFER_BINDING, &target)
	defer func() {
		gl.BindFramebuffer(gl.FRAMEBUFFER, uint32(target))
		for i := range uint32(5) {
			gl.ActiveTexture(gl.TEXTURE0 + i)
			gl.BindTexture(gl.TEXTURE_2D, 0)
		}
		gl.ActiveTexture(gl.TEXTURE0)
		gl.BindVertexArray(0)
		gl.BindBuffer(gl.ARRAY_BUFFER, 0)
		gl.UseProgram(0)
		gl.DepthMask(true)
		gl.Disable(gl.DEPTH_TEST)
		gl.BlendFunc(gl.SRC_ALPHA, gl.ONE_MINUS_SRC_ALPHA)
		gl.Disable(gl.BLEND)
	}()
	if err := r.resize(max(int32(sc.size.X), 1), max(int32(sc.size.Y), 1)); err != nil {
		return err
	}
	gl.BindFramebuffer(gl.FRAMEBUFFER, r.fbo)
	back := -float32(math.Log(1-math.Pow(float64(min(sc.background, 0.99)), 2.2))) / 1.35
	gl.ClearColor(back, back, back, 1)
	gl.DepthMask(true)
	gl.Clear(gl.COLOR_BUFFER_BIT | gl.DEPTH_BUFFER_BIT)
	gl.Enable(gl.DEPTH_TEST)
	gl.DepthFunc(gl.LEQUAL)
	gl.Disable(gl.CULL_FACE)
	gl.Enable(gl.BLEND)
	gl.BlendFunc(gl.ONE, gl.ONE_MINUS_SRC_ALPHA)

	gl.UseProgram(r.program)
	gl.UniformMatrix4fv(r.uniform("viewProjection"), 1, false, &sc.viewProjection[0])
	gl.Uniform3fv(r.uniform("eye"), 1, &sc.eye[0])
	gl.Uniform1f(r.uniform("exposure"), sc.exposure)
	gl.Uniform1f(r.uniform("seconds"), sc.seconds)
	gl.Uniform1i(r.uniform("ground"), boolInt(sc.ground))
	toEye := sc.eye.Sub(sc.center).Normalize()
	sun := toEye.Mul(0.35).Sub(sc.right.Mul(0.6)).Add(mgl32.Vec3{0, 0, 0.85}).Normalize()
	gl.Uniform3fv(r.uniform("sunDirection"), 1, &sun[0])
	gl.Uniform3f(r.uniform("sunColor"), 0.85, 0.82, 0.75)
	gl.Uniform3f(r.uniform("ambient"), 0.2, 0.21, 0.24)
	for i, name := range []string{"tex0", "tex1", "tex2", "tex3", "behind"} {
		gl.Uniform1i(r.uniform(name), int32(i))
	}

	r.quads = r.quads[:0]
	var lights []mgl32.Vec4 // position and range, then colour
	for i := range layers {
		if hidden(i) {
			continue
		}
		s, v := at(i)
		vis := &p.Effect.Systems[s].Visualizers[v]
		if vis.Type == particles.Light {
			p.Sprites(s, v, func(sp particles.Sprite) {
				if where, color, ok := effectLight(vis, sp, sc.exposure); ok {
					lights = append(lights, where, color)
				}
			})
			continue
		}
		if layers[i].look == nil {
			continue
		}
		r.addQuads(p, s, v, i, &layers[i], sc)
	}
	r.setLights(lights, sc.center)
	if sc.ground {
		r.drawGround(sc)
	}
	if sc.cell > 0 {
		r.drawGrid(sc)
	}

	// Ground paint first, then what hides others, then the rest from far to near.
	slices.SortStableFunc(r.quads, func(a, b effectQuad) int {
		if a.order != b.order {
			return cmp.Compare(a.order, b.order)
		}
		return cmp.Compare(b.distance, a.distance)
	})
	current := -1
	flush := func() {
		if len(r.vertices) > 0 {
			gl.BindVertexArray(r.vao)
			gl.BindBuffer(gl.ARRAY_BUFFER, r.vbo)
			gl.BufferData(gl.ARRAY_BUFFER, len(r.vertices)*int(unsafe.Sizeof(effectVertex{})), gl.Ptr(r.vertices), gl.STREAM_DRAW)
			gl.DrawArrays(gl.TRIANGLES, 0, int32(len(r.vertices)))
			r.vertices = r.vertices[:0]
		}
	}
	r.vertices = r.vertices[:0]
	for i := range r.quads {
		q := &r.quads[i]
		if q.layer != current {
			flush()
			current = q.layer
			r.useLayer(&layers[current], q.model)
		}
		if !q.model {
			r.vertices = append(r.vertices, q.v[0], q.v[1], q.v[2], q.v[0], q.v[2], q.v[3])
			continue
		}
		m := layers[q.layer].model
		gl.UniformMatrix4fv(r.uniform("model"), 1, false, &q.matrix[0])
		gl.Uniform4fv(r.uniform("modelColor"), 1, &q.v[0].Color[0])
		gl.Uniform4fv(r.uniform("modelLife"), 1, &q.v[0].Life[0])
		gl.BindVertexArray(m.vao)
		gl.DrawElements(gl.TRIANGLES, m.numIndices, gl.UNSIGNED_INT, nil)
	}
	flush()

	gl.BindFramebuffer(gl.FRAMEBUFFER, uint32(target))
	gl.Disable(gl.DEPTH_TEST)
	gl.Disable(gl.BLEND)
	gl.UseProgram(r.post)
	gl.ActiveTexture(gl.TEXTURE0)
	gl.BindTexture(gl.TEXTURE_2D, r.color)
	gl.GenerateMipmap(gl.TEXTURE_2D)
	gl.Uniform1i(gl.GetUniformLocation(r.post, gl.Str("scene\x00")), 0)
	gl.Uniform1f(gl.GetUniformLocation(r.post, gl.Str("bloom\x00")), sc.bloom)
	gl.BindVertexArray(r.emptyVAO)
	gl.DrawArrays(gl.TRIANGLES, 0, 3)
	return nil
}

func boolInt(b bool) int32 {
	if b {
		return 1
	}
	return 0
}

// effectLight gives a light's position and range, and its colour. The reach follows the
// size of the particle, as in the game.
func effectLight(vis *particles.Visualizer, s particles.Sprite, exposure float32) (where, color mgl32.Vec4, ok bool) {
	rng := (s.Width + vis.Light.ExtraSize) * vis.Light.FalloffEnd
	c := s.Color.Vec3().Mul(s.Color[3] * s.Color[3] * vis.Light.Intensity)
	top := max(c[0], c[1], c[2])
	if rng <= 0.001 || top <= 1e-4 {
		return where, color, false
	}
	// squeezed like everything that glows, see effect.frag
	bright := float32(math.Log2(1+float64(top*0.05*exposure))) * 0.8
	return s.Position.Vec4(rng), c.Mul(bright / top).Vec4(1), true
}

func (r *effectRenderer) setLights(lights []mgl32.Vec4, center mgl32.Vec3) {
	n := len(lights) / 2
	if n > maxEffectLights { // keep the ones that reach the most
		order := make([]int, n)
		for i := range order {
			order[i] = i
		}
		slices.SortStableFunc(order, func(a, b int) int {
			power := func(i int) float32 { return lights[2*i][3] * lights[2*i+1].Vec3().Len() }
			return cmp.Compare(power(b), power(a))
		})
		var kept []mgl32.Vec4
		for _, i := range order[:maxEffectLights] {
			kept = append(kept, lights[2*i], lights[2*i+1])
		}
		lights, n = kept, maxEffectLights
	}
	gl.Uniform1i(r.uniform("numLights"), int32(n))
	for i := range n {
		gl.Uniform4fv(r.uniform(fmt.Sprintf("lightPosition[%d]", i)), 1, &lights[2*i][0])
		gl.Uniform4fv(r.uniform(fmt.Sprintf("lightColor[%d]", i)), 1, &lights[2*i+1][0])
	}
}

// useLayer sets the shader up for a layer.
func (r *effectRenderer) useLayer(l *effectLayer, model bool) {
	k := l.look
	if k.kind == effectDistortion {
		gl.CopyImageSubData(r.color, gl.TEXTURE_2D, 0, 0, 0, 0, r.behind, gl.TEXTURE_2D, 0, 0, 0, 0, r.size[0], r.size[1], 1)
		gl.ActiveTexture(gl.TEXTURE4)
		gl.BindTexture(gl.TEXTURE_2D, r.behind)
	}
	gl.Uniform1i(r.uniform("kind"), int32(k.kind))
	gl.Uniform1i(r.uniform("isModel"), boolInt(model))
	gl.Uniform1i(r.uniform("additive"), boolInt(k.additive))
	gl.Uniform1i(r.uniform("animated"), boolInt(k.animated))
	gl.Uniform1i(r.uniform("looping"), boolInt(k.looping))
	gl.Uniform2f(r.uniform("atlas"), k.atlas[0], k.atlas[1])
	var has, colors [4]int32
	for i, t := range l.textures {
		gl.ActiveTexture(gl.TEXTURE0 + uint32(i))
		gl.BindTexture(gl.TEXTURE_2D, t)
		has[i], colors[i] = boolInt(t != 0), boolInt(k.colorMaps[i])
	}
	gl.Uniform4iv(r.uniform("hasTexture"), 1, &has[0])
	gl.Uniform4iv(r.uniform("isColorMap"), 1, &colors[0])
	for _, name := range effectUniforms {
		v := k.values[name]
		gl.Uniform4fv(r.uniform(name), 1, &v[0])
	}
	gl.DepthMask(k.opaque)
}

var effectUniforms = []string{"alphaCurve", "lifeCurve", "softness", "emission", "tint", "tint2", "glow", "smokeColor",
	"smokeColor2", "scatter", "normals", "useParticleColor", "erosion", "shine", "rim", "grey", "channel", "cutoff", "burn",
	"scroll", "noise1", "noise1Channel", "noise1Curve", "noise2", "noise2Channel", "noise2Curve", "bend", "bendAmount",
	"maskChannel", "mask", "core", "plainColor", "strength", "boundsMin", "boundsMax"}

const (
	effectOrderPaint = iota
	effectOrderOpaque
	effectOrderBlended
)

// effectAxes gives a sprite's right and up side.
func effectAxes(s particles.Sprite, eye, right, up mgl32.Vec3) (x, y mgl32.Vec3) {
	x, y = right, up
	switch s.Align {
	case particles.FixedAxes:
		x, y = s.AxisX, s.AxisY
	case particles.AlongAxis:
		y = s.AxisY
		if side := y.Cross(eye.Sub(s.Position)); side.Len() > 1e-6 {
			x = side.Normalize()
		}
	}
	if s.Rotation != 0 {
		sin64, cos64 := math.Sincos(float64(s.Rotation))
		sin, cos := float32(sin64), float32(cos64)
		x, y = x.Mul(cos).Add(y.Mul(sin)), y.Mul(cos).Sub(x.Mul(sin))
	}
	return x, y
}

func (r *effectRenderer) addQuads(p *particles.Player, system, visualizer, layer int, l *effectLayer, sc effectScene) {
	vis := &p.Effect.Systems[system].Visualizers[visualizer]
	order := effectOrderBlended
	if l.look.kind == effectDecal {
		order = effectOrderPaint
	} else if l.look.opaque {
		order = effectOrderOpaque
	}
	each := func(f func(particles.Sprite)) { p.Sprites(system, visualizer, f) }
	if l.still != nil {
		each = func(f func(particles.Sprite)) {
			s := *l.still
			if s.Life > 0 && s.Life < 1e4 {
				s.Age = float32(math.Mod(float64(p.Time), float64(s.Life))) // for models that move by themselves
			}
			f(s)
		}
	}
	each(func(s particles.Sprite) {
		if s.Width == 0 || s.Height == 0 || s.Color[3] <= 0.001 {
			return
		}
		life := mgl32.Vec4{0, float32(s.Frame), s.Age, float32(s.Index)}
		if s.Life > 0 {
			life[0] = min(s.Age/s.Life, 1)
		}
		q := effectQuad{distance: sc.eye.Sub(s.Position).LenSqr(), order: order, layer: layer}
		x, y := effectAxes(s, sc.eye, sc.right, sc.up)
		if l.model != nil {
			if s.Align == particles.FaceCamera {
				x, y = mgl32.Vec3{1, 0, 0}, mgl32.Vec3{0, 1, 0}
			}
			z := x.Cross(y)
			q.model = true
			q.matrix = mgl32.Mat4FromCols(x.Mul(s.Width).Vec4(0), y.Mul(s.Height).Vec4(0), z.Mul(s.Depth).Vec4(0), s.Position.Vec4(1))
			q.v[0].Color, q.v[0].Life = s.Color, life
			r.quads = append(r.quads, q)
			return
		}
		position := s.Position
		if upright := math.Abs(float64(x.Normalize().Cross(y.Normalize())[2])) < 0.3; vis.Type == particles.Decal ||
			vis.Type == particles.Quad && l.look.kind == effectDecal && upright {
			// thrown on the ground from above
			x[2], y[2] = 0, 0
			if x.Len() < 1e-3 || y.Len() < 1e-3 || math.Abs(float64(x.Normalize().Dot(y.Normalize()))) > 0.9 {
				x, y = mgl32.Vec3{1, 0, 0}, mgl32.Vec3{0, 1, 0}
			}
			x, y = x.Normalize(), y.Normalize()
			if math.Abs(float64(position[2])) < 1 {
				position[2] = 0
			}
		}
		if order == effectOrderPaint {
			position[2] += 0.004
		}
		w, h := s.Width*l.look.size[0], s.Height*l.look.size[1]
		for i, uv := range [4]mgl32.Vec2{{0, 0}, {1, 0}, {1, 1}, {0, 1}} {
			q.v[i] = effectVertex{
				Position: position.Add(x.Mul((uv[0] - l.look.pivot[0]) * w)).Add(y.Mul((l.look.pivot[1] - uv[1]) * h)),
				UV:       uv, Color: s.Color, Life: life, Side: x, Up: y,
			}
		}
		r.quads = append(r.quads, q)
	})
}

// drawGround draws a round piece of ground that catches the effect's light.
func (r *effectRenderer) drawGround(sc effectScene) {
	l := effectLayer{look: &effectLook{kind: effectSolid, opaque: true, atlas: mgl32.Vec2{1, 1}, values: map[string][4]float32{
		"tint": {0.03, 0.029, 0.027, 1}, "cutoff": {-1}, "lifeCurve": {1}, "alphaCurve": {1, 1}, "shine": {0, 1}, "softness": {1}}}}
	r.useLayer(&l, false)
	const corners = 48
	r.vertices = r.vertices[:0]
	corner := func(i int) effectVertex {
		sin, cos := math.Sincos(2 * math.Pi * float64(i) / corners)
		return effectVertex{
			Position: mgl32.Vec3{sc.center[0] + float32(cos)*sc.reach, sc.center[1] + float32(sin)*sc.reach, -0.002},
			Color:    white4, Side: mgl32.Vec3{1, 0, 0}, Up: mgl32.Vec3{0, 1, 0}}
	}
	middle := corner(0)
	middle.Position = mgl32.Vec3{sc.center[0], sc.center[1], -0.002}
	for i := range corners {
		r.vertices = append(r.vertices, middle, corner(i), corner(i+1))
	}
	r.flushAs(gl.TRIANGLES)
}

func (r *effectRenderer) flushAs(primitive uint32) {
	gl.BindVertexArray(r.vao)
	gl.BindBuffer(gl.ARRAY_BUFFER, r.vbo)
	gl.BufferData(gl.ARRAY_BUFFER, len(r.vertices)*int(unsafe.Sizeof(effectVertex{})), gl.Ptr(r.vertices), gl.STREAM_DRAW)
	gl.DrawArrays(primitive, 0, int32(len(r.vertices)))
	r.vertices = r.vertices[:0]
}

func (r *effectRenderer) drawGrid(sc effectScene) {
	l := effectLayer{look: &effectLook{kind: effectUnlit, additive: sc.background < 0.5, atlas: mgl32.Vec2{1, 1}, values: map[string][4]float32{
		"tint": white4, "emission": {1.2, 1}, "alphaCurve": {1, 1}, "lifeCurve": {1}, "softness": {1e6}}}}
	r.useLayer(&l, false)
	gl.Uniform1i(r.uniform("ground"), 0)
	gl.Uniform1f(r.uniform("exposure"), 1)
	const cells = 10
	r.vertices = r.vertices[:0]
	for i := -cells; i <= cells; i++ {
		a, b := float32(i)*sc.cell, cells*sc.cell
		for _, p := range [4]mgl32.Vec3{{a, -b, 0}, {a, b, 0}, {-b, a, 0}, {b, a, 0}} {
			r.vertices = append(r.vertices, effectVertex{Position: p, Color: mgl32.Vec4{1, 1, 1, 0.5}, Side: mgl32.Vec3{1, 0, 0}, Up: mgl32.Vec3{0, 1, 0}})
		}
	}
	r.flushAs(gl.LINES)
	gl.Uniform1i(r.uniform("ground"), boolInt(sc.ground))
	gl.Uniform1f(r.uniform("exposure"), sc.exposure)
}
