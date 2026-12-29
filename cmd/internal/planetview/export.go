// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package planetview

// Saving: the view or a whole flat map as a picture, and a planet as a ball with its
// colour, bump and light pictures for Blender and other 3D programs. Pictures are drawn in
// tiles, so that their size does not depend on the graphics card's memory.

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/AllenDang/cimgui-go/imgui"
	"github.com/go-gl/gl/v4.3-core/gl"
	"github.com/go-gl/mathgl/mgl32"
	"github.com/ncruces/zenity"
	"github.com/qmuntal/gltf"
	"github.com/qmuntal/gltf/modeler"
	fnt "github.com/xypwn/filediver/cmd/filediver-gui/fonts"
	"github.com/xypwn/filediver/cmd/filediver-gui/imutils"
	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

const tileSize = 2048

// tiled draws a picture piece by piece. draw gets each piece's corner and size as parts of
// the whole, from the lower left. The picture has straight (not premultiplied) alpha.
func (r *renderer) tiled(w, h int, transparent bool, draw func(tw, th int32, part [4]float32) error) (*image.NRGBA, error) {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	r.transparent = transparent
	defer func() { r.transparent = false }()
	for y := 0; y < h; y += tileSize {
		for x := 0; x < w; x += tileSize {
			tw, th := min(tileSize, w-x), min(tileSize, h-y)
			part := [4]float32{float32(x) / float32(w), float32(y) / float32(h), float32(tw) / float32(w), float32(th) / float32(h)}
			if err := draw(int32(tw), int32(th), part); err != nil {
				return nil, err
			}
			tile := r.picture()
			for ty := range th {
				copy(img.Pix[img.PixOffset(x, h-y-th+ty):], tile.Pix[ty*tile.Stride:(ty+1)*tile.Stride])
			}
		}
	}
	r.changes++ // the view has to be drawn again
	return img, nil
}

type bakePicture int

const (
	bakeColor bakePicture = iota
	bakeBumps
	bakeLights
)

// lightsPeak is the brightest channel of the planet's lights, as the shader caps them.
func (r *renderer) lightsPeak() float32 {
	peak := float32(0)
	for _, c := range r.settings["emissive_color"] {
		peak = max(peak, min(c*r.settings["emissive_intensity"][0], 6))
	}
	return peak
}

func (r *renderer) bakeGround(width int, what bakePicture, s *surface) (*image.NRGBA, error) {
	if !r.hasPlanet() {
		return nil, errors.New("no planet is loaded")
	}
	return r.tiled(width, width/2, false, func(tw, th int32, part [4]float32) error {
		return r.frame(tw, th, func() {
			gl.Disable(gl.DEPTH_TEST)
			gl.Disable(gl.BLEND)
			r.useSurface(r.bake, s)
			gl.Uniform4f(r.bake.at("part"), part[0], part[1], part[2], part[3])
			r.bake.int("picture", int(what))
			r.bake.float("lights_scale", 1/max(r.lightsPeak(), 1e-6))
			gl.BindVertexArray(r.emptyVAO)
			gl.DrawArrays(gl.TRIANGLES, 0, 3)
		})
	})
}

type pictureName struct {
	x, y float64 // pixels, the top middle of the text
	text string
}

// writeNames puts names under places on a picture.
func writeNames(img *image.NRGBA, names []pictureName, size float64) error {
	f, err := opentype.Parse(fnt.TextFont)
	if err != nil {
		return err
	}
	face, err := opentype.NewFace(f, &opentype.FaceOptions{Size: size, DPI: 72, Hinting: font.HintingNone})
	if err != nil {
		return err
	}
	defer face.Close()
	m := face.Metrics()
	for _, n := range names {
		wide := font.MeasureString(face, n.text).Ceil()
		pad := int(size / 4)
		x, y := int(n.x)-wide/2, int(n.y)
		box := image.Rect(x-pad, y, x+wide+pad, y+(m.Ascent+m.Descent).Ceil()+pad/2)
		draw.Draw(img, box, image.NewUniform(color.NRGBA{8, 16, 24, 176}), image.Point{}, draw.Over)
		d := font.Drawer{Dst: img, Src: image.White, Face: face, Dot: fixed.P(x, y+m.Ascent.Ceil()+pad/4)}
		d.DrawString(n.text)
	}
	return nil
}

// flatPicture draws the whole flat map, whatever part of it the window shows.
func (w *Window) flatPicture(width int, names bool) (*image.NRGBA, error) {
	if !w.r.hasPlanet() {
		return nil, errors.New("no planet is loaded")
	}
	w.updateMesh()
	m := w.mesh
	const margin = 1.02
	wide, high := (m.max[0]-m.min[0])*margin, (m.max[1]-m.min[1])*margin
	height := int(float64(width) * high / wide)
	if height > 4*width {
		return nil, errors.New("this map is too tall")
	}
	cx, cy := (m.min[0]+m.max[0])/2, (m.min[1]+m.max[1])/2
	turn := w.proj().turn(w.mapLat, w.mapLon)
	look := w.flatLook()
	look.MarkedCell = -1
	img, err := w.r.tiled(width, height, true, func(tw, th int32, part [4]float32) error {
		// Plane units to the whole picture's 0..1, then to the tile's clip space.
		sx, sy := 2/(wide*float64(part[2])), 2/(high*float64(part[3]))
		ox := -cx*sx + (1-2*float64(part[0]))/float64(part[2]) - 1
		oy := -cy*sy + (1-2*float64(part[1]))/float64(part[3]) - 1
		return w.r.drawFlat(tw, th, &look, [4]float32{float32(sx), float32(sy), float32(ox), float32(oy)}, turn)
	})
	if err != nil || !names || !look.ShowCities {
		return img, err
	}
	var labels []pictureName
	scale := float64(width) / wide
	for i := range w.planet.Cities {
		if x, y, ok := m.project(turnBack(turn, w.cityPlace(i))); ok {
			labels = append(labels, pictureName{(x-cx)*scale + float64(width)/2, float64(height)/2 - (y-cy)*scale + 0.045*scale, cityName(&w.planet.Cities[i])})
		}
	}
	return img, writeNames(img, labels, max(12, float64(width)/110))
}

// tileProjection makes a camera see only a part of its picture.
func tileProjection(p mgl32.Mat4, part [4]float32) mgl32.Mat4 {
	m := mgl32.Scale3D(1/part[2], 1/part[3], 1)
	m.Set(0, 3, -(2*part[0]+part[2]-1)/part[2])
	m.Set(1, 3, -(2*part[1]+part[3]-1)/part[3])
	return m.Mul4(p)
}

// viewPicture draws the window's own view of the globe or the galaxy, larger.
func (w *Window) viewPicture(width int, names bool) (*image.NRGBA, error) {
	aspect := float64(w.viewSize.X) / float64(w.viewSize.Y)
	if !(aspect > 0.1 && aspect < 10) {
		aspect = 16.0 / 9
	}
	height := int(float64(width) / aspect)
	if !w.galaxy {
		if !w.r.hasPlanet() {
			return nil, errors.New("no planet is loaded")
		}
		s := w.globeScene(float32(width), float32(height))
		s.MarkedCell = -1
		whole := s.Projection
		img, err := w.r.tiled(width, height, false, func(tw, th int32, part [4]float32) error {
			s.Projection = tileProjection(whole, part)
			var under func()
			if w.showTable && w.table != nil {
				under = func() {
					w.table.RenderInto(imgui.NewVec2(float32(tw), float32(th)), s.View, s.Projection, s.Eye)
				}
			}
			return w.r.drawGlobe(tw, th, s, under)
		})
		if err != nil || !names || !w.look.ShowCities {
			return img, err
		}
		s.Projection = whole
		var labels []pictureName
		for i := range w.planet.Cities {
			if at, ok := s.onScreen(w.cityPlace(i), 1, float32(width), float32(height)); ok {
				labels = append(labels, pictureName{float64(at.X), float64(at.Y) + float64(min(width, height))*0.032, cityName(&w.planet.Cities[i])})
			}
		}
		return img, writeNames(img, labels, max(12, float64(min(width, height))/55))
	}
	if !w.gx.ready() {
		return nil, errors.New("the galaxy is not loaded yet")
	}
	g := &w.gx
	marked := g.scene.MarkedSector
	defer func() { g.scene.MarkedSector = marked }()
	g.scene.MarkedSector = -1
	g.camera(float32(width), float32(height))
	whole := g.scene.Projection
	img, err := w.r.tiled(width, height, false, func(tw, th int32, part [4]float32) error {
		g.scene.Projection = tileProjection(whole, part)
		return w.r.frame(tw, th, func() { g.r.draw(&g.scene) })
	})
	g.scene.Projection = whole
	if err != nil || !names {
		return img, err
	}
	var labels []pictureName
	size := max(12, float64(width)/120)
	g.placeLabels(imgui.NewVec2(float32(width), float32(height)), nil, func(text string) imgui.Vec2 {
		return imgui.NewVec2(float32(float64(len(text))*size*0.62), float32(size*1.4))
	}, float32(size/14), func(l galaxyLabel) {
		labels = append(labels, pictureName{float64(l.at.X), float64(l.at.Y), l.text})
	})
	return img, writeNames(img, labels, size)
}

// ball draws the pictures, width x width/2, of a planet as a glTF model with them inside
// (.glb): for Blender, three.js, game engines.
func (w *Window) ball(width int) (encode func() ([]byte, error), err error) {
	if !w.r.hasPlanet() {
		return nil, errors.New("no planet is loaded")
	}
	look := w.look
	look.MarkedCell, look.PickedCity = -1, -1
	pictures := map[bakePicture]*image.NRGBA{}
	for _, what := range []bakePicture{bakeColor, bakeBumps, bakeLights} {
		img, err := w.r.bakeGround(width, what, &look)
		if err != nil {
			return nil, err
		}
		pictures[what] = img
	}
	name, lights := w.planet.DisplayName(), w.r.lightsPeak()
	return func() ([]byte, error) { return ballGLB(name, pictures, lights) }, nil
}

func ballGLB(name string, pictures map[bakePicture]*image.NRGBA, lights float32) ([]byte, error) {
	doc := gltf.NewDocument()
	doc.Asset.Generator = "Filediver, HD2 tools fork"
	const slices, rings = 128, 64
	var positions, normals [][3]float32
	var tangents [][4]float32
	var uvs [][2]float32
	var indices []uint32
	turned := func(v vec3) [3]float32 { return planetToWorld(v) }
	for y := range rings + 1 {
		lat := math.Pi/2 - math.Pi*float64(y)/rings
		for x := range slices + 1 {
			lon := 2 * math.Pi * (float64(x)/slices - 0.5)
			p := turned(dirOf(lat, lon))
			positions, normals = append(positions, p), append(normals, p)
			east := turned(vec3{-math.Sin(lon), math.Cos(lon), 0})
			tangents = append(tangents, [4]float32{east[0], east[1], east[2], 1})
			uvs = append(uvs, [2]float32{float32(x) / slices, float32(y) / rings})
			if x == slices || y == rings {
				continue
			}
			a := uint32(y*(slices+1) + x)
			b := a + slices + 1
			if y > 0 {
				indices = append(indices, a, b, a+1)
			}
			if y < rings-1 {
				indices = append(indices, a+1, b, b+1)
			}
		}
	}
	texture := func(what bakePicture, label string) (uint32, error) {
		var b bytes.Buffer
		if err := (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(&b, opaque(pictures[what])); err != nil {
			return 0, err
		}
		img, err := modeler.WriteImage(doc, name+" "+label, "image/png", &b)
		if err != nil {
			return 0, err
		}
		doc.Textures = append(doc.Textures, &gltf.Texture{Sampler: gltf.Index(0), Source: gltf.Index(img)})
		return uint32(len(doc.Textures) - 1), nil
	}
	doc.Samplers = []*gltf.Sampler{{MagFilter: gltf.MagLinear, MinFilter: gltf.MinLinearMipMapLinear, WrapS: gltf.WrapRepeat, WrapT: gltf.WrapClampToEdge}}
	colors, err := texture(bakeColor, "colour")
	if err != nil {
		return nil, err
	}
	bumps, err := texture(bakeBumps, "bumps")
	if err != nil {
		return nil, err
	}
	mat := &gltf.Material{
		Name: name,
		PBRMetallicRoughness: &gltf.PBRMetallicRoughness{
			BaseColorTexture: &gltf.TextureInfo{Index: colors},
			MetallicFactor:   gltf.Float(0), RoughnessFactor: gltf.Float(0.8),
		},
		NormalTexture: &gltf.NormalTexture{Index: gltf.Index(bumps)},
	}
	if lights > 0 {
		glow, err := texture(bakeLights, "lights")
		if err != nil {
			return nil, err
		}
		mat.EmissiveTexture = &gltf.TextureInfo{Index: glow}
		mat.EmissiveFactor = [3]float32{1, 1, 1}
		mat.Extensions = gltf.Extensions{"KHR_materials_emissive_strength": map[string]any{"emissiveStrength": lights}}
		doc.ExtensionsUsed = append(doc.ExtensionsUsed, "KHR_materials_emissive_strength")
	}
	doc.Materials = []*gltf.Material{mat}
	doc.Meshes = []*gltf.Mesh{{Name: name, Primitives: []*gltf.Primitive{{
		Attributes: map[string]uint32{
			gltf.POSITION:   modeler.WritePosition(doc, positions),
			gltf.NORMAL:     modeler.WriteNormal(doc, normals),
			gltf.TANGENT:    modeler.WriteTangent(doc, tangents),
			gltf.TEXCOORD_0: modeler.WriteTextureCoord(doc, uvs),
		},
		Indices:  gltf.Index(modeler.WriteIndices(doc, indices)),
		Material: gltf.Index(0),
	}}}}
	doc.Nodes = []*gltf.Node{{Name: name, Mesh: gltf.Index(0)}}
	doc.Scenes[0].Nodes = []uint32{0}
	var b bytes.Buffer
	enc := gltf.NewEncoder(&b)
	enc.AsBinary = true
	if err := enc.Encode(doc); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// opaque drops the alpha channel, which would only make files larger.
func opaque(img *image.NRGBA) image.Image {
	out := image.NewRGBA(img.Rect)
	copy(out.Pix, img.Pix)
	for i := 3; i < len(out.Pix); i += 4 {
		out.Pix[i] = 255
	}
	return out
}

// ExportKind is what to save.
type ExportKind int

const (
	ExportView   ExportKind = iota // the globe or the galaxy as the window shows it
	ExportFlat                     // the whole flat map, transparent around it
	ExportGround                   // the ground's colours for wrapping around a ball
	ExportBall                     // a .glb
)

func (k ExportKind) extension() string {
	if k == ExportBall {
		return ".glb"
	}
	return ".png"
}

// Export draws now (it needs the window's OpenGL context) and returns how to make the file,
// which may be done elsewhere.
func (w *Window) Export(kind ExportKind, width int, names bool) (encode func() ([]byte, error), err error) {
	width = max(256, min(16384, width)) &^ 1
	var img *image.NRGBA
	switch kind {
	case ExportBall:
		return w.ball(min(width, 8192)) // three pictures in one file
	case ExportGround:
		look := w.look
		look.MarkedCell, look.PickedCity = -1, -1
		img, err = w.r.bakeGround(width, bakeColor, &look)
	case ExportFlat:
		img, err = w.flatPicture(width, names)
	default:
		img, err = w.viewPicture(width, names)
	}
	return func() ([]byte, error) {
		var b bytes.Buffer
		err := (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(&b, img)
		return b.Bytes(), err
	}, err
}

// saving is the window's side of an export: ask for a name, draw in the next frame, write.
type saving struct {
	width int32
	names bool

	mu     sync.Mutex
	busy   bool
	kind   ExportKind
	path   string // chosen, to be drawn
	result string
	failed bool
}

func (s *saving) finish(err error, result string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.busy, s.path = false, ""
	s.failed = err != nil && !errors.Is(err, zenity.ErrCanceled)
	if s.result = result; s.failed {
		s.result = "Not saved: " + err.Error()
	}
}

func fileName(s string) string {
	return strings.Map(func(r rune) rune {
		if strings.ContainsRune(`<>:"/\|?*'`, r) || r < 32 {
			return -1
		}
		return r
	}, s)
}

func (w *Window) ask(kind ExportKind, name string) {
	s := &w.save
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.busy {
		return
	}
	s.busy, s.kind, s.result = true, kind, ""
	go func() {
		path, err := zenity.SelectFileSave(zenity.Title("Save as"), zenity.ConfirmOverwrite(), zenity.Filename(fileName(name)+kind.extension()),
			zenity.FileFilter{Name: kind.extension(), Patterns: []string{"*" + kind.extension()}})
		if err != nil {
			s.finish(err, "")
			return
		}
		if !strings.EqualFold(filepath.Ext(path), kind.extension()) {
			path += kind.extension()
			if _, err := os.Stat(path); err == nil {
				s.finish(fmt.Errorf("%v already exists", filepath.Base(path)), "")
				return
			}
		}
		s.mu.Lock()
		s.path = path
		s.mu.Unlock()
	}()
}

// saveNow draws an export whose file has been chosen.
func (w *Window) saveNow() {
	s := &w.save
	s.mu.Lock()
	path, kind := s.path, s.kind
	s.path = ""
	s.mu.Unlock()
	if path == "" {
		return
	}
	encode, err := w.Export(kind, int(s.width), s.names)
	if err != nil {
		s.finish(err, "")
		return
	}
	go func() {
		b, err := encode()
		if err == nil {
			err = os.WriteFile(path, b, 0o644)
		}
		s.finish(err, "Saved "+filepath.Base(path))
	}()
}

func (w *Window) drawSaveButton() {
	s := &w.save
	s.mu.Lock()
	busy, result, failed := s.busy, s.result, s.failed
	s.mu.Unlock()
	icon := fnt.I.Save
	if busy {
		icon = fnt.I.HourglassTop
	}
	if imgui.Button(icon + " Save") {
		imgui.OpenPopupStr("save planet")
	}
	if result != "" && imgui.IsItemHovered() {
		imgui.SetTooltip(result)
	}
	if !imgui.BeginPopup("save planet") {
		return
	}
	defer imgui.EndPopup()
	imgui.SetNextItemWidth(imutils.S(140))
	if imgui.BeginCombo("Width", fmt.Sprintf("%d pixels", s.width)) {
		for _, n := range []int32{1024, 2048, 4096, 8192, 16384} {
			if imgui.SelectableBoolV(fmt.Sprintf("%d pixels", n), n == s.width, 0, imgui.NewVec2(0, 0)) {
				s.width = n
			}
		}
		imgui.EndCombo()
	}
	imgui.Checkbox("With names", &s.names)
	imgui.Separator()
	imgui.BeginDisabledV(busy)
	name := w.planet.DisplayName()
	item := func(label, tip string, kind ExportKind, name string) {
		if imgui.MenuItemBool(label) {
			w.ask(kind, name)
		}
		imgui.SetItemTooltip(tip)
	}
	if w.galaxy {
		item("This view of the galaxy...", "A picture of what the window shows, on this day of the war.", ExportView, "Galaxy "+w.gx.war.Date(w.gx.day))
	} else {
		if w.flat {
			item("This flat map...", "The whole map in the chosen projection, with an empty (transparent) background.", ExportFlat, name+", "+w.proj().Name)
		} else {
			item("This view of the globe...", "A picture of what the window shows.", ExportView, name)
		}
		item("Ground picture for a ball...", "Longitude across, latitude up, without light: wrap it around a sphere in any 3D program.\nBorders and cities are on it if they are shown here.", ExportGround, name+" ground")
		item("Ball for Blender (.glb)...", "A ball with its colours, bumps and lights, ready to import.\nBorders and cities are on it if they are shown here.", ExportBall, name)
	}
	imgui.EndDisabled()
	if result != "" {
		imgui.Separator()
		if failed {
			imutils.TextError(errors.New(result))
		} else {
			imgui.TextUnformatted(result)
		}
	}
}
