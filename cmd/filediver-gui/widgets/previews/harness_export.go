//go:build gridharness

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package previews

import (
	"bytes"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/go-gl/gl/v4.3-core/gl"
	"github.com/go-gl/mathgl/mgl32"
	datalib "github.com/xypwn/filediver/datalibrary"
	"github.com/xypwn/filediver/extractor/planet_look"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/unit"
)

// HarnessRender renders one Model Grid tile and returns its RGBA pixels
// (top row first). Only built with the gridharness tag (offline checks).
func (t *UnitThumbnails) HarnessRender(id stingray.Hash) (pix []byte, size int, err error) {
	return t.harnessPixels(t.render(id))
}

// HarnessRenderTile renders a tile through TileImage / TileLoad, as the
// Model Grid's non-unit tabs do (levels, prefabs, SpeedTree plants, decals).
func (t *UnitThumbnails) HarnessRenderTile(id stingray.Hash) (pix []byte, size int, err error) {
	return t.harnessPixels(t.renderTile(id))
}

// HarnessRenderAssembly renders an assembly (Kit Assembler) like a Model Grid tile.
func (t *UnitThumbnails) HarnessRenderAssembly(id stingray.Hash, parts []AssemblyPart) (pix []byte, size int, res AssemblyResult, err error) {
	th := t.renderWith(id, func(pv *UnitPreviewState) error {
		res = pv.LoadAssembly(id, "assembly", parts, nil)
		return nil
	})
	pix, size, err = t.harnessPixels(th)
	return
}

// HarnessRenderAssemblyClip renders an assembly with clip played on its base, paused at
// at seconds. prime samples the base before the frame, like the interactive preview's
// earlier frames do; without it the frame shows what a first frame shows.
//
// With twoFrames the scene is drawn first at the clip's start and then again at at, as
// the interactive preview draws later frames.
func (t *UnitThumbnails) HarnessRenderAssemblyClip(id stingray.Hash, parts []AssemblyPart, clip stingray.Hash, at float32, prime, twoFrames bool) (pix []byte, size int, res AssemblyResult, err error) {
	// the camera is framed on the rest pose; the clip starts after that
	harnessAfterFrame = func(pv *UnitPreviewState) {
		if err := pv.PlayAnimation(clip); err != nil {
			return
		}
		pv.animation.sampleTime = at
		if twoFrames {
			pv.animation.sampleTime = 0
		}
		pv.animation.play = false
		if prime {
			pv.animation.Sample(parts[0].Unit, mgl32.Ident4())
		}
	}
	if twoFrames {
		harnessRedraw = func(pv *UnitPreviewState) bool {
			pv.animation.sampleTime = at
			return true
		}
	}
	defer func() { harnessAfterFrame, harnessRedraw = nil, nil }()
	th := t.renderWith(id, func(pv *UnitPreviewState) error {
		res = pv.LoadAssembly(id, "assembly", parts, nil)
		return nil
	})
	pix, size, err = t.harnessPixels(th)
	return
}

// HarnessRenderRider draws unit id, seats a diver (avatar) on seat as the Animations window
// does, and draws the same scene again (the selector's masks copied to the shown ones, as
// the preview does every frame). before/after are the two frames; diff lists what changed
// in the draw state of the unit's own objects.
//
// With unitClip set, the unit plays it (from at) in the second frame, and with riderClip
// set and seated, the diver plays riderClip with it; seated false leaves the diver out.
// door and slide are for SlideRider.
func (t *UnitThumbnails) HarnessRenderRider(id, avatar stingray.Hash, seat stingray.ThinHash, seatName string, unitClip, riderClip stingray.Hash, at float32, seated bool, door stingray.ThinHash, slide float32) (before, after []byte, size int, diff string, err error) {
	snap := func(pv *UnitPreviewState) map[string]string {
		m := map[string]string{}
		n := max(int(pv.numUdims), 1)
		m["selector numUdims"] = fmt.Sprint(pv.numUdims)
		m["selector names"] = fmt.Sprint(pv.udimNames[:n])
		m["selector selected"] = fmt.Sprint(pv.udimsSelected[:n])
		m["selector shown"] = fmt.Sprint(pv.udimsShown[:n])
		for fid, objs := range pv.objects {
			key := fid.Name.String()
			if fid.Name == id {
				key = "unit"
			}
			for name, o := range objs {
				m[key+" shown "+name] = fmt.Sprint(pv.objectsShown[fid][name])
				m[key+" hasMasks "+name] = fmt.Sprint(o.hasVisibilityMasks)
				m[key+" matrix "+name] = fmt.Sprint(o.matrix.Col(3))
				m[key+" materials "+name] = fmt.Sprint(len(o.materials))
				for k, mat := range o.materials {
					if mat == nil {
						continue
					}
					var v int32 = -9
					if loc := mat.GetUniform("hasVisibilityMasks"); loc >= 0 {
						gl.GetUniformiv(mat.Program(), loc, &v)
					}
					m[fmt.Sprintf("%s glMasks %s/%d", key, name, k)] = fmt.Sprintf("prog %d = %d", mat.Program(), v)
				}
			}
			if u, ok := pv.unitUdims[fid]; ok {
				m[key+" own masks"] = fmt.Sprint(u[:n])
			}
		}
		return m
	}
	var first, second map[string]string
	harnessRedraw = func(pv *UnitPreviewState) bool {
		before, size = t.readTex(harnessTex)
		first = snap(pv)
		if unitClip.Value != 0 {
			if perr := pv.PlayAnimation(unitClip); perr != nil {
				err = perr
				return false
			}
		}
		if seated {
			if rerr := pv.AddRider(avatar, seat, seatName); rerr != nil {
				err = rerr
				return false
			}
			if riderClip.Value != 0 {
				if rerr := pv.PlayRider(seat, riderClip, true); rerr != nil {
					err = rerr
					return false
				}
				pv.SlideRider(seat, door, slide)
			}
		}
		if unitClip.Value != 0 {
			pv.animation.sampleTime = at
			pv.animation.play = false
		} else {
			for _, r := range pv.riders { // the unit has no clip for this: the diver plays alone
				r.anim.sampleTime, r.anim.play = at, false
			}
		}
		pv.updateRiders()
		pv.applyDefaultVisibilityMasks()
		return true
	}
	harnessAfterRedraw = func(pv *UnitPreviewState) { second = snap(pv) }
	defer func() { harnessRedraw, harnessAfterRedraw = nil, nil }()
	unitID := stingray.NewFileID(id, UNIT)
	th := t.renderWith(id, func(pv *UnitPreviewState) error {
		mainData, _, err := t.getResource(unitID, stingray.DataMain)
		if err != nil {
			return err
		}
		gpuData, _, _ := t.getResource(unitID, stingray.DataGPU)
		return pv.LoadUnit(id, mainData, gpuData, nil)
	})
	if err != nil {
		return
	}
	if th.err != nil {
		return nil, nil, 0, "", th.err
	}
	after, size, err = t.harnessPixels(th)
	var keys []string
	for k := range first {
		keys = append(keys, k)
	}
	for k := range second {
		if _, ok := first[k]; !ok {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	for _, k := range keys {
		x, okx := first[k]
		y, oky := second[k]
		if okx && oky && x != y {
			diff += fmt.Sprintf("changed %s: %s -> %s\n", k, x, y)
		} else if okx && !oky {
			diff += fmt.Sprintf("gone %s: %s\n", k, x)
		} else if !okx && oky && strings.HasPrefix(k, "unit") {
			diff += fmt.Sprintf("new %s: %s\n", k, y)
		}
	}
	return
}

func (t *UnitThumbnails) harnessPixels(th *unitThumb) (pix []byte, size int, err error) {
	if th.err != nil {
		return nil, 0, th.err
	}
	defer gl.DeleteTextures(1, &th.tex)
	pix, size = t.readTex(th.tex)
	return pix, size, nil
}

// readTex reads a tile texture's RGBA pixels (top row first) and keeps the texture.
func (t *UnitThumbnails) readTex(tex uint32) (pix []byte, size int) {
	size = int(t.renderSize)
	pix = make([]byte, size*size*4)
	gl.BindTexture(gl.TEXTURE_2D, tex)
	gl.PixelStorei(gl.PACK_ALIGNMENT, 1)
	gl.GetTexImage(gl.TEXTURE_2D, 0, gl.RGBA, gl.UNSIGNED_BYTE, gl.Ptr(pix))
	gl.BindTexture(gl.TEXTURE_2D, 0)
	row := size * 4
	tmp := make([]byte, row)
	for y := 0; y < size/2; y++ {
		a, b := pix[y*row:(y+1)*row], pix[(size-1-y)*row:(size-y)*row]
		copy(tmp, a)
		copy(a, b)
		copy(b, tmp)
	}
	return pix, size
}

// HarnessDescribe prints what the last load put in the scene (debug aid).
func (t *UnitThumbnails) HarnessDescribe(id stingray.Hash) string {
	pv := t.pv
	s := ""
	mainData, _, _ := t.getResource(stingray.NewFileID(id, UNIT), stingray.DataMain)
	gpuData, _, _ := t.getResource(stingray.NewFileID(id, UNIT), stingray.DataGPU)
	pv.Clear()
	if err := pv.LoadUnit(id, mainData, gpuData, nil); err != nil {
		return err.Error()
	}
	ok := t.frame()
	s += fmt.Sprintf("frame=%v modelPos=%v dist=%v nodes=%d\n", ok, pv.modelPos, pv.viewDistance, len(pv.nodes))
	for i := 0; i < int(pv.numUdims); i++ {
		s += fmt.Sprintf("  mask %d %q default=%v\n", i, pv.udimNames[i], pv.udimsShownDefault[i])
	}
	for fid, objs := range pv.objects {
		for name, o := range objs {
			s += fmt.Sprintf("  %v %q shown=%v aabb=%v nIdx=%v\n", fid.Name, name, pv.objectsShown[fid][name], pv.aabb[fid][name], o.numIndices)
			if ps := pv.meshPositions[fid][name]; len(ps) > 0 {
				lo, hi := ps[0], ps[0]
				for _, p := range ps {
					for k := 0; k < 3; k++ {
						lo[k], hi[k] = min(lo[k], p[k]), max(hi[k], p[k])
					}
				}
				s += fmt.Sprintf("     vertex box %v %v, aabbMat=%v, objMat=%v\n", lo, hi, pv.aabbMat[fid][name], o.matrix)
			}
			for gi, m := range o.materials {
				s += fmt.Sprintf("     mat %d use=%v %T\n", gi, m.Use(), m)
			}
		}
	}
	pv.Clear()
	return s
}

// HarnessMaterials lists every material of the last loaded unit with its textures (debug aid).
func (t *UnitThumbnails) HarnessMaterials(id stingray.Hash) string {
	pv := t.pv
	s := ""
	mainData, _, _ := t.getResource(stingray.NewFileID(id, UNIT), stingray.DataMain)
	gpuData, _, _ := t.getResource(stingray.NewFileID(id, UNIT), stingray.DataGPU)
	pv.Clear()
	if err := pv.LoadUnit(id, mainData, gpuData, nil); err != nil {
		return err.Error()
	}
	for fid, objs := range pv.objects {
		for name, o := range objs {
			s += fmt.Sprintf("  obj %v %q shown=%v\n", t.lookupHash(fid.Name), name, pv.objectsShown[fid][name])
			for gi, m := range o.materials {
				s += fmt.Sprintf("     mat %d %T %q id=%v shown=%v\n", gi, m, m.Name(), t.lookupHash(m.ID().Name), m.Shown())
				if info, err := loadMaterialInfo(t.getResource, m.ID()); err == nil {
					s += fmt.Sprintf("       base=%v\n", t.lookupHash(info.BaseMaterial))
					for k, v := range info.Textures {
						s += fmt.Sprintf("       slot %-36s = %v\n", pv.lookupThinHash(k), t.lookupHash(v))
					}
					for k, v := range info.Settings {
						s += fmt.Sprintf("       set  %-36s = %v\n", pv.lookupThinHash(k), v)
					}
				}
				for _, tx := range m.Textures() {
					slot, tname, tid, target := tx.Info()
					var w, h, dd int32
					if tid != 0 {
						gl.BindTexture(target, tid)
						gl.GetTexLevelParameteriv(target, 0, gl.TEXTURE_WIDTH, &w)
						gl.GetTexLevelParameteriv(target, 0, gl.TEXTURE_HEIGHT, &h)
						gl.GetTexLevelParameteriv(target, 0, gl.TEXTURE_DEPTH, &dd)
						gl.BindTexture(target, 0)
					}
					s += fmt.Sprintf("        %-40s %v gl=%d %dx%dx%d\n", slot, t.lookupHash(tname), tid, w, h, dd)
				}
			}
		}
	}
	pv.Clear()
	return s
}

// HarnessUDIMs counts the triangles of each mesh per UV tile (the
// visibility-mask index the geometry shader uses) and says whether the
// default mask set shows that tile (debug aid).
func (t *UnitThumbnails) HarnessUDIMs(id stingray.Hash) string {
	pv := t.pv
	mainData, _, _ := t.getResource(stingray.NewFileID(id, UNIT), stingray.DataMain)
	gpuData, _, _ := t.getResource(stingray.NewFileID(id, UNIT), stingray.DataGPU)
	pv.Clear()
	if err := pv.LoadUnit(id, mainData, gpuData, nil); err != nil {
		return err.Error()
	}
	defer pv.Clear()
	info, err := unit.LoadInfo(bytes.NewReader(mainData))
	if err != nil || len(info.MeshInfos) == 0 || info.GeometryGroup.Value != 0 {
		return fmt.Sprintf("  udims: skipped (%v)\n", err)
	}
	meshes, _, err := pv.loadMeshes(stingray.NewFileID(id, UNIT), info, info.MeshInfos, info.MeshLayouts, gpuData)
	if err != nil {
		return err.Error()
	}
	s := ""
	for name, m := range meshes {
		if len(m.UVCoords) == 0 {
			s += fmt.Sprintf("  udims %q: no UVs\n", name)
			continue
		}
		uv := m.UVCoords[0]
		tile := func(i uint32) int {
			u, v := uv[i][0], uv[i][1]
			x := math.Floor(math.Min(math.Max(float64(u), 0), 31.999))
			y := math.Floor(math.Min(math.Max(0.99-float64(v), 0), 1))
			return int(x + 32*y)
		}
		counts := map[int]int{}
		for _, grp := range m.Indices {
			for i := 0; i+2 < len(grp); i += 3 {
				counts[min(tile(grp[i]), tile(grp[i+1]), tile(grp[i+2]))]++
			}
		}
		keys := make([]int, 0, len(counts))
		for k := range counts {
			keys = append(keys, k)
		}
		sort.Ints(keys)
		s += fmt.Sprintf("  udims %q:", name)
		for _, k := range keys {
			shown := k < 64 && pv.udimsShownDefault[k]
			s += fmt.Sprintf(" %d(%s)=%d/%v", k, pv.udimNames[min(k, 63)], counts[k], shown)
		}
		s += "\n"
	}
	return s
}

// SetHarnessMasks sets which visibility-mask tiles the next tiles draw:
// "all", or a comma-separated list of tile numbers. "" keeps the defaults.
func SetHarnessMasks(spec string) {
	if spec == "" {
		harnessMaskHook = nil
		return
	}
	harnessMaskHook = func(sel *[64]bool) {
		for i := range sel {
			sel[i] = spec == "all"
		}
		if spec == "all" {
			return
		}
		for _, f := range strings.Split(spec, ",") {
			if n, err := strconv.Atoi(strings.TrimSpace(f)); err == nil && n >= 0 && n < 64 {
				sel[n] = true
			}
		}
	}
}

// MaskListFallbacks returns how many loads so far replaced a mask list that
// did not fit the mesh (visibility_mask_fit.go).
func MaskListFallbacks() int { return maskListFallbacks }

// HarnessMeshList lists every mesh of a unit: name, type, triangles (debug aid).
func (t *UnitThumbnails) HarnessMeshList(id stingray.Hash) string {
	mainData, _, _ := t.getResource(stingray.NewFileID(id, UNIT), stingray.DataMain)
	info, err := unit.LoadInfo(bytes.NewReader(mainData))
	if err != nil {
		return err.Error() + "\n"
	}
	s := fmt.Sprintf("  geometry group %v, %d meshes\n", info.GeometryGroup, len(info.MeshInfos))
	for i, mi := range info.MeshInfos {
		s += fmt.Sprintf("  mesh %d %q type=%v tris=%d\n", i, t.pv.lookupThinHash(mi.Header.MeshName), mi.Header.MeshType, meshTriangles(mi))
	}
	return s
}

// HarnessRenderArmorSet draws a set the way the Kit Assembler's "Assemble in Preview" does
// (LoadArmorSetByKit: every piece of every body type, avatar skeleton and state machine).
// only, when set, keeps the units whose name contains it and lists every unit.
func (t *UnitThumbnails) HarnessRenderArmorSet(kitID uint32, only string) (pix []byte, size int, err error) {
	th := t.renderWith(stingray.Hash{Value: uint64(kitID)}, func(pv *UnitPreviewState) error {
		if !pv.LoadArmorSetByKit(kitID) {
			return fmt.Errorf("kit %v not found", kitID)
		}
		if only != "" {
			for fid, objs := range pv.objects {
				name := t.lookupHash(fid.Name)
				keep := strings.Contains(name, only)
				for o := range objs {
					fmt.Printf("OBJ\t%v\t%v\tshown %v\tkeep %v\n", name, o, pv.objectsShown[fid][o], keep)
					if !keep && pv.objectsShown[fid] != nil {
						pv.objectsShown[fid][o] = false
					}
				}
			}
		}
		return nil
	})
	pix, size, err = t.harnessPixels(th)
	return
}

// HarnessSetSkinTone picks the skin tone of the pictures (gridharness -skintone).
func (t *UnitThumbnails) HarnessSetSkinTone(tone int) { t.pv.SetSkinTone(tone) }

// HarnessSky shows a sky behind the renders, which tiles do not have: that of the planet with
// this model, or the usual one for an unknown model.
func (t *UnitThumbnails) HarnessSky(name string, planet stingray.Hash) {
	SetViewportSky(name)
	t.pv.skyAllowed = true
	if c, err := planet_look.LoadCatalog(); err == nil {
		for _, p := range c.Planets {
			if p.MissionPlanetUnit == planet {
				chosen := "sky"
				t.pv.planets.Name, t.pv.planets.Planets = &chosen, map[string]datalib.PlanetData{chosen: p}
				return
			}
		}
	}
}
