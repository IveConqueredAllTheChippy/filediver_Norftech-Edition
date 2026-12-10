// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package previews

// ProbeUnit: what a unit holds and, before anything is rendered, whether
// its tile can show anything at all. The Model Grid uses it to sort units
// into its tabs (Levels for terrain, No view for units the renderer would
// turn into a blue "no preview" tile) without touching the GPU. It follows
// the same steps as UnitPreviewState.loadUnit, minus the GL work.

import (
	"bytes"
	"fmt"
	"strings"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/xypwn/filediver/cmd/filediver-gui/widgets/previews/common"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/unit"
	geometrygroup "github.com/xypwn/filediver/stingray/unit/geometry_group"
)

// NoView reasons, short and stable (the grid groups the No view tab by them).
const (
	NoViewNoData       = "no unit data in this build"
	NoViewUnreadable   = "unit file can't be read"
	NoViewNoMeshes     = "no meshes (marker, trigger, light, sound or physics-only unit)"
	NoViewDevGeometry  = "meshes are in a dev geometry group the game doesn't ship"
	NoViewGeometry     = "its geometry group is missing or can't be read"
	NoViewNoMeshName   = "no mesh the preview can pick (no named or typed mesh)"
	NoViewDecode       = "mesh data can't be decoded"
	NoViewNoVertexData = "meshes lack positions, normals or UVs"
	NoViewOnlyHelpers  = "only helper meshes (shadow, collision, cull)"
)

// UnitProbe describes a unit for the Model Grid's tabs.
type UnitProbe struct {
	Terrain       bool    // the unit is a terrain stamp (a level piece): heightmap, no meshes
	GeometryGroup bool    // meshes live in a geometry group
	Meshes        int     // mesh infos, all LODs and helpers
	Shown         int     // objects drawn by default
	Lights        int     // light sources in the unit
	Bones         int     // nodes in the unit's scene graph
	StateMachine  bool    // has a state machine
	Materials     int     // material slots
	NoMaterial    bool    // no drawn mesh group has a material the unit names
	Triangles     int     // triangles of the shown meshes (most detailed LOD)
	Extent        float32 // largest side of the shown meshes' header boxes, metres
	NoView        string  // why a tile can't show anything; "" = it should draw
	Detail        string  // the error behind NoView, if any
}

// ProbeUnit reads a unit's main data (and its geometry group's main data,
// if it has one) and reports what a tile would show. No GPU data is read:
// vertex streams are judged from the mesh layouts, so it is cheap enough to
// run over every unit of a build in the background.
func ProbeUnit(id stingray.Hash, getResource common.GetResourceFunc, lookupThinHash func(stingray.ThinHash) string) (p UnitProbe) {
	return probeUnit(id, getResource, lookupThinHash, nil)
}

// UnitProber probes many units, keeping parsed geometry groups between calls.
type UnitProber struct {
	GetResource    common.GetResourceFunc
	LookupThinHash func(stingray.ThinHash) string
	geo            map[stingray.Hash]*geometrygroup.GeometryGroup
}

func (pr *UnitProber) Probe(id stingray.Hash) UnitProbe {
	if pr.geo == nil {
		pr.geo = make(map[stingray.Hash]*geometrygroup.GeometryGroup)
	}
	return probeUnit(id, pr.GetResource, pr.LookupThinHash, pr.geo)
}

func probeUnit(id stingray.Hash, getResource common.GetResourceFunc, lookupThinHash func(stingray.ThinHash) string, geoCache map[stingray.Hash]*geometrygroup.GeometryGroup) (p UnitProbe) {
	fileID := stingray.NewFileID(id, UNIT)
	mainData, ok, err := getResource(fileID, stingray.DataMain)
	if err != nil || !ok {
		p.NoView = NoViewNoData
		if err != nil {
			p.Detail = err.Error()
		}
		return
	}
	info, err := unit.LoadInfo(bytes.NewReader(mainData))
	if err != nil {
		p.NoView, p.Detail = NoViewUnreadable, err.Error()
		return
	}
	p.Terrain = len(info.TerrainInfos) > 0
	p.Lights = len(info.Lights)
	p.Bones = len(info.Bones)
	p.StateMachine = info.StateMachine.Value != 0
	p.Materials = len(info.Materials)
	p.Meshes = len(info.MeshInfos)
	p.GeometryGroup = info.GeometryGroup.Value != 0

	meshInfos, layouts := info.MeshInfos, info.MeshLayouts
	switch {
	case len(info.MeshInfos) > 0 && info.GeometryGroup.Value == 0:
	case p.Terrain:
		// loadUnit builds a sheet from the heightmap: it draws.
		if len(info.TerrainInfos[0].Textures) == 0 {
			p.NoView, p.Detail = NoViewDecode, "terrain without a heightmap texture"
			return
		}
		p.Shown = 1
		return
	case info.GeometryGroup.Value == devGeometryGroup:
		p.NoView = NoViewDevGeometry
		return
	case info.GeometryGroup.Value != 0:
		meshInfos, layouts, err = probeGeometryGroup(getResource, info, fileID, geoCache)
		if err != nil {
			p.NoView, p.Detail = NoViewGeometry, err.Error()
			return
		}
		p.Meshes = len(meshInfos)
	default:
		p.NoView = NoViewNoMeshes
		return
	}
	if len(meshInfos) == 0 {
		p.NoView = NoViewNoMeshes
		return
	}
	picks, shown, err := pickUnitMeshes(info, meshInfos, lookupThinHash)
	if err != nil {
		p.NoView, p.Detail = NoViewNoMeshName, err.Error()
		return
	}
	anyShown, anyMat := false, false
	var box boxAcc
	for object, idx := range picks {
		if !shown[object] {
			continue
		}
		anyShown = true
		mi := meshInfos[idx]
		if !layoutDrawable(mi, layouts) {
			continue
		}
		p.Shown++
		if hb := [2]mgl32.Vec3{mi.Header.AABB.Min, mi.Header.AABB.Max}; hb[0] != hb[1] {
			m := mgl32.Ident4()
			if i := int(mi.Header.AABBTransformIndex); i < len(info.Bones) {
				m = info.Bones[i].Matrix
			}
			box.add(m, hb)
		}
		for _, g := range mi.Groups {
			p.Triangles += int(g.NumIndices) / 3
			if int(g.MaterialIdx) < len(mi.Materials) {
				if _, ok := info.Materials[mi.Materials[g.MaterialIdx]]; ok {
					anyMat = true
				}
			}
		}
	}
	p.Extent = box.extent()
	switch {
	case !anyShown:
		p.NoView = NoViewOnlyHelpers
	case p.Shown == 0:
		p.NoView = NoViewNoVertexData
	default:
		p.NoMaterial = !anyMat
	}
	return
}

// layoutDrawable: the mesh has triangles and its vertex layout has the
// positions, normals and UVs the preview needs (it skips meshes without).
func layoutDrawable(mi unit.MeshInfo, layouts []unit.MeshLayout) bool {
	if mi.Header.LayoutIdx < 0 || int(mi.Header.LayoutIdx) >= len(layouts) {
		return false
	}
	tris := 0
	for _, g := range mi.Groups {
		tris += int(g.NumIndices) / 3
	}
	l := layouts[mi.Header.LayoutIdx]
	if tris == 0 || l.NumVertices == 0 {
		return false
	}
	var pos, nrm, uv bool
	for _, it := range l.Items[:min(int(l.NumItems), len(l.Items))] {
		switch it.Type {
		case unit.ItemPosition:
			pos = true
		case unit.ItemNormal:
			nrm = true
		case unit.ItemUVCoords:
			uv = true
		}
	}
	return pos && nrm && uv
}

// probeGeometryGroup is geometryGroupMeshInfos without the GPU data, with a cache.
func probeGeometryGroup(getResource common.GetResourceFunc, info *unit.Info, fileID stingray.FileID, cache map[stingray.Hash]*geometrygroup.GeometryGroup) ([]unit.MeshInfo, []unit.MeshLayout, error) {
	if cache == nil {
		mi, l, _, err := geometryGroupMeshInfos(getResource, info, fileID, false)
		return mi, l, err
	}
	gg, ok := cache[info.GeometryGroup]
	if !ok {
		geoID := stingray.NewFileID(info.GeometryGroup, stingray.Sum("geometry_group"))
		geoMain, exists, err := getResource(geoID, stingray.DataMain)
		if err == nil && exists {
			gg, err = geometrygroup.LoadGeometryGroup(bytes.NewReader(geoMain))
		}
		if err != nil || !exists {
			gg = nil
		}
		cache[info.GeometryGroup] = gg
	}
	if gg == nil {
		return nil, nil, fmt.Errorf("%v.geometry_group is missing or unreadable", info.GeometryGroup.String())
	}
	geoInfo, ok := gg.MeshInfos[fileID.Name]
	if !ok {
		return nil, nil, fmt.Errorf("%v.geometry_group does not contain %v.unit", info.GeometryGroup.String(), fileID)
	}
	meshInfos := make([]unit.MeshInfo, 0, len(geoInfo.MeshHeaders))
	for idx, header := range geoInfo.MeshHeaders {
		var aabb unit.AABB
		var transformIdx uint32
		for _, mi := range info.MeshInfos {
			if mi.Header.MeshName == geoInfo.MeshNames[idx] {
				aabb, transformIdx = mi.Header.AABB, mi.Header.AABBTransformIndex
				break
			}
		}
		meshInfos = append(meshInfos, unit.MeshInfo{
			Groups: header.Groups,
			Header: unit.MeshHeader{
				MeshName:           geoInfo.MeshNames[idx],
				AABB:               aabb,
				AABBTransformIndex: transformIdx,
				MeshType:           unit.MeshTypeUnknown01,
				LayoutIdx:          int32(header.MeshLayoutIndex),
			},
			Materials: header.Materials,
		})
	}
	return meshInfos, gg.MeshLayouts, nil
}

func (p UnitProbe) String() string {
	return fmt.Sprintf("terrain=%v geo=%v meshes=%d shown=%d lights=%d bones=%d sm=%v mats=%d nomat=%v tris=%d ext=%.2f",
		p.Terrain, p.GeometryGroup, p.Meshes, p.Shown, p.Lights, p.Bones, p.StateMachine, p.Materials, p.NoMaterial, p.Triangles, p.Extent)
}

// DescribeUnitMeshes lists a unit's meshes, its LOD groups and what
// pickUnitMeshes makes of them (offline checks: gridharness -classify -meshes).
func DescribeUnitMeshes(id stingray.Hash, getResource common.GetResourceFunc, lookupThinHash func(stingray.ThinHash) string) string {
	fileID := stingray.NewFileID(id, UNIT)
	mainData, ok, err := getResource(fileID, stingray.DataMain)
	if err != nil || !ok {
		return "  no main data\n"
	}
	info, err := unit.LoadInfo(bytes.NewReader(mainData))
	if err != nil {
		return "  " + err.Error() + "\n"
	}
	var b strings.Builder
	meshInfos, layouts := info.MeshInfos, info.MeshLayouts
	if info.GeometryGroup.Value != 0 && info.GeometryGroup.Value != devGeometryGroup {
		meshInfos, layouts, _, _ = geometryGroupMeshInfos(getResource, info, fileID, false)
		fmt.Fprintf(&b, "  geometry group %v\n", info.GeometryGroup)
	}
	for i, mi := range meshInfos {
		tris := 0
		for _, g := range mi.Groups {
			tris += int(g.NumIndices) / 3
		}
		fmt.Fprintf(&b, "  mesh %d %q type=%v tris=%d transform=%d aabbIdx=%d drawable=%v\n", i, lookupThinHash(mi.Header.MeshName),
			mi.Header.MeshType, tris, mi.Header.TransformIdx, mi.Header.AABBTransformIndex, layoutDrawable(mi, layouts))
	}
	for i, g := range info.LODGroups {
		fmt.Fprintf(&b, "  lodgroup %d hash=%v:", i, lookupThinHash(g.Header.UnkHash00))
		for _, e := range g.Entries {
			fmt.Fprintf(&b, " [%.3g..%.3g %v]", e.Detail.Min, e.Detail.Max, e.Indices)
		}
		b.WriteString("\n")
	}
	picks, shown, err := pickUnitMeshes(info, meshInfos, lookupThinHash)
	fmt.Fprintf(&b, "  picks %v shown %v err %v\n", picks, shown, err)
	for i, bone := range info.Bones {
		if i < 64 {
			fmt.Fprintf(&b, "  node %d %v\n", i, lookupThinHash(bone.NameHash))
		}
	}
	return b.String()
}
