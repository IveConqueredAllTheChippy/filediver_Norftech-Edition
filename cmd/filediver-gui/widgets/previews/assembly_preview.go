// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package previews

// Assemblies (Kit Assembler window): a unit plus the units mounted on it, each placed on
// a named node (bone) of the unit it hangs from, e.g. a vehicle and its turret.

import (
	"bytes"
	"fmt"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/unit"
)

// AssemblyPart is one unit of an assembly.
type AssemblyPart struct {
	Unit       stingray.Hash
	Parent     int               // index of the part it is mounted on; -1 for the base
	AttachNode stingray.ThinHash // node of the parent unit it sits on (0: the parent's origin)
	Label      string            // shown in the Tree View
}

// AssemblyTypeHash marks a preview that shows an assembly: ActiveID() is then
// {Name: the assembly's id (e.g. its entity), Type: AssemblyTypeHash}.
var AssemblyTypeHash = stingray.Sum("kit_assembly")

// AssemblyResult says what happened to each part (same order as the parts).
type AssemblyResult struct {
	Loaded     []bool
	NodeFound  []bool // false: the attach node was not found on the parent, placed at its origin
	FirstError error
}

// LoadAssembly loads the parts and places each on its parent's attach node.
func (pv *UnitPreviewState) LoadAssembly(id stingray.Hash, name string, parts []AssemblyPart) AssemblyResult {
	pv.Clear()
	if pv.nodes == nil {
		pv.nodes = make(map[stingray.Hash]unitPreviewNode)
	}
	pv.ml.SetEntity(nil)
	pv.enableAnimation = false
	res := AssemblyResult{Loaded: make([]bool, len(parts)), NodeFound: make([]bool, len(parts))}
	bones := make([]map[stingray.ThinHash]mgl32.Mat4, len(parts))
	nodeIDs := make([]stingray.FileID, len(parts))
	for i, p := range parts {
		nodeIDs[i] = stingray.NewFileID(stingray.Sum(fmt.Sprintf("kit_assembly/%v/part/%d", id.String(), i)), stingray.Hash{})
		fileID := stingray.NewFileID(p.Unit, UNIT)
		mainData, exists, err := pv.getResource(fileID, stingray.DataMain)
		if err == nil && !exists {
			err = fmt.Errorf("%v.unit is not in this game build", pv.lookupHash(p.Unit))
		}
		if err == nil {
			if _, loaded := pv.objects[fileID]; !loaded {
				gpuData, _, _ := pv.getResource(fileID, stingray.DataGPU)
				err = pv.loadUnit(fileID, mainData, gpuData)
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
		matrix := mgl32.Ident4()
		res.NodeFound[i] = p.Parent < 0 || p.AttachNode.Value == 0
		if p.Parent >= 0 && p.Parent < i && p.AttachNode.Value != 0 {
			if m, ok := bones[p.Parent][p.AttachNode]; ok {
				matrix = m
				res.NodeFound[i] = true
			}
		}
		children := []stingray.FileID{}
		if res.Loaded[i] {
			children = append(children, fileID)
		}
		label := p.Label
		if label == "" {
			label = pv.lookupHash(p.Unit)
		}
		pv.nodes[nodeIDs[i].Name] = unitPreviewNode{name: label, shown: true, matrix: matrix, children: children}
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
	pv.finalizeObjectMaterials()
	pv.maxViewDistance = pv.getMaxZoom(pv.root, pv.rootHash, false)
	pv.modelPos = mgl32.Vec4{0.0, 0.0, 0.0, 1.0}
	return res
}

// ShowAssembly shows an assembly in the unit preview.
func (pv *AutoPreview) ShowAssembly(id stingray.Hash, name string, parts []AssemblyPart) AssemblyResult {
	res := pv.previews.unit.LoadAssembly(id, name, parts)
	pv.err = nil
	pv.activeType = AutoPreviewUnit
	pv.activeID = stingray.NewFileID(id, AssemblyTypeHash)
	return res
}
