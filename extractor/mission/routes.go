// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package mission

import (
	"container/heap"
	"math"

	"github.com/go-gl/mathgl/mgl32"
)

// Paths (guess: the files only say what lies along them). They join the places of interest and
// lead off the map, the easiest way over the ground.

const (
	pathStep  = 4   // metres between the points a path is made of
	pathWidth = 1.5 // metres from its middle to its edge
)

func (m *maker) findRoutes() {
	ground := append([]float32(nil), m.height...)
	m.levelTowns(ground)
	m.addBlocks(ground)
	side := (m.Size+2*margin)/pathStep + 1
	point := func(i int) mgl32.Vec2 {
		half := float32(m.Size)/2 + margin
		return mgl32.Vec2{float32(i%side)*pathStep - half, float32(i/side)*pathStep - half}
	}
	node := func(p mgl32.Vec2) int {
		half := float32(m.Size)/2 + margin
		x := min(max(int((p[0]+half)/pathStep+0.5), 0), side-1)
		y := min(max(int((p[1]+half)/pathStep+0.5), 0), side-1)
		return y*side + x
	}
	h := make([]float32, side*side)
	busy, effort := make([]bool, side*side), make([]float32, side*side)
	for i := range h {
		h[i] = ground[m.sample(point(i))]
		// Real paths are not straight even on flat ground.
		effort[i] = 1 + 5*smooth(3*m.noise.at(point(i).Add(m.centre), 260, 2)-1)
		for _, s := range m.placed {
			if s.location && s.at.Sub(point(i)).Len() < s.block.radius {
				busy[i] = true
			}
		}
		if m.nearTown(point(i), 6) {
			effort[i] = 1000 // through its gates only
		}
	}

	// Two ways off the map, on opposite sides, and one to each place from the path nearest to it.
	turn := m.rng.Float64() * 2 * math.Pi
	out := mgl32.Vec2{float32(math.Cos(turn)), float32(math.Sin(turn))}.Mul(float32(m.Size)/2 + margin)
	used := map[int]bool{}
	join := func(from, to int) {
		path := easiest(side, h, effort, busy, used, from, to)
		var line []mgl32.Vec2
		for _, i := range path {
			used[i] = true
			line = append(line, point(i))
		}
		m.routes = append(m.routes, rounded(line))
	}
	join(node(out), node(out.Mul(-1)))
	type end struct { // a place, or the gate of a town
		at     mgl32.Vec2
		radius float32
	}
	var ends []end
	for _, s := range m.placed {
		if s.location && !m.nearTown(s.at, 0) {
			ends = append(ends, end{s.at, s.block.radius})
		}
	}
	for _, w := range m.towns {
		for _, d := range w.doors {
			ends = append(ends, end{d, 0})
		}
	}
	for _, s := range ends {
		best, near := -1, float32(math.Inf(1))
		for i := range used {
			if d := point(i).Sub(s.at).Len(); d < near || d == near && i < best {
				best, near = i, d
			}
		}
		if best < 0 {
			continue
		}
		edge := s.at.Add(point(best).Sub(s.at).Normalize().Mul(s.radius * 0.8))
		join(best, node(edge))
	}

	onPath := make([]bool, m.n*m.n)
	for _, line := range m.routes {
		for i := 1; i < len(line); i++ {
			step := line[i].Sub(line[i-1])
			for t := float32(0); t < 1; t += 0.25 / max(step.Len(), 0.25) {
				onPath[m.sample(line[i-1].Add(step.Mul(t)))] = true
			}
		}
	}
	m.routeDist = distances(m.n, func(i int) bool { return onPath[i] })
	for i := range m.routeDist {
		m.routeDist[i] = max(m.routeDist[i]/perMetre-pathWidth, 0)
	}
}

// rounded takes the corners out of a line.
func rounded(line []mgl32.Vec2) []mgl32.Vec2 {
	for range 6 {
		out := append([]mgl32.Vec2(nil), line...)
		for i := 1; i < len(line)-1; i++ {
			out[i] = line[i-1].Add(line[i].Mul(2)).Add(line[i+1]).Mul(0.25)
		}
		line = out
	}
	return line
}

type open struct {
	at   int
	cost float32
}
type opens []open

func (o opens) Len() int { return len(o) }
func (o opens) Less(i, j int) bool {
	return o[i].cost < o[j].cost || o[i].cost == o[j].cost && o[i].at < o[j].at
}
func (o opens) Swap(i, j int) { o[i], o[j] = o[j], o[i] }
func (o *opens) Push(v any)   { *o = append(*o, v.(open)) }
func (o *opens) Pop() any {
	last := (*o)[len(*o)-1]
	*o = (*o)[:len(*o)-1]
	return last
}

// easiest is the way between two nodes that climbs least; it follows ways there are already.
func easiest(side int, h, effort []float32, busy []bool, used map[int]bool, from, to int) []int {
	cost, back := make([]float32, len(h)), make([]int, len(h))
	for i := range cost {
		cost[i] = float32(math.Inf(1))
	}
	cost[from], back[from] = 0, from
	todo := &opens{{from, 0}}
	for todo.Len() > 0 {
		o := heap.Pop(todo).(open)
		if o.at == to {
			break
		}
		if o.cost > cost[o.at] {
			continue
		}
		for dy := -1; dy <= 1; dy++ {
			for dx := -1; dx <= 1; dx++ {
				x, y := o.at%side+dx, o.at/side+dy
				if dx == 0 && dy == 0 || x < 0 || y < 0 || x >= side || y >= side {
					continue
				}
				i := y*side + x
				long := pathStep * sqrt(float32(dx*dx+dy*dy))
				climb := (h[i] - h[o.at]) / long
				c := long * (effort[i] + 40*climb*climb)
				if busy[i] {
					c += 12 * long
				}
				if used[i] {
					c *= 0.4
				}
				if c += o.cost; c < cost[i] {
					cost[i], back[i] = c, o.at
					heap.Push(todo, open{i, c})
				}
			}
		}
	}
	if math.IsInf(float64(cost[to]), 1) {
		return nil // only with broken heights
	}
	var path []int
	for i := to; ; i = back[i] {
		path = append(path, i)
		if i == from {
			return path
		}
	}
}
