// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package mission

import (
	_ "embed"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/go-gl/mathgl/mgl32"
	datalib "github.com/xypwn/filediver/datalibrary"
	"github.com/xypwn/filediver/datalibrary/enum"
	"github.com/xypwn/filediver/extractor/planet_look"
	"github.com/xypwn/filediver/stingray"
)

// Cities (fork, FORK.md 285). The game does not make up its cities: it picks one of a few plans
// drawn by hand, each a list of the middles of its blocks and the width of the streets round
// them, and a small map that says which kind of district is where. A block is everything nearer
// to its middle than to any other, less half a street. What is random is what stands on it.
// How a block is filled follows the game's own steps where they are known (docs/notes/
// city-maps.md of the fork author); the rest is marked "guess".

// Kind is what sort of map to make.
type Kind int

const (
	Countryside Kind = iota
	City             // of Super Earth's colonies
	Megafactory      // of the Automatons
	Colony           // countryside with walled towns (colony.go)
)

// Kinds are all kinds of map, by the names the command line knows them by.
var Kinds = []struct {
	Name  string
	Label string
}{{"countryside", "Countryside"}, {"city", "Super Earth city"}, {"megafactory", "Automaton megafactory"}, {"colony", "Super Earth colony"}}

// KindOf finds a kind by its name.
func KindOf(name string) (Kind, bool) {
	for i, k := range Kinds {
		if k.Name == strings.ToLower(name) {
			return Kind(i), true
		}
	}
	return 0, false
}

func (k Kind) variation() enum.GenerationVariationType {
	switch k {
	case City:
		return enum.GenerationVariationType_Value_3_Len_28
	case Megafactory:
		return enum.GenerationVariationType_Value_5_Len_37
	}
	return enum.GenerationVariationType_None
}

//go:embed city_plans.txt
var cityPlansText string

// CityPlan is one of the game's city plans.
type CityPlan struct {
	Name string
	Code string // of its district map
	used bool   // whether the game picks it at present

	blocks    []planBlock
	districts []int // the district map, row by row from the south
	size      int   // of the district map, each way
}

type planBlock struct {
	at     mgl32.Vec2 // from the south west corner of the whole map
	street float32
}

// district is the number the district map has at a point, from the south west corner.
func (p *CityPlan) district(at mgl32.Vec2) int {
	x := min(max(int(at[0]/mapSize*float32(p.size)), 0), p.size-1)
	y := min(max(int(at[1]/mapSize*float32(p.size)), 0), p.size-1)
	return p.districts[y*p.size+x]
}

func readPlans(text string) (plans []CityPlan, err error) {
	type picture struct {
		size    int
		numbers []int
	}
	pictures := map[string]*picture{}
	var last *picture
	for i, line := range strings.Split(text, "\n") {
		var name, code string
		var used, size, group, kind int
		var scale, x, y, street float32
		bad := func(err error) error { return fmt.Errorf("city plans, line %v: %w", i+1, err) }
		switch {
		case line == "" || line[0] == '#':
		case strings.HasPrefix(line, "district "):
			if _, err := fmt.Sscanf(line, "district %s %s %d %g", &name, &code, &size, &scale); err != nil {
				return nil, bad(err)
			}
			last = &picture{size: size}
			pictures[code] = last
		case strings.HasPrefix(line, "plan "):
			if _, err := fmt.Sscanf(line, "plan %s %s %d", &name, &code, &used); err != nil {
				return nil, bad(err)
			}
			p := pictures[code]
			if p == nil || len(p.numbers) != p.size*p.size {
				return nil, bad(fmt.Errorf("no whole district map %q", code))
			}
			plans = append(plans, CityPlan{Name: name, Code: code, used: used != 0, districts: p.numbers, size: p.size})
		case len(plans) == 0:
			for _, f := range strings.Fields(line) {
				var n int
				if _, err := fmt.Sscan(f, &n); err != nil || last == nil {
					return nil, bad(fmt.Errorf("stray %q", f))
				}
				last.numbers = append(last.numbers, n)
			}
		default:
			if _, err := fmt.Sscanf(line, "%g %g %d %d %g", &x, &y, &group, &kind, &street); err != nil {
				return nil, bad(err)
			}
			p := &plans[len(plans)-1]
			p.blocks = append(p.blocks, planBlock{mgl32.Vec2{x, y}, street})
		}
	}
	return plans, nil
}

var cityPlans = func() []CityPlan {
	plans, err := readPlans(cityPlansText)
	if err != nil {
		panic(err) // the file is part of the program, and a test reads it
	}
	return plans
}()

// HasPlans says whether maps of a kind are made from the game's city plans.
func (k Kind) HasPlans() bool { return k.variation() != enum.GenerationVariationType_None }

// PlansOf are the plans the game can use for a kind of map on a planet.
func PlansOf(catalog *planet_look.Catalog, planet *datalib.PlanetData, kind Kind) (plans []*CityPlan) {
	for _, v := range catalog.RegionVariants(planet) {
		s := citySettings(v.Settings, kind)
		if s == nil {
			continue
		}
		for i := range cityPlans {
			if p := &cityPlans[i]; p.used && slices.Contains(s.CityMaps, p.Code) && !slices.Contains(plans, p) {
				plans = append(plans, p)
			}
		}
	}
	return plans
}

func citySettings(r *datalib.GenerationRegionSettings, kind Kind) *datalib.SubRegionVariationSomething {
	for i := range r.GenerationVariations {
		if g := &r.GenerationVariations[i]; kind.HasPlans() && g.Type == kind.variation() && len(g.Something.CityDistricts) != 0 {
			return &g.Something
		}
	}
	return nil
}

// city is the plan of a map in the making, from the middle of its piece.
type city struct {
	plan  *CityPlan
	cells []cell
	seen  map[stingray.Hash][]mgl32.Vec2 // where each building stands already
}

// cell is a block with its half of the streets round it, or a piece of nature.
type cell struct {
	at     mgl32.Vec2
	region int
	built  bool
	street float32
	block  shape // without the streets
}

// setCity adds the districts to the regions of the map and picks its plan.
func (m *maker) setCity(catalog *planet_look.Catalog, s *datalib.SubRegionVariationSomething) error {
	var plans []*CityPlan
	for i := range cityPlans {
		if p := &cityPlans[i]; slices.Contains(s.CityMaps, p.Code) && (p.used && m.Plan == "" || strings.EqualFold(p.Name, m.Plan)) {
			plans = append(plans, p)
		}
	}
	if len(plans) == 0 {
		return fmt.Errorf("%v has no plan %q for this kind of map", m.Planet.Setup(), m.Plan)
	}
	m.city = &city{plan: plans[m.rng.IntN(len(plans))], seen: map[stingray.Hash][]mgl32.Vec2{}}
	m.out.Plan = m.city.plan.Name

	wild := len(m.regions)
	index := map[enum.ZoneId]int{}
	districts := make([]int, len(s.CityDistricts))
	for i, kind := range s.CityDistricts {
		districts[i] = -1
		for _, r := range s.SubRegionVariations {
			if r.Type != kind {
				continue
			}
			for _, o := range s.SubRegionVariationOverrides { // the same district after a fight
				if o.RegionType == kind && affiliated(o.RaceAffiliation, m.Enemy) {
					r.Zone = o.OverrideZoneId
				}
			}
			at, known := index[r.Zone]
			if z := catalog.Zone(r.Zone); !known && z != nil {
				at, known = len(m.regions), true
				index[r.Zone] = at
				m.regions = append(m.regions, region{r, z})
				m.out.Zones = append(m.out.Zones, int(r.Zone))
			}
			if known {
				districts[i] = at
			}
		}
	}
	for _, b := range m.city.plan.blocks {
		if slices.ContainsFunc(m.city.cells, func(c cell) bool { return c.at.Add(mgl32.Vec2{mapSize / 2, mapSize / 2}).Sub(b.at).Len() < 1 }) {
			continue // some are listed twice
		}
		c := cell{at: b.at.Sub(mgl32.Vec2{mapSize / 2, mapSize / 2}), street: b.street}
		if n := m.city.plan.district(b.at); n < len(districts) && districts[n] >= 0 {
			c.region = districts[n]
			c.built = m.regions[c.region].zone.CityPlacementHeuristic != enum.CityPlacementHeuristic_Value_0_Len_46
		} else {
			c.region = pick(m.rng, wild, func(i int) float32 { return m.regions[i].Weight })
		}
		if !c.built {
			c.street = 0
		} else if c.street == 0 { // guess: where the plan has no width the district's own holds
			c.street = m.regions[c.region].zone.PatrolFloat10
		}
		m.city.cells = append(m.city.cells, c)
	}
	return nil
}

func affiliated(a datalib.StampRaceAffiliation, enemy string) bool {
	switch enemy {
	case "bugs":
		return a.Bugs()
	case "cyborg":
		return a.Cyborg()
	case "illuminate":
		return a.Illuminate()
	}
	return false
}

// cityCentre picks the part of the city to show: any block, not too far out.
func (m *maker) cityCentre(room float32) mgl32.Vec2 {
	var at []mgl32.Vec2
	for _, c := range m.city.cells {
		if c.built && max(c.at[0], -c.at[0], c.at[1], -c.at[1]) <= room && c.at.Len() < mapSize/4 {
			at = append(at, c.at)
		}
	}
	if len(at) == 0 {
		return mgl32.Vec2{}
	}
	return at[m.rng.IntN(len(at))]
}

// layCity divides the map into the blocks of the plan.
func (m *maker) layCity() {
	c := m.city
	for i := range c.cells {
		c.cells[i].at = c.cells[i].at.Sub(m.centre)
	}
	for i := range c.cells {
		c.cells[i].block = c.outline(i, func(j int) float32 { return c.street(i, j) / 2 })
	}
	const tile = 32 // samples
	nr := len(m.regions)
	m.zone, m.weights = make([]uint8, m.n*m.n), make([]float32, m.n*m.n*nr)
	m.blockIn = make([]float32, m.n*m.n)
	near := make([]int, 0, len(c.cells))
	for ty := 0; ty < m.n; ty += tile {
		for tx := 0; tx < m.n; tx += tile {
			middle := m.at((ty)*m.n + tx).Add(mgl32.Vec2{tile / 2, tile / 2}.Mul(1.0 / perMetre))
			best := float32(math.Inf(1))
			for i := range c.cells {
				best = min(best, c.cells[i].at.Sub(middle).Len())
			}
			near = near[:0]
			for i := range c.cells { // what can be nearest anywhere in this tile, or next to it
				if c.cells[i].at.Sub(middle).Len() <= best+tile*math.Sqrt2/perMetre+100 {
					near = append(near, i)
				}
			}
			for y := ty; y < min(ty+tile, m.n); y++ {
				for x := tx; x < min(tx+tile, m.n); x++ {
					i := y*m.n + x
					in, dist := c.cellAt(m.at(i), near)
					m.zone[i], m.blockIn[i] = uint8(c.cells[in].region), dist
					m.weights[i*nr+c.cells[in].region] = 1
				}
			}
		}
	}
	m.measureRegions()
}

// street is the width of the street between two blocks: the wider of what both ask for.
func (c *city) street(i, j int) float32 {
	if j < 0 {
		return 0
	}
	return max(c.cells[i].street, c.cells[j].street)
}

// cellAt finds what a point belongs to and how deep inside its block it is; on streets and in
// nature that is below 0. A street along nature belongs to the city in all its width.
func (c *city) cellAt(p mgl32.Vec2, near []int) (in int, depth float32) {
	best := float32(math.Inf(1))
	for _, i := range near {
		if d := c.cells[i].at.Sub(p).LenSqr(); d < best {
			in, best = i, d
		}
	}
	depth = float32(math.Inf(1))
	own, city := in, -1
	for _, j := range near {
		if j == own {
			continue
		}
		between := c.cells[j].at.Sub(c.cells[own].at)
		edge := c.cells[j].at.Add(c.cells[own].at).Mul(0.5).Sub(p).Dot(between.Normalize())
		if d := edge - c.street(own, j)/2; d < depth {
			depth = d
			if d < 0 && c.cells[j].built {
				city = j
			}
		}
	}
	if !c.cells[own].built {
		depth = -1
		if city >= 0 {
			in = city
		}
	}
	return in, depth
}

// outline is everything nearer to a cell than to any other, less some of each side.
func (c *city) outline(i int, less func(j int) float32) shape {
	const far = 250 // metres; blocks on the rim of the plan end there or at the map's edge
	at := c.cells[i].at
	s := shape{{at.Add(mgl32.Vec2{-far, -far}), -1}, {at.Add(mgl32.Vec2{far, -far}), -1}, {at.Add(mgl32.Vec2{far, far}), -1}, {at.Add(mgl32.Vec2{-far, far}), -1}}
	for j := range c.cells {
		if between := c.cells[j].at.Sub(at); j != i && between.Len() > 0 && between.Len() < 4*far {
			n := between.Normalize()
			s = s.cut(n, n.Dot(at.Add(between.Mul(0.5)))-less(j), j)
		}
	}
	return s
}

// shape is a convex outline, counterclockwise. Each corner knows what is on the other side of
// the edge that starts there.
type shape []corner

type corner struct {
	at   mgl32.Vec2
	past int
}

// cut keeps the part with n·p <= most.
func (s shape) cut(n mgl32.Vec2, most float32, past int) (out shape) {
	for i, a := range s {
		b := s[(i+1)%len(s)]
		da, db := n.Dot(a.at)-most, n.Dot(b.at)-most
		if da <= 0 {
			out = append(out, a)
		}
		if da <= 0 != (db <= 0) {
			cross := corner{a.at.Add(b.at.Sub(a.at).Mul(da / (da - db))), a.past}
			if da <= 0 {
				cross.past = past
			}
			out = append(out, cross)
		}
	}
	return out
}

// side is an edge of a shape: where it starts, which way it goes, how long it is, and which way
// is out.
type side struct {
	from, along, out mgl32.Vec2
	long             float32
	past             int
}

func (s shape) sides() (sides []side) {
	for i, a := range s {
		d := s[(i+1)%len(s)].at.Sub(a.at)
		if long := d.Len(); long > 0.1 {
			d = d.Mul(1 / long)
			sides = append(sides, side{a.at, d, mgl32.Vec2{d[1], -d[0]}, long, a.past})
		}
	}
	return sides
}

// box is a rectangle on the ground.
type box struct {
	at, half mgl32.Vec2
	turn     float64
}

func (b box) axes() (x, y mgl32.Vec2) {
	sin, cos := math.Sincos(b.turn)
	return mgl32.Vec2{float32(cos), float32(sin)}, mgl32.Vec2{float32(-sin), float32(cos)}
}

func (b box) corners() (out [4]mgl32.Vec2) {
	x, y := b.axes()
	x, y = x.Mul(b.half[0]), y.Mul(b.half[1])
	return [4]mgl32.Vec2{b.at.Sub(x).Sub(y), b.at.Add(x).Sub(y), b.at.Add(x).Add(y), b.at.Sub(x).Add(y)}
}

// within says whether all of a rectangle is between the sides of a shape.
func (b box) within(sides []side) bool {
	corners := b.corners()
	for _, s := range sides {
		for _, c := range corners {
			if c.Sub(s.from).Dot(s.out) > 0.01 {
				return false
			}
		}
	}
	return len(sides) > 2
}

// hits says whether two rectangles overlap.
func (b box) hits(o box) bool {
	if reach := b.half.Len() + o.half.Len(); b.at.Sub(o.at).LenSqr() >= reach*reach {
		return false
	}
	bc, oc := b.corners(), o.corners()
	for _, p := range [2]box{b, o} {
		x, y := p.axes()
		for _, n := range [2]mgl32.Vec2{x, y} {
			bl, bh := float32(math.Inf(1)), float32(math.Inf(-1))
			ol, oh := bl, bh
			for i := range 4 {
				v, w := n.Dot(bc[i]), n.Dot(oc[i])
				bl, bh, ol, oh = min(bl, v), max(bh, v), min(ol, w), max(oh, w)
			}
			if bh <= ol+0.01 || oh <= bl+0.01 {
				return false
			}
		}
	}
	return true
}

func hitsAny(b box, all []box) bool {
	return slices.ContainsFunc(all, b.hits)
}

// facing is the turn that points the front of a building (its +y) that way.
func facing(d mgl32.Vec2) float64 { return math.Atan2(float64(-d[0]), float64(d[1])) }

// Bits of StampGroup.Flags.
const (
	groupStreet = 1 << 1  // stands on the streets
	groupWall   = 1 << 10 // pieces of a city wall
)

// buildCity fills the blocks with buildings and the streets with what stands on them.
func (m *maker) buildCity() {
	for i := range m.city.cells {
		c := &m.city.cells[i]
		if !c.built || len(c.block) < 3 || !m.touches(c.block) {
			continue
		}
		m.fillBlock(c)
		m.kerbs(c)
		for _, s := range c.block.sides() {
			if s.past > i && m.city.cells[s.past].built {
				m.fillStreet(c, s, m.city.street(i, s.past))
			}
		}
	}
}

// touches says whether any of a shape is on the map.
func (m *maker) touches(s shape) bool {
	half := float32(m.Size) / 2
	for _, n := range [4]mgl32.Vec2{{1, 0}, {-1, 0}, {0, 1}, {0, -1}} {
		s = s.cut(n, half, -1)
	}
	return len(s) > 2
}

// fillBlock goes through the zone's groups of buildings, large to small, and puts one of the
// group wherever its rectangle still fits.
func (m *maker) fillBlock(c *cell) {
	sides := c.block.sides()
	zone := m.regions[c.region].zone
	lo, hi := c.block[0].at, c.block[0].at
	for _, p := range c.block {
		lo = mgl32.Vec2{min(lo[0], p.at[0]), min(lo[1], p.at[1])}
		hi = mgl32.Vec2{max(hi[0], p.at[0]), max(hi[1], p.at[1])}
	}
	longest := sides[0]
	for _, s := range sides {
		if s.long > longest.long {
			longest = s
		}
	}
	var taken []box
	for g := range zone.StampGroups {
		group := &zone.StampGroups[g]
		if group.Flags.Bits&(groupStreet|groupWall) != 0 || !m.wanted(group) {
			continue
		}
		half := mgl32.Vec2{group.GridCellSize, group.UnkFloat1}.Mul(0.5)
		if half[1] <= 0 {
			half[1] = half[0]
		}
		choice := m.available(group)
		if len(choice) == 0 {
			continue
		}
		var gaps []box
		for _, p := range spots(lo, hi, min(half[0], half[1]), zone.UnknownEnum == 0) {
			if r := group.MaxRandomOffsetInCell; r > 0 {
				p = p.Add(mgl32.Vec2{2*m.rng.Float32() - 1, 2*m.rng.Float32() - 1}.Mul(r))
			}
			front, gap := longest, float32(math.Inf(1))
			for _, s := range sides {
				if d := s.from.Sub(p).Dot(s.out); d < gap {
					gap = d
					if zone.CityPlacementHeuristic == enum.CityPlacementHeuristic_Value_4_Len_50 {
						front = s
					}
				}
			}
			b := box{p, half, facing(front.out)}
			// Guess: the farthest a building may stand back from the street.
			if most := group.MaxDistanceFromRoute; gap < min(half[0], half[1]) || most > 0 && gap-half[1] > most {
				continue
			}
			if !b.within(sides) || hitsAny(b, taken) || hitsAny(b, gaps) {
				continue
			}
			if m.rng.Float32() >= group.FillRate { // guess: a chance per place, for this group only
				gaps = append(gaps, b)
				continue
			}
			if m.putCity(choice, b, group) {
				taken = append(taken, b)
			}
		}
	}
}

// spots are the places to try in a block, about a metre apart, from its rim inwards or from its
// middle outwards.
func spots(lo, hi mgl32.Vec2, inset float32, rimFirst bool) (out []mgl32.Vec2) {
	lo, hi = lo.Add(mgl32.Vec2{inset, inset}), hi.Sub(mgl32.Vec2{inset, inset})
	if hi[0] < lo[0] || hi[1] < lo[1] {
		return nil
	}
	nx, ny := min(max(int(hi[0]-lo[0]+0.5), 1), 64), min(max(int(hi[1]-lo[1]+0.5), 1), 64)
	at := func(x, y int) mgl32.Vec2 {
		return mgl32.Vec2{lo[0] + (hi[0]-lo[0])*(float32(x)+0.5)/float32(nx), lo[1] + (hi[1]-lo[1])*(float32(y)+0.5)/float32(ny)}
	}
	for ring := 0; ring*2 < min(nx, ny); ring++ {
		x0, y0, x1, y1 := ring, ring, nx-1-ring, ny-1-ring
		for x := x0; x <= x1; x++ {
			out = append(out, at(x, y0))
		}
		for y := y0 + 1; y <= y1; y++ {
			out = append(out, at(x1, y))
		}
		for x := x1 - 1; x >= x0 && y1 > y0; x-- {
			out = append(out, at(x, y1))
		}
		for y := y1 - 1; y > y0 && x1 > x0; y-- {
			out = append(out, at(x0, y))
		}
	}
	if !rimFirst {
		slices.Reverse(out)
	}
	return out
}

func (m *maker) wanted(g *datalib.StampGroup) bool {
	return g.GridCellSize > 0 && len(g.Stamps) != 0 && (m.Difficulty == 0 || g.DifficultyBitfield.Bits == 0 || g.DifficultyBitfield.Bits>>(m.Difficulty-1)&1 != 0)
}

type choiceOf struct {
	*datalib.StampInfo
	block *block
}

// available are the members of a group this game build has. The see-through stand-ins for
// buildings far outside the mission are left out.
func (m *maker) available(g *datalib.StampGroup) (out []choiceOf) {
	for i := range g.Stamps {
		s := &g.Stamps[i]
		if strings.Contains(m.nameOf(s.Path), "proxy") {
			continue
		}
		if b := m.load(s.Path, 0); b != nil {
			out = append(out, choiceOf{s, b})
		} else {
			m.out.Missing[s.Path]++
		}
	}
	return out
}

// putCity puts one of the choices down, none that stands too near already.
func (m *maker) putCity(choice []choiceOf, b box, g *datalib.StampGroup) bool {
	i := pick(m.rng, len(choice), func(i int) float32 {
		for _, p := range m.city.seen[choice[i].Path] {
			if p.Sub(b.at).Len() < choice[i].UnkFloat1 {
				return 0
			}
		}
		return choice[i].Weight
	})
	if i < 0 {
		return false
	}
	m.city.seen[choice[i].Path] = append(m.city.seen[choice[i].Path], b.at)
	m.placed = append(m.placed, placement{block: choice[i].block, at: b.at, turn: b.turn, half: b.half, group: g.StampOverlapGroup, built: true})
	m.out.Stamps++
	return true
}

const kerbDeep = 1 // metres from the middle of a kerb stone to the street

// kerbs puts the kerb stones round a block, and the lamps on them.
func (m *maker) kerbs(c *cell) {
	zone := m.regions[c.region].zone
	for _, s := range c.block.sides() {
		if s.past < 0 {
			continue
		}
		at := func(along, back float32) mgl32.Vec2 {
			return s.from.Add(s.along.Mul(along)).Sub(s.out.Mul(back))
		}
		back := facing(s.out.Mul(-1)) // stones and lamps have the street at their -y
		// Each side starts at its corner and leaves the next corner to the next side.
		const long = 2
		n := int(max(s.long-long, 0)/long + 0.5)
		for i := range n {
			m.object(zone.ColoniesCurbPath, at((float32(i)+0.5)*(s.long-long)/float32(n), kerbDeep), 0, back, false)
		}
		const lampFirst, lampStep = 5, 30
		for d := float32(lampFirst); d < s.long-lampFirst+1; d += lampStep {
			m.object(zone.CityStreetlights, at(d, kerbDeep), 0, back, true)
		}
		if s.long > 20 && m.rng.Float32() < zone.UnkFloat8 { // guess: which corners have traffic lights
			m.object(zone.TrafficlightPrefab, at(s.long-1, kerbDeep), 0, facing(s.along), true)
		}
	}
}

// fillStreet puts things on the street along one side of a block.
func (m *maker) fillStreet(c *cell, s side, wide float32) {
	zone := m.regions[c.region].zone
	middle := func(along, across float32) mgl32.Vec2 {
		return s.from.Add(s.along.Mul(along)).Add(s.out.Mul(wide/2 + across))
	}
	turn := facing(s.out) + math.Pi
	split := false
	if gap := zone.UnkFloat29; wide >= 20 && zone.UnkHash.Value != 0 && s.long > 2*gap+4 {
		// The planted strip in the middle, new in 8.0.0. Guess: the number is how far from the
		// crossings it ends.
		split = true
		n := int(s.long - 2*gap)
		from := (s.long - float32(n)) / 2
		for i := range n {
			m.object(zone.UnkHash, middle(from+float32(i)+0.5, 0), 0, turn, false)
		}
		m.object(zone.UnkHash2, middle(from, 0), 0, turn+math.Pi, false)
		m.object(zone.UnkHash2, middle(from+float32(n), 0), 0, turn, false)
	}
	var taken []box
	for g := range zone.StampGroups {
		group := &zone.StampGroups[g]
		if group.Flags.Bits&groupStreet == 0 || !m.wanted(group) || zone.UnkInt3 == 0 {
			continue
		}
		choice := m.available(group)
		half := mgl32.Vec2{group.GridCellSize, group.UnkFloat1}.Mul(0.5)
		if len(choice) == 0 || half[0]*2 > s.long {
			continue
		}
		for range m.rng.IntN(int(zone.UnkInt3)) + 1 {
			for range 10 {
				along := half[0] + m.rng.Float32()*(s.long-2*half[0])
				across := (m.rng.Float32() - 0.5) * max(wide-2*half[1], 0)
				if split { // guess: on one half, not across the strip
					across = (m.rng.Float32() - 0.5) * max(wide/2-2*half[1], 0)
					across += (float32(m.rng.IntN(2)) - 0.5) * wide / 2
				}
				b := box{middle(along, across), half, turn + float64(m.rng.IntN(2))*math.Pi}
				if !hitsAny(b, taken) && m.putCity(choice, b, group) {
					taken = append(taken, b)
					break
				}
			}
		}
	}
}

// looseObject is a thing that is not part of a block; its height counts from the ground.
type looseObject struct {
	name   stingray.Hash
	prefab bool
	stingray.Transform
}

// isBuilt says whether a point is on a block or street of a city.
func (m *maker) isBuilt(p mgl32.Vec2) bool {
	return m.regions[m.zone[m.sample(p)]].zone.CityPlacementHeuristic != enum.CityPlacementHeuristic_Value_0_Len_46
}

// object puts a single thing on the map: a unit, or a prefab if there is one.
func (m *maker) object(name stingray.Hash, at mgl32.Vec2, up float32, turn float64, prefab bool) {
	if half := float32(m.Size) / 2; name.Value == 0 || max(at[0], -at[0], at[1], -at[1]) > half {
		return
	}
	kinds := []stingray.Hash{typeUnit, typePrefab}
	if prefab {
		kinds[0], kinds[1] = kinds[1], kinds[0]
	}
	for _, kind := range kinds {
		if !m.exists(stingray.NewFileID(name, kind)) {
			continue
		}
		q := mgl32.QuatRotate(float32(turn), mgl32.Vec3{0, 0, 1})
		t := stingray.Transform{PositionVec: at.Vec3(up), RotationVec: q.V.Vec4(q.W), ScaleVec: mgl32.Vec3{1, 1, 1}}
		m.loose = append(m.loose, looseObject{name, kind == typePrefab, t})
		return
	}
	m.out.Missing[name]++
}

func (m *maker) exists(id stingray.FileID) bool {
	is, known := m.found[id]
	if !known {
		_, ok, err := m.read(id, stingray.DataMain)
		is = ok && err == nil
		m.found[id] = is
	}
	return is
}

// pavement is how much higher than the streets a block is at a sample.
func (m *maker) pavement(i int) float32 {
	return m.regions[m.zone[i]].zone.UnkFloat6 * smooth((m.blockIn[i]-kerbDeep)*2)
}
