// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package previews

import (
	"bytes"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/AllenDang/cimgui-go/imgui"
	fnt "github.com/xypwn/filediver/cmd/filediver-gui/fonts"
	"github.com/xypwn/filediver/cmd/filediver-gui/imutils"
	"github.com/xypwn/filediver/cmd/filediver-gui/textutils"
	"github.com/xypwn/filediver/cmd/filediver-gui/widgets"
	"github.com/xypwn/filediver/cmd/filediver-gui/widgets/previews/common"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/unit/material"
)

// ShaderPreview shows the shaders of a base material or shader library: the structure of the
// file and, for each shader, readable text (FORK.md 166). For a shader library group it lists
// the libraries.
type ShaderPreview struct {
	lookupHash     func(stingray.Hash) string
	lookupThinHash func(stingray.ThinHash) string

	set       *material.ShaderSet
	summary   string
	rows      []shaderRow
	shown     []int // rows that match the filter
	libraries []stingray.FileID
	filter    string

	selected int // index in rows, -1 = the structure of the file
	text     string
}

// shaderRow is one shader; the same code used by several passes is listed once.
type shaderRow struct {
	label  string
	uses   int
	shader *material.Shader
}

func NewShaderPreview(lookupHash func(stingray.Hash) string, lookupThinHash func(stingray.ThinHash) string) *ShaderPreview {
	return &ShaderPreview{lookupHash: lookupHash, lookupThinHash: lookupThinHash, selected: -1}
}

func (pv *ShaderPreview) Clear() {
	*pv = ShaderPreview{lookupHash: pv.lookupHash, lookupThinHash: pv.lookupThinHash, selected: -1}
}

// LoadLibrary shows a shader_library from its gpu data.
func (pv *ShaderPreview) LoadLibrary(gpu []byte) error {
	pv.Clear()
	lib, err := material.ParseShaderLibrary(gpu)
	if err != nil {
		return err
	}
	pv.loadSet(&lib.ShaderSet)
	return nil
}

// LoadGroup shows a shader_library_group from its main data.
func (pv *ShaderPreview) LoadGroup(main []byte) error {
	pv.Clear()
	names, err := material.ParseShaderLibraryGroup(main)
	if err != nil {
		return err
	}
	for _, n := range names {
		pv.libraries = append(pv.libraries, stingray.NewFileID(n, stingray.Sum("shader_library")))
	}
	slices.SortStableFunc(pv.libraries, func(a, b stingray.FileID) int {
		return strings.Compare(pv.lookupHash(a.Name), pv.lookupHash(b.Name))
	})
	pv.updateFilter()
	return nil
}

// LoadMaterial shows the shaders of a material's own gpu data.
func (pv *ShaderPreview) LoadMaterial(gpu []byte) error {
	pv.Clear()
	m, err := material.ParseGPU(gpu)
	if err != nil {
		return err
	}
	pv.loadSet(&m.ShaderSet)
	return nil
}

func (pv *ShaderPreview) loadSet(set *material.ShaderSet) {
	pv.set = set
	type key struct{ id, size uint32 }
	seen := map[key]int{}
	set.AllShaders(func(v, p int, sh *material.Shader) bool {
		k := key{sh.ID, uint32(len(sh.Code))}
		if i, ok := seen[k]; ok && sh.ID != 0 {
			pv.rows[i].uses++
			return true
		}
		seen[k] = len(pv.rows)
		layer := "no layer"
		if l := set.Variants[v].Passes[p].Layer; l.Value != 0 {
			layer = pv.lookupThinHash(l)
		}
		pv.rows = append(pv.rows, shaderRow{
			label:  fmt.Sprintf("%d: %s, %v", v, layer, sh.Stage),
			uses:   1,
			shader: sh,
		})
		return true
	})
	pv.summary = shaderSummary(set, len(pv.rows), pv.lookupThinHash)
	pv.selectRow(-1)
	pv.updateFilter()
}

// shaderSummary says in one line how much there is and how the material is drawn.
func shaderSummary(set *material.ShaderSet, shaders int, lookup func(stingray.ThinHash) string) string {
	var names []string
	for _, s := range set.Shaders {
		names = append(names, lookup(s.Name))
	}
	s := fmt.Sprintf("%s: variants: %d, different shaders: %d", strings.Join(names, ", "), len(set.Variants), shaders)
	look, ok := set.Look()
	if !ok {
		return s
	}
	s += "\nDrawn " + look.Blend.String()
	if look.TwoSided {
		s += ", both sides"
	}
	if look.Cutout {
		s += ", with cut out pixels"
	}
	if look.Emissive {
		s += ", glows"
	}
	if look.Layer.Value != 0 {
		s += " (layer " + lookup(look.Layer) + ")"
	}
	return s
}

// selectRow puts the text of a row on the right side; -1 is the structure of the file.
func (pv *ShaderPreview) selectRow(i int) {
	pv.selected = i
	if i < 0 {
		pv.text = pv.set.Describe(pv.lookupThinHash)
		return
	}
	text, err := pv.rows[i].shader.GLSL(pv.lookupThinHash)
	if err != nil {
		text = fmt.Sprintf("// This shader could not be turned into text: %v\n%s", err, text)
	}
	pv.text = text
}

func (pv *ShaderPreview) updateFilter() {
	q := textutils.NewQuery(pv.filter)
	pv.shown = pv.shown[:0]
	for i, r := range pv.rows {
		if q.MatchesAny(r.label) {
			pv.shown = append(pv.shown, i)
		}
	}
	for i, l := range pv.libraries {
		if q.MatchesAny(pv.lookupHash(l.Name), l.Name.String()) {
			pv.shown = append(pv.shown, i)
		}
	}
}

func (pv *ShaderPreview) Draw(name string) {
	imgui.PushIDStr(name)
	defer imgui.PopID()
	if pv.set == nil && pv.libraries == nil {
		imgui.TextUnformatted("No shaders.")
		return
	}
	if pv.set == nil {
		imutils.Textf("%d shader libraries", len(pv.libraries))
	} else {
		imutils.TextWrapped(pv.summary)
	}
	imgui.SetNextItemWidth(imgui.ContentRegionAvail().X)
	if imgui.InputTextWithHint("##filter", fnt.I.Search+" Filter...", &pv.filter, 0, nil) {
		pv.updateFilter()
	}
	if pv.set == nil {
		pv.drawLibraries()
		return
	}
	const flags = imgui.TableFlagsResizable | imgui.TableFlagsBordersInnerV
	if !imgui.BeginTableV("##shaders", 2, flags, imgui.ContentRegionAvail(), 0) {
		return
	}
	defer imgui.EndTable()
	imgui.TableSetupColumnV("List", imgui.TableColumnFlagsWidthStretch, 1, 0)
	imgui.TableSetupColumnV("Text", imgui.TableColumnFlagsWidthStretch, 2, 0)
	imgui.TableNextColumn()
	if imgui.BeginChildStr("##list") {
		if imgui.SelectableBoolV("Structure of the file", pv.selected < 0, 0, imgui.NewVec2(0, 0)) {
			pv.selectRow(-1)
		}
		clipper := imgui.NewListClipper()
		clipper.Begin(int32(len(pv.shown)))
		for clipper.Step() {
			for n := clipper.DisplayStart(); n < clipper.DisplayEnd(); n++ {
				i := pv.shown[n]
				r := pv.rows[i]
				imgui.PushIDInt(int32(i))
				if imgui.SelectableBoolV(r.label, pv.selected == i, 0, imgui.NewVec2(0, 0)) {
					pv.selectRow(i)
				}
				if imgui.IsItemHovered() {
					imutils.SetTooltip(fmt.Sprintf("Shader %08x, %d bytes, used by %d passes", r.shader.ID, len(r.shader.Code), r.uses))
				}
				imgui.PopID()
			}
		}
		clipper.End()
		clipper.Destroy()
	}
	imgui.EndChild()

	imgui.TableNextColumn()
	if imgui.SmallButton(fnt.I.ContentCopy + " Copy text") {
		imgui.SetClipboardText(pv.text)
	}
	imgui.PushIDInt(int32(pv.selected)) // a new shader starts at the top
	imgui.InputTextMultiline("##text", &pv.text, imgui.ContentRegionAvail(), imgui.InputTextFlagsReadOnly, nil)
	imgui.PopID()
}

func (pv *ShaderPreview) drawLibraries() {
	const flags = imgui.TableFlagsBorders | imgui.TableFlagsScrollY | imgui.TableFlagsRowBg
	if !imgui.BeginTableV("##libraries", 1, flags, imgui.NewVec2(0, 0), 0) {
		return
	}
	defer imgui.EndTable()
	clipper := imgui.NewListClipper()
	clipper.Begin(int32(len(pv.shown)))
	for clipper.Step() {
		for n := clipper.DisplayStart(); n < clipper.DisplayEnd(); n++ {
			id := pv.libraries[pv.shown[n]]
			imgui.PushIDInt(int32(n))
			imgui.TableNextColumn()
			widgets.GamefileLinkTextF(id, "%v", pv.lookupHash(id.Name))
			imgui.PopID()
		}
	}
	clipper.End()
	clipper.Destroy()
}

// errNoShaders: neither the material nor its parents have shaders that can be found.
var errNoShaders = errors.New("the file with this material's shaders was not found")

// maxParents stops at materials that name each other as parent.
const maxParents = 16

// findShaders returns the gpu data with a material's shaders and where they are: its own file,
// a parent, or a shader library.
func findShaders(id stingray.FileID, mat *material.Material, getResource common.GetResourceFunc, lookupThinHash func(stingray.ThinHash) string) (from stingray.FileID, gpu []byte, err error) {
	read := func(id stingray.FileID, typ stingray.DataType) ([]byte, error) {
		b, exists, err := getResource(id, typ)
		if err != nil {
			if errors.Is(err, stingray.ErrFileDataTypeNotExist) {
				return nil, nil
			}
			return nil, err
		}
		if !exists {
			return nil, nil
		}
		return b, nil
	}
	for range maxParents {
		if mat.LibraryShader.Value != 0 {
			file, ok := material.LibraryFile(mat.LibraryShader, lookupThinHash)
			if !ok {
				return stingray.FileID{}, nil, fmt.Errorf("library shader %v: no known file has it", lookupThinHash(mat.LibraryShader))
			}
			id = stingray.NewFileID(file, stingray.Sum("shader_library"))
			if gpu, err = read(id, stingray.DataGPU); err != nil {
				return id, nil, err
			}
			break
		}
		if mat.BaseMaterial.Value == 0 {
			if gpu, err = read(id, stingray.DataGPU); err != nil {
				return id, nil, err
			}
			break
		}
		id = stingray.NewFileID(mat.BaseMaterial, stingray.Sum("material"))
		main, err := read(id, stingray.DataMain)
		if err != nil {
			return id, nil, err
		}
		if main == nil {
			break
		}
		if mat, err = material.LoadMain(bytes.NewReader(main)); err != nil {
			return id, nil, err
		}
	}
	if len(gpu) == 0 {
		return id, nil, errNoShaders
	}
	return id, gpu, nil
}

// Select shows a shader of the list; -1 is the structure of the file.
func (pv *ShaderPreview) Select(row int) {
	if pv.set != nil && row < len(pv.rows) {
		pv.selectRow(max(row, -1))
	}
}
