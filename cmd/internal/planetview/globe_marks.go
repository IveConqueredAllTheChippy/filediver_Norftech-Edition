// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package planetview

// What the ship's table shows on a planet besides its surface: polar seas, city blocks with
// their signs, and the ring in the holder's colour.

import (
	"image"
	"math"
	"slices"
	"sync"

	"github.com/go-gl/gl/v4.3-core/gl"
	"github.com/go-gl/mathgl/mgl32"
)

// polarSeas is a continents picture for a layout: water where its polar regions are, with a
// ragged coast. Only the swamp planets, Super Earth and Cyberstan have a picture of their own
// in the files, yet the ship's table shows such seas on others too (seen on Gatria and
// Charon Prime; that the polar regions are the sea was worked out from there). nil: no poles.
func polarSeas(l *Layout) *texData {
	if !slices.ContainsFunc(l.Cells, func(c Cell) bool { return c.Type == CellPolar }) {
		return nil
	}
	const w, h = 1024, 512
	hash := func(x, y, z int) float64 {
		n := uint32(x)*374761393 ^ uint32(y)*668265263 ^ uint32(z)*2246822519
		n = (n ^ n>>13) * 1274126177
		return float64((n^n>>16)&0xFFFF)/0x8000 - 1
	}
	noise := func(p vec3) float64 {
		var i [3]int
		var t [3]float64
		for c := range 3 {
			f := math.Floor(p[c])
			i[c], t[c] = int(f), smooth(0, 1, p[c]-f)
		}
		v := 0.0
		for k := range 8 {
			weight := 1.0
			var at [3]int
			for c := range 3 {
				if at[c] = i[c] + k>>c&1; k>>c&1 == 1 {
					weight *= t[c]
				} else {
					weight *= 1 - t[c]
				}
			}
			v += weight * hash(at[0], at[1], at[2])
		}
		return v
	}
	push := func(p vec3) vec3 {
		out := p
		for c := range 3 {
			size, scale := 0.035, 9.0
			for range 4 {
				out[c] += size * noise(vec3{p[0]*scale + float64(c)*17.3 + 100, p[1]*scale + 200, p[2]*scale + 300})
				size, scale = size*0.6, scale*2.1
			}
		}
		return normalize(out)
	}
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	var wait sync.WaitGroup
	for part := range 8 {
		wait.Go(func() {
			for y := part; y < h; y += 8 {
				sinT, cosT := math.Sincos((float64(y) + 0.5) / h * math.Pi)
				for x := range w {
					sinA, cosA := math.Sincos(((float64(x)+0.5)/w - 0.5) * 2 * math.Pi)
					land := uint8(255)
					if math.Abs(cosT) > 0.25 && l.Cells[l.CellAt(push(vec3{sinT * cosA, sinT * sinA, cosT}))].Type == CellPolar {
						land = 0
					}
					copy(img.Pix[y*img.Stride+x*4:], []uint8{255, land, 255, 255})
				}
			}
		})
	}
	wait.Wait()
	return &texData{width: w, height: h, img: img}
}

// putSeas gives a planet without a continents picture the polar seas of its layout.
func (r *renderer) putSeas() {
	if !r.noSeas || r.textures == nil || r.layout == nil || r.seasOf == r.layout.ID {
		return
	}
	r.seasOf = r.layout.ID
	if r.seas == nil {
		r.seas = map[uint32]*texData{}
	}
	t, ok := r.seas[r.seasOf]
	if !ok {
		if t = polarSeas(r.layout); t == nil {
			t = &texData{width: 1, height: 1, img: image.NewNRGBA(image.Rect(0, 0, 1, 1))}
			copy(t.img.Pix, []uint8{255, 255, 255, 255})
		}
		r.seas[r.seasOf] = t
	}
	id := r.textures["continents"]
	gl.DeleteTextures(1, &id)
	r.textures["continents"] = t.upload()
}

// town is a city as it stands on the globe.
type town struct {
	place   vec3
	name    string
	color   [3]float32
	factory bool
	blocks  *solid
	state   *CityState
}

func (r *renderer) setTowns(t []town) {
	r.changes++
	for i := range r.towns {
		r.towns[i].blocks.delete()
	}
	r.towns = t
}

// drawTowns draws the glass blocks and the signs of the cities, which lie on the ground.
func (r *renderer) drawTowns(s *globeScene, viewProj mgl32.Mat4) {
	turn := s.WorldToPlanet.Transpose()
	world := func(p vec3) mgl32.Vec3 {
		return turn.Mul3x1(mgl32.Vec3{float32(p[0]), float32(p[1]), float32(p[2])})
	}
	gl.Enable(gl.DEPTH_TEST)
	gl.DepthFunc(gl.LEQUAL)
	place := mgl32.Translate3D(s.Center[0], s.Center[1], s.Center[2]).Mul4(turn.Mat4()).Mul4(mgl32.Scale3D(s.Radius, s.Radius, s.Radius))
	for i := range r.towns {
		r.marks.drawSolid(viewProj, place, s.Eye, r.towns[i].blocks, r.towns[i].color, true)
	}
	var list []mark
	for i := range r.towns {
		t := &r.towns[i]
		out := world(t.place)
		if out.Dot(s.Eye.Sub(s.Center.Add(out.Mul(s.Radius))).Normalize()) < 0.02 {
			continue
		}
		east := world(normalize(cross(vec3{0, 0, 1}, t.place)))
		north := out.Cross(east)
		// A sign lies on the ground, a little over it so that its edges do not sink into the ball.
		sign := func(m mark, x, y, high, width, height float32) {
			at := s.Center.Add(out.Mul(1.03 + high).Add(east.Mul(x)).Add(north.Mul(y)).Mul(s.Radius))
			list = append(list, m.centered(at, east.Mul(width*s.Radius), north.Mul(height*s.Radius)))
		}
		alpha := float32(1)
		if t.state != nil && !t.state.Open {
			alpha = 0.55
		}
		face := [4]float32{.96, .98, 1, alpha}
		if i == s.PickedCity {
			face = [4]float32{1, .88, .35, alpha}
		}
		icon := r.cityIcons[0]
		if t.factory {
			icon = r.cityIcons[1]
		}
		sign(mark{kind: markDisc, color: [4]float32{.05, .06, .07, alpha}}, 0.006, -0.008, 0, 0.17, 0.17)
		sign(mark{kind: markDisc, color: face}, 0, 0, 0.002, 0.17, 0.17)
		if icon != 0 {
			sign(mark{picture: icon, color: [4]float32{.08, .09, .1, alpha}}, 0, 0, 0.003, 0.17, 0.17)
		}
		if !s.Names {
			continue
		}
		const high, below = 0.062, -0.115
		w := r.marks.text(t.name)
		sign(mark{picture: w.picture, color: [4]float32{.04, .04, .05, .85}}, 0.003, below-0.004, 0, high*w.aspect, high)
		sign(mark{picture: w.picture, color: [4]float32{1, 1, 1, 1}}, 0, below, 0.002, high*w.aspect, high)
		if t.state != nil && t.state.Open {
			ours, theirs := sideColors[SideSuperEarth], sideColors[t.state.Owner]
			sign(mark{kind: markBar, value: 1 - float32(t.state.Health)/100,
				color: [4]float32{ours[0], ours[1], ours[2], 1}, back: [4]float32{theirs[0], theirs[1], theirs[2], 1}}, 0, below-0.05, 0.002, 0.26, 0.04)
		}
	}
	r.marks.drawMarks(viewProj, list)
}

// drawRing draws the ring in the holder's colour that the table shows around a planet.
func (r *renderer) drawRing(s *globeScene, viewProj mgl32.Mat4) {
	facing := s.Eye.Sub(s.Center)
	far := facing.Len()
	right, up := s.View.Row(0).Vec3(), s.View.Row(1).Vec3()
	// From the camera the ball's edge looks a little larger than its radius.
	size := s.Radius / float32(math.Sqrt(float64(1-s.Radius*s.Radius/(far*far)))) * 2 * 1.058
	gl.Disable(gl.DEPTH_TEST)
	r.marks.drawMarks(viewProj, []mark{mark{kind: markRing, value: 0.985, color: s.Ring}.centered(s.Center, right.Mul(size), up.Mul(size))})
	gl.Enable(gl.DEPTH_TEST)
}
