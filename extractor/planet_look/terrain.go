// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package planet_look

import (
	"math"

	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/unit"
)

// GroundTiling is how often a ground texture repeats per metre (every 5.33 m). It is not
// stored with the grounds: it is what most rocks use for the ground on top of them, which
// are the same textures.
const GroundTiling = 0.1875

// Paint is a terrain's paint map.
type Paint struct {
	Size    int // samples each way, at the terrain's height samples
	Samples []unit.TerrainPaint
}

// LoadPaint reads the paint map of a terrain; one without a readable map is unpainted.
func LoadPaint(t *unit.TerrainInfo, read Read) *Paint {
	size := 2
	if len(t.Textures) > 0 {
		size = max(int(t.Textures[0].Resolution), 2)
	}
	if name, ok := t.PaintTexture(); ok {
		data, exists, err := read(stingray.NewFileID(name, stingray.Sum("texture")), stingray.DataGPU)
		if err == nil && exists && len(data) >= 4*size*size {
			return &Paint{size, unit.ReadTerrainPaint(data[:4*size*size])}
		}
	}
	p := &Paint{size, make([]unit.TerrainPaint, size*size)}
	for i := range p.Samples {
		p.Samples[i] = unit.TerrainPaint{A: unit.PaintNone, B: unit.PaintNone}
	}
	return p
}

// Used is which ground numbers the paint shows.
func (p *Paint) Used() [32]bool {
	var used [32]bool
	for _, s := range p.Samples {
		if s.Share < 255 {
			used[s.A&31] = true
		}
		if s.Share > 0 {
			used[s.B&31] = true
		}
	}
	return used
}

// Grounds loads the ground materials a paint map shows, at most size pixels wide. A number
// the planet has no material for gets the planet's usual ground.
func (l *Look) Grounds(p *Paint, s Scene, size int) (grounds [32]*Ground) {
	usual := l.Ground(l.DefaultGround, s, size)
	for n, used := range p.Used() {
		if !used {
			continue
		}
		if grounds[n] = l.Ground(uint8(n), s, size); grounds[n] == nil {
			grounds[n] = usual
		}
	}
	return grounds
}

// Resized gives the ground's pictures at another size.
func (g *Ground) Resized(size int) (color, nar []uint8) {
	if g.Size == size {
		return g.Color, g.NAR
	}
	scale := func(pix []uint8) []uint8 {
		out := make([]uint8, 0, 4*size*size)
		for y := range size {
			for x := range size {
				i := 4 * (y*g.Size/size*g.Size + x*g.Size/size)
				out = append(out, pix[i:i+4]...)
			}
		}
		return out
	}
	return scale(g.Color), scale(g.NAR)
}

// Bake paints a terrain into two square pictures of size pixels: colour (RGB, display
// values) and normal x, normal y, occlusion, roughness. Both start at the terrain's
// smallest x and y, rows going up in y; normal y points against the rows.
func (p *Paint) Bake(t *unit.TerrainInfo, grounds [32]*Ground, size int) (color, nar []uint8) {
	color, nar = make([]uint8, 4*size*size), make([]uint8, 4*size*size)
	wx, wy := float64(t.Max[0]-t.Min[0]), float64(t.Max[1]-t.Min[1])
	for y := range size {
		v := (float64(y) + 0.5) / float64(size)
		sy, fy := cell(v, p.Size)
		for x := range size {
			u := (float64(x) + 0.5) / float64(size)
			sx, fx := cell(u, p.Size)
			tu, tv := (float64(t.Min[0])+u*wx)*GroundTiling, (float64(t.Min[1])+v*wy)*GroundTiling
			var sum [7]float64
			add := func(n uint8, w float64) {
				g := grounds[n&31]
				if g == nil || w <= 0 {
					return
				}
				i := 4 * (int((tv-math.Floor(tv))*float64(g.Size))%g.Size*g.Size + int((tu-math.Floor(tu))*float64(g.Size))%g.Size)
				for c := range 3 {
					sum[c] += w * float64(g.Color[i+c])
				}
				for c := range 4 {
					sum[3+c] += w * float64(g.NAR[i+c])
				}
			}
			for i, w := range [4]float64{(1 - fx) * (1 - fy), fx * (1 - fy), (1 - fx) * fy, fx * fy} {
				s := p.Samples[(sy+i>>1)*p.Size+sx+i&1]
				share := float64(s.Share) / 255
				add(s.A, w*(1-share))
				add(s.B, w*share)
			}
			o := 4 * (y*size + x)
			for c := range 3 {
				color[o+c] = uint8(sum[c] + 0.5)
			}
			color[o+3] = 255
			for c := range 4 {
				nar[o+c] = uint8(sum[3+c] + 0.5)
			}
		}
	}
	return color, nar
}

// cell is the sample left of u (0 to 1 over the terrain) and how far u is to the next one.
func cell(u float64, samples int) (int, float64) {
	at := u * float64(samples-1)
	i := min(int(at), samples-2)
	return i, at - float64(i)
}
