// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package unit

import "github.com/go-gl/mathgl/mgl32"

// SkinBinds returns, per skeleton map (the index a mesh header's SkeletonMapIdx gives),
// the map's inverse bind matrices by unit node. They are in the space of the mesh's own
// vertices: they take a vertex of a mesh using the map to the node, so a skinned vertex is
// nodePose * bind * vertex, whatever the mesh node's own transform.
//
// Until 2026-11-11 these equalled inverse rest poses times the mesh node (often identity),
// so the rest pose could stand in for them. In 2026-12-08 the diver's (avatar_helldiver)
// body mesh node moved off identity and 18 of its 91 nodes were bound in another pose, so
// binding with the rest pose turned the diver into noodles. Empty matrices are left out.
func (info *Info) SkinBinds() []map[uint32]mgl32.Mat4 {
	out := make([]map[uint32]mgl32.Mat4, len(info.SkeletonMaps))
	for si, sm := range info.SkeletonMaps {
		out[si] = map[uint32]mgl32.Mat4{}
		for k, ni := range sm.BoneIndices {
			if k >= len(sm.Matrices) || int(ni) >= len(info.Bones) {
				continue
			}
			if _, ok := out[si][ni]; ok {
				continue
			}
			m := sm.Matrices[k]
			inv := mgl32.Mat4FromCols(m[0], m[1], m[2], m[3])
			if inv == (mgl32.Mat4{}) {
				continue
			}
			out[si][ni] = inv
		}
	}
	return out
}

// SkinInverseBinds returns, per unit node a mesh is skinned to, its inverse bind matrix in
// unit space: for vertices that have been moved by their mesh node's rest matrix (as the
// glTF exporter writes them). Each map's binds are multiplied by the inverse of the node of
// the first mesh in MeshInfos that uses the map. Where maps disagree, the lowest index (the
// unit's most detailed mesh) wins; maps no mesh uses are left out.
func (info *Info) SkinInverseBinds() map[uint32]mgl32.Mat4 {
	meshNode := map[int]mgl32.Mat4{}
	for _, m := range info.MeshInfos {
		si, ti := int(m.Header.SkeletonMapIdx), int(m.Header.TransformIdx)
		if si < 0 || si >= len(info.SkeletonMaps) || ti >= len(info.Bones) {
			continue
		}
		if _, ok := meshNode[si]; !ok {
			meshNode[si] = info.Bones[ti].Matrix
		}
	}
	out := map[uint32]mgl32.Mat4{}
	for si, binds := range info.SkinBinds() {
		mesh, ok := meshNode[si]
		if !ok {
			continue
		}
		meshInv := mesh.Inv()
		for ni, b := range binds {
			if _, ok := out[ni]; !ok {
				out[ni] = b.Mul4(meshInv)
			}
		}
	}
	return out
}
