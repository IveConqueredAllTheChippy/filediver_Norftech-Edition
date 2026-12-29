// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package previews

// Assemblies (Kit Assembler window): a unit plus the units mounted on it, each placed on
// a named node (bone) of the unit it hangs from, e.g. a vehicle and its turret.

import (
	"bytes"
	"fmt"
	"slices"
	"strings"

	"github.com/go-gl/mathgl/mgl32"

	datalib "github.com/xypwn/filediver/datalibrary"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/unit"
	"github.com/xypwn/filediver/stingray/unit/material"
)

// AssemblyPart is one unit of an assembly.
type AssemblyPart struct {
	Unit       stingray.Hash
	Parent     int               // index of the part it is mounted on; -1 for the base
	AttachNode stingray.ThinHash // node of the parent unit it sits on (0: the parent's origin)
	Label      string            // shown in the Object Hierarchy
	// MaterialSwaps replaces the unit's material in a slot (0: every slot), from the
	// part entity's default material swaps (e.g. a walker variant's body paint).
	MaterialSwaps map[stingray.ThinHash]stingray.Hash
	// Offset (metres) and RotationOffset (degrees, XYZ) on top of the attach node, as an
	// attachable entity's settings give them.
	Offset, RotationOffset mgl32.Vec3
	// NodeHints (non-nil), for a part the data gives no attach node (a related part the game attaches
	// from scripts), are words to look for in the parent's attach_* node names, e.g. "tank"
	// finds the oil rig's attach_tanks. No match: the part is not placed (see KeepUnplaced).
	NodeHints []string
	// KeepUnplaced shows the part at its parent's origin when its attach node is missing
	// (else it is hidden), so it can be placed by hand with the offsets.
	KeepUnplaced bool
}

// hintNode finds the node of the parent whose name starts with attach and fits the hint
// words best (plural s ignored): most hint words in it, fewest other words, then by name.
func hintNode(bones map[stingray.ThinHash]mgl32.Mat4, hints []string, lookup func(stingray.ThinHash) string) (stingray.ThinHash, string, bool) {
	var best stingray.ThinHash
	bestName, bestScore := "", 0
	for h := range bones {
		name := strings.ToLower(lookup(h))
		if !strings.HasPrefix(name, "attach_") {
			continue
		}
		hit, other := 0, 0
		for _, w := range strings.Split(name, "_")[1:] {
			if slices.ContainsFunc(hints, func(hint string) bool { return strings.TrimSuffix(w, "s") == strings.TrimSuffix(hint, "s") }) {
				hit++
			} else {
				other++
			}
		}
		if hit == 0 {
			continue
		}
		score := 100*hit - other
		if bestName == "" || score > bestScore || (score == bestScore && name < bestName) {
			best, bestName, bestScore = h, name, score
		}
	}
	return best, bestName, bestName != ""
}

func partMatrix(node mgl32.Mat4, p AssemblyPart) mgl32.Mat4 {
	r := p.RotationOffset
	rot := mgl32.HomogRotate3DZ(mgl32.DegToRad(r[2])).Mul4(mgl32.HomogRotate3DY(mgl32.DegToRad(r[1]))).Mul4(mgl32.HomogRotate3DX(mgl32.DegToRad(r[0])))
	return node.Mul4(mgl32.Translate3D(p.Offset[0], p.Offset[1], p.Offset[2])).Mul4(rot)
}

// opticMount returns the matrix that puts a sight's own mount point, its attach_offset node,
// on the weapon's node it sits on: a sight's origin is in the middle of its lens, not at its
// foot. Only sights work like this (nodes attach_optic, attach_optics); every other part, and
// a sight without the node, sits with its origin on the weapon's node.
func opticMount(node stingray.ThinHash, part map[stingray.ThinHash]mgl32.Mat4) mgl32.Mat4 {
	if node == attachOptic || node == attachOptics {
		if m, ok := part[attachOffset]; ok && m.Det() != 0 {
			return m.Inv()
		}
	}
	return mgl32.Ident4()
}

var (
	attachOptic  = stingray.Sum("attach_optic").Thin()
	attachOptics = stingray.Sum("attach_optics").Thin()
	attachOffset = stingray.Sum("attach_offset").Thin()
)

func assemblyPartNode(id stingray.Hash, i int) stingray.Hash {
	return stingray.Sum(fmt.Sprintf("kit_assembly/%v/part/%d", id.String(), i))
}

// AssemblyTypeHash marks a preview that shows an assembly: ActiveID() is then
// {Name: the assembly's id (e.g. its entity), Type: AssemblyTypeHash}.
var AssemblyTypeHash = stingray.Sum("kit_assembly")

// AssemblyResult says what happened to each part (same order as the parts).
type AssemblyResult struct {
	Loaded    []bool
	NodeFound []bool // false: the attach node was not found on the parent
	// Hidden: the node was not found and the part is not shown (KeepUnplaced off)
	Hidden []bool
	// GuessedNode: node picked by NodeHints ("" when none)
	GuessedNode []string
	FirstError  error
}

// LoadAssembly loads the parts and places each on its parent's attach node.
// skin (may be nil) paints every part, like the game's vehicle customization.
func (pv *UnitPreviewState) LoadAssembly(id stingray.Hash, name string, parts []AssemblyPart, skin *datalib.UnitSkinOverride) AssemblyResult {
	pv.Clear()
	if pv.nodes == nil {
		pv.nodes = make(map[stingray.Hash]unitPreviewNode)
	}
	pv.skin = skin
	pv.assemblyID = id
	pv.assemblyNodeBase = make([]mgl32.Mat4, len(parts))
	pv.materialSwaps = map[stingray.FileID]map[stingray.ThinHash]stingray.Hash{}
	for _, p := range parts {
		if len(p.MaterialSwaps) > 0 {
			pv.materialSwaps[stingray.NewFileID(p.Unit, UNIT)] = p.MaterialSwaps
		}
	}
	pv.ml.SetEntity(nil)
	// the base plays on the preview's own player, every other part on one of its own
	pv.enableAnimation = true
	pv.asm = &assemblyAnim{parts: parts, units: make([]stingray.FileID, len(parts)), nodes: make([]stingray.Hash, len(parts)),
		offsets: make([][2]mgl32.Vec3, len(parts)), mounts: make([]mgl32.Mat4, len(parts)), players: map[stingray.FileID]*AnimationPreview{}, forced: map[stingray.FileID]bool{}}
	res := AssemblyResult{Loaded: make([]bool, len(parts)), NodeFound: make([]bool, len(parts)),
		Hidden: make([]bool, len(parts)), GuessedNode: make([]string, len(parts))}
	bones := make([]map[stingray.ThinHash]mgl32.Mat4, len(parts))
	nodeIDs := make([]stingray.FileID, len(parts))
	for i, p := range parts {
		nodeIDs[i] = stingray.NewFileID(assemblyPartNode(id, i), stingray.Hash{})
		fileID := stingray.NewFileID(p.Unit, UNIT)
		pv.asm.units[i], pv.asm.nodes[i], pv.asm.offsets[i] = fileID, nodeIDs[i].Name, [2]mgl32.Vec3{p.Offset, p.RotationOffset}
		mainData, exists, err := pv.getResource(fileID, stingray.DataMain)
		if err == nil && !exists {
			err = fmt.Errorf("%v.unit is not in this game build", pv.lookupHash(p.Unit))
		}
		if err == nil {
			if _, loaded := pv.objects[fileID]; !loaded {
				gpuData, _, _ := pv.getResource(fileID, stingray.DataGPU)
				if i == 0 {
					err = pv.loadUnit(fileID, mainData, gpuData)
				} else {
					err = pv.loadAssemblyPart(fileID, mainData, gpuData)
				}
			}
		}
		if err == nil {
			if info, ierr := unit.LoadInfo(bytes.NewReader(mainData)); ierr == nil {
				bones[i] = map[stingray.ThinHash]mgl32.Mat4{}
				for _, b := range info.Bones {
					bones[i][b.NameHash] = b.Matrix
				}
			}
		}
		if err != nil {
			if res.FirstError == nil {
				res.FirstError = err
			}
		} else {
			res.Loaded[i] = true
		}
		node, sitsOn := mgl32.Ident4(), stingray.ThinHash{}
		res.NodeFound[i] = p.Parent < 0 || (p.AttachNode.Value == 0 && p.NodeHints == nil)
		if p.Parent >= 0 && p.Parent < i && p.AttachNode.Value != 0 {
			if m, ok := bones[p.Parent][p.AttachNode]; ok {
				node, sitsOn = m, p.AttachNode
				res.NodeFound[i] = true
			}
		} else if p.Parent >= 0 && p.Parent < i && p.NodeHints != nil {
			if h, name, ok := hintNode(bones[p.Parent], p.NodeHints, pv.lookupThinHash); ok {
				node, sitsOn = bones[p.Parent][h], h
				res.NodeFound[i] = true
				res.GuessedNode[i] = name
			}
		}
		shown := res.NodeFound[i] || p.KeepUnplaced
		res.Hidden[i] = !shown
		pv.assemblyNodeBase[i] = node
		pv.asm.mounts[i] = opticMount(sitsOn, bones[i])
		matrix := partMatrix(node, p).Mul4(pv.asm.mounts[i])
		children := []stingray.FileID{}
		if res.Loaded[i] {
			children = append(children, fileID)
		}
		label := p.Label
		if label == "" {
			label = pv.lookupHash(p.Unit)
		}
		if !shown {
			label += "  (no attach node on its parent: hidden)"
		}
		pv.nodes[nodeIDs[i].Name] = unitPreviewNode{name: label, shown: shown, matrix: matrix, children: children}
	}
	// hang every part below its parent (parents come first)
	var tops []stingray.FileID
	for i, p := range parts {
		if p.Parent >= 0 && p.Parent < i {
			parent := pv.nodes[nodeIDs[p.Parent].Name]
			parent.children = append(parent.children, nodeIDs[i])
			pv.nodes[nodeIDs[p.Parent].Name] = parent
			child := pv.nodes[nodeIDs[i].Name]
			child.parent = nodeIDs[p.Parent].Name
			pv.nodes[nodeIDs[i].Name] = child
		} else {
			tops = append(tops, nodeIDs[i])
		}
	}
	// The root node gets a key of its own: an entity often has the same path (hash) as its unit.
	rootKey := stingray.Sum("kit_assembly/" + id.String())
	pv.rootHash = stingray.NewFileID(rootKey, AssemblyTypeHash)
	pv.root = unitPreviewNode{name: name, shown: true, matrix: mgl32.Ident4(), children: tops}
	pv.nodes[rootKey] = pv.root
	for _, top := range tops {
		n := pv.nodes[top.Name]
		n.parent = rootKey
		pv.nodes[top.Name] = n
	}
	if len(parts) > 0 && res.Loaded[0] {
		pv.useOwnMasks(stingray.NewFileID(parts[0].Unit, UNIT))
	}
	pv.finalizeObjectMaterials()
	pv.maxViewDistance = pv.getMaxZoom(pv.root, pv.rootHash, false)
	pv.modelPos = mgl32.Vec4{0.0, 0.0, 0.0, 1.0}
	return res
}

// ShowAssembly shows an assembly in the unit preview.
func (pv *AutoPreview) ShowAssembly(id stingray.Hash, name string, parts []AssemblyPart, skin *datalib.UnitSkinOverride) AssemblyResult {
	res := pv.previews.unit.LoadAssembly(id, name, parts, skin)
	pv.err = nil
	pv.activeType = AutoPreviewUnit
	pv.activeID = stingray.NewFileID(id, AssemblyTypeHash)
	return res
}

type unitMaskState struct {
	numUdims     uint32
	shownDefault [64]bool
	names        [64]string
}

func (pv *UnitPreviewState) recordUnitMasks(fileID stingray.FileID) {
	if pv.unitMasks == nil {
		pv.unitMasks = map[stingray.FileID]unitMaskState{}
	}
	pv.unitMasks[fileID] = unitMaskState{numUdims: pv.numUdims, shownDefault: pv.udimsShownDefault, names: pv.udimNames}
}

// udimsFor returns the shown flags to draw a unit with: its own default ones in an
// assembly (except for the unit the mask selector controls), else the selector's.
func (pv *UnitPreviewState) udimsFor(fileID stingray.FileID) *int32 {
	if u, ok := pv.unitUdims[fileID]; ok {
		return &u[0]
	}
	return &pv.udimsShown[0]
}

// useOwnMasks makes every loaded unit but base draw with its own default visibility
// masks, and points the mask selector at base.
func (pv *UnitPreviewState) useOwnMasks(base stingray.FileID) {
	pv.unitUdims = map[stingray.FileID]*[64]int32{}
	for id, st := range pv.unitMasks {
		if id == base {
			continue
		}
		var shown [64]int32
		for i, v := range st.shownDefault {
			if v {
				shown[i] = 1
			}
		}
		pv.unitUdims[id] = &shown
	}
	if st, ok := pv.unitMasks[base]; ok {
		pv.numUdims, pv.udimsShownDefault, pv.udimNames = st.numUdims, st.shownDefault, st.names
		pv.udimsSelected = st.shownDefault
		for i, v := range st.shownDefault {
			pv.udimsShown[i] = 0
			if v {
				pv.udimsShown[i] = 1
			}
		}
	}
}

// swappedMaterial returns the material to load for a unit's material slot.
func (pv *UnitPreviewState) swappedMaterial(unitID stingray.FileID, slot stingray.ThinHash, material stingray.Hash) stingray.Hash {
	sw := pv.materialSwaps[unitID]
	if m, ok := sw[slot]; ok && m.Value != 0 {
		return m
	}
	if m, ok := sw[stingray.ThinHash{}]; ok && m.Value != 0 {
		return m
	}
	return material
}

// applySkin sets a vehicle skin's LUTs on the material of one slot (like the exporter's
// skin variants).
func applySkin(mat *material.Material, skin *datalib.UnitSkinOverride, slot stingray.ThinHash) {
	if mat == nil || mat.Textures == nil || skin == nil {
		return
	}
	for _, o := range skin.Overrides[slot] {
		set := func(name string, h stingray.Hash) {
			if h.Value == 0 {
				return
			}
			if _, ok := mat.Textures[stingray.Sum(name).Thin()]; ok {
				mat.Textures[stingray.Sum(name).Thin()] = h
			}
		}
		set("material_lut", o.MaterialLut)
		set("pattern_lut", o.PatternLut)
		set("decal_sheet", o.DecalSheet)
		set("pattern_masks_array", o.PatternMasksArray)
	}
}

// SetAssemblyPartOffset moves a part of the assembly on screen (offset in metres,
// rotation in degrees) without reloading it.
func (pv *UnitPreviewState) SetAssemblyPartOffset(i int, offset, rotation mgl32.Vec3) {
	if i < 0 || i >= len(pv.assemblyNodeBase) {
		return
	}
	key := assemblyPartNode(pv.assemblyID, i)
	n, ok := pv.nodes[key]
	if !ok {
		return
	}
	n.matrix = partMatrix(pv.assemblyNodeBase[i], AssemblyPart{Offset: offset, RotationOffset: rotation})
	if pv.asm != nil && i < len(pv.asm.offsets) {
		n.matrix = n.matrix.Mul4(pv.asm.mounts[i])
		pv.asm.offsets[i] = [2]mgl32.Vec3{offset, rotation}
	}
	pv.nodes[key] = n
}

// SetAssemblyPartOffset moves a part of the assembly shown in Preview.
func (pv *AutoPreview) SetAssemblyPartOffset(i int, offset, rotation mgl32.Vec3) {
	pv.previews.unit.SetAssemblyPartOffset(i, offset, rotation)
}
