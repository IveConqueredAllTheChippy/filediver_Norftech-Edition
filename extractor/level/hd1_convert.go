// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package level

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/qmuntal/gltf"
	"github.com/xypwn/filediver/extractor"
	extr_material "github.com/xypwn/filediver/extractor/material"
	extr_speedtree "github.com/xypwn/filediver/extractor/speedtree"
	extr_unit "github.com/xypwn/filediver/extractor/unit"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/level"
	"github.com/xypwn/filediver/stingray/unit"
)

// fork (FORK.md 252): how levels were exported before package scene (FORK.md 157). Levels of the
// first game stay with it: it knows their variations, and the Blender importer reads them.

func GetLevelExtrasID(fileId stingray.FileID) string {
	return fileId.Name.String() + ".level"
}

// convertHD1 exports a level of the first game: units only, and its variations as groups.
func convertHD1(ctx *extractor.Context, gltfDoc *gltf.Document) error {
	cfg := ctx.Config()
	r, err := ctx.Open(ctx.FileID(), stingray.DataMain)
	if err != nil {
		return err
	}
	levelData, err := level.LoadLevel(r, ctx.EntityVarMapping())
	if err != nil {
		return err
	}
	imgOpts, err := extr_material.GetImageOpts(ctx)
	if err != nil {
		return err
	}

	doc := extractor.GetDocument(ctx, gltfDoc)

	extras, ok := doc.Extras.(map[string]any)
	if !ok {
		extras = make(map[string]any)
	}

	levelIdx := uint32(len(doc.Nodes))
	doc.Nodes = append(doc.Nodes, &gltf.Node{
		Name:     ctx.LookupHash(ctx.FileID().Name) + ".level",
		Children: make([]uint32, 0),
		Extras: map[string]any{
			"node": levelIdx,
			"hash": GetLevelExtrasID(ctx.FileID()),
		},
	})
	doc.Scenes[0].Nodes = append(doc.Scenes[0].Nodes, levelIdx)
	extras[GetLevelExtrasID(ctx.FileID())] = map[string]any{
		"parent": nil,
	}
	doc.Extras = extras

	totalObjectCount := float32(len(levelData.Units))
	unitParent := levelGroups(ctx, doc, levelIdx, levelData) // fork (FORK.md 252)
	for idx, unit := range levelData.Units {
		if ctxErr := ctx.Ctx().Err(); errors.Is(ctxErr, context.Canceled) {
			return ctxErr
		}
		if ctx.FileID() == ctx.RootFileID() {
			percentComplete := 100 * float32(idx+1) / totalObjectCount
			ctx.Statusf("%.2f%% - %v.unit", percentComplete, ctx.LookupHash(unit.Path()))
		}
		materialOverrides, ok := levelData.MaterialOverrides[idx]
		if !ok {
			materialOverrides = nil
		}
		metadata := make(map[string]any)
		for _, entry := range levelData.Metadata[idx] {
			metadata[entry.Key(ctx.LookupThinHash)] = entry.Value()
		}
		unitId := ctx.OverrideAsset(stingray.NewFileID(unit.Path(), stingray.Sum("unit")))
		err := addOrDuplicateModel(ctx.WithFileID(unitId), doc, imgOpts, &unit, unitParent(idx), materialOverrides, metadata)
		if err != nil {
			return err
		}
	}

	extractor.ClearChildNodesFromScene(ctx, doc)

	if gltfDoc == nil {
		err := extractor.SaveDocument(ctx, doc, "level", cfg.Model.Format)
		if err != nil {
			return err
		}
	}
	ctx.Statusf("Done")
	return nil
}

func getModelMetadata(ctx *extractor.Context, doc *gltf.Document, extrasId string) (extras map[string]any, modelMetadata map[string]any, instanceList []map[string]any, err error) {
	extras, ok := doc.Extras.(map[string]any)
	if !ok {
		err = fmt.Errorf("could not resolve %s.%s gltf metadata? (this should not happen)", ctx.FileID().Name.String(), ctx.LookupHash(ctx.FileID().Type))
		return
	}
	modelMetadataIface, ok := extras[extrasId]
	if !ok {
		err = fmt.Errorf("could not resolve %s.%s gltf metadata? (this should not happen)", ctx.FileID().Name.String(), ctx.LookupHash(ctx.FileID().Type))
		return
	}
	modelMetadata, ok = modelMetadataIface.(map[string]any)
	if !ok {
		err = fmt.Errorf("could not cast %s.%s gltf metadata? (this should not happen)", ctx.FileID().Name.String(), ctx.LookupHash(ctx.FileID().Type))
		return
	}
	instanceListIface, contains := modelMetadata["filediver_instances"]
	if !contains {
		instanceList = make([]map[string]any, 0)
	} else if instanceList, ok = instanceListIface.([]map[string]any); !ok {
		err = fmt.Errorf("failed to cast instance list")
		return
	}
	return
}

// overrideDuplicateModelMaterials returns the materials of a further copy of a model, by
// material slot. Units with several meshes have slots of their own in each, so meshMaterials
// has them by the name of the mesh's node, then by slot (fork, FORK.md 252); materials,
// which mixes the meshes up, is for importers that don't know it.
func overrideDuplicateModelMaterials(ctx *extractor.Context, doc *gltf.Document, imgOpts *extr_material.ImageOptions, materialOverrides map[stingray.ThinHash]stingray.Hash, modelMetadata map[string]any) (materials map[uint32]uint32, meshMaterials map[string]map[uint32]uint32, err error) {
	if materialOverrides == nil && modelMetadata["overridden"] == nil {
		return
	}

	fMain, err := ctx.Open(ctx.FileID(), stingray.DataMain)
	if err != nil {
		return
	}
	unitInfo, err := unit.LoadInfo(fMain)
	if err != nil {
		return
	}
	materialVariants, err := extr_unit.AddMaterials(ctx.WithMaterialOverrides(materialOverrides), doc, imgOpts, unitInfo, nil)
	if err != nil {
		return
	}
	if len(materialVariants) > 1 {
		return nil, nil, fmt.Errorf("unexpected extra variants when duplicating model")
	}
	materialSlots := materialVariants[0].MaterialHashToIndex
	materials = make(map[uint32]uint32)
	meshMaterials = make(map[string]map[uint32]uint32)
	meshNodesIface, contains := modelMetadata["objects"]
	if !contains {
		err = fmt.Errorf("no objects to duplicate? Should not happen")
		return
	}
	meshNodes, ok := meshNodesIface.([]uint32)
	if !ok {
		err = fmt.Errorf("failed to convert meshnodes to []uint32")
		return
	}
	for _, nodeIdx := range meshNodes {
		meshIdx := doc.Nodes[nodeIdx].Mesh
		if meshIdx == nil {
			err = fmt.Errorf("object does not have a mesh? Should not happen")
			return
		}
		var slotMaterials []uint32 // primitives with the same material share a slot
		for idx, primitive := range doc.Meshes[*meshIdx].Primitives {
			meshSlot := -1
			if primitive.Material != nil {
				if meshSlot = slices.Index(slotMaterials, *primitive.Material); meshSlot == -1 {
					meshSlot = len(slotMaterials)
					slotMaterials = append(slotMaterials, *primitive.Material)
				}
			}
			slotExtras, ok := primitive.Extras.(map[string]stingray.ThinHash)
			if !ok {
				err = fmt.Errorf("failed to convert primitive extras to map[string]stingray.ThinHash")
				return
			}
			slot, contains := slotExtras["slot"]
			if !contains {
				err = fmt.Errorf("primitive extras didn't have a slot?")
				return
			}
			materialIdx, contains := materialSlots[slot]
			if !contains {
				// I mean I assume they don't need to override every slot?
				continue
			}
			if meshSlot != -1 {
				name := doc.Nodes[nodeIdx].Name
				if meshMaterials[name] == nil {
					meshMaterials[name] = make(map[uint32]uint32)
				}
				meshMaterials[name][uint32(meshSlot)] = materialIdx
			}
			materials[uint32(idx)] = materialIdx
		}
	}
	return
}

func addOrDuplicateModel(ctx *extractor.Context, doc *gltf.Document, imgOpts *extr_material.ImageOptions, obj extractor.Object, parentNode uint32, materialOverrides map[stingray.ThinHash]stingray.Hash, levelMetadata map[string]any) error {
	if ctxErr := ctx.Ctx().Err(); errors.Is(ctxErr, context.Canceled) {
		return ctxErr
	}
	extras, ok := doc.Extras.(map[string]any)
	if !ok {
		extras = make(map[string]any)
	}

	var extrasId string
	switch ctx.FileID().Type {
	case stingray.Sum("unit"):
		extrasId = extr_unit.GetUnitExtrasID(ctx.FileID())
	case stingray.Sum("speedtree"):
		extrasId = extr_speedtree.GetSpeedtreeExtrasID(ctx.FileID())
	default:
		return fmt.Errorf("level: request for extrasId for %v", ctx.LookupHash(ctx.FileID().Type))
	}
	if _, contains := extras[extrasId]; !contains {
		// We have not already loaded this model, load it now
		var err error
		switch ctx.FileID().Type {
		case stingray.Sum("unit"):
			err = extr_unit.ConvertOpts(ctx.WithMaterialOverrides(materialOverrides), imgOpts, doc)
		case stingray.Sum("speedtree"):
			err = extr_speedtree.ConvertOpts(ctx, imgOpts, doc)
		default:
			return fmt.Errorf("level: trying to load %v filetype", ctx.LookupHash(ctx.FileID().Type))
		}

		if err != nil {
			return err
		}

		extras, ok := doc.Extras.(map[string]any)
		if !ok {
			return fmt.Errorf("could not resolve doc extras? (this should not happen)")
		}
		modelMetadataIface, ok := extras[extrasId]
		if !ok {
			return fmt.Errorf("could not resolve %s.%s gltf metadata? (this should not happen)", ctx.FileID().Name.String(), ctx.LookupHash(ctx.FileID().Type))
		}
		modelMetadata, ok := modelMetadataIface.(map[string]any)
		if !ok {
			return fmt.Errorf("could not cast %s.%s gltf metadata? (this should not happen)", ctx.FileID().Name.String(), ctx.LookupHash(ctx.FileID().Type))
		}
		root, ok := modelMetadata["root"].(uint32)
		if !ok {
			return fmt.Errorf("%s.%s did not have a root set? (this should not happen)", ctx.FileID().Name.String(), ctx.LookupHash(ctx.FileID().Type))
		}

		translation, rotation, scale := obj.ToGLTF()
		doc.Nodes[root].Translation = translation
		doc.Nodes[root].Rotation = rotation
		doc.Nodes[root].Scale = scale
		if levelMetadata != nil {
			rootExtras, ok := doc.Nodes[root].Extras.(map[string]any)
			if !ok {
				rootExtras = make(map[string]any)
			}
			for key, value := range levelMetadata {
				rootExtras[key] = value
			}
			doc.Nodes[root].Extras = rootExtras
		}

		doc.Nodes[parentNode].Children = append(doc.Nodes[parentNode].Children, root)

		modelMetadata["parent"] = parentNode
		if materialOverrides != nil { // fork (FORK.md 252): copies without overrides must not take these
			modelMetadata["overridden"] = true
		}
		extras[extrasId] = modelMetadata
		doc.Extras = extras
	} else {
		extras, modelMetadata, instanceList, err := getModelMetadata(ctx, doc, extrasId)
		if err != nil {
			return err
		}

		materials, meshMaterials, err := overrideDuplicateModelMaterials(ctx, doc, imgOpts, materialOverrides, modelMetadata)
		if err != nil {
			return err
		}

		translation, rotation, scale := obj.ToGLTF()
		instance := map[string]any{
			"parent":      parentNode,
			"translation": translation,
			"rotation":    rotation,
			"scale":       scale,
			"materials":   materials,
			"metadata":    levelMetadata,
		}
		if len(meshMaterials) > 0 {
			instance["mesh_materials"] = meshMaterials
		}
		instanceList = append(instanceList, instance)
		modelMetadata["filediver_instances"] = instanceList
		extras[extrasId] = modelMetadata
		doc.Extras = extras
	}
	return nil
}
