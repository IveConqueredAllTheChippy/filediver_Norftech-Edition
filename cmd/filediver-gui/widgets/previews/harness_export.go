//go:build gridharness

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package previews

import (
	"fmt"
	"github.com/go-gl/gl/v4.3-core/gl"
	"github.com/xypwn/filediver/stingray"
)

// HarnessRender renders one Model Grid tile and returns its RGBA pixels
// (top row first). Only built with the gridharness tag (offline checks).
func (t *UnitThumbnails) HarnessRender(id stingray.Hash) (pix []byte, size int, err error) {
	return t.harnessPixels(t.render(id))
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

func (t *UnitThumbnails) harnessPixels(th *unitThumb) (pix []byte, size int, err error) {
	if th.err != nil {
		return nil, 0, th.err
	}
	defer gl.DeleteTextures(1, &th.tex)
	size = int(t.renderSize)
	pix = make([]byte, size*size*4)
	gl.BindTexture(gl.TEXTURE_2D, th.tex)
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
	return pix, size, nil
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
	for fid, objs := range pv.objects {
		for name, o := range objs {
			s += fmt.Sprintf("  %v %q shown=%v aabb=%v nIdx=%v\n", fid.Name, name, pv.objectsShown[fid][name], pv.aabb[fid][name], o.numIndices)
			for gi, m := range o.materials {
				s += fmt.Sprintf("     mat %d use=%v %T\n", gi, m.Use(), m)
			}
		}
	}
	pv.Clear()
	return s
}
