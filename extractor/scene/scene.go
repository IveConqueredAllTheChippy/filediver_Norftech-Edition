// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

// Package scene exports levels and prefabs as models (fork, FORK.md 157-159). It follows the
// same rules as the preview's Level view: layers by planet, enemy and difficulty, one outcome
// of random prefabs, intact or wrecked things, objects standing on the terrain, material
// swaps, the planet's rocks, ground and colours, and decals lying on what they are thrown on.
package scene

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"maps"
	"math/rand/v2"
	"path"
	"slices"
	"strings"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/qmuntal/gltf"
	datalib "github.com/xypwn/filediver/datalibrary"
	"github.com/xypwn/filediver/extractor"
	extr_material "github.com/xypwn/filediver/extractor/material"
	"github.com/xypwn/filediver/extractor/plainlook"
	"github.com/xypwn/filediver/extractor/planet_look"
	extr_unit "github.com/xypwn/filediver/extractor/unit"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/level"
	"github.com/xypwn/filediver/stingray/prefab"
	"github.com/xypwn/filediver/stingray/unit"
	"github.com/xypwn/filediver/stingray/unit/material"
)

var (
	typeUnit      = stingray.Sum("unit")
	typeLevel     = stingray.Sum("level")
	typePrefab    = stingray.Sum("prefab")
	typeSpeedtree = stingray.Sum("speedtree")
)

// maxDepth is how deep levels in levels and prefabs in prefabs are followed.
const maxDepth = 10

type builder struct {
	ctx    *extractor.Context
	doc    *gltf.Document
	opts   *extr_material.ImageOptions
	choice level.Choice
	ground extr_unit.TerrainScene
	baker  *plainlook.Baker

	models  map[string]*model
	units   map[stingray.Hash]*unit.Info
	terrain []terrain
	decals  []decal
	placed  []placed
	missing map[stingray.FileID]bool
	depth   int

	done, total int
}

// terrain is a placed ground to stand things on.
type terrain struct {
	info   unit.TerrainInfo
	matrix mgl32.Mat4 // to the scene, glTF axes
}

// place is where something goes: a node, with where that node is in the scene.
type place struct {
	node  uint32
	world mgl32.Mat4
}

// pose is a position, rotation and scale in glTF axes.
type pose struct {
	t mgl32.Vec3
	r mgl32.Quat
	s mgl32.Vec3
}

func poseOf(t stingray.Transform) pose {
	p, r, s := t.ToGLTF()
	return pose{p, r.Quat().Normalize(), s}
}

func (p pose) matrix() mgl32.Mat4 {
	return mgl32.Translate3D(p.t.Elem()).Mul4(p.r.Mat4()).Mul4(mgl32.Scale3D(p.s.Elem()))
}

// Convert exports the level or prefab ctx is for.
func Convert(ctx *extractor.Context, gltfDoc *gltf.Document) error {
	data, err := ctx.Read(ctx.FileID(), stingray.DataMain)
	if err != nil {
		return err
	}
	name := ctx.LookupHash(ctx.FileID().Name)
	if ctx.FileID().Type != typeLevel {
		pf, err := prefab.Load(bytes.NewReader(data))
		if err != nil {
			return err
		}
		return convert(ctx, gltfDoc, name, nil, nil, pf, level.Choice{})
	}
	lv, err := level.LoadLevel(bytes.NewReader(data), ctx.EntityVarMapping())
	if err != nil {
		return err
	}
	return convert(ctx, gltfDoc, name, lv, level.LightChanges(data), nil, chooseLayers(ctx, lv))
}

// ConvertLevel exports a level that is not a file (fork, FORK.md 260). lights are its
// changes to the lights of its units.
func ConvertLevel(ctx *extractor.Context, gltfDoc *gltf.Document, name string, lv *level.Level, lights map[int][]unit.Light, choice level.Choice) error {
	return convert(ctx, gltfDoc, name, lv, lights, nil, choice)
}

// convert exports either a level or a prefab.
func convert(ctx *extractor.Context, gltfDoc *gltf.Document, name string, lv *level.Level, lights map[int][]unit.Light, pf *prefab.Prefab, choice level.Choice) (err error) {
	b := &builder{
		doc:    extractor.GetDocument(ctx, gltfDoc),
		models: map[string]*model{}, units: map[stingray.Hash]*unit.Info{}, missing: map[stingray.FileID]bool{},
	}
	if b.opts, err = extr_material.GetImageOpts(ctx); err != nil {
		return err
	}
	isLevel := lv != nil
	cfg := ctx.Config()
	b.ctx = ctx

	if isLevel {
		b.choice = choice
		b.total = len(lv.Units) + len(lv.Prefabs) + len(lv.EmbeddedPrefabs) + len(lv.Speedtrees) + len(lv.NestedLevels)
		cfg.Model.NoBones = true
	} else {
		b.total = len(pf.Units) + len(pf.NestedPrefabs) + len(pf.Trees)
	}
	b.ground.Scene = planet_look.Scene{Path: name, Enemy: b.choice.Faction}
	look, err := planet_look.LookFor(ctx, b.choice.Biome, name)
	if err != nil {
		ctx.Warnf("planet: %v; exporting without one", err)
	} else {
		b.ground.Look = look
		if planet_look.ChosenPlanet(ctx) == nil {
			b.ctx = look.Dress(b.ctx)
		}
	}
	cfg.Model.EnableAnimations = false
	b.ctx = b.ctx.WithConfig(cfg)
	b.baker = plainlook.New(b.ctx, b.doc, b.opts, func() *planet_look.Look { return look })

	keep := slices.Clone(b.doc.Scenes[0].Nodes)
	extras := map[string]any{"level_or_prefab": name}
	if look != nil {
		extras["planet"] = look.Planet.Setup()
	}
	if isLevel {
		extras["filediver_daylight"] = 1 // for the Blender importer
		extras["biome"], extras["enemy"], extras["difficulty"] = b.choice.Biome, b.choice.Faction, b.choice.Difficulty
	}
	root := b.node(path.Base(name), nil, nil, extras)
	if isLevel {
		err = b.level(lights, lv, root)
	} else {
		err = b.prefab(pf, root, 0)
	}
	if err != nil {
		return err
	}
	if len(b.placed) == 0 && len(b.missing) != 0 {
		return fmt.Errorf("none of the %v files it is made of can be exported", len(b.missing))
	}
	b.layDecals(root)
	b.doc.Scenes[0].Nodes = append(keep, root.node)
	b.finish()

	if gltfDoc == nil {
		kind := "prefab"
		if isLevel {
			kind = "level"
		}
		if cfg.Model.Format != "blend" {
			extractor.DropSparePictures(b.doc)
		}
		if err := extractor.SaveDocument(b.ctx, b.doc, kind, cfg.Model.Format); err != nil {
			return err
		}
	}
	ctx.Statusf("Done")
	return nil
}

// enemies are the layer tags of the enemies by their names in the config.
var enemies = map[string]string{"bugs": "bugs", "bots": "cyborg", "illuminate": "illuminate", "none": ""}

// chooseLayers says what a level is exported for: what the config asks for, and otherwise
// what the level has most to show for.
func chooseLayers(ctx *extractor.Context, lv *level.Level) level.Choice {
	counts := lv.LayerCounts()
	c := level.DefaultChoice(lv.Layers, func(l *level.Layer) int { return counts[l.Name] })
	cfg := ctx.Config().Level
	if tag, ok := enemies[cfg.Enemy]; ok {
		c.Faction = tag
	}
	if cfg.Difficulty != 0 {
		c.Difficulty = cfg.Difficulty
	}
	if planet := planet_look.ChosenPlanet(ctx); planet != nil {
		var has []string
		for i := range lv.Layers {
			has = append(has, lv.Layers[i].Biomes()...)
		}
		for _, biome := range datalib.BiomesOfSetup(planet.Setup()) {
			if slices.Contains(has, biome) {
				c.Biome = biome
				break
			}
		}
	}
	return c
}

// node adds a node without a mesh. at nil: where the parent is.
func (b *builder) node(name string, in *place, at *pose, extras map[string]any) place {
	idx := uint32(len(b.doc.Nodes))
	if extras == nil {
		extras = map[string]any{}
	}
	extras["node"] = idx // the Blender importer finds the parents of copies by it
	n := &gltf.Node{Name: name, Extras: extras}
	b.doc.Nodes = append(b.doc.Nodes, n)
	p := place{idx, mgl32.Ident4()}
	if in != nil {
		p.world = in.world
		b.doc.Nodes[in.node].Children = append(b.doc.Nodes[in.node].Children, idx)
	}
	if at != nil {
		setPose(n, *at)
		p.world = p.world.Mul4(at.matrix())
	}
	return p
}

func setPose(n *gltf.Node, p pose) {
	n.Translation, n.Rotation, n.Scale = p.t, p.r.V.Vec4(p.r.W), p.s
}

func (b *builder) step(what string) error {
	if err := b.ctx.Ctx().Err(); err != nil {
		return err
	}
	if b.depth == 0 && b.total > 0 {
		b.done++
		b.ctx.Statusf("%.0f%% - %v", 100*float32(b.done)/float32(b.total), what)
	}
	return nil
}

// lost notes a file that cannot be exported, once.
func (b *builder) lost(id stingray.FileID, err error) {
	if !b.missing[id] {
		b.missing[id] = true
		b.ctx.Warnf("left out %v.%v: %v", b.ctx.LookupHash(id.Name), b.ctx.LookupHash(id.Type), err)
	}
}

func (b *builder) read(name, typ stingray.Hash) ([]byte, error) {
	id := b.ctx.OverrideAsset(stingray.NewFileID(name, typ))
	if !b.ctx.Exists(id, stingray.DataMain) {
		return nil, errors.New("not in this game build")
	}
	return b.ctx.Read(id, stingray.DataMain)
}

// unit is a unit's file, nil if it cannot be read.
func (b *builder) unit(name stingray.Hash) *unit.Info {
	info, ok := b.units[name]
	if !ok {
		data, err := b.read(name, typeUnit)
		if err == nil {
			info, err = unit.LoadInfo(bytes.NewReader(data))
		}
		if err != nil {
			info = nil
			b.lost(stingray.NewFileID(name, typeUnit), err)
		}
		b.units[name] = info
	}
	return info
}

// stand puts an object of a level on the terrain, if the file says so.
func (b *builder) stand(in place, p pose, g level.Grounding) pose {
	if g.Mode&level.GroundHeight == 0 {
		return p
	}
	axes, axesBack := stingray.ToGLTFMatrix, stingray.ToGLTFMatrix.Inv()
	at := axesBack.Mul4(in.world).Mul4x1(p.t.Vec4(1)).Vec3()
	for _, t := range b.terrain {
		lift, tilt, ok := t.info.Stand(axesBack.Mul4(t.matrix).Mul4(axes), at, g.Up, g.Mode&level.GroundTilt != 0)
		if !ok {
			continue
		}
		p.t = p.t.Add(in.world.Inv().Mul4(axes).Mul4x1(lift.Vec4(0)).Vec3())
		if tilt != mgl32.QuatIdent() {
			tilt = axes.Mul4x1(tilt.V.Vec4(tilt.W)).Quat()
			turn := mgl32.Mat4ToQuat(in.world)
			p.r = turn.Inverse().Mul(tilt).Mul(turn).Mul(p.r).Normalize()
		}
		return p
	}
	return p
}

// level places everything of a level under a node.
func (b *builder) level(lights map[int][]unit.Light, lv *level.Level, in place) error {
	if b.depth >= maxDepth {
		return nil
	}
	b.outlines(lv, in)
	fits := map[stingray.ThinHash]bool{}
	nodes := map[stingray.ThinHash]place{}
	layers := map[stingray.ThinHash]*level.Layer{}
	for i := range lv.Layers {
		l := &lv.Layers[i]
		fits[l.Name], layers[l.Name] = l.Fits(b.choice) || b.ctx.Config().Level.AllLayers, l
	}
	// in finds the node of the layer an object is in; false if the layer stays out.
	layerOf := func(ranges []level.HashIndexRange, i int) (place, bool) {
		name, ok := level.LayerAt(ranges, i)
		if !ok {
			return in, true
		}
		if use, listed := fits[name]; listed && !use {
			return in, false
		}
		n, ok := nodes[name]
		if !ok {
			extras := map[string]any{"layer": b.ctx.LookupThinHash(name)}
			if l := layers[name]; l != nil && len(l.Tags) != 0 {
				var tags []string
				for _, t := range l.Tags {
					tags = append(tags, b.ctx.LookupThinHash(t))
				}
				extras["layer_tags"] = strings.Join(tags, ", ")
			}
			n = b.node(b.ctx.LookupThinHash(name), &in, nil, extras)
			nodes[name] = n
		}
		return n, true
	}

	if b.depth == 0 { // first the ground, so that things can stand on it
		for i := range lv.Units {
			u := &lv.Units[i]
			if _, ok := layerOf(lv.UnitHashIndexRange, i); !ok {
				continue
			}
			if info := b.unit(u.Hash); info != nil {
				for _, t := range info.TerrainInfos {
					b.terrain = append(b.terrain, terrain{t, in.world.Mul4(poseOf(u.Transform).matrix())})
				}
			}
		}
	}

	for i := range lv.Units {
		u := &lv.Units[i]
		if err := b.step(b.ctx.LookupHash(u.Hash) + ".unit"); err != nil {
			return err
		}
		to, ok := layerOf(lv.UnitHashIndexRange, i)
		if !ok {
			continue
		}
		swaps := lv.MaterialOverrides[i]
		if u.Material.Value != 0 {
			if swaps = maps.Clone(swaps); swaps == nil {
				swaps = map[stingray.ThinHash]stingray.Hash{}
			}
			swaps[stingray.ThinHash{}] = u.Material // slot 0: every slot
		}
		extras := map[string]any{}
		for _, e := range lv.Metadata[i] {
			extras[e.Key(b.ctx.LookupThinHash)] = e.Value()
		}
		b.placeUnit(u.Hash, swaps, to, b.stand(to, poseOf(u.Transform), u.Grounding), u.Name, extras, lights[i])
	}
	for _, plant := range lv.Speedtrees {
		if err := b.step(b.ctx.LookupHash(plant.Hash) + ".speedtree"); err != nil {
			return err
		}
		for i := range plant.Transforms {
			t := &plant.Transforms[i]
			if to, ok := layerOf(plant.Layers, i); ok {
				b.placePlant(plant.Hash, to, b.stand(to, poseOf(t.Placement()), t.Grounding))
			}
		}
	}
	for i := range lv.Prefabs {
		p := &lv.Prefabs[i]
		if err := b.step(b.ctx.LookupHash(p.Path) + ".prefab"); err != nil {
			return err
		}
		if to, ok := layerOf(lv.PrefabHashIndexRange, i); ok {
			b.placePrefab(p.Path, p.Name, to, b.stand(to, poseOf(p.Transform), p.Grounding()), p.Name.Value)
		}
	}
	for i := range lv.EmbeddedPrefabs {
		p := &lv.EmbeddedPrefabs[i]
		if err := b.step("prefab"); err != nil {
			return err
		}
		to, ok := layerOf(lv.EmbeddedPrefabHashIndexRange, i)
		if !ok {
			continue
		}
		at := b.stand(to, poseOf(p.EmbeddedPrefabTransform.Transform), p.Grounding())
		id := p.EmbeddedPrefabTransform.Hash
		b.depth++
		err := b.prefab(&p.Prefab, b.node(path.Base(b.ctx.LookupHash(id)), &to, &at, nil), id.Value)
		b.depth--
		if err != nil {
			return err
		}
	}
	for i := range lv.Particles {
		p := &lv.Particles[i]
		if to, ok := layerOf(lv.ParticleHashIndexRange, i); ok {
			at := poseOf(p.Transform)
			b.node(path.Base(b.ctx.LookupHash(p.Hash))+" (effect)", &to, &at, map[string]any{"particles": b.ctx.LookupHash(p.Hash)})
		}
	}
	for i := range lv.NestedLevels {
		n := &lv.NestedLevels[i]
		if err := b.step(b.ctx.LookupHash(n.Path) + ".level"); err != nil {
			return err
		}
		id := stingray.NewFileID(n.Path, typeLevel)
		data, err := b.read(n.Path, typeLevel)
		var nested *level.Level
		if err == nil {
			nested, err = level.LoadLevel(bytes.NewReader(data), b.ctx.EntityVarMapping())
		}
		if err != nil {
			b.lost(id, err)
			continue
		}
		at := poseOf(n.Transform)
		name := b.ctx.LookupHash(n.Path)
		b.depth++
		err = b.level(level.LightChanges(data), nested, b.node(path.Base(name), &in, &at, map[string]any{"level": name}))
		b.depth--
		if err != nil {
			return err
		}
	}
	return nil
}

// placePrefab places a prefab file. seed picks its random outcome.
func (b *builder) placePrefab(file, name stingray.Hash, in place, at pose, seed uint64) {
	if b.depth >= maxDepth {
		return
	}
	data, err := b.read(file, typePrefab)
	var p *prefab.Prefab
	if err == nil {
		p, err = prefab.Load(bytes.NewReader(data))
	}
	if err != nil {
		b.lost(stingray.NewFileID(file, typePrefab), err)
		return
	}
	full := b.ctx.LookupHash(file)
	b.depth++
	b.prefab(p, b.node(path.Base(full), &in, &at, map[string]any{"prefab": full}), seed)
	b.depth--
}

// prefab places what a prefab spawns under its node.
func (b *builder) prefab(p *prefab.Prefab, in place, seed uint64) error {
	// The same outcome as in the preview.
	spawned := p.Spawn(rand.New(rand.NewPCG(seed, 0)).Float32)
	for i := range p.Units {
		u := &p.Units[i]
		if err := b.step(b.ctx.LookupHash(u.Hash) + ".unit"); err != nil {
			return err
		}
		if spawned.Units[i] {
			b.placeUnit(u.Hash, p.Swaps[i], in, poseOf(u.Transform), u.Name, nil, nil)
		}
	}
	for i := range p.Trees {
		if err := b.step(b.ctx.LookupHash(p.Trees[i].Path) + ".speedtree"); err != nil {
			return err
		}
		if spawned.Trees[i] {
			b.placePlant(p.Trees[i].Path, in, poseOf(p.Trees[i].Placement()))
		}
	}
	for i := range p.NestedPrefabs {
		n := &p.NestedPrefabs[i]
		if err := b.step(b.ctx.LookupHash(n.Path) + ".prefab"); err != nil {
			return err
		}
		if spawned.Prefabs[i] {
			b.placePrefab(n.Path, n.Name, in, poseOf(n.Transform), seed*31+uint64(i)+1)
		}
	}
	return nil
}

// nameOf is what a placed object is called: its own name if known, or its file's.
func (b *builder) nameOf(own, file stingray.Hash) string {
	if n, ok := b.ctx.Hashes()[own]; ok && own.Value != 0 && n != "" {
		return path.Base(n)
	}
	return path.Base(b.ctx.LookupHash(file))
}

func (b *builder) placeUnit(file stingray.Hash, swaps map[stingray.ThinHash]stingray.Hash, in place, at pose, name stingray.Hash, extras map[string]any, changed []unit.Light) {
	full := b.ctx.LookupHash(file)
	if extras == nil {
		extras = map[string]any{}
	}
	extras["unit"] = full
	info := b.unit(file)
	if info == nil {
		return
	}
	if material.IsDecalBox(full) {
		n := b.node(b.nameOf(name, file), &in, &at, extras)
		extras["decal"] = true
		if !b.ctx.Config().Level.NoDecals {
			b.decals = append(b.decals, decal{info: info, swaps: swaps, in: n, name: b.nameOf(name, file)})
		}
		return
	}
	lit := place{node: in.node, world: in.world}
	b.placeLights(info, lit, at, changed)
	if !b.ctx.Config().Level.Markers && (level.IsHelperUnit(full, len(swaps) != 0) || level.IsSkyDome(full)) {
		extras["helper"] = true
		b.node(b.nameOf(name, file), &in, &at, extras)
		return
	}
	id := stingray.NewFileID(file, typeUnit)
	m, err := b.model(id, info, swaps)
	if err != nil {
		b.lost(id, err)
		return
	}
	b.placeModel(m, in, at, b.nameOf(name, file), extras)
}

func (b *builder) placePlant(file stingray.Hash, in place, at pose) {
	id := stingray.NewFileID(file, typeSpeedtree)
	if b.missing[id] {
		return
	}
	m, err := b.model(id, nil, nil)
	if err != nil {
		b.lost(id, err)
		return
	}
	b.placeModel(m, in, at, path.Base(b.ctx.LookupHash(file)), map[string]any{"speedtree": b.ctx.LookupHash(file)})
}

// placeLights adds a placed unit's lights next to it, with the level's changes to them.
func (b *builder) placeLights(info *unit.Info, in place, at pose, changed []unit.Light) {
	for _, l := range info.Lights {
		if int(l.BoneIndex) >= len(info.Bones) {
			continue
		}
		bone := l.BoneIndex
		for _, c := range changed {
			if c.NameHash == l.NameHash {
				l = c
				l.BoneIndex = bone
			}
		}
		if l.Intensity <= 0 {
			continue
		}
		m := at.matrix().Mul4(stingray.ToGLTFMatrix).Mul4(info.Bones[bone].Matrix)
		p := pose{t: m.Col(3).Vec3(), r: rotationOf(m), s: mgl32.Vec3{1, 1, 1}}
		holder := b.node(b.ctx.LookupThinHash(l.NameHash)+" (light)", &in, &p, nil)
		b.doc.Nodes[holder.node].Children = []uint32{extr_unit.AddLight(b.ctx, b.doc, l)}
	}
}

// rotationOf is the rotation of a matrix that may also scale.
func rotationOf(m mgl32.Mat4) mgl32.Quat {
	var axes [3]mgl32.Vec3
	for i := range axes {
		axes[i] = m.Col(i).Vec3()
		if l := axes[i].Len(); l > 0 {
			axes[i] = axes[i].Mul(1 / l)
		}
	}
	r := mgl32.Mat3FromCols(axes[0], axes[1], axes[2])
	if r.Det() < 0 { // mirrored: turn one axis that lights do not care about
		r = mgl32.Mat3FromCols(axes[0].Mul(-1), axes[1], axes[2])
	}
	return mgl32.Mat4ToQuat(r.Mat4()).Normalize()
}

// swapKey names a unit with its material swaps.
func swapKey(id stingray.FileID, swaps map[stingray.ThinHash]stingray.Hash) string {
	var s strings.Builder
	fmt.Fprintf(&s, "%v.%v", id.Name, id.Type)
	for _, slot := range slices.SortedFunc(maps.Keys(swaps), func(a, b stingray.ThinHash) int { return cmp.Compare(a.Value, b.Value) }) {
		fmt.Fprintf(&s, " %v=%v", slot, swaps[slot])
	}
	return s.String()
}
