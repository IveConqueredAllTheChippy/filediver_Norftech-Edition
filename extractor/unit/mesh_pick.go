// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package unit

import (
	"slices"

	"github.com/qmuntal/gltf"
	"github.com/xypwn/filediver/extractor"
	"github.com/xypwn/filediver/extractor/geometry"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/unit"
	"github.com/xypwn/filediver/stingray/unit/material"
)

// fork (FORK.md 157): which meshes of a unit are exported, by what the unit's file says they
// are for (unit.MeshUses) instead of by their names, as in the preview.

// inScene says whether the unit is exported as part of a level or prefab.
func inScene(ctx *extractor.Context) bool {
	t := ctx.RootFileID().Type
	return t == stingray.Sum("level") || t == stingray.Sum("prefab")
}

// pickMeshes leaves out the meshes that are not for looking at: far-away versions, shadow
// and grass-trampling shapes, trigger boxes, and leftovers in the geometry file that the unit does
// not list. The wreck of a thing is left out too, or exported instead of the intact thing if the
// config says so; the .blend of a single unit has both, the wreck hidden. With "include LODs" everything stays.
//
// It returns the context to export them with, and by mesh name what they are for; nil when
// the unit does not say, in which case the exporter goes by their names.
func pickMeshes(ctx *extractor.Context, info *unit.Info, meshes []geometry.MeshInfo, names []stingray.ThinHash) (*extractor.Context, []geometry.MeshInfo, []stingray.ThinHash, map[stingray.ThinHash]unit.MeshRole) {
	// The first game has none of these flags; its converted units list only the drawn meshes.
	if ctx.IsHD1() || len(info.MeshInfos) == 0 || len(names) < len(meshes) {
		return ctx, meshes, names, nil
	}
	uses := info.MeshUses(ctx.LookupThinHash)
	if info.GeometryGroup.Value != 0 || len(uses) != len(meshes) {
		uses = info.MeshUsesOf(names[:len(meshes)], ctx.LookupThinHash)
	}
	cfg := ctx.Config()
	if uses == nil || cfg.Model.IncludeLODS {
		return ctx, meshes, names, nil
	}
	wreck := cfg.Level.Destroyed && slices.ContainsFunc(uses, func(u unit.MeshUse) bool { return u.Role == unit.MeshDestroyed })
	both := !inScene(ctx) && cfg.Model.Format == "blend" // the importer hides the wreck there
	var pickedMeshes []geometry.MeshInfo
	var pickedNames []stingray.ThinHash
	roles := map[stingray.ThinHash]unit.MeshRole{}
	baseOf := func(name stingray.Hash) string {
		r, err := ctx.Open(stingray.NewFileID(name, stingray.Sum("material")), stingray.DataMain)
		if err != nil {
			return ""
		}
		mat, err := material.LoadMain(r)
		if err != nil {
			return ""
		}
		return unit.ShaderName(ctx.LookupHash(name), ctx.LookupHash(mat.BaseMaterial))
	}
	for i, u := range uses {
		keep := !u.Far && (u.Role == unit.MeshVisual || u.Role == unit.MeshDestroyed)
		if !both {
			keep = keep && (u.Role == unit.MeshDestroyed) == wreck
		}
		mesh := meshes[i]
		if keep && len(mesh.Groups) != 0 { // some shapes that are never drawn are part of a mesh that is
			mesh.Groups = slices.DeleteFunc(slices.Clone(mesh.Groups), func(g unit.MeshGroup) bool {
				return int(g.MaterialIdx) < len(mesh.Materials) && info.OnlyHelperShaders(mesh.Materials[g.MaterialIdx:][:1], baseOf)
			})
			keep = len(mesh.Groups) != 0
		}
		if keep {
			pickedMeshes = append(pickedMeshes, mesh)
			pickedNames = append(pickedNames, names[i])
			roles[names[i]] = u.Role
		}
	}
	if len(pickedMeshes) == 0 {
		if inScene(ctx) {
			return ctx, nil, nil, nil // not for looking at
		}
		return ctx, meshes, names, nil
	}
	cfg.Model.IncludeLODS = true // the exporter's rules by name are not needed any more
	return ctx.WithConfig(cfg), pickedMeshes, pickedNames, roles
}

// markMeshRoles notes on the nodes of a wreck what they are; the Blender importer hides them.
func markMeshRoles(ctx *extractor.Context, doc *gltf.Document, nodes []uint32, roles map[stingray.ThinHash]unit.MeshRole) {
	if inScene(ctx) {
		return
	}
	wrecks := map[string]bool{}
	for name, role := range roles {
		if role == unit.MeshDestroyed {
			wrecks[ctx.LookupThinHash(name)] = true
		}
	}
	for _, n := range nodes {
		if !wrecks[doc.Nodes[n].Name] {
			continue
		}
		extras, ok := doc.Nodes[n].Extras.(map[string]any)
		if !ok {
			extras = map[string]any{}
		}
		extras["mesh_role"], extras["default_hidden"] = unit.MeshDestroyed.String(), 1
		doc.Nodes[n].Extras = extras
	}
}
