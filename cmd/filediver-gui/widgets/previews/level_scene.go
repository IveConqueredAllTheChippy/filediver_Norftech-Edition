// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package previews

// fork (FORK.md 151, 152, 154): loading of level and prefab scenes. LoadLevel, LoadPrefab and
// their helpers were in unit_preview.go; they now follow the level's layers, material swaps
// and ground heights, and a piece that cannot be loaded is left out and listed instead of
// stopping the whole scene.

import (
	"bytes"
	"cmp"
	"fmt"
	"maps"
	"math/rand/v2"
	"slices"
	"strings"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/entity"
	"github.com/xypwn/filediver/stingray/level"
	"github.com/xypwn/filediver/stingray/prefab"
	"github.com/xypwn/filediver/stingray/unit"
)

// scene is what the preview knows about the level or prefab on screen, besides its nodes.
type scene struct {
	path     string
	layers   []sceneLayer
	choice   level.Choice
	biomes   []string // the biomes and enemies the level has layers for
	factions []string
	showing  sceneMeshes

	prefabs     []scenePrefab // the placed ones with a choice of what they spawn
	variant     int32         // which random outcomes to show
	allVariants bool          // show every outcome at once

	grounds  []sceneGround
	grounded []groundedNode

	missing    []string // what could not be loaded, and why
	missingSet map[stingray.FileID]bool
	roles      map[stingray.FileID]map[string]unit.MeshRole
	helpers    map[stingray.FileID]bool // units that are not there to be looked at
	loading    int                      // depth of nested levels being loaded
}

// sceneMeshes picks which version of the units a scene shows.
type sceneMeshes uint8

const (
	sceneIntact    sceneMeshes = iota
	sceneDestroyed             // the wreck, for units that have one
)

// sceneLayer is a layer of the level on screen.
type sceneLayer struct {
	level.Layer
	name    string
	node    stingray.Hash // its node, zero if it holds nothing
	objects int
	forced  int8 // 1: switched on by hand, -1: off, 0: follows the choice
}

// sceneGround is a placed terrain, to stand things on.
type sceneGround struct {
	layer  stingray.ThinHash
	info   unit.TerrainInfo
	matrix mgl32.Mat4 // terrain to scene, both in glTF axes (y up)
}

// groundedNode is an object whose height the game counts from the terrain.
type groundedNode struct {
	node      stingray.Hash
	matrix    mgl32.Mat4 // as the file has it
	grounding level.Grounding
}

// layerNodeID is the node of a layer.
func layerNodeID(scope stingray.Hash, layer stingray.ThinHash, name string) stingray.FileID {
	hash := stingray.Sum(name)
	if scope.Value != 0 {
		hash = stingray.Sum(fmt.Sprintf("%v layer %v", scope, layer))
	} else if strings.HasPrefix(name, "0x") {
		hash = stingray.Hash{Value: uint64(layer.Value) << 32}
	}
	return stingray.NewFileID(hash, stingray.Sum("collection"))
}

func (pv *UnitPreviewState) startScene(id stingray.Hash, entityInfo *entity.Entity) {
	if pv.nodes == nil {
		pv.nodes = make(map[stingray.Hash]unitPreviewNode)
	}
	pv.ml.SetEntity(entityInfo)
	pv.enableAnimation = false
	pv.maxViewDistance = 0.001
	pv.scene = &scene{
		path:       pv.lookupHash(id),
		showing:    defaultSceneMeshes,
		missingSet: map[stingray.FileID]bool{},
		roles:      map[stingray.FileID]map[string]unit.MeshRole{},
	}
}

// finishScene puts the children under a root node and works out what is shown.
func (pv *UnitPreviewState) finishScene(id stingray.FileID, children []stingray.FileID) error {
	pv.root = unitPreviewNode{
		name:     pv.lookupHash(id.Name),
		shown:    true,
		matrix:   mgl32.Ident4(),
		children: children,
	}
	pv.rootHash = id
	if old := pv.sceneBefore; old != nil {
		s := pv.scene
		s.showing, s.variant, s.allVariants = old.showing, old.variant, old.allVariants
		for i := range s.layers {
			if i < len(old.layers) {
				s.layers[i].forced = old.layers[i].forced
			}
		}
	}
	pv.applySceneMeshes()
	pv.applyVariants()
	pv.applyLayers()
	pv.findSceneHelpers()
	pv.classifySkyUnits() // fork: sky spheres (FORK.md 93)
	pv.maxViewDistance = pv.getMaxZoom(pv.root, pv.rootHash, false)
	return pv.finalizeObjectMaterials()
}

func (pv *UnitPreviewState) LoadLevel(fileID stingray.Hash, mainData []byte, entityInfo *entity.Entity) error {
	levelInfo, err := level.LoadLevel(bytes.NewReader(mainData), nil)
	if err != nil {
		return err
	}
	pv.startScene(fileID, entityInfo)

	counts := levelInfo.LayerCounts()
	choice := level.DefaultChoice(levelInfo.Layers, func(l *level.Layer) int { return counts[l.Name] })
	if wantedBiome != "" {
		choice.Biome = wantedBiome
	}
	if pv.sceneBefore != nil {
		choice = pv.sceneBefore.choice
	}
	pv.scene.choice = choice
	pv.usePlanet(choice.Biome, pv.scene.path)
	children := pv.loadLevelInfo(fileID, stingray.Hash{}, levelInfo)
	if len(pv.objects) == 0 && len(pv.scene.missing) != 0 {
		return fmt.Errorf("nothing in %v.level can be shown: %v", pv.lookupHash(fileID), pv.scene.missing[0])
	}
	return pv.finishScene(stingray.NewFileID(fileID, LEVEL), children)
}

// maxNestedLevels is how deep levels in levels and prefabs in prefabs are followed.
const maxNestedLevels = 10

// loadLevelInfo makes the nodes of a level and returns the top ones: one per layer that
// holds anything, and the objects in no layer. scope is zero for the level opened, and the
// placement's id for a level placed in it, whose layers are fixed by the choice.
func (pv *UnitPreviewState) loadLevelInfo(fileID, scope stingray.Hash, info *level.Level) []stingray.FileID {
	var children []stingray.FileID
	inLayer := make(map[stingray.ThinHash][]stingray.FileID)
	place := func(ranges []level.HashIndexRange, i int, child stingray.FileID) {
		if layer, ok := level.LayerAt(ranges, i); ok {
			inLayer[layer] = append(inLayer[layer], child)
		} else {
			children = append(children, child)
		}
	}
	ground := func(node stingray.Hash, matrix mgl32.Mat4, g level.Grounding) {
		if g.Mode&level.GroundHeight != 0 && scope.Value == 0 {
			pv.scene.grounded = append(pv.scene.grounded, groundedNode{node, matrix, g})
		}
	}

	for idx, placed := range info.Units {
		swaps := info.MaterialOverrides[idx]
		if placed.Material.Value != 0 {
			swaps = maps.Clone(swaps)
			if swaps == nil {
				swaps = map[stingray.ThinHash]stingray.Hash{}
			}
			swaps[stingray.ThinHash{}] = placed.Material // slot 0: every slot (swappedMaterial)
		}
		unitID, ok := pv.loadSceneUnit(placed.Hash, swaps)
		if !ok {
			continue
		}
		place(info.UnitHashIndexRange, idx, stingray.NewFileID(placed.UUID, stingray.Hash{}))
		pv.nodes[placed.UUID] = unitPreviewNode{
			name:     pv.lookupHash(placed.Name),
			shown:    true,
			matrix:   placed.Matrix(),
			children: []stingray.FileID{unitID},
			parent:   fileID,
		}
		ground(placed.UUID, placed.Matrix(), placed.Grounding)
		if terrain, ok := pv.terrainOf[unitID]; ok && scope.Value == 0 {
			layer, _ := level.LayerAt(info.UnitHashIndexRange, idx)
			for _, t := range terrain {
				pv.scene.grounds = append(pv.scene.grounds, sceneGround{layer, t, placed.Matrix()})
			}
		}
	}

	for _, plant := range info.Speedtrees {
		plantID, ok := pv.loadScenePlant(plant.Hash)
		if !ok {
			continue
		}
		for idx, transform := range plant.Transforms {
			name := pv.lookupHash(plant.Hash) + fmt.Sprintf(" instance %v", idx)
			node := stingray.Sum(name)
			place(plant.Layers, idx, stingray.NewFileID(node, stingray.Hash{}))
			placedAt := transform.Placement()
			pv.nodes[node] = unitPreviewNode{
				name:     name,
				shown:    true,
				matrix:   placedAt.Matrix(),
				children: []stingray.FileID{plantID},
				parent:   fileID,
			}
			ground(node, placedAt.Matrix(), transform.Grounding)
		}
	}

	for idx, placed := range info.Prefabs {
		nested, ok := pv.loadScenePrefab(placed.Path, placed.Name)
		if !ok {
			continue
		}
		place(info.PrefabHashIndexRange, idx, stingray.NewFileID(placed.Name, stingray.Hash{}))
		pv.nodes[placed.Name] = unitPreviewNode{
			name:     pv.lookupHash(placed.Name),
			shown:    true,
			matrix:   placed.Matrix(),
			children: nested,
			parent:   fileID,
		}
		ground(placed.Name, placed.Matrix(), placed.Grounding())
	}

	for idx := range info.EmbeddedPrefabs {
		placed := &info.EmbeddedPrefabs[idx]
		id := placed.EmbeddedPrefabTransform.Hash
		place(info.EmbeddedPrefabHashIndexRange, idx, stingray.NewFileID(id, stingray.Hash{}))
		pv.nodes[id] = unitPreviewNode{
			name:     pv.lookupHash(id),
			shown:    true,
			matrix:   placed.Matrix(),
			children: pv.loadPrefabInfo(id, &placed.Prefab),
			parent:   fileID,
		}
		ground(id, placed.Matrix(), placed.Grounding())
	}

	for _, placed := range info.NestedLevels {
		id := stingray.NewFileID(placed.Path, LEVEL)
		if pv.scene.loading >= maxNestedLevels {
			break
		}
		data, exists, err := pv.getResource(id, stingray.DataMain)
		if err != nil || !exists {
			pv.sceneMissing(id, err)
			continue
		}
		nested, err := level.LoadLevel(bytes.NewReader(data), nil)
		if err != nil {
			pv.sceneMissing(id, err)
			continue
		}
		pv.scene.loading++
		nestedChildren := pv.loadLevelInfo(placed.Path, placed.Name, nested)
		pv.scene.loading--
		children = append(children, stingray.NewFileID(placed.Name, stingray.Hash{}))
		pv.nodes[placed.Name] = unitPreviewNode{
			name:     pv.lookupHash(placed.Path),
			shown:    true,
			matrix:   placed.Matrix(),
			children: nestedChildren,
			parent:   fileID,
		}
	}

	// The layers, in the file's order; then any layer the table does not have.
	layers := slices.Clone(info.Layers)
	for _, h := range slices.SortedFunc(maps.Keys(inLayer), stingray.ThinHash.Cmp) {
		if !slices.ContainsFunc(layers, func(l level.Layer) bool { return l.Name == h }) {
			layers = append(layers, level.Layer{Name: h})
		}
	}
	for _, l := range layers {
		sl := sceneLayer{Layer: l, name: pv.lookupThinHash(l.Name), objects: len(inLayer[l.Name])}
		if members, ok := inLayer[l.Name]; ok {
			id := layerNodeID(scope, l.Name, sl.name)
			sl.node = id.Name
			pv.nodes[id.Name] = unitPreviewNode{
				name:     sl.name,
				shown:    l.Fits(pv.scene.choice),
				matrix:   mgl32.Ident4(),
				children: members,
				parent:   fileID,
			}
			children = append(children, id)
			delete(inLayer, l.Name)
		}
		if scope.Value != 0 {
			continue
		}
		pv.scene.layers = append(pv.scene.layers, sl)
		pv.scene.biomes = append(pv.scene.biomes, l.Biomes()...)
		pv.scene.factions = append(pv.scene.factions, l.Factions()...)
	}
	for _, list := range []*[]string{&pv.scene.biomes, &pv.scene.factions} {
		slices.Sort(*list)
		*list = slices.Compact(*list)
	}
	return children
}

func (pv *UnitPreviewState) LoadPrefab(fileID stingray.Hash, mainData []byte, entityInfo *entity.Entity) error {
	pv.startScene(fileID, entityInfo)
	pv.usePlanet("", pv.scene.path)
	info, err := prefab.Load(bytes.NewReader(mainData))
	if err != nil {
		return err
	}
	children := pv.loadPrefabInfo(fileID, info)
	if len(pv.objects) == 0 && len(pv.scene.missing) != 0 {
		return fmt.Errorf("nothing in %v.prefab can be shown: %v", pv.lookupHash(fileID), pv.scene.missing[0])
	}
	return pv.finishScene(stingray.NewFileID(fileID, PREFAB), children)
}

// scenePrefab is a placed prefab, for picking which of its random things show.
type scenePrefab struct {
	info                   *prefab.Prefab
	seed                   uint64
	units, prefabs, plants []stingray.Hash // their nodes, zero for what could not be loaded
}

// loadPrefabInfo makes the nodes of a prefab placed as node parent. The nodes have ids of
// their own in every placement, so that each can show another random outcome.
func (pv *UnitPreviewState) loadPrefabInfo(parent stingray.Hash, info *prefab.Prefab) []stingray.FileID {
	if pv.scene.loading >= maxNestedLevels {
		return nil
	}
	pv.scene.loading++
	defer func() { pv.scene.loading-- }()
	placed := scenePrefab{
		info: info, seed: parent.Value,
		units:   make([]stingray.Hash, len(info.Units)),
		prefabs: make([]stingray.Hash, len(info.NestedPrefabs)),
		plants:  make([]stingray.Hash, len(info.Trees)),
	}
	var contents []stingray.FileID
	add := func(kind string, i int, name string, matrix mgl32.Mat4) stingray.Hash {
		id := stingray.Sum(fmt.Sprintf("%v %v %v", parent, kind, i))
		contents = append(contents, stingray.NewFileID(id, stingray.Hash{}))
		pv.nodes[id] = unitPreviewNode{name: name, shown: true, matrix: matrix, parent: parent}
		return id
	}
	setChildren := func(id stingray.Hash, children []stingray.FileID) {
		node := pv.nodes[id]
		node.children = children
		pv.nodes[id] = node
	}
	for i := range info.Units {
		u := &info.Units[i]
		if unitID, ok := pv.loadSceneUnit(u.Hash, info.Swaps[i]); ok {
			placed.units[i] = add("unit", i, pv.lookupHash(cmp.Or(u.Name, u.Hash)), u.Matrix())
			setChildren(placed.units[i], []stingray.FileID{unitID})
		}
	}
	for i := range info.NestedPrefabs {
		p := &info.NestedPrefabs[i]
		id := add("prefab", i, pv.lookupHash(cmp.Or(p.Name, p.Path)), p.Matrix())
		children, ok := pv.loadScenePrefab(p.Path, id)
		if !ok {
			delete(pv.nodes, id)
			contents = contents[:len(contents)-1]
			continue
		}
		placed.prefabs[i] = id
		setChildren(id, children)
	}
	for i := range info.Trees {
		t := &info.Trees[i]
		if plantID, ok := pv.loadScenePlant(t.Path); ok {
			at := t.Placement()
			placed.plants[i] = add("plant", i, pv.lookupHash(t.Path), at.Matrix())
			setChildren(placed.plants[i], []stingray.FileID{plantID})
		}
	}
	if len(info.Choices) != 0 {
		pv.scene.prefabs = append(pv.scene.prefabs, placed)
	}
	return contents
}

// applyVariants shows one outcome of every random group in the prefabs, as the game would
// spawn it. scene.variant gives another set of outcomes.
func (pv *UnitPreviewState) applyVariants() {
	if pv.scene == nil {
		return
	}
	for i := range pv.scene.prefabs {
		p := &pv.scene.prefabs[i]
		roll := rand.New(rand.NewPCG(p.seed, uint64(pv.scene.variant)))
		spawned := p.info.Spawn(roll.Float32)
		for _, list := range []struct {
			nodes []stingray.Hash
			shown []bool
		}{{p.units, spawned.Units}, {p.prefabs, spawned.Prefabs}, {p.plants, spawned.Trees}} {
			for j, id := range list.nodes {
				if node, ok := pv.nodes[id]; ok && id.Value != 0 {
					node.shown = list.shown[j] || pv.scene.allVariants
					pv.nodes[id] = node
				}
			}
		}
	}
}

// sceneMissing notes a file the scene uses and could not load, once.
func (pv *UnitPreviewState) sceneMissing(id stingray.FileID, err error) {
	if pv.scene == nil || pv.scene.missingSet[id] {
		return
	}
	pv.scene.missingSet[id] = true
	why := "not in this game build"
	if err != nil {
		why = err.Error()
	}
	pv.scene.missing = append(pv.scene.missing, fmt.Sprintf("%v.%v: %v", pv.lookupHash(id.Name), pv.lookupHash(id.Type), why))
}

// loadSceneUnit loads a unit once per set of material swaps and returns the id its objects
// are under; false if it cannot be loaded.
func (pv *UnitPreviewState) loadSceneUnit(name stingray.Hash, swaps map[stingray.ThinHash]stingray.Hash) (stingray.FileID, bool) {
	source := stingray.NewFileID(name, UNIT)
	id := source
	if len(swaps) != 0 {
		id = stingray.NewFileID(swapVariantID(name, swaps), UNIT)
	}
	if _, contains := pv.objects[id]; contains {
		return id, true
	}
	if pv.scene != nil && pv.scene.missingSet[source] {
		return id, false
	}
	mainData, exists, err := pv.getResource(source, stingray.DataMain)
	if err != nil || !exists {
		pv.sceneMissing(source, err)
		return id, false
	}
	// Some units have no GPU data but a terrain or a geometry group.
	gpuData, _, _ := pv.getResource(source, stingray.DataGPU)
	if id != source {
		if pv.riderAlias == nil {
			pv.riderAlias = map[stingray.FileID]stingray.FileID{}
		}
		pv.riderAlias[id] = source
		if pv.materialSwaps == nil {
			pv.materialSwaps = map[stingray.FileID]map[stingray.ThinHash]stingray.Hash{}
		}
		pv.materialSwaps[id] = swaps
	}
	if err := pv.loadUnit(id, mainData, gpuData); err != nil {
		pv.sceneMissing(source, err)
		_, contains := pv.objects[id]
		return id, contains
	}
	return id, true
}

// swapVariantID is a made-up id for a unit with material swaps.
func swapVariantID(name stingray.Hash, swaps map[stingray.ThinHash]stingray.Hash) stingray.Hash {
	var b strings.Builder
	fmt.Fprintf(&b, "%v", name)
	for _, slot := range slices.SortedFunc(maps.Keys(swaps), stingray.ThinHash.Cmp) {
		fmt.Fprintf(&b, " %v=%v", slot, swaps[slot])
	}
	return stingray.Sum(b.String())
}

func (pv *UnitPreviewState) loadScenePlant(name stingray.Hash) (stingray.FileID, bool) {
	id := stingray.NewFileID(name, SPEEDTREE)
	if _, contains := pv.objects[id]; contains {
		return id, true
	}
	mainData, exists, err := pv.getResource(id, stingray.DataMain)
	if err != nil || !exists {
		pv.sceneMissing(id, err)
		return id, false
	}
	gpuData, _, _ := pv.getResource(id, stingray.DataGPU)
	if err := pv.loadSpeedtree(id, mainData, gpuData); err != nil {
		pv.sceneMissing(id, err)
		return id, false
	}
	return id, true
}

// loadScenePrefab loads the prefab a node places.
func (pv *UnitPreviewState) loadScenePrefab(path, node stingray.Hash) ([]stingray.FileID, bool) {
	id := stingray.NewFileID(path, PREFAB)
	mainData, exists, err := pv.getResource(id, stingray.DataMain)
	if err != nil || !exists {
		pv.sceneMissing(id, err)
		return nil, false
	}
	info, err := prefab.Load(bytes.NewReader(mainData))
	if err != nil {
		pv.sceneMissing(id, err)
		return nil, false
	}
	return pv.loadPrefabInfo(node, info), true
}

// layerShown says whether a layer is on: by hand, or because it fits the choice.
func (s *scene) layerShown(l *sceneLayer) bool {
	return cmp.Or(l.forced, map[bool]int8{true: 1, false: -1}[l.Fits(s.choice)]) > 0
}

// applyLayers shows and hides the layers' nodes and stands the grounded objects on the
// terrain that shows.
func (pv *UnitPreviewState) applyLayers() {
	s := pv.scene
	if s == nil {
		return
	}
	shown := map[stingray.ThinHash]bool{{}: true}
	for i := range s.layers {
		l := &s.layers[i]
		shown[l.Name] = s.layerShown(l)
		if node, ok := pv.nodes[l.node]; ok && l.node.Value != 0 {
			node.shown = shown[l.Name]
			pv.nodes[l.node] = node
		}
	}
	for _, g := range s.grounded {
		node, ok := pv.nodes[g.node]
		if !ok {
			continue
		}
		node.matrix = g.matrix
		for i := range s.grounds {
			if t := &s.grounds[i]; shown[t.layer] {
				if m, ok := t.stand(g.matrix, g.grounding); ok {
					node.matrix = m
					break
				}
			}
		}
		pv.nodes[g.node] = node
	}
}

// stand moves an object to the terrain below it; false if it is not over the terrain.
func (t *sceneGround) stand(object mgl32.Mat4, g level.Grounding) (mgl32.Mat4, bool) {
	local := t.matrix.Inv().Mul4x1(object.Col(3)).Vec3()
	height, normal, ok := t.info.HeightAt(local.X(), -local.Z())
	if !ok {
		return object, false
	}
	lift := t.matrix.Mul4x1(mgl32.Vec4{0, height, 0, 0}).Vec3()
	if g.Mode&level.GroundTilt == 0 {
		return mgl32.Translate3D(lift.Elem()).Mul4(object), true
	}
	up := mgl32.Vec3{0, 1, 0}
	if g.Up.Len() > 0.5 {
		up = stingray.ToGLTFMatrix.Mul4x1(g.Up.Vec4(0)).Vec3().Normalize()
	}
	slope := t.matrix.Mul4x1(mgl32.Vec4{normal[0], normal[2], -normal[1], 0}).Vec3().Normalize()
	pos := object.Col(3).Vec3()
	return mgl32.Translate3D(pos.Add(lift).Elem()).Mul4(mgl32.QuatBetweenVectors(up, slope).Mat4()).
		Mul4(mgl32.Translate3D(pos.Mul(-1).Elem())).Mul4(object), true
}

// noteMeshRoles keeps what the picked meshes of a scene's unit are for.
func (pv *UnitPreviewState) noteMeshRoles(id stingray.FileID, roles map[string]unit.MeshRole) {
	if pv.scene != nil {
		pv.scene.roles[id] = roles
	}
}

// applySceneMeshes switches the units between their intact and destroyed version. Units
// without a wreck stay as they are.
func (pv *UnitPreviewState) applySceneMeshes() {
	if pv.scene == nil {
		return
	}
	for id, roles := range pv.scene.roles {
		if !hasWreck(roles) {
			continue
		}
		for object, role := range roles {
			shown := pv.objectsShownDefault[id][object]
			if pv.scene.showing == sceneDestroyed {
				shown = role == unit.MeshDestroyed
			}
			if _, ok := pv.objectsShown[id][object]; ok {
				pv.objectsShown[id][object] = shown
				pv.objectsSelected[id][object] = shown
			}
		}
	}
}

func hasWreck(roles map[string]unit.MeshRole) bool {
	for _, r := range roles {
		if r == unit.MeshDestroyed {
			return true
		}
	}
	return false
}

// sourceUnit is the file behind a unit's id: scenes keep a unit with material swaps, and a
// seated diver, under an id of its own.
func (pv *UnitPreviewState) sourceUnit(id stingray.FileID) stingray.FileID {
	if source, ok := pv.riderAlias[id]; ok {
		return source
	}
	return id
}
