// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package mission

import (
	"math"
	"math/rand/v2"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/go-gl/mathgl/mgl32"
	datalib "github.com/xypwn/filediver/datalibrary"
	"github.com/xypwn/filediver/datalibrary/enum"
	"github.com/xypwn/filediver/extractor/planet_look"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/level"
)

// Colonies (fork, FORK.md 286): the walled towns of Super Earth's settlers. A colony map is a
// countryside map with towns in it. A town has no plan: it grows round a place of interest on
// a grid of square tiles, and its zone's groups of blocks, walls first, are fitted to the tiles.
//
// Known, from the game's files: the zones of a town (one more each after bugs or Automatons were
// there), their blocks in this order with their chances, the 32 m grid, that a wall block goes by
// how many sides of it lie outside the town, how each block sits on its tiles, and that the ground
// is flat. The three steps that shape a town follow the game's too. The rest is marked "guess".

const (
	townTile      = 32 // metres
	townSkirt     = 40 // guess: metres over which the land outside comes down to the town
	townPaint     = 4  // guess: metres over which the town's ground turns into the land's
	townGap       = 3  // guess: tiles between two towns
	townPlaceMost = 6  // guess: tiles; the few larger places are for maps of their own

	subRegionTown = enum.SubRegionType_Value_24_Len_20
)

// The sides of a tile, counter-clockwise, so that a quarter turn is one more.
const (
	south = iota
	east
	north
	west
)

type tile [2]int

var beside = [4]tile{{0, -1}, {1, 0}, {0, 1}, {-1, 0}}

func (t tile) add(o tile) tile { return tile{t[0] + o[0], t[1] + o[1]} }

// turned is a tile after a number of quarter turns round the tile at 0, 0.
func (t tile) turned(quarters int) tile {
	for range quarters & 3 {
		t = tile{-t[1], t[0]}
	}
	return t
}

// town is one walled town on the grid of the map.
type town struct {
	n     int    // tiles of the map each way
	free  []bool // tiles it may use
	in    []bool // its tiles
	place []bool // those of its place of interest
	owner []int  // the block on each tile, counted from 1; 0: none yet
	gates map[int]bool
	doors []mgl32.Vec2 // just outside of its gates
	base  float32      // height of its ground
}

func newTown(n int) *town {
	return &town{n: n, free: make([]bool, n*n), in: make([]bool, n*n), place: make([]bool, n*n), owner: make([]int, n*n), gates: map[int]bool{}}
}

func (w *town) has(set []bool, t tile) bool {
	return t[0] >= 0 && t[1] >= 0 && t[0] < w.n && t[1] < w.n && set[t[1]*w.n+t[0]]
}

func (w *town) each(do func(i int, t tile)) {
	for i := range w.n * w.n {
		do(i, tile{i % w.n, i / w.n})
	}
}

// middle is the middle of a tile on the map.
func (w *town) middle(t tile) mgl32.Vec2 {
	return mgl32.Vec2{float32(2*t[0] - w.n + 1), float32(2*t[1] - w.n + 1)}.Mul(townTile / 2)
}

// step gives every tile that is not part of the place a new state, all from the state before.
func (w *town) step(next func(t tile, in bool) bool) {
	out := slices.Clone(w.in)
	w.each(func(i int, t tile) {
		if !w.place[i] && w.free[i] {
			out[i] = next(t, w.in[i])
		}
	})
	w.in = out
}

func (w *town) around(t tile) (n int) {
	for dy := -1; dy <= 1; dy++ {
		for dx := -1; dx <= 1; dx++ {
			if (dx != 0 || dy != 0) && w.has(w.in, t.add(tile{dx, dy})) {
				n++
			}
		}
	}
	return n
}

// grow shapes the town from its first tiles, in the game's three steps.
func (w *town) grow(rng *rand.Rand) {
	w.step(func(t tile, in bool) bool { // fill holes
		if n := w.around(t); in {
			return n >= 2
		} else {
			return n >= 4
		}
	})
	before := slices.Clone(w.in) // corridors: thin strips turn wider or break
	w.each(func(i int, t tile) {
		if !before[i] || w.place[i] || !w.free[i] {
			return
		}
		var next []int
		for s, b := range beside {
			if w.has(before, t.add(b)) {
				next = append(next, s)
			}
		}
		if len(next) != 2 || rng.Float32() >= 0.5 {
			return
		}
		if next[1]-next[0] == 2 {
			w.in[i] = false
		} else if c := t.add(beside[next[0]]).add(beside[next[1]]); w.has(w.free, c) {
			w.in[c[1]*w.n+c[0]] = true
		}
	})
	w.step(func(t tile, in bool) bool { // even out
		n := w.around(t)
		if in && n < 2 || !in && n >= 3 {
			return in != (rng.Float32() < 0.5)
		}
		return in
	})
}

// square makes the outline one that the wall blocks can go round: they need two tiles between
// two walls. (The game has a step for this as well, but how it goes is not known: a guess.)
func (w *town) square() {
	for range 50 {
		w.open()
		changed := false
		w.each(func(i int, t tile) {
			if !w.in[i] || changed {
				return
			}
			sides, corners := w.outside(t)
			if len(corners) == 0 || len(corners) == 1 && len(sides) == 0 {
				return
			}
			changed = true
			for _, c := range corners {
				if w.has(w.free, c) {
					w.in[c[1]*w.n+c[0]] = true
					return
				}
			}
			w.in[i] = false
		})
		if !changed {
			break
		}
	}
	// Only what hangs together with the place is this town.
	keep := slices.Clone(w.place)
	for more := true; more; {
		more = false
		w.each(func(i int, t tile) {
			if keep[i] || !w.in[i] {
				return
			}
			for _, b := range beside {
				if w.has(keep, t.add(b)) {
					keep[i], more = true, true
				}
			}
		})
	}
	w.in = keep
}

// open takes away what is only one tile wide: all that is not part of a square of four.
func (w *town) open() {
	keep := make([]bool, len(w.in))
	w.each(func(i int, t tile) {
		square := [4]tile{t, t.add(tile{1, 0}), t.add(tile{0, 1}), t.add(tile{1, 1})}
		for _, s := range square {
			if !w.has(w.in, s) {
				return
			}
		}
		for _, s := range square {
			keep[s[1]*w.n+s[0]] = true
		}
	})
	w.in = keep
}

// outside are the sides of a tile that lie outside the town, and the tiles outside that touch
// it with a corner only.
func (w *town) outside(t tile) (sides []int, corners []tile) {
	for s, b := range beside {
		next := beside[(s+1)&3]
		if !w.has(w.in, t.add(b)) {
			sides = append(sides, s)
		} else if c := t.add(b).add(next); w.has(w.in, t.add(next)) && !w.has(w.in, c) {
			corners = append(corners, c)
		}
	}
	return sides, corners
}

// piece is how a block lies on the tiles, the one its origin is in the middle of at 0, 0.
type piece struct {
	tiles  []tile
	walls  [][4]bool // which sides of each tile are outside the town
	corner bool      // the inner corner: only the tile to the south east is outside
	gate   bool
}

var tilesInName = regexp.MustCompile(`_(\d+)x(\d+)m(_|$)`)

// Flags of the groups a wall block is in: what part of the town's edge it is for.
const (
	wallStraight = 4
	wallInner    = 8
	wallOuter    = 16
	wallEnd      = 32
)

// pieceOf finds out how a block of a town lies: from its name ("..._wall_64x32m_01"), its
// group's flags, and where it leaves a tile of its rectangle empty. Read from the blocks.
func pieceOf(name string, flags uint32, b *block) (p piece, ok bool) {
	found := tilesInName.FindStringSubmatch(name)
	if found == nil {
		return p, false
	}
	wide, _ := strconv.Atoi(found[1])
	deep, _ := strconv.Atoi(found[2])
	wide, deep = wide/townTile, deep/townTile
	if wide < 1 || deep < 1 || wide > 4 || deep > 4 {
		return p, false
	}
	from := tile{}
	switch {
	case flags&wallStraight != 0:
		from[0] = 1 - wide
	case flags&(wallInner|wallOuter|wallEnd) == 0:
		if wide == 2 { // these houses stand end on
			wide, deep = deep, wide
		}
		from[0] = -(wide - 1) / 2
	}
	used := map[tile]bool{}
	if b != nil {
		for i := range b.level.Units {
			at := b.level.Units[i].PositionVec.Vec2().Mul(1. / townTile)
			x, y := math.Round(float64(at[0])), math.Round(float64(at[1]))
			if math.Abs(float64(at[0])-x) < 0.36 && math.Abs(float64(at[1])-y) < 0.36 { // not on the border
				used[tile{int(x), int(y)}] = true
			}
		}
	}
	for y := range deep {
		for x := range wide {
			t := from.add(tile{x, y})
			if len(used) > 1 && !used[t] && t != (tile{}) {
				continue
			}
			var out [4]bool
			if flags&(wallStraight|wallOuter|wallEnd) != 0 {
				out[south] = y == 0
			}
			if flags&(wallOuter|wallEnd) != 0 {
				out[west] = x == 0
			}
			if flags&wallEnd != 0 {
				out[north] = y == deep-1
			}
			p.tiles, p.walls = append(p.tiles, t), append(p.walls, out)
		}
	}
	p.corner = flags&wallInner != 0
	p.gate = strings.Contains(name, "_gate_")
	return p, true
}

// fits says whether a piece can go on a tile, turned.
func (w *town) fits(p *piece, at tile, quarters int) bool {
	for i, t := range p.tiles {
		t = at.add(t.turned(quarters))
		if !w.has(w.in, t) || w.place[t[1]*w.n+t[0]] || w.owner[t[1]*w.n+t[0]] != 0 {
			return false
		}
		for s := range beside {
			if side := (s + quarters) & 3; p.walls[i][s] == w.has(w.in, t.add(beside[side])) {
				return false
			}
		}
	}
	return !p.corner || !w.has(w.in, at.add(tile{1, -1}.turned(quarters)))
}

func (w *town) take(p *piece, at tile, quarters, number int) {
	for _, t := range p.tiles {
		t = at.add(t.turned(quarters))
		w.owner[t[1]*w.n+t[0]] = number
	}
	if p.gate {
		w.gates[number] = true
		w.doors = append(w.doors, w.middle(at).Add(quarterTurn(mgl32.Vec2{-townTile / 2, -townTile}, quarters)))
	}
}

func quarterTurn(v mgl32.Vec2, quarters int) mgl32.Vec2 {
	for range quarters & 3 {
		v = mgl32.Vec2{-v[1], v[0]}
	}
	return v
}

// road says whether there is a road between a tile and the one beside it: roads run where two
// blocks meet, as the kerbs in the blocks show, and out through the middle of a gate.
func (w *town) road(t tile, side int) bool {
	o := t.add(beside[side])
	if !w.has(w.in, t) || !w.has(w.in, o) {
		return false
	}
	i, j := t[1]*w.n+t[0], o[1]*w.n+o[0]
	if w.place[i] && w.place[j] {
		return false
	}
	return w.owner[i] != w.owner[j] || w.owner[i] == 0 || w.gates[w.owner[i]]
}

// roadsAt says which ways roads go from the south west corner of a tile: south, east, north, west.
func (w *town) roadsAt(t tile) [4]bool {
	sw := t.add(tile{-1, -1})
	return [4]bool{w.road(sw, east), w.road(t, south), w.road(t, west), w.road(sw, north)}
}

// crossings are the ways each marking of a crossing has, as it lies in its block.
var crossings = []struct {
	name string
	ways [4]bool
}{
	{"crossing_4", [4]bool{true, true, true, true}},
	{"crossing_3", [4]bool{true, true, true, false}},
	{"crossing_2_01", [4]bool{true, true, false, false}},
	{"crossing_2_02", [4]bool{true, false, true, false}},
}

// FindColonyPlaces lists the places of interest made for colonies in a game build, in a fixed
// order. Guess: those that say so in their name; which of them the game picks is not known.
func FindColonyPlaces(names map[stingray.Hash]string, exists func(stingray.FileID) bool) (found []stingray.Hash) {
	for h, name := range names {
		if strings.HasPrefix(name, "content/env_shared/stamps/locations/") && strings.Contains(path.Base(name), "colony") &&
			!strings.Contains(name, "/horde_mode/") && exists(stingray.NewFileID(h, typeLevel)) {
			found = append(found, h)
		}
	}
	slices.SortFunc(found, func(a, b stingray.Hash) int { return a.Cmp(b) })
	return found
}

// colonyPlaceFor says whether a colony's place of interest suits the enemy, by its name.
func colonyPlaceFor(name, enemy string) bool {
	for start, race := range map[string]string{"bug_": "bugs", "cy_": "cyborg", "il_": "illuminate"} {
		if strings.HasPrefix(path.Base(name), start) {
			return race == enemy
		}
	}
	return true
}

// setColony adds the zone of the towns to the regions of the map.
func (m *maker) setColony(catalog *planet_look.Catalog, s *datalib.GenerationRegionSettings) bool {
	for _, r := range s.SubregionSettings {
		if r.Type != subRegionTown {
			continue
		}
		for _, o := range s.SubregionSettingsOverrides { // a town after a fight
			if o.RegionType == r.Type && affiliated(o.RaceAffiliation, m.Enemy) && catalog.Zone(o.OverrideZoneId) != nil {
				r.Zone = o.OverrideZoneId
			}
		}
		if z := catalog.Zone(r.Zone); z != nil {
			r.Weight = 0 // it only goes where the towns are
			m.townRegion = len(m.regions)
			m.regions = append(m.regions, region{r, z})
			m.out.Zones = append(m.out.Zones, int(r.Zone))
			return true
		}
	}
	return false
}

// layTowns finds the room for the towns, with a place of interest in the middle of each.
func (m *maker) layTowns() {
	n := m.Size / townTile
	want := max(m.Size*m.Size/(300*300), 1) // guess
	var places []stingray.Hash
	if m.Places != 0 {
		for _, p := range m.ColonyPlaces {
			if name := m.nameOf(p); strings.Contains(name, "/satellites/") {
				// Farms and the like bring wild ground of their own. Guess: they lie outside.
				m.Locations = append(slices.Clone(m.Locations), p)
			} else if colonyPlaceFor(name, m.Enemy) {
				places = append(places, p)
			}
		}
		m.rng.Shuffle(len(places), func(i, j int) { places[i], places[j] = places[j], places[i] })
	}
	taken := make([]bool, n*n)
	extraction := false
	for ; want > 0; want-- {
		var b *block
		var from, to tile
		quarters := m.rng.IntN(4)
		for len(places) > 0 && b == nil {
			name := places[0]
			places = places[1:]
			leave := strings.Contains(m.nameOf(name), "/extraction/")
			if leave && extraction { // there is one on a map
				continue
			}
			if b = m.load(name, 0); b == nil {
				continue
			}
			from, to = m.tilesOf(b)
			if from, to = from.turned(quarters), to.turned(quarters); max(from[0]-to[0], to[0]-from[0], from[1]-to[1], to[1]-from[1]) >= min(n-2, townPlaceMost) {
				b = nil // too large
			}
			extraction = extraction || leave && b != nil
		}
		if b == nil {
			from, to = tile{}, tile{1 + m.rng.IntN(3), 1 + m.rng.IntN(3)}
		}
		from, to = tile{min(from[0], to[0]), min(from[1], to[1])}, tile{max(from[0], to[0]), max(from[1], to[1])}
		wide, deep := to[0]-from[0]+1, to[1]-from[1]+1
		w := newTown(n)
		w.each(func(i int, t tile) {
			w.free[i] = true
			for dy := -townGap; dy <= townGap; dy++ {
				for dx := -townGap; dx <= townGap; dx++ {
					if w.has(taken, t.add(tile{dx, dy})) {
						w.free[i] = false
					}
				}
			}
		})
		corner, ok := tile{}, false
		for range 200 {
			if n < max(wide, deep)+2 {
				break
			}
			corner = tile{1 + m.rng.IntN(n-wide-1), 1 + m.rng.IntN(n-deep-1)}
			ok = true
			for y := -1; y <= deep; y++ {
				for x := -1; x <= wide; x++ {
					ok = ok && w.has(w.free, corner.add(tile{x, y}))
				}
			}
			if ok {
				break
			}
		}
		if !ok {
			continue
		}
		// Guess: the first tiles are the place, all round it, and fewer farther out.
		w.each(func(i int, t tile) {
			d := max(corner[0]-t[0], t[0]-corner[0]-wide+1, corner[1]-t[1], t[1]-corner[1]-deep+1)
			chance := m.rng.Float32()
			w.place[i] = d <= 0
			w.in[i] = w.free[i] && (d <= 1 || d == 2 && chance < 0.6 || d == 3 && chance < 0.3)
		})
		w.grow(m.rng)
		w.square()
		if b != nil {
			at := w.middle(corner.add(tile{-from[0], -from[1]}))
			m.placed = append(m.placed, placement{block: b, at: at, turn: float64(quarters) * math.Pi / 2, flatten: 1, location: true})
			m.out.Places = append(m.out.Places, b.path)
		} else {
			clear(w.place)
		}
		for i, in := range w.in {
			taken[i] = taken[i] || in
		}
		m.towns = append(m.towns, w)
	}
	m.markTowns()
}

// tilesOf is the rectangle of tiles a place of interest takes, counted from the one its origin is
// in the middle of. Read from the places: they lie on the tiles like the houses do. A few things
// far from the rest do not count.
func (m *maker) tilesOf(b *block) (lo, hi tile) {
	count := map[tile]int{}
	most := tile{}
	for i := range b.level.Units {
		u := &b.level.Units[i]
		if b.has(b.level.UnitHashIndexRange, i) && !m.isGround(u.Hash) && !level.IsHelperUnit(m.nameOf(u.Hash), false) {
			t := tile{int(math.Round(float64(u.PositionVec[0] / townTile))), int(math.Round(float64(u.PositionVec[1] / townTile)))}
			if count[t]++; count[t] > count[most] || count[t] == count[most] && (t[1] < most[1] || t[1] == most[1] && t[0] < most[0]) {
				most = t
			}
		}
	}
	lo, hi = most, most
	const few = 3
	for todo := []tile{most}; len(todo) > 0; todo = todo[1:] {
		t := todo[0]
		lo, hi = tile{min(lo[0], t[0]), min(lo[1], t[1])}, tile{max(hi[0], t[0]), max(hi[1], t[1])}
		for dy := -1; dy <= 1; dy++ {
			for dx := -1; dx <= 1; dx++ {
				if o := t.add(tile{dx, dy}); count[o] >= few {
					delete(count, o)
					todo = append(todo, o)
				}
			}
		}
	}
	return lo, hi
}

// markTowns gives the ground of the towns to their zone.
func (m *maker) markTowns() {
	m.townDist, m.townOf = make([]float32, m.n*m.n), make([]uint8, m.n*m.n)
	for i := range m.townDist {
		m.townDist[i] = float32(math.Inf(1))
	}
	for k, w := range m.towns {
		w.each(func(i int, t tile) {
			if !w.in[i] {
				return
			}
			mid := w.middle(t)
			m.under(mid, townTile/2*math.Sqrt2+townSkirt, func(i int, p mgl32.Vec2) {
				d := p.Sub(mid)
				d = mgl32.Vec2{max(d[0], -d[0], townTile/2) - townTile/2, max(d[1], -d[1], townTile/2) - townTile/2}
				if l := d.Len(); l < m.townDist[i] {
					m.townDist[i], m.townOf[i] = l, uint8(k)
				}
			})
		})
	}
	nr := len(m.regions)
	for i, d := range m.townDist {
		if d == 0 {
			m.zone[i] = uint8(m.townRegion)
		}
		share := smooth(1 - d/townPaint)
		for r := range nr {
			m.weights[i*nr+r] *= 1 - share
		}
		m.weights[i*nr+m.townRegion] += share
	}
	m.measureRegions()
}

// levelTowns makes the ground of each town flat, at the mean height of what was there.
func (m *maker) levelTowns(height []float32) {
	if len(m.towns) == 0 {
		return
	}
	sum, count := make([]float64, len(m.towns)), make([]float64, len(m.towns))
	for i, d := range m.townDist {
		if d == 0 {
			sum[m.townOf[i]] += float64(height[i])
			count[m.townOf[i]]++
		}
	}
	for k, w := range m.towns {
		w.base = float32(sum[k] / max(count[k], 1))
	}
	for i, d := range m.townDist {
		if d < townSkirt {
			height[i] += (m.towns[m.townOf[i]].base - height[i]) * smooth(1-d/townSkirt)
		}
	}
}

// nearTown says whether something would reach into a town.
func (m *maker) nearTown(at mgl32.Vec2, radius float32) bool {
	return len(m.towns) != 0 && m.townDist[m.sample(at)] < max(radius, 0.1)
}

type townChoice struct {
	choiceOf
	piece
}

// buildTowns puts the walls, houses and road markings down, group by group.
func (m *maker) buildTowns() {
	groups := m.regions[m.townRegion].zone.StampGroups
	choices := make([][]townChoice, len(groups))
	for g := range groups {
		if !m.wanted(&groups[g]) {
			continue
		}
		for _, c := range m.available(&groups[g]) {
			if p, ok := pieceOf(m.nameOf(c.Path), uint32(groups[g].Flags.Bits), c.block); ok {
				choices[g] = append(choices[g], townChoice{c, p})
			}
		}
	}
	for _, w := range m.towns {
		number := 0
		try := func(g int, at tile) bool {
			first := m.rng.IntN(4)
			for k := range 4 {
				quarters := (first + k) & 3
				i := pick(m.rng, len(choices[g]), func(i int) float32 {
					if !w.fits(&choices[g][i].piece, at, quarters) {
						return 0
					}
					return choices[g][i].Weight
				})
				if i >= 0 {
					number++
					w.take(&choices[g][i].piece, at, quarters, number)
					m.putTown(choices[g][i].block, w.middle(at), quarters, &groups[g])
					return true
				}
			}
			return false
		}
		for g := range groups { // guess: a town has a gate at least
			if len(choices[g]) != 0 && choices[g][0].gate {
				for _, i := range m.rng.Perm(w.n * w.n) {
					if try(g, tile{i % w.n, i / w.n}) {
						break
					}
				}
			}
		}
		for g := range groups {
			w.each(func(i int, t tile) {
				if len(choices[g]) != 0 && w.in[i] && w.owner[i] == 0 && m.rng.Float32() < groups[g].FillRate {
					try(g, t)
				}
			})
		}
		m.markRoads(w, groups)
	}
}

func (m *maker) putTown(b *block, at mgl32.Vec2, quarters int, g *datalib.StampGroup) {
	m.placed = append(m.placed, placement{
		block: b, at: at, turn: float64(quarters) * math.Pi / 2, group: g.StampOverlapGroup, built: true, half: mgl32.Vec2{townTile / 2, townTile / 2},
	})
	m.out.Stamps++
}

// markRoads paints the lines on the roads. Guess: each marking goes where the roads are as it
// shows them; the files only give the markings, and that they may lie over other blocks.
func (m *maker) markRoads(w *town, groups []datalib.StampGroup) {
	done := map[string]bool{} // some are listed twice
	for g := range groups {
		if !m.wanted(&groups[g]) {
			continue
		}
		for _, c := range m.available(&groups[g]) {
			name := path.Base(m.nameOf(c.Path))
			_, kind, is := strings.Cut(name, "_roadmarking_")
			if !is || done[name] {
				continue
			}
			done[name] = true
			for side, start := range map[int]string{north: "n_", east: "e_"} {
				if strings.HasPrefix(kind, start) {
					w.each(func(_ int, t tile) {
						if w.road(t, side) && !w.gateRoad(t, side) {
							m.putTown(c.block, w.middle(t), 0, &groups[g])
						}
					})
				}
			}
			for _, x := range crossings {
				if !strings.HasPrefix(kind, x.name) {
					continue
				}
				w.each(func(_ int, t tile) {
					have := w.roadsAt(t)
					for quarters := range 4 {
						var ways [4]bool
						for s := range ways {
							ways[(s+quarters)&3] = x.ways[s]
						}
						if ways == have { // in its block the crossing is at the north west corner of the tile
							corner := w.middle(t).Sub(mgl32.Vec2{townTile / 2, townTile / 2})
							m.putTown(c.block, corner.Sub(quarterTurn(mgl32.Vec2{-townTile / 2, townTile / 2}, quarters)), quarters, &groups[g])
							break
						}
					}
				})
			}
		}
	}
}

// gateRoad says whether the road beside a tile is the one of a gate, which has its own lines.
func (w *town) gateRoad(t tile, side int) bool {
	o := t.add(beside[side])
	number := w.owner[t[1]*w.n+t[0]]
	return number != 0 && number == w.owner[o[1]*w.n+o[0]]
}
