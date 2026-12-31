// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package mission

import (
	"fmt"
	"math"

	"github.com/go-gl/mathgl/mgl32"
	datalib "github.com/xypwn/filediver/datalibrary"
	"github.com/xypwn/filediver/datalibrary/enum"
	"github.com/xypwn/filediver/extractor/planet_look"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/unit"
)

// noise is the picture all of the generator's noise comes from: four noises in its channels.
type noise struct {
	size int
	pix  []uint8
}

func loadNoise(read planet_look.Read) (*noise, error) {
	const name = "content/art_shared/textures/noise_map"
	pix, size, err := planet_look.Pixels(read, stingray.Sum(name), 256)
	if err != nil {
		return nil, fmt.Errorf("the map generator's noise: %w", err)
	}
	return &noise{size, pix}, nil
}

// at is the noise at a point of the whole map. It repeats every scale metres.
func (n *noise) at(p mgl32.Vec2, scale float32, channel int) float32 {
	if scale <= 0 {
		return 0
	}
	const repeats = mapSize
	x := (0.5 + float64(p[0])/mapSize) * repeats / float64(scale) * float64(n.size)
	y := (0.5 - float64(p[1])/mapSize) * repeats / float64(scale) * float64(n.size)
	x, y = x-0.5, y-0.5
	fx, fy := math.Floor(x), math.Floor(y)
	get := func(dx, dy int) float64 {
		ix, iy := (int(fx)+dx)%n.size, (int(fy)+dy)%n.size
		if ix < 0 {
			ix += n.size
		}
		if iy < 0 {
			iy += n.size
		}
		return float64(n.pix[4*(iy*n.size+ix)+channel]) / 255
	}
	tx, ty := x-fx, y-fy
	return float32((get(0, 0)*(1-tx)+get(1, 0)*tx)*(1-ty) + (get(0, 1)*(1-tx)+get(1, 1)*tx)*ty)
}

// recipe is a generator of a zone: a shader and its settings.
type recipe struct {
	shader stingray.Hash
	values map[stingray.ThinHash]float32
}

func recipeOf(p datalib.ShaderProperties) recipe {
	r := recipe{p.Shader, map[stingray.ThinHash]float32{}}
	for _, s := range p.Settings {
		r.values[s.Name] = s.Value
	}
	return r
}

func (r recipe) get(name string) float32 { return r.values[stingray.Sum(name).Thin()] }

const generators = "content/level_generation_settings/material_generation/materials/"

var (
	genBasic     = stingray.Sum(generators + "generator_basic")
	genRoute     = stingray.Sum(generators + "generator_route")
	genSlope     = stingray.Sum(generators + "generator_slope")
	genLakebed   = stingray.Sum(generators + "generator_lakebed")
	genLakebed2  = stingray.Sum(generators + "generator_lakebed_simple")
	genCurvature = stingray.Sum(generators + "generator_curvature")
	genHeight    = stingray.Sum(generators + "height_noise")
	genLandscape = stingray.Sum(generators + "height_noise_landscape")
)

// height is what a height generator adds, by the game's own formula.
func (m *maker) heightNoise(r recipe, p mgl32.Vec2, routeDist float32) float32 {
	v := float32(math.Pow(float64(m.noise.at(p, r.get("noise_scale"), 0)), float64(r.get("power"))))
	low, amplitude, off := r.get("low_value"), r.get("amplitude"), sat(routeDist/7)
	switch r.shader {
	case genLandscape:
		return (v*(1-low) + low) * amplitude * off
	case genHeight:
		flat := r.get("flat_bottom")
		return ((max(v, flat)-flat)*(1-low)/(1-flat) + low) * amplitude * smooth(off)
	}
	return 0
}

// Grounds of Super Earth's streets.
const (
	asphalt       = 19
	brokenAsphalt = 20
)

// isStreet says whether a sample is on a street of a Super Earth city. Guess: those are asphalt
// all over, also next to a park, and the paving of a district belongs to its blocks.
func (m *maker) isStreet(i int) bool {
	return m.Kind == City && m.blockIn[i] <= 0 && m.regions[m.zone[i]].zone.CityPlacementHeuristic != enum.CityPlacementHeuristic_Value_0_Len_46
}

const (
	regionCell   = 130 // guess: metres between the middles of regions
	regionBlend  = 14  // guess: metres over which one region turns into the next
	curveStep    = 16  // guess: metres between the values of a zone's height curve
	regionWander = 40  // guess: how crooked the borders are
)

// layRegions divides the map into regions. The files only give their weights: the shapes are a
// guess, cells around random points.
func (m *maker) layRegions() {
	half := float32(m.Size)/2 + margin
	cells := int(2*half/regionCell) + 5
	type middle struct {
		at     mgl32.Vec2
		region int
	}
	middles := make([]middle, cells*cells)
	for i := range middles {
		cell := mgl32.Vec2{float32(i%cells) - 2, float32(i/cells) - 2}
		jitter := mgl32.Vec2{0.1 + 0.8*m.rng.Float32(), 0.1 + 0.8*m.rng.Float32()}
		middles[i] = middle{
			cell.Add(jitter).Mul(regionCell).Sub(mgl32.Vec2{half, half}),
			pick(m.rng, len(m.regions), func(i int) float32 { return m.regions[i].Weight }),
		}
	}
	nr := len(m.regions)
	m.zone, m.weights = make([]uint8, m.n*m.n), make([]float32, m.n*m.n*nr)
	near := make([]float32, nr)
	for i := range m.zone {
		p := m.at(i)
		onMap := p.Add(m.centre)
		p = p.Add(mgl32.Vec2{m.noise.at(onMap, 180, 0) - 0.5, m.noise.at(onMap, 180, 1) - 0.5}.Mul(regionWander))
		cx, cy := int((p[0]+half)/regionCell)+2, int((p[1]+half)/regionCell)+2
		for r := range near {
			near[r] = 1e9
		}
		best := float32(1e9)
		for y := max(cy-2, 0); y <= min(cy+2, cells-1); y++ {
			for x := max(cx-2, 0); x <= min(cx+2, cells-1); x++ {
				c := middles[y*cells+x]
				d := c.at.Sub(p).Len()
				near[c.region] = min(near[c.region], d)
				if d < best {
					best, m.zone[i] = d, uint8(c.region)
				}
			}
		}
		var total float32
		for r := range near {
			near[r] = smooth(1 - (near[r]-best)/(2*regionBlend))
			total += near[r]
		}
		for r := range near {
			m.weights[i*nr+r] = near[r] / total
		}
	}
	m.measureRegions()
}

// measureRegions finds how deep in its region every sample is, and how high that makes it.
func (m *maker) measureRegions() {
	m.inside = make([]float32, m.n*m.n)
	for r := range m.regions {
		d := distances(m.n, func(i int) bool { return int(m.zone[i]) != r })
		for i := range d {
			if int(m.zone[i]) == r {
				m.inside[i] = d[i] / perMetre
			}
		}
	}
	m.height = make([]float32, m.n*m.n)
	for i := range m.height {
		m.height[i] = curve(m.regions[m.zone[i]].zone.HeightModificationCurve, m.inside[i])
	}
	m.height = blur(m.height, m.n, 2*perMetre)
}

// curve is the height a zone rises to at a distance from its edge; the last value holds.
func curve(values []float32, distance float32) float32 {
	if len(values) == 0 {
		return 0
	}
	at := distance / curveStep
	i := int(at)
	if i >= len(values)-1 {
		return values[len(values)-1]
	}
	t := smooth(at - float32(i))
	return values[i]*(1-t) + values[i+1]*t
}

// blur averages over a square, twice.
func blur(v []float32, n, radius int) []float32 {
	for range 4 { // rows, columns, rows, columns: every pass also turns the picture
		out := make([]float32, len(v))
		for y := range n {
			row := v[y*n:][:n]
			var sum float32
			for x := -radius; x <= radius; x++ {
				sum += row[min(max(x, 0), n-1)]
			}
			for x := range n {
				out[x*n+y] = sum / float32(2*radius+1)
				sum += row[min(x+radius+1, n-1)] - row[max(x-radius, 0)]
			}
		}
		v = out
	}
	return v
}

// distances is how far every sample is from the nearest one that is a target, in samples.
func distances(n int, target func(i int) bool) []float32 {
	const far = 1e12
	d := make([]float64, n*n)
	for i := range d {
		if !target(i) {
			d[i] = far
		}
	}
	// Felzenszwalb and Huttenlocher's distance transform: lower envelope of parabolas.
	f, v, z := make([]float64, n), make([]int, n), make([]float64, n+1)
	line := func(start, step int) {
		for q := range n {
			f[q] = d[start+q*step]
		}
		k := 0
		v[0], z[0], z[1] = 0, math.Inf(-1), math.Inf(1)
		for q := 1; q < n; q++ {
			for {
				s := (f[q] + float64(q*q) - f[v[k]] - float64(v[k]*v[k])) / float64(2*(q-v[k]))
				if s > z[k] {
					k++
					v[k], z[k], z[k+1] = q, s, math.Inf(1)
					break
				}
				k--
			}
		}
		k = 0
		for q := range n {
			for z[k+1] < float64(q) {
				k++
			}
			d[start+q*step] = float64((q-v[k])*(q-v[k])) + f[v[k]]
		}
	}
	for x := range n {
		line(x, n)
	}
	for y := range n {
		line(y*n, 1)
	}
	out := make([]float32, n*n)
	for i := range d {
		out[i] = float32(math.Sqrt(d[i]))
	}
	return out
}

// shape makes the final heights: the regions' own, flattened under the building blocks, and
// then the blocks' ground on top.
func (m *maker) shape() {
	nr := len(m.regions)
	recipes := make([][]recipe, nr)
	for r := range m.regions {
		for _, g := range m.regions[r].zone.HeightGenerators {
			recipes[r] = append(recipes[r], recipeOf(g))
		}
	}
	rough := make([]float32, len(m.height))
	for i := range rough {
		p := m.at(i).Add(m.centre)
		for r := range recipes {
			if w := m.weights[i*nr+r]; w > 0 {
				for _, g := range recipes[r] {
					h := w * m.heightNoise(g, p, m.routeDist[i])
					if m.city != nil { // its regions do not blend: level where they meet
						h *= smooth(m.inside[i] / regionBlend)
					}
					rough[i] += h
				}
			}
		}
	}
	// Guess: nature lies on the hills and only levels the small bumps, its objects follow the
	// ground anyway. Places of interest are built on level ground.
	for i := range m.placed {
		s := &m.placed[i]
		if s.location || s.built {
			continue
		}
		level := rough[m.sample(s.at)]
		m.under(s.at, s.block.radius, func(i int, p mgl32.Vec2) {
			rough[i] += (level - rough[i]) * s.flatten * smooth(2-2*p.Sub(s.at).Len()/s.block.radius)
		})
	}
	for i := range rough {
		m.height[i] += rough[i]
	}
	if m.city != nil {
		for i := range m.height {
			m.height[i] += m.pavement(i)
		}
	}
	m.levelTowns(m.height)
	for i := range m.placed {
		s := &m.placed[i]
		if s.location {
			s.height = m.height[m.sample(s.at)]
			end := s.block.radius + 12
			m.under(s.at, end, func(i int, p mgl32.Vec2) {
				m.height[i] += (s.height - m.height[i]) * s.flatten * smooth((end-p.Sub(s.at).Len())/(end-s.block.radius))
			})
		}
	}
	for i := range m.placed {
		m.placed[i].height = m.height[m.sample(m.placed[i].at)]
	}
	m.addBlocks(m.height)
}

// addBlocks adds the ground of the building blocks to heights.
func (m *maker) addBlocks(height []float32) {
	for i := range m.placed {
		s := &m.placed[i]
		for _, t := range s.block.grounds {
			m.under(s.at, t.at.Len()+t.reach*math.Sqrt2, func(i int, p mgl32.Vec2) {
				local := s.local(p).Sub(t.at)
				if h, _, ok := t.info.HeightAt(local[0], local[1]); ok {
					height[i] += h * smooth((t.reach-max(local[0], -local[0], local[1], -local[1]))/1.5)
				}
			})
		}
	}
}

// under calls do for the samples around a point.
func (m *maker) under(at mgl32.Vec2, radius float32, do func(i int, p mgl32.Vec2)) {
	lo, hi := m.sample(at.Sub(mgl32.Vec2{radius, radius})), m.sample(at.Add(mgl32.Vec2{radius, radius}))
	for y := lo / m.n; y <= hi/m.n; y++ {
		for x := lo % m.n; x <= hi%m.n; x++ {
			i := y*m.n + x
			if p := m.at(i); p.Sub(at).LenSqr() <= radius*radius {
				do(i, p)
			}
		}
	}
}

// steepness is the slope at every sample, 0 to 1 for 0 to 90 degrees, on heights averaged over
// 2^mip metres.
func (m *maker) steepness(mip int) []float32 {
	h, step := m.height, perMetre<<mip
	if mip > 0 {
		h = blur(h, m.n, step/4)
	}
	out := make([]float32, len(h))
	for i := range out {
		x, y := i%m.n, i/m.n
		x0, x1, y0, y1 := max(x-step, 0), min(x+step, m.n-1), max(y-step, 0), min(y+step, m.n-1)
		dx := (h[y*m.n+x1] - h[y*m.n+x0]) * perMetre / float32(x1-x0)
		dy := (h[y1*m.n+x] - h[y0*m.n+x]) * perMetre / float32(y1-y0)
		out[i] = float32(math.Acos(1/math.Sqrt(float64(dx*dx+dy*dy+1)))) * 2 / math.Pi
	}
	return out
}

// paint lays the zones' ground materials over each other by the game's own formulas, then the
// building blocks' paint, and keeps the two strongest at each sample.
func (m *maker) paint() []unit.TerrainPaint {
	const numbers = 32
	nr, side := len(m.regions), m.Size*perMetre+1
	share := make([][numbers]float32, side*side)
	index := make([]int, len(share))  // in the whole grid
	lie := make([]int, len(m.height)) // and back, plus 1
	for i := range share {
		index[i] = (i/side+margin*perMetre)*m.n + i%side + margin*perMetre
		lie[index[i]] = i + 1
		for r := range m.regions {
			n := m.regions[r].zone.DefaultMaterial
			if n <= 0 || n >= numbers {
				n = unit.PaintNone
			}
			if m.isStreet(index[i]) {
				n = asphalt
			}
			share[i][n] += m.weights[index[i]*nr+r]
		}
	}
	steep := map[int][]float32{}
	generate := func(paths bool) {
		for r := range m.regions {
			for _, props := range m.regions[r].zone.MaterialGenerators {
				g := recipeOf(props)
				number := int(g.get("material"))
				if number <= 0 || number >= numbers || (g.shader == genRoute) != paths {
					continue
				}
				channel := min(max(int(g.get("noise_id")), 0), 3)
				scale, sharp, bias := g.get("noise_scale"), g.get("noise_sharpness"), g.get("noise_bias")
				mip := int(g.get("terrain_normal_mip"))
				if g.shader == genSlope && steep[mip] == nil {
					steep[mip] = m.steepness(mip)
				}
				for i := range share {
					at := index[i]
					w := m.weights[at*nr+r]
					if w <= 0 {
						continue
					}
					if number != brokenAsphalt && m.isStreet(at) {
						continue
					}
					mask, times := float32(1), float32(1)
					switch g.shader {
					case genBasic:
					case genRoute:
						mask = ramp(m.routeDist[at], g.get("path_distance_start"), g.get("path_distance_end"))
					case genSlope:
						mask = ramp(steep[mip][at], g.get("angle_start"), g.get("angle_end"))
					case genLakebed:
						soft := max(g.get("height_gradient_scale"), 0.01)
						start, end := g.get("height_limit_start"), g.get("height_limit_end")
						mask = sat((m.height[at]-min(start, end))/soft) * sat((max(start, end)-m.height[at])/soft)
					case genLakebed2:
						times = ramp(m.height[at], g.get("height_limit_start"), g.get("height_limit_end"))
					default: // curvature (rare) and whatever is new
						continue
					}
					v := m.noise.at(m.at(at).Add(m.centre), scale, channel)*sharp + mask*bias*sqrt(w)*(1+sharp) - sharp
					if v = sat(sat(v) * times); v > 0 {
						for n := range share[i] {
							share[i][n] *= 1 - v
						}
						share[i][number] += v
					}
				}
			}
		}
	}
	generate(false)
	for i := range m.placed {
		s := &m.placed[i]
		for _, t := range s.block.grounds {
			m.under(s.at, t.at.Len()+t.reach*math.Sqrt2, func(i int, p mgl32.Vec2) {
				if lie[i] == 0 {
					return
				}
				local := s.local(p).Sub(t.at)
				own, ok := t.paintAt(local)
				if !ok {
					return
				}
				// Guess: many blocks are painted right up to the border, so the game must fade
				// them out. Nature is round, what is built is square.
				from := max(local[0], -local[0], local[1], -local[1])
				soft := max(t.reach*0.2, 1.5)
				if s.built {
					soft = 0.5 // guess: they are cut to size, and meet the kerbs
				} else if !s.location {
					from = local.Len()
				}
				cover := smooth((t.reach - from) / soft)
				see := 1 - cover*(1-own[unit.PaintNone])
				to := &share[lie[i]-1]
				for n := range to {
					to[n] *= see
					if n != unit.PaintNone {
						to[n] += own[n] * cover
					}
				}
			})
		}
	}
	generate(true) // guess: paths lie over the blocks' ground too
	paint := make([]unit.TerrainPaint, len(share))
	for i := range share {
		a, b := 0, 1
		if share[i][1] > share[i][0] {
			a, b = 1, 0
		}
		for n := 2; n < numbers; n++ {
			if share[i][n] > share[i][a] {
				a, b = n, a
			} else if share[i][n] > share[i][b] {
				b = n
			}
		}
		paint[i] = unit.TerrainPaint{A: uint8(a), B: uint8(b), Share: uint8(255*share[i][b]/max(share[i][a]+share[i][b], 1e-6) + 0.5)}
		if share[i][b] == 0 {
			paint[i].B = paint[i].A
		}
	}
	return paint
}

// ramp is 0 at start and 1 at end; start may be the larger one.
func ramp(v, start, end float32) float32 {
	if start == end {
		if v >= start {
			return 1
		}
		return 0
	}
	return sat((v - start) / (end - start))
}
