// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package previews

// Kit pictures: renders one customization kit (an armor, a helmet or a cape) on its own to an
// RGBA image with a transparent background, using the same renderer and materials as the
// interactive Armor Set view. Used by the batch export (FILEDIVER_RENDER_KITS).

import (
	"errors"
	"fmt"
	"image"
	"math"
	"os"
	"path/filepath"
	"runtime/debug"

	"github.com/AllenDang/cimgui-go/imgui"
	"github.com/go-gl/gl/v4.3-core/gl"
	"github.com/go-gl/mathgl/mgl32"
	datalib "github.com/xypwn/filediver/datalibrary"
	"github.com/xypwn/filediver/stingray"
)

var kitDebug = os.Getenv("FILEDIVER_RENDER_DEBUG") != ""

// Kits returns every kit the game data defines.
func (t *UnitThumbnails) Kits() []datalib.ArmorSet {
	out := make([]datalib.ArmorSet, 0, len(t.pv.armorSets))
	for _, set := range t.pv.armorSets {
		out = append(out, set)
	}
	return out
}

// RenderKit renders the kit with this id alone. w, h: output size in pixels; ss: supersampling
// factor (2 = render at double size and average down). yaw / pitch in radians (yaw 0 = front).
// slim selects the slim body pieces instead of the stocky ones.
func (t *UnitThumbnails) RenderKit(kitID uint32, w, h, ss int, yaw, pitch float32, slim bool) (img *image.NRGBA, err error) {
	pv := t.pv
	var set *datalib.ArmorSet
	for _, s := range pv.armorSets {
		if s.Id.Value == kitID {
			c := s
			set = &c
			break
		}
	}
	if set == nil {
		return nil, errors.New("unknown kit id")
	}
	return t.renderKitScene(kitID, w, h, ss, yaw, pitch, slim, func() error {
		pv.Clear()
		if pv.nodes == nil {
			pv.nodes = make(map[stingray.Hash]unitPreviewNode)
		}
		pv.ml.WaitMaterialDetailer()
		pv.kitInfoOverride = nil
		if _, noUnit := set.UnitMetadata[stingray.Hash{}]; noUnit && len(set.UnitMetadata) == 1 {
			// Capes list no unit of their own: every cape is the shared cape mesh with this kit's textures.
			data := set.UnitMetadata[stingray.Hash{}]
			data.BodyType = datalib.BodyTypeAny
			pv.kitInfoOverride = &data
			set.UnitMetadata = map[stingray.Hash]datalib.UnitData{mediumCapeUnit: data}
		}
		if kitDebug {
			for unit, d := range set.UnitMetadata {
				fmt.Printf("[kit render]   unit %v slot=%v type=%v body=%v lut=%v capeLut=%v\n", t.lookupHash(unit), d.Slot, d.Type, d.BodyType, d.MaterialLut.Value != 0, d.CapeLut.Value != 0)
				if dir := os.Getenv("FILEDIVER_RENDER_DUMPTEX"); dir != "" && d.CapeLut.Value != 0 {
					for n, h := range map[string]stingray.Hash{"cape_lut": d.CapeLut, "cape_gradient": d.CapeGradient, "cape_nac": d.CapeNac, "decal_sheet": d.DecalSheet, "base_data": d.BaseData, "scalar_fields": d.DecalScalarFields, "material_lut": d.MaterialLut, "pattern_lut": d.PatternLut} {
						if h.Value != 0 {
							fmt.Printf("[kit render]   texture %v: %v\n", n, pv.ml.DumpTexturePNG(h, fmt.Sprintf("%v/%v_%v.png", dir, kitID, n)))
						}
					}
				}
			}
		}
		if len(set.UnitMetadata) > 1 {
			// an armor's picture shows the armor only: leave out cape-slot pieces
			units := make(map[stingray.Hash]datalib.UnitData, len(set.UnitMetadata))
			for unit, d := range set.UnitMetadata {
				if d.Slot != datalib.SlotCape {
					units[unit] = d
				}
			}
			if len(units) > 0 {
				set.UnitMetadata = units
			}
		}
		pv.armorContextArchives = []stingray.Hash{set.Archive}
		pv.selectedSet = int64(kitID)
		pv.kitMaxEdge = 0.45
		pv.loadArmorSet([]datalib.ArmorSet{*set})
		pv.kitMaxEdge = 0
		pv.kitInfoOverride = nil
		if len(pv.objects) == 0 {
			return fmt.Errorf("no meshes (%d units in kit)", len(set.UnitMetadata))
		}
		if kitDebug {
			fmt.Printf("[kit render] %v: %d units in kit, %d nodes, %d units with meshes\n", kitID, len(set.UnitMetadata), len(pv.nodes), len(pv.objects))
		}
		return nil
	})
}

// renderKitScene renders what load puts in the preview (one kit, or an assembly of kits),
// framed on the shown body, to an image with a transparent background.
func (t *UnitThumbnails) renderKitScene(kitID uint32, w, h, ss int, yaw, pitch float32, slim bool, load func() error) (img *image.NRGBA, err error) {
	pv := t.pv
	if ss < 1 {
		ss = 1
	}
	W, H := int32(w*ss), int32(h*ss)

	var oldViewport [4]int32
	gl.GetIntegerv(gl.VIEWPORT, &oldViewport[0])
	var fbo, tex, rbo uint32
	defer func() {
		gl.BindFramebuffer(gl.FRAMEBUFFER, 0)
		gl.Viewport(oldViewport[0], oldViewport[1], oldViewport[2], oldViewport[3])
		if tex != 0 {
			gl.DeleteTextures(1, &tex)
		}
		if rbo != 0 {
			gl.DeleteRenderbuffers(1, &rbo)
		}
		if fbo != 0 {
			gl.DeleteFramebuffers(1, &fbo)
		}
		if r := recover(); r != nil {
			fmt.Printf("[kit render] panic on kit %v: %v\n%s\n", kitID, r, debug.Stack())
			img, err = nil, fmt.Errorf("crashed while rendering: %v", r)
		}
		if err == nil && HarnessBakeDir != "" { // fork: gridharness -bake
			if n, bakeErr := pv.harnessBake(filepath.Join(HarnessBakeDir, fmt.Sprint(kitID))); bakeErr != nil {
				fmt.Printf("BAKE\t%v\tERR %v\n", kitID, bakeErr)
			} else {
				fmt.Printf("BAKE\t%v\t%d parts\n", kitID, n)
			}
		}
		pv.Clear()
	}()

	if err := load(); err != nil {
		return nil, err
	}
	hide := stingray.Sum("body_female")
	if slim {
		hide = stingray.Sum("body_male")
	}
	if n, ok := pv.nodes[hide]; ok {
		n.shown = false
		pv.nodes[hide] = n
	}
	if pv.isHD1() { // fork (FORK.md 128): its characters face the other way
		yaw += math.Pi
	}
	pv.viewRotation = mgl32.Vec2{yaw, pitch}
	pv.animTime = -1
	widthFit := float32(1)
	if h > w {
		widthFit = 0.8 // tall pictures: let outstretched hands run slightly past the edge so the body is larger
	}
	if !t.frameKit(hide, float32(w)/float32(h), widthFit) {
		return nil, errors.New("no visible meshes")
	}

	gl.GenFramebuffers(1, &fbo)
	gl.GenTextures(1, &tex)
	gl.GenRenderbuffers(1, &rbo)
	gl.BindTexture(gl.TEXTURE_2D, tex)
	gl.TexImage2D(gl.TEXTURE_2D, 0, gl.RGBA8, W, H, 0, gl.RGBA, gl.UNSIGNED_BYTE, nil)
	gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_MIN_FILTER, gl.NEAREST)
	gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_MAG_FILTER, gl.NEAREST)
	gl.BindTexture(gl.TEXTURE_2D, 0)
	gl.BindRenderbuffer(gl.RENDERBUFFER, rbo)
	gl.RenderbufferStorage(gl.RENDERBUFFER, gl.DEPTH24_STENCIL8, W, H)
	gl.BindRenderbuffer(gl.RENDERBUFFER, 0)
	gl.BindFramebuffer(gl.FRAMEBUFFER, fbo)
	gl.FramebufferTexture2D(gl.FRAMEBUFFER, gl.COLOR_ATTACHMENT0, gl.TEXTURE_2D, tex, 0)
	gl.FramebufferRenderbuffer(gl.FRAMEBUFFER, gl.DEPTH_STENCIL_ATTACHMENT, gl.RENDERBUFFER, rbo)
	if gl.CheckFramebufferStatus(gl.FRAMEBUFFER) != gl.FRAMEBUFFER_COMPLETE {
		return nil, errors.New("framebuffer is incomplete")
	}
	col := make([]byte, int(W)*int(H)*4)
	dep := make([]float32, int(W)*int(H))
	draw := func(vw, vh int32) {
		gl.Viewport(0, 0, vw, vh)
		drainGLErrors() // a left-over error would make the first material refuse to draw
		pv.animTime = -1
		pv.doAutoZoomNextFrame = false
		pv.renderScene(imgui.NewVec2(float32(vw), float32(vh)))
		gl.Finish()
		gl.PixelStorei(gl.PACK_ALIGNMENT, 1)
		gl.ReadPixels(0, 0, vw, vh, gl.RGBA, gl.UNSIGNED_BYTE, gl.Ptr(col))
		gl.ReadPixels(0, 0, vw, vh, gl.DEPTH_COMPONENT, gl.FLOAT, gl.Ptr(dep))
	}
	// The bounding boxes in the files are loose (and wrong for some armors), so frame by what is
	// actually drawn: render small, measure the covered area, move and zoom the camera, repeat.
	rot := mgl32.Ident3().Mul3(mgl32.Rotate3DY(pv.viewRotation[0])).Mul3(mgl32.Rotate3DX(pv.viewRotation[1]))
	toCam := rot.Mul3x1(mgl32.Vec3{0, 0, 1}).Normalize()
	right := mgl32.Vec3{0, 1, 0}.Cross(toCam).Normalize()
	up := toCam.Cross(right).Normalize()
	tv := float32(math.Tan(float64(pv.vfov / 2)))
	th := tv * float32(w) / float32(h)
	modelInv := pv.model.Inv()
	for pass := 0; pass < 6; pass++ {
		draw(int32(w), int32(h))
		x0, x1, y0, y1 := w, -1, h, -1
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				if dep[y*w+x] < 1 {
					x0, x1, y0, y1 = min(x0, x), max(x1, x), min(y0, y), max(y1, y)
				}
			}
		}
		if x1 < 0 {
			if pass == 0 {
				return nil, errors.New("nothing was drawn")
			}
			break
		}
		cx := (float32(x0+x1+1)/float32(w) - 1)
		cy := (float32(y0+y1+1)/float32(h) - 1)
		fill := max(widthFit*float32(x1-x0+1)/float32(w), float32(y1-y0+1)/float32(h))
		shift := right.Mul(cx * th * pv.viewDistance).Add(up.Mul(cy * tv * pv.viewDistance))
		local := modelInv.Mul4x1(shift.Vec4(0)).Vec3()
		pv.modelPos = pv.modelPos.Vec3().Sub(local).Vec4(1)
		if (x0 == 0 || x1 == w-1) && widthFit*float32(x1-x0+1)/float32(w) >= 1 || y0 == 0 || y1 == h-1 {
			pv.viewDistance *= 1.2 // runs off the picture: back off, the next pass measures again
		} else {
			pv.viewDistance *= max(0.05, 0.5+0.5*fill/0.93) // half-way steps: perspective makes zooming non-linear
		}
		if kitDebug {
			fmt.Printf("[kit render]   pass %d: covered x %d..%d y %d..%d, fill %.2f, distance now %.2f\n", pass, x0, x1, y0, y1, fill, pv.viewDistance)
		}
	}
	pv.maxViewDistance = max(pv.maxViewDistance, pv.viewDistance*2)
	draw(W, H)

	// Coverage comes from the depth buffer (the scene is drawn opaque); average ss x ss blocks.
	img = image.NewNRGBA(image.Rect(0, 0, w, h))
	covered := 0
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var r, g, b, a int
			for sy := 0; sy < ss; sy++ {
				row := int(H) - 1 - (y*ss + sy) // GL rows are bottom-up
				for sx := 0; sx < ss; sx++ {
					i := row*int(W) + x*ss + sx
					if dep[i] < 1 {
						r += int(col[i*4])
						g += int(col[i*4+1])
						b += int(col[i*4+2])
						a++
					}
				}
			}
			if a > 0 {
				o := img.PixOffset(x, y)
				img.Pix[o] = uint8(r / a)
				img.Pix[o+1] = uint8(g / a)
				img.Pix[o+2] = uint8(b / a)
				img.Pix[o+3] = uint8(a * 255 / (ss * ss))
				covered++
			}
		}
	}
	if covered == 0 {
		return nil, errors.New("nothing was drawn")
	}
	return img, nil
}

// frameKit centres the camera on the meshes of the shown body and picks the distance at which
// they fill the picture (both directions, for the given aspect ratio = width / height).
func (t *UnitThumbnails) frameKit(hiddenBody stingray.Hash, aspect, widthFit float32) bool {
	pv := t.pv
	var pts []mgl32.Vec3
	var box boxAcc
	units := 0
	for _, body := range []string{"body_any", "body_male", "body_female", "body_cape"} { // body_cape: FORK.md 97
		bodyHash := stingray.Sum(body)
		node, ok := pv.nodes[bodyHash]
		if !ok || bodyHash == hiddenBody {
			continue
		}
		for _, hash := range node.children {
			units++
			for name := range pv.objects[hash] {
				if shown, ok := pv.objectsShown[hash][name]; ok && !shown {
					continue
				}
				if kitDebug {
					bb := pv.aabb[hash][name]
					o := pv.objects[hash][name]
					fmt.Printf("[kit render]     %v / %v: box %.2f %.2f %.2f .. %.2f %.2f %.2f, %d verts, groups %v, mat %v\n", t.lookupHash(hash.Name), name, bb[0][0], bb[0][1], bb[0][2], bb[1][0], bb[1][1], bb[1][2], o.numVertices, o.numIndices, pv.aabbMat[hash][name])
				}
				for _, v := range pv.getAABBVertices(hash, name) {
					p := node.matrix.Mul4(pv.aabbMat[hash][name]).Mul4x1(v.Vec4(1)).Vec3()
					if math.IsNaN(float64(p[0]+p[1]+p[2])) || p.Len() > 1e4 {
						continue
					}
					pts = append(pts, p)
					box.addPoint(p)
				}
			}
		}
	}
	lo, hi := box.lo, box.hi
	if kitDebug {
		fmt.Printf("[kit render] frame: %d units, %d points, box %v .. %v\n", units, len(pts), lo, hi)
	}
	if len(pts) == 0 {
		return false
	}
	center := lo.Add(hi).Mul(0.5)
	pv.modelPos = center.Mul(-1).Vec4(1)

	// Camera basis for the current rotation (same construction as computeMVP).
	rot := mgl32.Ident3().Mul3(mgl32.Rotate3DY(pv.viewRotation[0])).Mul3(mgl32.Rotate3DX(pv.viewRotation[1]))
	toCam := rot.Mul3x1(mgl32.Vec3{0, 0, 1}).Normalize()
	right := mgl32.Vec3{0, 1, 0}.Cross(toCam).Normalize()
	up := toCam.Cross(right).Normalize()
	tv := float32(math.Tan(float64(pv.vfov / 2)))
	th := tv * aspect
	var d float32 = 1e-3
	for _, p := range pts {
		q := pv.model.Mul4x1(p.Sub(center).Vec4(1)).Vec3()
		s := q.Dot(toCam)
		need := s + max(widthFit*mgl32.Abs(q.Dot(right))/th, mgl32.Abs(q.Dot(up))/tv)
		d = max(d, need)
	}
	pv.viewDistance = d * 1.04
	pv.maxViewDistance = max(pv.maxViewDistance, pv.viewDistance*2)
	return true
}

// RenderAssembly renders kits together as the Kit Assembler assembles them (cape included),
// with the cape coloured by capeKitID (0: the set's own cape kit). Used by gridharness -kitset.
func (t *UnitThumbnails) RenderAssembly(kitIDs []uint32, capeKitID uint32, w, h, ss int, yaw, pitch float32, slim bool) (img *image.NRGBA, err error) {
	pv := t.pv
	sets := pv.kitsByID(kitIDs)
	if len(sets) == 0 {
		return nil, errors.New("unknown kit ids")
	}
	var cape *datalib.UnitData
	if capeKitID != 0 {
		for _, s := range pv.armorSets {
			if s.Id.Value == capeKitID {
				if c, ok := CapeKitColours(s); ok {
					cape = &c
				}
			}
		}
		if cape == nil {
			return nil, errors.New("unknown cape kit id")
		}
	}
	defer func() { pv.capeKit = nil }()
	return t.renderKitScene(kitIDs[0], w, h, ss, yaw, pitch, slim, func() error {
		pv.Clear()
		if pv.nodes == nil {
			pv.nodes = make(map[stingray.Hash]unitPreviewNode)
		}
		pv.ml.WaitMaterialDetailer()
		pv.kitInfoOverride = nil
		pv.capeKit = cape
		pv.armorContextArchives = pv.armorContextArchives[:0]
		for _, s := range sets {
			pv.armorContextArchives = append(pv.armorContextArchives, s.Archive)
		}
		pv.selectedSet = int64(kitIDs[0])
		pv.kitMaxEdge = 0.45
		pv.kitMix = true // FORK.md 99: any kits together, as the Kit Assembler's Mix and match
		pv.loadArmorSet(sets)
		pv.kitMix = false
		pv.kitMaxEdge = 0
		if len(pv.objects) == 0 {
			return fmt.Errorf("no meshes (%d kits)", len(sets))
		}
		return nil
	})
}
