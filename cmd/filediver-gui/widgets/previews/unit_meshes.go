// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package previews

// Which meshes of a unit the preview draws, shared by the preview, the
// Model Grid and the grid's sort figures (triangles, size), so the numbers
// describe exactly what a tile shows.

import (
	"bytes"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/xypwn/filediver/cmd/filediver-gui/widgets/previews/common"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/unit"
	geometrygroup "github.com/xypwn/filediver/stingray/unit/geometry_group"
)

// pickUnitMeshes groups a unit's meshes into objects by their names and
// picks the most detailed LOD of each. It returns object name -> mesh index
// and whether each object is shown by default (shadow, cull, collision,
// rubble, debris and similar helper meshes are hidden). If no mesh has a
// known name, the single largest mesh is picked as "highest-detail".
func pickUnitMeshes(meshInfos []unit.MeshInfo, lookupThinHash func(stingray.ThinHash) string) (picks map[string]int, shownDefault map[string]bool, err error) {
	objects := make(map[string]map[string]int)
	for idx, info := range meshInfos {
		meshName := lookupThinHash(info.Header.MeshName)
		if vistaName, ok := vistaMeshes[info.Header.MeshName]; ok {
			meshName = vistaName
		}
		if strings.HasPrefix(meshName, "0x") {
			continue
		}
		object := objectRegex.FindStringSubmatch(meshName)
		if object == nil || object[2] == "" {
			continue
		}
		objectName := object[2]
		if object[3] != "" {
			objectName += "_" + object[3]
		}
		if object[4] != "" {
			objectName += "_" + object[4]
		}
		lods, ok := objects[objectName]
		if !ok {
			lods = make(map[string]int)
			objects[objectName] = lods
		}
		lods[object[5]] = idx
	}

	picks = make(map[string]int)
	shownDefault = make(map[string]bool)
	if len(objects) == 0 {
		best, bestCount := -1, -1
		for i, info := range meshInfos {
			for _, group := range info.Groups {
				if int(group.NumIndices) > bestCount && info.Header.MeshType != unit.MeshTypeUnknown00 {
					best, bestCount = i, int(group.NumIndices)
				}
			}
		}
		if best == -1 {
			return nil, nil, fmt.Errorf("unable to find mesh to load")
		}
		picks["highest-detail"] = best
		shownDefault["highest-detail"] = true
		return picks, shownDefault, nil
	}
	anyShown := false
	for object, lods := range objects {
		picks[object] = lods[slices.Sorted(maps.Keys(lods))[0]]
		shownDefault[object] = !helperObjectName(object)
		anyShown = anyShown || shownDefault[object]
	}
	if !anyShown {
		// Every object looked like a helper. Some real meshes only match the weaker rules
		// (the SEAF medic backpack's one mesh is "medi_c"): show those rather than nothing.
		for object := range objects {
			if !strings.Contains(object, "shadow") && !strings.Contains(object, "coll") && !strings.Contains(object, "cull") {
				shownDefault[object] = true
			}
		}
	}
	return picks, shownDefault, nil
}

// helperObjectName reports whether an object name looks like a mesh that is
// not meant to be seen (shadow, cull, collision, rubble, debris, AI
// blockers, navigation).
func helperObjectName(object string) bool {
	return strings.Contains(object, "shadow") ||
		strings.HasPrefix(object, "c_") ||
		strings.HasSuffix(object, "_c") ||
		strings.Contains(object, "cull") ||
		strings.Contains(object, "coll") ||
		(strings.HasSuffix(object, "rubble") && !strings.Contains(object, "rock")) ||
		(strings.HasPrefix(object, "rubble") && !strings.Contains(object, "rock")) ||
		strings.HasSuffix(object, "debris") ||
		object == "ai_blocker" ||
		object == "v" ||
		object == "navigation"
}

// geometryGroupMeshInfos returns the mesh infos, layouts and GPU data of a
// unit whose meshes live in a geometry group.
func geometryGroupMeshInfos(getResource common.GetResourceFunc, info *unit.Info, fileID stingray.FileID, needGPU bool) ([]unit.MeshInfo, []unit.MeshLayout, []byte, error) {
	geoID := stingray.NewFileID(info.GeometryGroup, stingray.Sum("geometry_group"))
	geoMain, exists, err := getResource(geoID, stingray.DataMain)
	if !exists {
		return nil, nil, nil, fmt.Errorf("%v.geometry_group does not exist", info.GeometryGroup.String())
	} else if err != nil {
		return nil, nil, nil, fmt.Errorf("failed to load %v.geometry_group: %v", info.GeometryGroup.String(), err)
	}
	geoGroup, err := geometrygroup.LoadGeometryGroup(bytes.NewReader(geoMain))
	if err != nil {
		return nil, nil, nil, fmt.Errorf("failed to parse %v.geometry_group: %v", info.GeometryGroup.String(), err)
	}
	geoInfo, ok := geoGroup.MeshInfos[fileID.Name]
	if !ok {
		return nil, nil, nil, fmt.Errorf("%v.geometry_group does not contain %v.unit", info.GeometryGroup.String(), fileID)
	}
	meshInfos := make([]unit.MeshInfo, 0, len(geoInfo.MeshHeaders))
	for idx, header := range geoInfo.MeshHeaders {
		meshName := geoInfo.MeshNames[idx]
		var aabb unit.AABB
		var transformIdx uint32
		for _, meshInfo := range info.MeshInfos {
			if meshInfo.Header.MeshName == meshName {
				aabb = meshInfo.Header.AABB
				transformIdx = meshInfo.Header.AABBTransformIndex
				break
			}
		}
		meshInfos = append(meshInfos, unit.MeshInfo{
			Groups: header.Groups,
			Header: unit.MeshHeader{
				MeshName:           meshName,
				AABB:               aabb,
				AABBTransformIndex: transformIdx,
				MeshType:           unit.MeshTypeUnknown01,
				LayoutIdx:          int32(header.MeshLayoutIndex),
			},
			Materials: header.Materials,
		})
	}
	if !needGPU {
		return meshInfos, geoGroup.MeshLayouts, nil, nil
	}
	geoGPU, exists, err := getResource(geoID, stingray.DataGPU)
	if !exists {
		return nil, nil, nil, fmt.Errorf("%v.geometry_group missing gpu data", info.GeometryGroup.String())
	} else if err != nil {
		return nil, nil, nil, fmt.Errorf("failed to load %v.geometry_group gpu data: %v", info.GeometryGroup.String(), err)
	}
	return meshInfos, geoGroup.MeshLayouts, geoGPU, nil
}

// devGeometryGroup is a "dev assets" geometry group that isn't in the game's
// release, so a unit pointing at it is treated as having none.
const devGeometryGroup = 0xfce38c71ca9c2166

// UnitStats are the figures the Model Grid can sort by. Triangles and
// Extent describe the meshes a tile shows (the most detailed LOD of each
// visible object); AllTriangles counts every mesh and LOD, helper meshes
// included.
type UnitStats struct {
	Triangles    int
	AllTriangles int
	Extent       float32 // largest side of the shown meshes' bounding box, in game units (metres)
	Err          error
}

// MeasureUnit reads a unit's main data (and its geometry group's main data,
// if it has one) and works out its [UnitStats]. It loads no GPU data.
func MeasureUnit(id stingray.Hash, getResource common.GetResourceFunc, lookupThinHash func(stingray.ThinHash) string) (st UnitStats) {
	fileID := stingray.NewFileID(id, UNIT)
	mainData, ok, err := getResource(fileID, stingray.DataMain)
	if err != nil || !ok {
		st.Err = fmt.Errorf("no unit data: %v", err)
		return
	}
	info, err := unit.LoadInfo(bytes.NewReader(mainData))
	if err != nil {
		st.Err = err
		return
	}
	meshInfos := info.MeshInfos
	if info.GeometryGroup.Value != 0 {
		if info.GeometryGroup.Value == devGeometryGroup {
			st.Err = fmt.Errorf("meshes are in a geometry group the game does not ship")
			return
		}
		meshInfos, _, _, err = geometryGroupMeshInfos(getResource, info, fileID, false)
		if err != nil {
			st.Err = err
			return
		}
	}
	if len(meshInfos) == 0 {
		if len(info.TerrainInfos) > 0 {
			st.Err = fmt.Errorf("terrain unit, no mesh figures")
			return
		}
		st.Err = fmt.Errorf("no meshes")
		return
	}
	for _, mi := range meshInfos {
		for _, g := range mi.Groups {
			st.AllTriangles += int(g.NumIndices) / 3
		}
	}
	picks, shown, err := pickUnitMeshes(meshInfos, lookupThinHash)
	if err != nil {
		st.Err = err
		return
	}
	lo := mgl32.Vec3{math.MaxFloat32, math.MaxFloat32, math.MaxFloat32}
	hi := lo.Mul(-1)
	anyBox := false
	for object, idx := range picks {
		if !shown[object] {
			continue
		}
		mi := meshInfos[idx]
		for _, g := range mi.Groups {
			st.Triangles += int(g.NumIndices) / 3
		}
		mat := mgl32.Ident4()
		if int(mi.Header.AABBTransformIndex) < len(info.Bones) {
			mat = info.Bones[mi.Header.AABBTransformIndex].Matrix
		}
		a, b := mi.Header.AABB.Min, mi.Header.AABB.Max
		if a == b {
			continue
		}
		for c := 0; c < 8; c++ {
			v := mgl32.Vec3{pick(c&1 != 0, b[0], a[0]), pick(c&2 != 0, b[1], a[1]), pick(c&4 != 0, b[2], a[2])}
			p := mat.Mul4x1(v.Vec4(1)).Vec3()
			for k := 0; k < 3; k++ {
				lo[k] = min(lo[k], p[k])
				hi[k] = max(hi[k], p[k])
			}
			anyBox = true
		}
	}
	if anyBox {
		d := hi.Sub(lo)
		st.Extent = max(d[0], d[1], d[2])
	}
	return
}

func pick(c bool, a, b float32) float32 {
	if c {
		return a
	}
	return b
}

// oversizedAABBFix returns the bounding box of positions when the mesh header's
// box is more than 4 times larger on its longest side, else ok is false. Some
// units (cyborg_fighter, 8.0.0) carry a header box hundreds of metres wide,
// presumably for culling while they fly; framing on it leaves an empty tile.
func oversizedAABBFix(header [2]mgl32.Vec3, positions [][3]float32) (box [2]mgl32.Vec3, ok bool) {
	if len(positions) == 0 {
		return box, false
	}
	lo := mgl32.Vec3(positions[0])
	hi := lo
	for _, p := range positions[1:] {
		for k := 0; k < 3; k++ {
			lo[k] = min(lo[k], p[k])
			hi[k] = max(hi[k], p[k])
		}
	}
	hd := header[1].Sub(header[0])
	vd := hi.Sub(lo)
	hs, vs := max(hd[0], hd[1], hd[2]), max(vd[0], vd[1], vd[2])
	if vs <= 0 || hs <= 4*vs {
		return box, false
	}
	return [2]mgl32.Vec3{lo, hi}, true
}
