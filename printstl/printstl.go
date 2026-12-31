// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

// Package printstl turns glTF models into .stl files that can go straight to a 3D printer
// (fork, FORK.md 286). It knows nothing about the game, so other programs can use it too.
//
// An .stl file holds flat triangles and nothing else. What makes a game model look finely made
// (smooth shading, the normal map) is only drawn on top and gets lost. And a game model is a pile of
// open, overlapping, paper-thin shells without a size that means anything to a printer. So:
//
//  1. solid.go fills the model into a fine grid. The winding number says what is inside, also for
//     shells with holes (Jacobson et al. 2013, Barill et al. 2018). Walls too thin to print grow.
//  2. skin.go lays one closed skin around the grid and pulls it onto the model's own surface.
//  3. relief.go moves the skin so that it leans the way the drawn normals say, which brings back
//     the round shapes and the relief (Nehab et al. 2005).
package printstl

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"runtime"
	"sync"
	"sync/atomic"

	"github.com/qmuntal/gltf"
)

// Options say what comes out. The zero value is what most people want.
type Options struct {
	Size   float64 // longest side in mm; 0 = 150
	Real   bool    // life size instead of Size
	Points int     // about how many points the skin may have; 0 = 1,250,000 (an .stl of 125 MB)
	Relief float64 // how strong the drawn relief comes out, 1 = as drawn; 0 = 1, below 0 = none
	Wall   float64 // thinnest wall in mm; 0 = 0.8, below 0 = leave thin walls out

	// Status is told what is going on, if set.
	Status func(string)
}

const (
	defaultSize   = 150
	defaultWall   = .8
	defaultPoints = 1_250_000
	mostPoints    = 20_000_000
	firstGrid     = 200     // steps along the longest side in the first, rough go
	mostGrid      = 1500    // and in the second
	finest        = .05     // mm; no printer shows less
	mostBits      = 3 << 30 // the grid's points; eight fit into a byte, and two grids are needed
)

// Report says what was made.
type Report struct {
	Triangles int        `json:"triangles"`
	Size      [3]float64 `json:"size_mm"` // width, depth, height
	Scale     float64    `json:"scale"`   // 1 : Scale
	Parts     int        `json:"parts"`   // that do not touch
	Notes     []string   `json:"notes,omitempty"`
}

// ErrEmpty means there is nothing with a surface in the model.
var ErrEmpty = errors.New("there is no surface in this model to print")

// Write writes the document's scene as one closed .stl.
func Write(w io.Writer, doc *gltf.Document, o Options) (Report, error) {
	s, r, err := build(doc, o)
	if err != nil {
		return r, err
	}
	return r, s.write(w)
}

// SaveFile is Write into a file. A file that could not be finished is removed.
func SaveFile(name string, doc *gltf.Document, o Options) (Report, error) {
	s, r, err := build(doc, o)
	if err != nil {
		return r, err
	}
	f, err := os.Create(name)
	if err != nil {
		return r, err
	}
	err = s.write(f)
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		os.Remove(name)
	}
	return r, err
}

func build(doc *gltf.Document, o Options) (*skin, Report, error) {
	var r Report
	if o.Size <= 0 {
		o.Size = defaultSize
	}
	if o.Points <= 0 {
		o.Points = defaultPoints
	}
	o.Points = min(max(o.Points, 1000), mostPoints)
	if o.Relief == 0 {
		o.Relief = 1
	}
	o.Relief = min(max(o.Relief, 0), 5)
	if o.Wall == 0 {
		o.Wall = defaultWall
	}
	say := o.Status
	if say == nil {
		say = func(string) {}
	}

	say("Reading the model")
	m, err := gather(doc, &r)
	if err != nil {
		return nil, r, err
	}
	long := 0.
	for k := range 3 {
		long = max(long, m.hi[k]-m.lo[k])
	}
	if long <= 0 {
		return nil, r, ErrEmpty
	}
	mm := o.Size / long // file units (mm) per metre
	if o.Real {
		mm = 1000
	}
	t := newTree(m)
	say("Making it solid")
	t.thicken(o.Wall / mm)
	least := .5 / (mm * mm * mm) // half a cubic millimetre
	s := wrap(fill(t, long/firstGrid))
	if s.dropCrumbs(least); len(s.pos) == 0 {
		return nil, r, ErrEmpty
	}
	// now it is known how much surface there is, so the points can be spent well
	step := long / firstGrid * math.Sqrt(float64(len(s.pos))/float64(o.Points))
	step = max(step, long/mostGrid, min(finest/mm, long/firstGrid))
	room := 1.
	for k := range 3 {
		room *= m.hi[k] - m.lo[k] + 2*t.grown + 10*step
	}
	step = max(step, math.Cbrt(room/mostBits))
	s = wrap(fill(t, step))
	s.dropCrumbs(least)
	say("Laying the skin")
	s.settle(t)
	say("Adding the detail")
	s.relief(m, o.Relief, long)
	r.Parts = s.parts
	r.Triangles = 2 * len(s.quads)
	if !o.Real { // rounding moved the ends a little
		long = 0
		lo, hi := s.box()
		for k := range 3 {
			long = max(long, hi[k]-lo[k])
		}
		mm = o.Size / long
	}
	r.Scale = 1000 / mm
	s.place(mm, &r)
	return s, r, nil
}

// place turns the model upright for printers (Z up), stands it on 0 and scales it to mm.
func (s *skin) place(mm float64, r *Report) {
	for i, p := range s.pos {
		s.pos[i] = vec{p[0] * mm, -p[2] * mm, p[1] * mm}
	}
	lo, hi := s.box()
	move := vec{-(lo[0] + hi[0]) / 2, -(lo[1] + hi[1]) / 2, -lo[2]}
	for i := range s.pos {
		s.pos[i] = s.pos[i].add(move)
	}
	r.Size = hi.sub(lo)
}

func (s *skin) box() (lo, hi vec) {
	lo, hi = vec{math.Inf(1), math.Inf(1), math.Inf(1)}, vec{math.Inf(-1), math.Inf(-1), math.Inf(-1)}
	for _, p := range s.pos {
		for k := range 3 {
			lo[k], hi[k] = min(lo[k], p[k]), max(hi[k], p[k])
		}
	}
	return
}

func (s *skin) write(w io.Writer) error {
	b := bufio.NewWriterSize(w, 1<<20)
	head := make([]byte, 84)
	copy(head, "Norftech print file, millimetres, Z up") // must not start with "solid"
	binary.LittleEndian.PutUint32(head[80:], uint32(2*len(s.quads)))
	b.Write(head)
	var rec [50]byte
	put := func(p, q, r vec) {
		n := q.sub(p).cross(r.sub(p)).unit()
		for i, v := range [4]vec{n, p, q, r} {
			for k := range 3 {
				binary.LittleEndian.PutUint32(rec[12*i+4*k:], math.Float32bits(float32(v[k])))
			}
		}
		b.Write(rec[:])
	}
	for _, q := range s.quads {
		p := [4]vec{s.pos[q[0]], s.pos[q[1]], s.pos[q[2]], s.pos[q[3]]}
		if s.splitOdd(q, p) {
			put(p[1], p[2], p[3])
			put(p[1], p[3], p[0])
		} else {
			put(p[0], p[1], p[2])
			put(p[0], p[2], p[3])
		}
	}
	return b.Flush()
}

// splitOdd picks the diagonal whose two triangles lie flatter against each other.
func (s *skin) splitOdd(q [4]int32, p [4]vec) bool {
	bend := func(a, b, c, d vec) float64 { // along a-c
		return a.sub(b).cross(c.sub(b)).unit().dot(c.sub(d).cross(a.sub(d)).unit())
	}
	return bend(p[1], p[2], p[3], p[0]) > bend(p[0], p[1], p[2], p[3])
}

// each calls f for 0 to n-1 on all processors, in lumps.
func each(n, lump int, f func(from, to int)) {
	var next atomic.Int64
	var wg sync.WaitGroup
	var broken atomic.Value
	for range min(runtime.GOMAXPROCS(0), (n+lump-1)/lump) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { // pass it on to the caller, who may want to catch it
				if x := recover(); x != nil {
					broken.CompareAndSwap(nil, fmt.Sprint(x))
				}
			}()
			for {
				a := int(next.Add(int64(lump))) - lump
				if a >= n {
					return
				}
				f(a, min(a+lump, n))
			}
		}()
	}
	wg.Wait()
	if x := broken.Load(); x != nil {
		panic(x)
	}
}

type vec [3]float64

func (a vec) add(b vec) vec           { return vec{a[0] + b[0], a[1] + b[1], a[2] + b[2]} }
func (a vec) sub(b vec) vec           { return vec{a[0] - b[0], a[1] - b[1], a[2] - b[2]} }
func (a vec) mul(f float64) vec       { return vec{a[0] * f, a[1] * f, a[2] * f} }
func (a vec) to(b vec, f float64) vec { return a.add(b.mul(f)) }
func (a vec) dot(b vec) float64       { return a[0]*b[0] + a[1]*b[1] + a[2]*b[2] }
func (a vec) len() float64            { return math.Sqrt(a.dot(a)) }
func (a vec) cross(b vec) vec {
	return vec{a[1]*b[2] - a[2]*b[1], a[2]*b[0] - a[0]*b[2], a[0]*b[1] - a[1]*b[0]}
}
func (a vec) unit() vec {
	if l := a.len(); l > 1e-300 {
		return a.mul(1 / l)
	}
	return vec{}
}
