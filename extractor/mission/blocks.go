// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package mission

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"maps"
	"math"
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
	"github.com/xypwn/filediver/stingray/unit"
)

var (
	typeLevel   = stingray.Sum("level")
	typeUnit    = stingray.Sum("unit")
	typeTexture = stingray.Sum("texture")
	typePrefab  = stingray.Sum("prefab")
)

// block is a building block: a level the generator puts down whole ("stamp").
type block struct {
	path    stingray.Hash
	level   *level.Level
	lights  map[int][]unit.Light
	grounds []blockGround
	radius  float32
	fits    map[stingray.ThinHash]bool // its layers
}

type blockGround struct {
	info  unit.TerrainInfo
	paint *planet_look.Paint
	at    mgl32.Vec2
	reach float32
}

// placement is a block on the map.
type placement struct {
	block    *block
	at       mgl32.Vec2
	turn     float64
	group    enum.StampOverlapGroups
	overlap  float32
	flatten  float32
	location bool
	half     mgl32.Vec2 // of its rectangle, in a city
	built    bool       // part of a city: square, and stands on flat ground
	height   float32    // of its origin
}

// local takes a point of the map to the block.
func (s *placement) local(p mgl32.Vec2) mgl32.Vec2 {
	return mgl32.Rotate2D(float32(-s.turn)).Mul2x1(p.Sub(s.at))
}

// load reads a block, nil if the game build has no such file.
func (m *maker) load(name stingray.Hash, radius float32) *block {
	if b, ok := m.blocks[name]; ok {
		return b
	}
	m.blocks[name] = nil
	data, ok, err := m.read(stingray.NewFileID(name, typeLevel), stingray.DataMain)
	if err != nil || !ok {
		return nil
	}
	lv, err := level.LoadLevel(bytes.NewReader(data), nil)
	if err != nil {
		return nil
	}
	b := &block{path: name, level: lv, lights: level.LightChanges(data), radius: radius, fits: map[stingray.ThinHash]bool{}}
	for i := range lv.Layers {
		b.fits[lv.Layers[i].Name] = lv.Layers[i].Fits(m.out.Choice)
	}
	for i := range lv.Units {
		u := &lv.Units[i]
		if !b.has(lv.UnitHashIndexRange, i) {
			continue
		}
		data, ok, err := m.read(stingray.NewFileID(u.Hash, typeUnit), stingray.DataMain)
		if err != nil || !ok {
			continue
		}
		info, err := unit.LoadInfo(bytes.NewReader(data))
		if err != nil {
			continue
		}
		for _, t := range info.TerrainInfos {
			g := blockGround{t, planet_look.LoadPaint(&t, m.read), u.PositionVec.Vec2(), max(t.Max[0], -t.Min[0], t.Max[1], -t.Min[1])}
			b.grounds = append(b.grounds, g)
			if m.out.files[groundUnit] == nil { // any terrain is the mould for the map's own
				m.out.files[groundUnit] = map[stingray.DataType][]byte{stingray.DataMain: data}
			}
		}
	}
	if radius == 0 {
		b.radius = max(b.reaches(m), 8)
	}
	m.blocks[name] = b
	return b
}

// reaches is how far from its middle a block has anything: painted or shaped ground, or things
// other than its ground. The ground unit itself is often much larger.
func (b *block) reaches(m *maker) (radius float32) {
	for _, g := range b.grounds {
		n := g.paint.Size
		for i, s := range g.paint.Samples {
			x := g.info.Min[0] + (g.info.Max[0]-g.info.Min[0])*float32(i%n)/float32(n-1)
			y := g.info.Min[1] + (g.info.Max[1]-g.info.Min[1])*float32(i/n)/float32(n-1)
			if s.A == unit.PaintNone && s.Share < 128 {
				if h, _, ok := g.info.HeightAt(x, y); !ok || max(h, -h) < 0.25 {
					continue
				}
			}
			radius = max(radius, g.at.Add(mgl32.Vec2{x, y}).Len())
		}
	}
	for i := range b.level.Units {
		if u := &b.level.Units[i]; b.has(b.level.UnitHashIndexRange, i) && !m.isGround(u.Hash) && !level.IsHelperUnit(m.nameOf(u.Hash), false) {
			radius = max(radius, u.PositionVec.Vec2().Len())
		}
	}
	return radius
}

func (b *block) has(ranges []level.HashIndexRange, i int) bool {
	name, ok := level.LayerAt(ranges, i)
	if !ok {
		return true
	}
	fits, listed := b.fits[name]
	return fits || !listed
}

// paintAt is how much of each ground number lies at a point of a block's ground.
func (g *blockGround) paintAt(p mgl32.Vec2) (share [32]float32, ok bool) {
	n := g.paint.Size
	x := (p[0] - g.info.Min[0]) / (g.info.Max[0] - g.info.Min[0]) * float32(n-1)
	y := (p[1] - g.info.Min[1]) / (g.info.Max[1] - g.info.Min[1]) * float32(n-1)
	if !(x >= 0 && y >= 0 && x <= float32(n-1) && y <= float32(n-1)) {
		return share, false
	}
	ix, iy := min(int(x), n-2), min(int(y), n-2)
	fx, fy := x-float32(ix), y-float32(iy)
	for i, w := range [4]float32{(1 - fx) * (1 - fy), fx * (1 - fy), (1 - fx) * fy, fx * fy} {
		s := g.paint.Samples[(iy+i>>1)*n+ix+i&1]
		b := w * float32(s.Share) / 255
		share[s.A&31] += w - b
		share[s.B&31] += b
	}
	return share, true
}

// placeLocations puts the places of interest down. Guess: flat ground, well apart.
func (m *maker) placeLocations() {
	want := m.Options.Places
	if want < 0 {
		want = max(m.Size*m.Size/(150*150), 1)
	}
	names := append([]stingray.Hash(nil), m.Locations...)
	m.rng.Shuffle(len(names), func(i, j int) { names[i], names[j] = names[j], names[i] })
	for _, name := range names {
		if want <= 0 {
			break
		}
		b := m.load(name, 0)
		if b == nil {
			continue
		}
		room := float32(m.Size)/2 - b.radius - 12
		best, bestScore := mgl32.Vec2{}, float32(math.Inf(1))
		for range 300 {
			at := mgl32.Vec2{(2*m.rng.Float32() - 1) * room, (2*m.rng.Float32() - 1) * room}
			if m.regions[m.zone[m.sample(at)]].AllowsLocation == enum.AllowLocationMode_None {
				continue
			}
			if m.city != nil && (m.isBuilt(at) || m.inside[m.sample(at)] < b.radius) {
				continue // guess: not across a street
			}
			if m.nearTown(at, b.radius+8) {
				continue
			}
			lo, hi := float32(math.Inf(1)), float32(math.Inf(-1))
			for i := range 8 {
				turn := float64(i) * math.Pi / 4
				h := m.height[m.sample(at.Add(mgl32.Vec2{float32(math.Cos(turn)), float32(math.Sin(turn))}.Mul(b.radius)))]
				lo, hi = min(lo, h), max(hi, h)
			}
			score := hi - lo
			for _, s := range m.placed {
				score += max(s.block.radius+b.radius+70-at.Sub(s.at).Len(), 0)
			}
			if score < bestScore {
				best, bestScore = at, score
			}
		}
		if math.IsInf(float64(bestScore), 1) {
			continue
		}
		m.placed = append(m.placed, placement{block: b, at: best, turn: m.rng.Float64() * 2 * math.Pi, flatten: 1, location: true})
		m.out.Places = append(m.out.Places, name)
		want--
	}
}

// placeStamps fills the zones with their building blocks: for each group of blocks a grid of
// cells, a random point near each, and a block there if it is in the zone and has room.
func (m *maker) placeStamps() {
	half := float32(m.Size)/2 + margin
	most := 0
	for _, r := range m.regions {
		most = max(most, len(r.zone.StampGroups))
	}
	for g := range most { // the groups go from large blocks to small ones
		for r := range m.regions {
			if g < len(m.regions[r].zone.StampGroups) {
				m.placeGroup(r, &m.regions[r].zone.StampGroups[g], half)
			}
		}
	}
}

func (m *maker) placeGroup(r int, g *datalib.StampGroup, half float32) {
	if g.GridCellSize <= 0 || len(g.Stamps) == 0 || m.Difficulty > 0 && g.DifficultyBitfield.Bits != 0 && g.DifficultyBitfield.Bits>>(m.Difficulty-1)&1 == 0 {
		return
	}
	cells := int(2*half/g.GridCellSize) + 1
	order := m.rng.Perm(cells * cells)
	for _, i := range order {
		if m.rng.Float32() >= g.FillRate {
			continue
		}
		at := mgl32.Vec2{float32(i%cells) + 0.5, float32(i/cells) + 0.5}.Mul(g.GridCellSize).Sub(mgl32.Vec2{half, half})
		at = at.Add(mgl32.Vec2{2*m.rng.Float32() - 1, 2*m.rng.Float32() - 1}.Mul(g.MaxRandomOffsetInCell))
		s := pick(m.rng, len(g.Stamps), func(i int) float32 { return g.Stamps[i].Weight })
		turn := m.rng.Float64() * 2 * math.Pi
		if s < 0 || max(at[0], -at[0], at[1], -at[1]) > half || int(m.zone[m.sample(at)]) != r {
			continue
		}
		if m.city != nil && m.isBuilt(at) || m.nearTown(at, 0) {
			continue
		}
		info := &g.Stamps[s]
		b := m.load(info.Path, m.radiusOf(info.Path))
		if b == nil {
			m.out.Missing[info.Path]++
			continue
		}
		if m.city != nil && m.inside[m.sample(at)] < b.radius*0.8 {
			continue // guess: nature does not grow into the streets
		}
		if m.nearTown(at, b.radius*0.8) {
			continue
		}
		if m.roomFor(b, at, g) {
			m.placed = append(m.placed, placement{
				block: b, at: at, turn: turn, group: g.StampOverlapGroup, overlap: g.StampMaxOverlap, flatten: info.FlatteningIntensity,
			})
			m.out.Stamps++
		}
	}
}

func (m *maker) roomFor(b *block, at mgl32.Vec2, g *datalib.StampGroup) bool {
	for i := range m.placed {
		s := &m.placed[i]
		overlap := b.radius + s.block.radius - s.at.Sub(at).Len()
		if overlap <= 0 {
			continue
		}
		if s.location {
			return false
		}
		if s.group != g.StampOverlapGroup {
			continue // guess: groups with other letters do not mind each other
		}
		if overlap > max(g.StampMaxOverlap, 0) {
			return false
		}
	}
	return true
}

func (m *maker) nameOf(h stingray.Hash) string {
	if m.Names == nil {
		return h.String()
	}
	return m.Names(h)
}

var metresInName = regexp.MustCompile(`_(\d+)m(_|$)`)

// radiusOf is the radius in a block's name ("moor_field_48m_01"), 0 if it has none.
func (m *maker) radiusOf(name stingray.Hash) float32 {
	if found := metresInName.FindStringSubmatch(path.Base(m.nameOf(name))); found != nil {
		r, _ := strconv.Atoi(found[1])
		return float32(r)
	}
	return 0
}

// fill puts the objects of all blocks into one level, where they stand in the end.
func (m *maker) fill() error {
	m.out.Level.Units = append(m.out.Level.Units, level.Unit{
		UUID: m.id(), Name: groundUnit.Name, Hash: groundUnit.Name,
		Transform: stingray.Transform{RotationVec: mgl32.Vec4{0, 0, 0, 1}, ScaleVec: mgl32.Vec3{1, 1, 1}},
	})
	for i := range m.placed {
		s := &m.placed[i]
		matrix := mover{s.at.Vec3(s.height), mgl32.QuatRotate(float32(s.turn), mgl32.Vec3{0, 0, 1})}
		m.unpack(s.block, matrix, 0, !s.location)
	}
	for _, o := range m.loose {
		o.PositionVec[2] += m.height[m.sample(o.PositionVec.Vec2())]
		if o.prefab {
			m.out.Level.Prefabs = append(m.out.Level.Prefabs, level.Prefab{Name: m.id(), Path: o.name, Transform: o.Transform})
		} else {
			m.out.Level.Units = append(m.out.Level.Units, level.Unit{UUID: m.id(), Name: o.name, Hash: o.name, Transform: o.Transform})
		}
	}
	return nil
}

// id makes a name for an object that no other has.
func (m *maker) id() stingray.Hash {
	m.ids++
	return stingray.Sum(fmt.Sprintf("sample mission %v object %v", m.Seed, m.ids))
}

// mover takes the objects of a block to the map.
type mover struct {
	to   mgl32.Vec3
	turn mgl32.Quat
}

func (v mover) move(t stingray.Transform, grounded bool) stingray.Transform {
	z := t.PositionVec[2]
	t.PositionVec = v.turn.Rotate(t.PositionVec).Add(v.to)
	if grounded {
		t.PositionVec[2] = z // from the ground, not from the block
	}
	if t.RotationVec.LenSqr() == 0 {
		t.RotationVec[3] = 1
	}
	q := v.turn.Mul(t.RotationVec.Quat()).Normalize()
	t.RotationVec = q.V.Vec4(q.W)
	return t
}

func (v mover) ground(g level.Grounding) level.Grounding {
	g.Up = v.turn.Rotate(g.Up)
	return g
}

func (m *maker) unpack(b *block, v mover, depth int, clear bool) {
	lv, out := b.level, m.out.Level
	// drop says whether to leave something out: what lies off the map, and small things that
	// would stand in the middle of a path.
	drop := func(t stingray.Transform, mode uint32) bool {
		if half := float32(m.Size) / 2; max(t.PositionVec[0], -t.PositionVec[0], t.PositionVec[1], -t.PositionVec[1]) > half {
			return true
		}
		return clear && mode&level.GroundHeight != 0 && m.routeDist[m.sample(t.PositionVec.Vec2())] < 0.7
	}
	for i := range lv.Units {
		u := lv.Units[i]
		if !b.has(lv.UnitHashIndexRange, i) || m.isGround(u.Hash) {
			continue
		}
		u.UUID, u.Transform, u.Grounding = m.id(), v.move(u.Transform, u.Mode&level.GroundHeight != 0), v.ground(u.Grounding)
		if drop(u.Transform, u.Mode) {
			continue
		}
		n := len(out.Units)
		if s := lv.MaterialOverrides[i]; s != nil {
			out.MaterialOverrides[n] = s
		}
		if e := lv.Metadata[i]; e != nil {
			out.Metadata[n] = e
		}
		if l := b.lights[i]; l != nil {
			m.out.Lights[n] = l
		}
		out.Units = append(out.Units, u)
	}
	for _, plant := range lv.Speedtrees {
		at := -1
		for i := range out.Speedtrees {
			if out.Speedtrees[i].Hash == plant.Hash {
				at = i
			}
		}
		if at < 0 {
			at = len(out.Speedtrees)
			out.Speedtrees = append(out.Speedtrees, level.Speedtree{Hash: plant.Hash})
		}
		for i := range plant.Transforms {
			if !b.has(plant.Layers, i) {
				continue
			}
			t := plant.Transforms[i]
			moved := v.move(t.Placement(), t.Mode&level.GroundHeight != 0)
			if drop(moved, t.Mode) {
				continue
			}
			t.Position, t.Rotation, t.Grounding = moved.PositionVec, moved.RotationVec, v.ground(t.Grounding)
			out.Speedtrees[at].Transforms = append(out.Speedtrees[at].Transforms, t)
		}
	}
	for i := range lv.Prefabs {
		p := lv.Prefabs[i]
		if b.has(lv.PrefabHashIndexRange, i) {
			p.Name, p.Transform, p.Up = m.id(), v.move(p.Transform, p.GroundMode&level.GroundHeight != 0), v.turn.Rotate(p.Up)
			if !drop(p.Transform, p.GroundMode) {
				out.Prefabs = append(out.Prefabs, p)
			}
		}
	}
	for i := range lv.EmbeddedPrefabs {
		p := lv.EmbeddedPrefabs[i]
		if b.has(lv.EmbeddedPrefabHashIndexRange, i) {
			t := &p.EmbeddedPrefabTransform
			t.Hash, t.Transform, t.Up = m.id(), v.move(t.Transform, t.GroundMode&level.GroundHeight != 0), v.turn.Rotate(t.Up)
			if !drop(t.Transform, t.GroundMode) {
				out.EmbeddedPrefabs = append(out.EmbeddedPrefabs, p)
			}
		}
	}
	for i := range lv.Particles {
		p := lv.Particles[i]
		if b.has(lv.ParticleHashIndexRange, i) {
			if p.Transform = v.move(p.Transform, false); !drop(p.Transform, 0) {
				out.Particles = append(out.Particles, p)
			}
		}
	}
	for i := range lv.NestedLevels {
		n := &lv.NestedLevels[i]
		if inner := m.load(n.Path, 0); inner != nil && depth < 10 {
			t := v.move(n.Transform, false)
			m.unpack(inner, mover{t.PositionVec, t.RotationVec.Quat()}, depth+1, clear)
		}
	}
}

// isGround says whether a unit is a block's own ground, which is part of the map's by now.
func (m *maker) isGround(name stingray.Hash) bool {
	is, ok := m.ground[name]
	if !ok {
		data, exists, err := m.read(stingray.NewFileID(name, typeUnit), stingray.DataMain)
		if err == nil && exists {
			info, err := unit.LoadInfo(bytes.NewReader(data))
			is = err == nil && len(info.TerrainInfos) != 0
		}
		m.ground[name] = is
	}
	return is
}

var (
	groundUnit  = stingray.NewFileID(stingray.Sum("sample mission/ground"), typeUnit)
	groundPaint = stingray.NewFileID(stingray.Sum("sample mission/ground paint"), typeTexture)
)

// writeGround makes the map's ground a terrain unit like the game's: some block's ground unit
// with another terrain in it.
func (m *maker) writeGround(paint []unit.TerrainPaint) error {
	mould := m.out.files[groundUnit][stingray.DataMain]
	if mould == nil {
		return fmt.Errorf("none of the building blocks for %v are in this game build", m.Planet.Setup())
	}
	info, err := unit.LoadInfo(bytes.NewReader(mould))
	if err != nil {
		return err
	}
	const tall = 1000 // metres, as in the game's own
	side, half := m.Size*perMetre+1, float32(m.Size)/2
	heights := make([]byte, 0, 2*side*side)
	for i := range side * side {
		h := m.height[(i/side+margin*perMetre)*m.n+i%side+margin*perMetre]
		heights = binary.LittleEndian.AppendUint16(heights, uint16(sat(h/tall+0.5)*65535+0.5))
	}
	t := info.TerrainInfos[0]
	t.Min, t.Max = mgl32.Vec3{-half, -half, 0}, mgl32.Vec3{half, half, tall}
	t.QuadtreeNodes, t.HeightmapData = nil, heights
	painted := false
	for i := range t.Textures {
		t.Textures[i].Resolution = uint32(side)
		if name, ok := t.PaintTexture(); ok && t.Textures[i].Path == name {
			t.Textures[i].Path = groundPaint.Name
			painted = true
		}
	}
	if !painted {
		return fmt.Errorf("the ground of the building blocks has no paint")
	}
	m.out.files[groundUnit] = map[stingray.DataType][]byte{stingray.DataMain: unit.WithTerrain(mould, t)}
	m.out.files[groundPaint] = map[stingray.DataType][]byte{stingray.DataGPU: unit.WriteTerrainPaint(paint)}
	return nil
}

// Overlay reads the map's own files where they exist and the game's otherwise.
func (m *Mission) Overlay(read planet_look.Read) planet_look.Read {
	return func(id stingray.FileID, typ stingray.DataType) ([]byte, bool, error) {
		if data, ok := m.File(id, typ); ok {
			return data, true, nil
		} else if m.Has(id) {
			return nil, false, nil
		}
		return read(id, typ)
	}
}

// Files are the files that only exist for this map.
func (m *Mission) Files() map[stingray.FileID]map[stingray.DataType][]byte {
	return maps.Clone(m.files)
}

// locationFolder is where the places of interest any planet can have are.
const locationFolder = "content/env_shared/stamps/locations/exploration/gen_"

// FindLocations lists the places of interest in a game build, in a fixed order.
func FindLocations(names map[stingray.Hash]string, exists func(stingray.FileID) bool) (found []stingray.Hash) {
	for h, name := range names {
		if strings.HasPrefix(name, locationFolder) && exists(stingray.NewFileID(h, typeLevel)) {
			found = append(found, h)
		}
	}
	slices.SortFunc(found, func(a, b stingray.Hash) int { return a.Cmp(b) })
	return found
}

// Ground is the map's ground and its paint. read reads the game's files.
func (m *Mission) Ground(read planet_look.Read) (*unit.TerrainInfo, *planet_look.Paint) {
	info, err := unit.LoadInfo(bytes.NewReader(m.files[groundUnit][stingray.DataMain]))
	if err != nil || len(info.TerrainInfos) == 0 {
		return nil, nil // cannot be: writeGround made it
	}
	t := &info.TerrainInfos[0]
	return t, planet_look.LoadPaint(t, m.Overlay(read))
}
