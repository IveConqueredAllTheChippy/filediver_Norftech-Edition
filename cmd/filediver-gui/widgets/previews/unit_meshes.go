// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package previews

// Which meshes of a unit the preview draws, shared by the preview, the
// Model Grid and the grid's sort figures (triangles, size), so the numbers
// describe exactly what a tile shows.

import (
	"bytes"
	"encoding/binary"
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
func pickNamedMeshes(meshInfos []unit.MeshInfo, lookupThinHash func(stingray.ThinHash) string) (picks map[string]int, shownDefault map[string]bool, err error) {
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
		// fork: every named object is a helper, but the real meshes may have
		// names we do not know yet (0x...). The cut dune_walker sniper rifle
		// has only "c_body" and "c_bipod" (collision) named, and its five
		// visual LODs unnamed: it drew as two grey collision boxes. Take the
		// largest unnamed mesh if it beats every named one.
		if best, n := largestUnnamedMesh(meshInfos, lookupThinHash); best >= 0 && n > largestNamedTriangles(meshInfos, picks) {
			picks = map[string]int{"highest-detail": best}
			shownDefault = map[string]bool{"highest-detail": true}
			return picks, shownDefault, nil
		}
		// Every object looked like a helper. Some real meshes only match the weaker rules
		// (the SEAF medic backpack's one mesh is "medi_c"): show those rather than nothing.
		for object := range objects {
			if !strings.Contains(object, "shadow") && !strings.Contains(object, "coll") && !strings.Contains(object, "cull") {
				shownDefault[object] = true
				anyShown = true
			}
		}
	}
	if !anyShown {
		// fork: still nothing (a rock or crate whose every mesh is named like a
		// shadow, collision or cull mesh): show the most detailed one rather than
		// an empty "no preview" tile. These helper meshes are real shapes, only coarser.
		best, bestTris := "", -1
		for object, idx := range picks {
			tris := meshTriangles(meshInfos[idx])
			if tris > bestTris || (tris == bestTris && object < best) {
				best, bestTris = object, tris
			}
		}
		if best != "" {
			shownDefault[best] = true
		}
	}
	if _, ok := picks["glow_mesh"]; ok && len(picks) == 1 {
		// fork (FORK.md 222): the hologram planets name only the glow around them
		if best, _ := largestUnnamedMesh(meshInfos, lookupThinHash); best >= 0 {
			picks["planet"], shownDefault["planet"] = best, true
		}
	}
	return picks, shownDefault, nil
}

// pickUnitMeshes is pickNamedMeshes, and when no real mesh has a known name, the
// unnamed meshes picked from the unit's LOD groups (the most detailed entry of
// each group), leaving out the ones under a shadow or collision node. The cut
// dune_walker rifle is like this: its 19,077-triangle body has no known name, so
// only its two collision meshes were picked and the tile drew nothing.
// info may be nil (only names are used then); meshInfos must be info's own
// (not a geometry group's) for the LOD groups to apply.
func pickUnitMeshes(info *unit.Info, meshInfos []unit.MeshInfo, lookupThinHash func(stingray.ThinHash) string) (picks map[string]int, shownDefault map[string]bool, err error) {
	if picks, shownDefault := pickHD1Meshes(meshInfos, lookupThinHash); picks != nil {
		return picks, shownDefault, nil
	}
	// fork (FORK.md 151): what the file itself says each mesh is for comes first.
	if picks, shownDefault := pickMeshesByUse(info, meshInfos, lookupThinHash); picks != nil {
		return picks, shownDefault, nil
	}
	picks, shownDefault, err = pickNamedMeshes(meshInfos, lookupThinHash)
	if info == nil || len(info.LODGroups) == 0 || len(meshInfos) != len(info.MeshInfos) {
		return
	}
	for object := range picks {
		if object != "highest-detail" && !helperObjectName(object) {
			// A real named mesh is there: keep the names' choice. (Unnamed LOD
			// meshes next to named ones are often the same shape again, so adding
			// them would draw it twice: 187 units of 8.0.0.)
			return
		}
	}
	nodeName := func(i uint32) string {
		if int(i) < len(info.Bones) {
			return strings.ToLower(lookupThinHash(info.Bones[i].NameHash))
		}
		return ""
	}
	// under a shadow / collision node (or named like one)?
	helperNode := func(i uint32) bool {
		for depth := 0; depth < 16 && int(i) < len(info.Bones); depth++ {
			n := nodeName(i)
			if strings.Contains(n, "shadow") || strings.Contains(n, "collision") || strings.HasPrefix(n, "c_") {
				return true
			}
			p := info.Bones[i].ParentIndex
			if p == i || int(p) >= len(info.Bones) {
				break
			}
			i = p
		}
		return false
	}
	added := map[string]int{}
	for _, g := range info.LODGroups {
		best := -1
		for e := range g.Entries {
			if best < 0 || g.Entries[e].Detail.Max > g.Entries[best].Detail.Max {
				best = e
			}
		}
		if best < 0 {
			continue
		}
		for _, idx := range g.Entries[best].Indices {
			if int(idx) >= len(meshInfos) {
				continue
			}
			mi := meshInfos[idx]
			name := lookupThinHash(mi.Header.MeshName)
			if !strings.HasPrefix(name, "0x") || mi.Header.MeshType == unit.MeshTypeUnknown00 {
				continue // named meshes were handled by name
			}
			if helperNode(mi.Header.TransformIdx) {
				continue
			}
			added[name+" (LOD)"] = int(idx)
		}
	}
	if len(added) == 0 {
		return
	}
	if idx, ok := picks["highest-detail"]; ok {
		// No names at all: keep the single largest mesh unless the LOD set is
		// more detailed (on 8.0.0 it is for craters, ruins, stalactites; a few
		// adboards and rubble have a larger mesh outside their best LOD entry).
		lod := 0
		for _, i := range added {
			lod += meshTriangles(meshInfos[i])
		}
		if lod < meshTriangles(meshInfos[idx]) {
			return
		}
	}
	if picks == nil {
		picks, shownDefault = map[string]int{}, map[string]bool{}
	}
	// Real meshes found: the named helper meshes the weaker fallbacks showed go back to hidden.
	for object := range picks {
		if helperObjectName(object) || object == "highest-detail" {
			shownDefault[object] = false // (the largest mesh alone is one of the LOD meshes)
		}
	}
	for name, idx := range added {
		picks[name], shownDefault[name] = idx, true
	}
	return picks, shownDefault, nil
}

// largestUnnamedMesh returns the mesh with the most triangles among those
// whose name is unknown (and not of type 0), and its triangle count; -1 if none.
func largestUnnamedMesh(meshInfos []unit.MeshInfo, lookupThinHash func(stingray.ThinHash) string) (best, bestTris int) {
	best = -1
	for i, info := range meshInfos {
		if info.Header.MeshType == unit.MeshTypeUnknown00 || !strings.HasPrefix(lookupThinHash(info.Header.MeshName), "0x") {
			continue
		}
		if n := meshTriangles(info); n > bestTris {
			best, bestTris = i, n
		}
	}
	return best, bestTris
}

// largestNamedTriangles is the triangle count of the largest picked mesh.
func largestNamedTriangles(meshInfos []unit.MeshInfo, picks map[string]int) int {
	n := 0
	for _, idx := range picks {
		n = max(n, meshTriangles(meshInfos[idx]))
	}
	return n
}

// meshTriangles is the triangle count of a mesh (all its groups).
func meshTriangles(info unit.MeshInfo) int {
	n := 0
	for _, g := range info.Groups {
		n += int(g.NumIndices) / 3
	}
	return n
}

var realCollWords = strings.NewReplacer("collar", "co_ar", "collector", "co_ector", "collaps", "co_aps")

// helperObjectName reports whether an object name looks like a mesh that is
// not meant to be seen (shadow, cull, collision, rubble, debris, AI
// blockers, navigation).
func helperObjectName(object string) bool {
	// "coll" is for collision; real parts such as collars and water collectors have it too
	// (idea from upstream's meshShown).
	object = realCollWords.Replace(object)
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
	meshInfos := geoUnitMeshInfos(info, geoInfo)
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

// geoUnitMeshInfos builds the unit's mesh infos from its entry in a geometry group,
// placing each mesh by geoMeshPlacement.
func geoUnitMeshInfos(info *unit.Info, geoInfo geometrygroup.MeshInfo) []unit.MeshInfo {
	meshInfos := make([]unit.MeshInfo, 0, len(geoInfo.MeshHeaders))
	for idx, header := range geoInfo.MeshHeaders {
		meshName := geoInfo.MeshNames[idx]
		aabb, aabbIdx, transformIdx := geoMeshPlacement(info, meshName)
		meshInfos = append(meshInfos, unit.MeshInfo{
			Groups: header.Groups,
			Header: unit.MeshHeader{
				MeshName:           meshName,
				AABB:               aabb,
				AABBTransformIndex: aabbIdx,
				TransformIdx:       transformIdx,
				SkeletonMapIdx:     geoMeshSkeletonMap(info, meshName),
				MeshType:           unit.MeshTypeUnknown01,
				LayoutIdx:          int32(header.MeshLayoutIndex),
			},
			Materials: header.Materials,
		})
	}
	return meshInfos
}

// geoMeshPlacement returns the box and bones of a geometry-group mesh. Most units also
// list the mesh in their own mesh table, which holds its box and its node. fork (FORK.md 69): some units list no meshes at all (hellpod_delivery_system,
// robotics_module_hellpods): the mesh had a zero box, so the camera framed a point and
// could not move, and it was drawn without its bone, so robotics_module_hellpods' g_ref
// (a bone scaled 100x) came out 2 cm wide. Those meshes are now placed by the bone named
// like the mesh (preferably under game_mesh, as the glTF exporter does) and get no box:
// the caller measures their vertices instead.
func geoMeshPlacement(info *unit.Info, meshName stingray.ThinHash) (aabb unit.AABB, aabbIdx, transformIdx uint32) {
	for _, mi := range info.MeshInfos {
		if mi.Header.MeshName == meshName {
			// fork (FORK.md 164): with the node the unit's table names. It was node 0,
			// so the ship's walls, ceilings and belts lay on their side outside the frame.
			if int(mi.Header.TransformIdx) < len(info.Bones) {
				transformIdx = mi.Header.TransformIdx
			}
			return mi.Header.AABB, mi.Header.AABBTransformIndex, transformIdx
		}
	}
	if b := meshNameBone(info, meshName); b >= 0 {
		return aabb, uint32(b), uint32(b)
	}
	return aabb, 0, 0
}

// geoMeshSkeletonMap is the skeleton map a geometry-group mesh skins with: the one the
// unit's own mesh table gives the mesh of that name, as the glTF exporter does. fork
// (legacy animations): the geometry group holds no map index, and the header used to be
// left at 0. From 2024-03-06 on, the units' main meshes happen to use map 0, but in the
// release-day builds (2024-02-08, 2024-02-12) the weapon rack's main mesh uses map 3, so its
// vertices took map 0's bones and the rack flew apart whenever a clip played. A mesh the
// unit does not list keeps map 0.
func geoMeshSkeletonMap(info *unit.Info, meshName stingray.ThinHash) int32 {
	for _, mi := range info.MeshInfos {
		if mi.Header.MeshName == meshName {
			if idx := mi.Header.SkeletonMapIdx; idx >= 0 && int(idx) < len(info.SkeletonMaps) {
				return idx
			}
			return 0 // unskinned (-1) or out of range in the unit table: keep map 0 as before
		}
	}
	// fork (FORK.md 122): a mesh the unit does not list has no map of its own; map 0 belongs to
	// another mesh and gave its raw bone indices unrelated bones (generic_human's g_mannequin and
	// generic_human_female's g_body_old tore into shards). -1 lets the mesh loader guess the bones.
	return -1
}

// meshNameBone is the index of the bone named like the mesh, preferring one under the
// game_mesh bone; -1 if there is none.
func meshNameBone(info *unit.Info, meshName stingray.ThinHash) int {
	gameMesh := -1
	gameMeshHash := stingray.Sum("game_mesh").Thin()
	for i, b := range info.Bones {
		if b.NameHash == gameMeshHash {
			gameMesh = i
			break
		}
	}
	found := -1
	for i, b := range info.Bones {
		if b.NameHash != meshName {
			continue
		}
		if gameMesh >= 0 && int(b.ParentIndex) == gameMesh {
			return i
		}
		if found < 0 {
			found = i
		}
	}
	return found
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
	// HeaderExtent is the same figure from the boxes the unit file stores in
	// its mesh headers. SizeMismatch is true when the file's figure is more
	// than twice the real one (mesh header boxes more than 4 times their
	// vertices' box replaced by the vertices'); Extent is then the real size.
	HeaderExtent float32
	SizeMismatch bool
	// VertexChecked is true when MeasureUnit was asked for the size (needSize)
	// and so checked the header boxes against the vertices. When false, Extent
	// is the file's own figure and SizeMismatch is always false.
	VertexChecked bool
	Err           error
}

// MeasureUnit reads a unit's main data (and its geometry group's, if it has
// one) and works out its [UnitStats]. It also reads the GPU data of the shown
// meshes to check each header box against the real vertices (see
// [oversizedAABBFix]); if that fails the header boxes are used as they are.
// With needSize false the GPU data is not read: triangle counts are exact,
// sizes are the file's own figures.
func MeasureUnit(id stingray.Hash, getResource common.GetResourceFunc, lookupThinHash func(stingray.ThinHash) string, needSize bool) (st UnitStats) {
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
	meshInfos, layouts := info.MeshInfos, info.MeshLayouts
	var gpuData []byte
	if info.GeometryGroup.Value != 0 {
		if info.GeometryGroup.Value == devGeometryGroup {
			st.Err = fmt.Errorf("meshes are in a geometry group the game does not ship")
			return
		}
		meshInfos, layouts, gpuData, err = geometryGroupMeshInfos(getResource, info, fileID, needSize)
		if err != nil && needSize {
			// The figures need only the main data; measure without the vertex check.
			gpuData = nil
			meshInfos, _, _, err = geometryGroupMeshInfos(getResource, info, fileID, false)
		}
		if err != nil {
			st.Err = err
			return
		}
	} else if needSize {
		if data, ok, err := getResource(fileID, stingray.DataGPU); err == nil && ok {
			gpuData = data
		}
	}
	st.VertexChecked = needSize
	if len(meshInfos) == 0 {
		if len(info.TerrainInfos) > 0 {
			st.Err = fmt.Errorf("terrain unit, no mesh figures")
			return
		}
		st.Err = fmt.Errorf("no meshes")
		return
	}
	for _, mi := range meshInfos {
		st.AllTriangles += meshTriangles(mi)
	}
	picks, shown, err := pickUnitMeshes(info, meshInfos, lookupThinHash)
	if err != nil {
		st.Err = err
		return
	}
	var toLoad []uint32
	for object, idx := range picks {
		if shown[object] {
			toLoad = append(toLoad, uint32(idx))
		}
	}
	bone := func(i uint32) mgl32.Mat4 {
		if int(i) < len(info.Bones) {
			return info.Bones[i].Matrix
		}
		return mgl32.Ident4()
	}
	var real, header boxAcc
	for _, idx := range toLoad {
		mi := meshInfos[idx]
		st.Triangles += meshTriangles(mi)
		hb := [2]mgl32.Vec3{mi.Header.AABB.Min, mi.Header.AABB.Max}
		if hb[0] == hb[1] {
			// fork (FORK.md 69): a geometry-group mesh the unit does not list has no box;
			// its vertices give the size.
			if vb, ok := vertexBox(gpuData, mi, layouts); ok {
				header.add(bone(mi.Header.TransformIdx), vb)
				real.add(bone(mi.Header.TransformIdx), vb)
			}
			continue
		}
		header.add(bone(mi.Header.AABBTransformIndex), hb)
		if vb, ok := vertexBox(gpuData, mi, layouts); ok && boxTooLarge(hb, vb) {
			real.add(bone(mi.Header.TransformIdx), vb)
		} else {
			real.add(bone(mi.Header.AABBTransformIndex), hb)
		}
	}
	st.Extent, st.HeaderExtent = real.extent(), header.extent()
	// Only a stated size clearly larger than the measured one counts as a
	// mismatch. When the vertex boxes come out larger (a mesh placed by a
	// transform we don't model) or about the same (another mesh sets the
	// size anyway), keep the file's figure.
	if st.HeaderExtent > 2*st.Extent && st.Extent > 0 {
		st.SizeMismatch = true
	} else {
		st.SizeMismatch = false
		st.Extent = st.HeaderExtent
	}
	return
}

// boxAcc collects the corners of transformed boxes.
type boxAcc struct {
	lo, hi mgl32.Vec3
	any    bool
}

func (b *boxAcc) add(mat mgl32.Mat4, box [2]mgl32.Vec3) {
	a, c := box[0], box[1]
	for i := 0; i < 8; i++ {
		v := mgl32.Vec3{pick(i&1 != 0, c[0], a[0]), pick(i&2 != 0, c[1], a[1]), pick(i&4 != 0, c[2], a[2])}
		b.addPoint(mat.Mul4x1(v.Vec4(1)).Vec3())
	}
}

// addPoint grows the box to hold p.
func (b *boxAcc) addPoint(p mgl32.Vec3) {
	if !b.any {
		b.lo, b.hi, b.any = p, p, true
		return
	}
	for k := 0; k < 3; k++ {
		b.lo[k] = min(b.lo[k], p[k])
		b.hi[k] = max(b.hi[k], p[k])
	}
}

// box returns the collected box as {min, max}.
func (b *boxAcc) box() [2]mgl32.Vec3 { return [2]mgl32.Vec3{b.lo, b.hi} }

func (b *boxAcc) extent() float32 {
	if !b.any {
		return 0
	}
	d := b.hi.Sub(b.lo)
	return max(d[0], d[1], d[2])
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
	var acc boxAcc
	for _, p := range positions {
		acc.addPoint(p)
	}
	box = acc.box()
	return box, boxTooLarge(header, box)
}

// boxBoneScaleMismatch reports whether the bone a mesh's header box hangs on
// scales more than 4 times differently from the bone the mesh is drawn with
// (fork, FORK.md 96).
func boxBoneScaleMismatch(boxBone, drawBone mgl32.Mat4) bool {
	scale := func(m mgl32.Mat4) float32 {
		return max(m.Col(0).Vec3().Len(), m.Col(1).Vec3().Len(), m.Col(2).Vec3().Len())
	}
	b, d := scale(boxBone), scale(drawBone)
	if b <= 0 || d <= 0 {
		return false
	}
	return b > 4*d || d > 4*b
}

// boxTooLarge reports whether header is more than 4 times larger than real on
// its longest side.
func boxTooLarge(header, real [2]mgl32.Vec3) bool {
	hd := header[1].Sub(header[0])
	vd := real[1].Sub(real[0])
	hs, vs := max(hd[0], hd[1], hd[2]), max(vd[0], vd[1], vd[2])
	return vs > 0 && hs > 4*vs
}

// vertexBox is the bounding box of a mesh's vertex positions, read straight
// from the GPU data (positions only, no other attribute is decoded, so it is
// cheap enough for the Model Grid's size sort). ok is false when the mesh
// has no readable float32 positions.
func vertexBox(gpu []byte, mi unit.MeshInfo, layouts []unit.MeshLayout) (box [2]mgl32.Vec3, ok bool) {
	if gpu == nil || mi.Header.LayoutIdx < 0 || int(mi.Header.LayoutIdx) >= len(layouts) {
		return box, false
	}
	l := layouts[mi.Header.LayoutIdx]
	posOff := -1
	off := 0
	for _, item := range l.Items[:min(l.NumItems, uint32(len(l.Items)))] {
		if item.Type == unit.ItemPosition {
			if item.Format != unit.FormatVec3F {
				return box, false
			}
			posOff = off
			break
		}
		sz := item.Format.Size()
		if sz < 0 {
			return box, false
		}
		off += sz
	}
	if posOff < 0 || l.VertexStride == 0 {
		return box, false
	}
	f := func(at int) float32 { return math.Float32frombits(binary.LittleEndian.Uint32(gpu[at:])) }
	var acc boxAcc
	for _, g := range mi.Groups {
		for i := uint32(0); i < g.NumVertices; i++ {
			at := int(l.VertexOffset) + int(g.VertexOffset+i)*int(l.VertexStride) + posOff
			if at < 0 || at+12 > len(gpu) {
				return box, false
			}
			acc.addPoint(mgl32.Vec3{f(at), f(at + 4), f(at + 8)})
		}
	}
	return acc.box(), acc.any
}
