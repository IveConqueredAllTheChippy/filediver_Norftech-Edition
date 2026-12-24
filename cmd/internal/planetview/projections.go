// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package planetview

import (
	"math"

	"github.com/gracefulearth/flatsphere"
)

// A flat map is drawn as a mesh: points of a globe laid out on the plane, each carrying its
// direction on that globe. The globe is turned (to centre the map on any place) by a matrix
// in the shader, so the mesh only depends on the projection. The standard projections come
// from the flatsphere library (MIT); the orange peel wedges and the Euler spiral are here.

// Projection is a way of laying the sphere flat.
type Projection struct {
	Name string
	Tip  string

	lib interface {
		Project(lat, lon float64) (x, y float64)
	} // nil: Wedges or Spiral
	polar  bool    // the library centres it on the north pole
	latMin float64 // degrees shown, for the ones that run off to infinity
	latMax float64

	Wedges bool // interrupted sinusoidal: number of wedges is a parameter
	Spiral bool // one thin spiral strip: number of turns is a parameter
}

// Projections in menu order: the five asked for first.
var Projections = []Projection{
	{Name: "Euler spiral", Spiral: true,
		Tip: "The sphere is cut along one thin spiral from pole to pole and the strip is laid flat.\nThe thinner the strip, the less anything is stretched; the peel nears an Euler spiral.\n(Bartholdi and Henriques, \"Orange Peels and Fresnel Integrals\")"},
	{Name: "Orange wedges", Wedges: true,
		Tip: "Interrupted sinusoidal: the peel in wedges, as printed for gluing onto a globe.\nTrue areas, and true shapes near the middle of each wedge."},
	{Name: "Mercator (seafaring)", lib: flatsphere.NewMercator(), latMin: -85, latMax: 85,
		Tip: "Keeps every compass bearing a straight line and every small shape true.\nAreas grow without end towards the poles; cut at 85 degrees."},
	{Name: "Light in a cylinder (central)", lib: flatsphere.NewCentral(), latMin: -72, latMax: 72,
		Tip: "A lamp in the middle of the globe throws it onto a cylinder around it.\nCut at 72 degrees: the poles would be endlessly far away."},
	{Name: "Circle around a place (azimuthal equidistant)", lib: flatsphere.NewPolar(), polar: true, latMin: -90, latMax: 90,
		Tip: "The embassy map: distance and direction from the centre are true.\nThe place opposite the centre becomes the whole outer ring."},
	{Name: "Plain grid (equirectangular)", lib: flatsphere.NewPlateCarree(), latMin: -90, latMax: 90,
		Tip: "Longitude across, latitude up. The usual picture for wrapping around a sphere in 3D programs."},
	{Name: "Equal area cylinder (Gall-Peters)", lib: flatsphere.NewGallOrthographic(), latMin: -90, latMax: 90, Tip: "True areas, stretched shapes."},
	{Name: "Miller", lib: flatsphere.NewMiller(), latMin: -90, latMax: 90, Tip: "A milder Mercator that can show the poles."},
	{Name: "Sinusoidal", lib: flatsphere.NewSinusoidal(), latMin: -90, latMax: 90, Tip: "True areas in one piece: a single wedge."},
	{Name: "Mollweide", lib: mollweide{}, latMin: -90, latMax: 90, Tip: "True areas in an ellipse."},
	{Name: "Equal Earth", lib: flatsphere.NewEqualEarth(), latMin: -90, latMax: 90, Tip: "True areas with gentle shapes."},
	{Name: "Equal area circle (Lambert)", lib: flatsphere.NewLambertAzimuthal(), polar: true, latMin: -90, latMax: 90, Tip: "The circle map with true areas instead of true distances."},
	{Name: "Stereographic", lib: flatsphere.NewStereographic(), polar: true, latMin: -30, latMax: 90, Tip: "True small shapes; circles stay circles. Shows 120 degrees around the centre."},
	{Name: "Gnomonic", lib: flatsphere.NewGnomonic(), polar: true, latMin: 25, latMax: 90, Tip: "Every shortest path is a straight line. Shows 65 degrees around the centre."},
}

// mollweide replaces the library's (v0.2.1), whose solver starts too far off and lands on
// wrong latitudes. Its Robinson is left out as well: it mixes up degrees and radians.
type mollweide struct{}

func (mollweide) Project(lat, lon float64) (x, y float64) {
	t := lat
	for range 60 { // Newton for 2t + sin 2t = pi sin(lat); slow only right at the poles
		d := 2 + 2*math.Cos(2*t)
		if d < 1e-12 {
			break
		}
		t = max(-math.Pi/2, min(math.Pi/2, t-(2*t+math.Sin(2*t)-math.Pi*math.Sin(lat))/d))
	}
	return 2 * math.Sqrt2 / math.Pi * lon * math.Cos(t), math.Sqrt2 * math.Sin(t)
}

// flatMesh is a projection laid out as triangles.
type flatMesh struct {
	vertices []float32 // x, y on the plane, then the direction on the unturned globe
	indices  []uint32
	min, max [2]float64
	// project gives a direction's place on the plane; ok is false outside the map.
	project func(p vec3) (x, y float64, ok bool)
}

const flatVertexFloats = 5

func dirOf(lat, lon float64) vec3 {
	return vec3{math.Cos(lat) * math.Cos(lon), math.Cos(lat) * math.Sin(lon), math.Sin(lat)}
}

func latLon(p vec3) (lat, lon float64) {
	return math.Asin(max(-1, min(1, p[2]))), math.Atan2(p[1], p[0])
}

func (m *flatMesh) add(x, y float64, p vec3) uint32 {
	m.vertices = append(m.vertices, float32(x), float32(y), float32(p[0]), float32(p[1]), float32(p[2]))
	if len(m.vertices) == flatVertexFloats {
		m.min, m.max = [2]float64{x, y}, [2]float64{x, y}
	}
	m.min = [2]float64{min(m.min[0], x), min(m.min[1], y)}
	m.max = [2]float64{max(m.max[0], x), max(m.max[1], y)}
	return uint32(len(m.vertices)/flatVertexFloats - 1)
}

// grid adds rows x cols quads; at gives the corner (r, c) of the grid.
func (m *flatMesh) grid(rows, cols int, at func(r, c int) (x, y float64, p vec3)) {
	first := uint32(0)
	for r := range rows + 1 {
		for c := range cols + 1 {
			i := m.add(at(r, c))
			if r == 0 && c == 0 {
				first = i
			}
		}
	}
	w := uint32(cols + 1)
	for r := range uint32(rows) {
		for c := range uint32(cols) {
			a := first + r*w + c
			m.indices = append(m.indices, a, a+1, a+w, a+1, a+w+1, a+w)
		}
	}
}

const (
	minWedges, maxWedges, defaultWedges = 4, 36, 12
	minTurns, maxTurns, defaultTurns    = 3, 40, 6
)

// build lays the projection out. parts is the number of wedges or spiral turns.
func (pr *Projection) build(parts int) *flatMesh {
	switch {
	case pr.Wedges:
		return buildWedges(max(minWedges, min(maxWedges, parts)))
	case pr.Spiral:
		return buildSpiral(max(minTurns, min(maxTurns, parts)))
	}
	m := &flatMesh{}
	const rows, cols = 180, 360
	lo, hi := pr.latMin*math.Pi/180, pr.latMax*math.Pi/180
	// The library divides by zero exactly at some poles and seams.
	const eps = 1e-9
	lo, hi = max(lo, -math.Pi/2+eps), min(hi, math.Pi/2-eps)
	m.grid(rows, cols, func(r, c int) (x, y float64, p vec3) {
		lat := lo + (hi-lo)*float64(r)/rows
		lon := (-math.Pi + eps) + (2*math.Pi-2*eps)*float64(c)/cols
		x, y = pr.lib.Project(lat, lon)
		return x, y, dirOf(lat, lon)
	})
	m.project = func(p vec3) (x, y float64, ok bool) {
		lat, lon := latLon(p)
		if lat < lo-1e-6 || lat > hi+1e-6 {
			return 0, 0, false
		}
		x, y = pr.lib.Project(max(lo, min(hi, lat)), lon)
		return x, y, true
	}
	return m
}

func buildWedges(n int) *flatMesh {
	m := &flatMesh{}
	width := 2 * math.Pi / float64(n)
	const rows = 180
	cols := max(4, 96/n)
	for g := range n {
		mid := -math.Pi + (float64(g)+0.5)*width
		m.grid(rows, cols, func(r, c int) (x, y float64, p vec3) {
			lat := -math.Pi/2 + math.Pi*float64(r)/rows
			d := (float64(c)/float64(cols) - 0.5) * width
			return mid + d*math.Cos(lat), lat, dirOf(lat, mid+d)
		})
	}
	m.project = func(p vec3) (x, y float64, ok bool) {
		lat, lon := latLon(p)
		g := max(0, min(n-1, int((lon+math.Pi)/width)))
		mid := -math.Pi + (float64(g)+0.5)*width
		return mid + (lon-mid)*math.Cos(lat), lat, true
	}
	return m
}

// spiralPoint is a point of the cutting curve's middle line: its place on the globe, the
// direction it runs in and the direction across it (on the globe and on the plane).
type spiralPoint struct {
	lat, lon       float64
	pos, run, side vec3
	x, y           float64
	runX, runY     float64
}

// buildSpiral peels the globe along lon = 2*turns*lat, a spiral that climbs the same angle
// each turn. The strip's middle line keeps its length and its (geodesic) curvature when it
// is laid flat, which is what a thin strip of peel does by itself. That curvature runs from
// very tight at one pole through straight at the equator to very tight the other way, so
// the strip becomes an S with a coil at each end; its middle part tends to an Euler spiral
// as the strip gets thinner.
func buildSpiral(turns int) *flatMesh {
	k := 2 * float64(turns)                // longitude per latitude
	half := math.Pi / (2 * float64(turns)) // half the strip's height in latitude
	steps := turns * 192

	at := func(lat float64) (s spiralPoint, speed, bend float64) {
		s.lat, s.lon = lat, k*lat
		sl, cl := math.Sincos(lat)
		so, co := math.Sincos(s.lon)
		north, east := vec3{-sl * co, -sl * so, cl}, vec3{-so, co, 0}
		s.pos = vec3{cl * co, cl * so, sl}
		speed = math.Sqrt(1 + k*k*cl*cl)
		cosA, sinA := 1/speed, k*cl/speed // of the angle from north to the path, towards east
		for i := range 3 {
			s.run[i] = cosA*north[i] + sinA*east[i]
			s.side[i] = sinA*north[i] - cosA*east[i] // left of the path, seen from outside
		}
		// How fast the path turns left, per unit of latitude: from its own turning against
		// north, and from north turning as the longitude runs.
		// d(angle from north)/dlat with tan(angle) = k*cos(lat).
		dA := -k * sl / (speed * speed)
		bend = -dA + k*sl // left turn: minus the turn towards east, plus the meridians' own turn
		return
	}

	pts := make([]spiralPoint, steps+1)
	mid := steps / 2
	step := math.Pi / float64(steps)
	heading := func(a, b float64) float64 { // Simpson over one step
		_, _, b0 := at(a)
		_, _, b1 := at((a + b) / 2)
		_, _, b2 := at(b)
		return (b - a) * (b0 + 4*b1 + b2) / 6
	}
	walk := func(dir int) {
		var x, y, th float64
		for i := mid; ; i += dir {
			lat := float64(i-mid) * step
			s, speed, _ := at(lat)
			s.x, s.y = x, y
			s.runY, s.runX = math.Sincos(th)
			pts[i] = s
			if i+dir < 0 || i+dir > steps {
				return
			}
			next := lat + float64(dir)*step
			thMid, thNext := th+heading(lat, (lat+next)/2), th+heading(lat, next)
			_, sMid, _ := at((lat + next) / 2)
			_, sNext, _ := at(next)
			h := next - lat
			s0, c0 := math.Sincos(th)
			s1, c1 := math.Sincos(thMid)
			s2, c2 := math.Sincos(thNext)
			x += h * (speed*c0 + 4*sMid*c1 + sNext*c2) / 6
			y += h * (speed*s0 + 4*sMid*s1 + sNext*s2) / 6
			th = thNext
		}
	}
	walk(1)
	walk(-1)

	// flat puts a direction near a middle line point on the plane: same distance and same
	// bearing from that point as on the globe.
	flat := func(s *spiralPoint, p vec3) (x, y float64) {
		a, b := dot(p, s.run), dot(p, s.side)
		h := math.Hypot(a, b)
		if h > 1e-12 {
			f := math.Atan2(h, dot(p, s.pos)) / h
			a, b = a*f, b*f
		}
		return s.x + a*s.runX - b*s.runY, s.y + a*s.runY + b*s.runX
	}
	m := &flatMesh{}
	const across = 12 // fine enough to find the place under the mouse
	m.grid(steps, across, func(r, c int) (x, y float64, p vec3) {
		s := &pts[r]
		lat := s.lat + half*(2*float64(c)/across-1)
		p = dirOf(max(-math.Pi/2, min(math.Pi/2, lat)), s.lon)
		x, y = flat(s, p)
		return x, y, p
	})
	m.project = func(p vec3) (x, y float64, ok bool) {
		lat, lon := latLon(p)
		turn := math.Round((k*lat - lon) / (2 * math.Pi))
		on := max(-math.Pi/2, min(math.Pi/2, (lon+2*math.Pi*turn)/k))
		s := &pts[max(0, min(steps, mid+int(math.Round(on/step))))]
		x, y = flat(s, p)
		return x, y, true
	}
	return m
}

// nearest finds the direction (on the unturned globe) shown at a place of the plane.
func (m *flatMesh) nearest(x, y, maxDist float64) (p vec3, ok bool) {
	best := maxDist * maxDist
	for i := 0; i < len(m.vertices); i += flatVertexFloats {
		dx, dy := float64(m.vertices[i])-x, float64(m.vertices[i+1])-y
		if d := dx*dx + dy*dy; d < best {
			best, ok = d, true
			p = vec3{float64(m.vertices[i+2]), float64(m.vertices[i+3]), float64(m.vertices[i+4])}
		}
	}
	return p, ok
}

// turn gives the matrix (columns) that turns the projection's own globe so that the place
// at lat, lon becomes the centre of the map, north up.
func (pr *Projection) turn(lat, lon float64) [3]vec3 {
	c := dirOf(lat, lon)
	east := vec3{-math.Sin(lon), math.Cos(lon), 0}
	north := cross(c, east)
	if pr.polar {
		return [3]vec3{{-north[0], -north[1], -north[2]}, east, c}
	}
	return [3]vec3{c, east, north}
}
