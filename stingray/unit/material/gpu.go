// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package material

import (
	"bytes"
	"cmp"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"slices"
	"sync"

	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/unit/material/d3d"
	d3dops "github.com/xypwn/filediver/stingray/unit/material/d3d/opcodes"
)

// The gpu part of a base shader material, and the gpu part of a shader_library (FORK.md 160).
//
// The old reader guessed where lists end (by looking for zeros and a -1), so it stopped with
// "not a DXBC file" on most materials of newer builds. This one follows the counts in the file.
// Layout: docs/notes/stingray-rendering.md of the hub project; in short, three sections:
//
//   - variants: each has an id, its inputs (textures, constant buffers) and a list of passes
//     (gbuffer, shadow_caster, emissive...);
//   - conditions: which variant is used for which context (default, ui_3d, ...);
//   - programs: per variant and pass, the render states, samplers and up to six shader stages.
//
// Lists are stored as headers with a count, and the data of all headers follows in the order of
// the counts. Two things depend on the version: a pass is 0x408 bytes in old files and 0x410 in
// newer ones, and from version 0xb5 on a shader that already appeared earlier in the file is not
// stored again.

// Sizes of the fixed parts.
const (
	gpuMaterialHeaderSize = 0x30
	gpuLibraryHeaderSize  = 0x88
	gpuVariantSize        = 0x58
	gpuConditionSize      = 0x18
	gpuProgramHeaderSize  = 0x60
	gpuProgramSize        = 0x220
	gpuStageSize          = 0x50

	// dedupVersion is the first gpu part version that stores a repeated shader only once.
	dedupVersion = 0xb5
)

// StageKind is a shader stage, in the file's order.
type StageKind int

const (
	StageVertex StageKind = iota
	StageDomain
	StageHull
	StageGeometry
	StagePixel
	StageCompute
	NumStages
)

func (s StageKind) String() string {
	return [...]string{"vertex", "domain", "hull", "geometry", "pixel", "compute", "?"}[min(max(s, 0), NumStages)]
}

// Suffix is the usual file name ending of a GLSL shader of this stage.
func (s StageKind) Suffix() string {
	return [...]string{"vert", "tese", "tesc", "geom", "frag", "comp", "unk"}[min(max(s, 0), NumStages)]
}

// BindingKind says what a shader input is.
type BindingKind uint32

const (
	BindingTexture BindingKind = 4 // 0-3 are constant buffers
	BindingUAV     BindingKind = 7
)

// Binding is one input of a variant.
type Binding struct {
	Name   stingray.ThinHash
	Kind   BindingKind
	Offset uint32
}

// ShaderVariable is one value in a constant buffer.
type ShaderVariable struct {
	Type   uint32 // 0 float, 1 vec2, 2 vec3, 3 vec4, 4 matrix, 5 uint, 7 bool, 8 float array, 10 resource, 12 matrix array
	Count  uint32
	Name   stingray.ThinHash
	Offset uint32
	Size   uint32
}

// ConstantBuffer lists the values of one constant buffer.
type ConstantBuffer struct {
	Name      stingray.ThinHash
	Size      uint32
	Variables []ShaderVariable
}

// RenderState is one fixed-function setting: Direct3D's own numbers, field by field.
type RenderState struct {
	ID           int32
	FromVariable bool // Value is the name of a setting instead of a number
	Value        uint32
}

// SamplerState is one texture sampler's settings.
type SamplerState struct {
	Name     stingray.ThinHash
	Settings []SamplerSetting
}

type SamplerSetting struct {
	ID           uint32
	FromVariable bool
	Value        uint32
}

// ConstantBufferSlot ties a register of a shader to one of the variant's constant buffers.
type ConstantBufferSlot struct {
	Buffer   uint32 // position in the variant's Bindings
	Size     uint32
	Register uint32
	Count    uint32
}

// ResourceSlot ties a texture register (or compute output) of a shader to a named input.
type ResourceSlot struct {
	Name     stingray.ThinHash
	Kind     uint32
	Register uint32
	Count    uint32
}

// SamplerSlot ties a sampler register of a shader to a named sampler.
type SamplerSlot struct {
	Name     stingray.ThinHash
	Register uint32
	Count    uint32
}

// Shader is one compiled shader with its register table.
type Shader struct {
	Stage           StageKind
	ID              uint32
	Code            []byte // DXBC container
	ConstantBuffers []ConstantBufferSlot
	Textures        []ResourceSlot
	Outputs         []ResourceSlot // compute outputs
	Samplers        []SamplerSlot
	Shared          bool // the code was stored with an earlier shader of the file

	variant *ShaderVariant
}

// Pass is one way a variant is drawn.
type Pass struct {
	Layer     stingray.ThinHash // gbuffer, shadow_caster, emissive...; zero if it has none
	DebugFlag stingray.ThinHash
	Variables []ShaderVariable

	States   []RenderState
	Samplers []SamplerState
	Stages   [NumStages]*Shader // nil = stage not used
}

// ShaderVariant is one version of the material's shader.
type ShaderVariant struct {
	ID              stingray.ThinHash
	Bindings        []Binding
	ConstantBuffers []ConstantBuffer
	Passes          []Pass
}

// Textures returns the names of the variant's texture inputs.
func (v *ShaderVariant) Textures() []stingray.ThinHash {
	var l []stingray.ThinHash
	for _, b := range v.Bindings {
		if b.Kind == BindingTexture {
			l = append(l, b.Name)
		}
	}
	return l
}

// BoundBuffer is the constant buffer a shader's slot points at, nil if there is none.
func (v *ShaderVariant) BoundBuffer(slot ConstantBufferSlot) *ConstantBuffer {
	if int64(slot.Buffer) >= int64(len(v.Bindings)) || v.Bindings[slot.Buffer].Kind >= BindingTexture {
		return nil
	}
	n := 0
	for _, b := range v.Bindings[:slot.Buffer] {
		if b.Kind < BindingTexture {
			n++
		}
	}
	if n >= len(v.ConstantBuffers) {
		return nil
	}
	return &v.ConstantBuffers[n]
}

// Condition is one rule of a context: use Variant when Expression (a small program) is true.
// Rules are tried in order.
type Condition struct {
	Variant    stingray.ThinHash
	Expression []byte
}

// ShaderContext lists the variants for one use of the material (default, ui_3d, ...).
type ShaderContext struct {
	Name       stingray.ThinHash
	Conditions []Condition
}

// NamedShader is one shader name of the file with its contexts.
type NamedShader struct {
	Name     stingray.ThinHash
	Contexts []ShaderContext
}

// ShaderSet is what materials with own shaders and shader libraries have in common.
type ShaderSet struct {
	Variants []ShaderVariant
	Shaders  []NamedShader
}

// Variant finds a variant by its id, or returns nil.
func (s *ShaderSet) Variant(id stingray.ThinHash) *ShaderVariant {
	for i := range s.Variants {
		if s.Variants[i].ID == id {
			return &s.Variants[i]
		}
	}
	return nil
}

// AllShaders calls yield for every shader with its variant and pass.
func (s *ShaderSet) AllShaders(yield func(variant, pass int, shader *Shader) bool) {
	for i := range s.Variants {
		for j := range s.Variants[i].Passes {
			for _, sh := range s.Variants[i].Passes[j].Stages {
				if sh != nil && !yield(i, j, sh) {
					return
				}
			}
		}
	}
}

// MaterialGPU is a material's own shaders.
type MaterialGPU struct {
	Version       uint32
	Name          stingray.ThinHash
	RenderConfigs []stingray.Hash // render configs the shaders were built for
	ShaderSet
}

// ShaderLibrary is a shader_library file.
type ShaderLibrary struct {
	ShaderSet
}

// errGPU is wrapped by every error about the file's structure.
var errGPU = errors.New("material shaders")

// gpuReader walks the file. The first problem is kept in err; after it every read gives zeros,
// so callers check err where a count decides how much work follows.
type gpuReader struct {
	data     []byte
	pos      int
	passSize int
	passList int // offset of the variable count inside a pass
	dedup    bool
	seen     map[[2]uint32]*Shader
	err      error
}

func (r *gpuReader) fail(format string, args ...any) {
	if r.err == nil {
		r.err = fmt.Errorf("%w: %s", errGPU, fmt.Sprintf(format, args...))
	}
}

func (r *gpuReader) u32(at int) uint32 {
	if at < 0 || at+4 > len(r.data) {
		r.fail("offset 0x%x is outside the file (0x%x bytes)", at, len(r.data))
		return 0
	}
	return binary.LittleEndian.Uint32(r.data[at:])
}

func (r *gpuReader) thin(at int) stingray.ThinHash { return stingray.ThinHash{Value: r.u32(at)} }

func (r *gpuReader) align(n int) { r.pos = (r.pos + n - 1) / n * n }

// take reserves count items of size bytes at the current position and returns where they start.
// It fails when they don't fit, so no count can ask for more memory than the file has bytes.
func (r *gpuReader) take(count uint32, size int) int {
	at := r.pos
	if r.err != nil {
		return at
	}
	if n := uint64(count) * uint64(size); n > uint64(len(r.data)-min(at, len(r.data))) {
		r.fail("list of %d x 0x%x at 0x%x runs past the end (0x%x bytes)", count, size, at, len(r.data))
		return at
	}
	r.pos += int(count) * size
	return at
}

func (r *gpuReader) variables(n uint32) []ShaderVariable {
	at := r.take(n, 0x14)
	if r.err != nil || n == 0 {
		return nil
	}
	l := make([]ShaderVariable, n)
	for i := range l {
		p := at + i*0x14
		l[i] = ShaderVariable{Type: r.u32(p), Count: r.u32(p + 4), Name: r.thin(p + 8), Offset: r.u32(p + 12), Size: r.u32(p + 16)}
	}
	return l
}

// variant reads the variant whose header is at p; its data starts at the current position.
func (r *gpuReader) variant(p int) (v ShaderVariant) {
	v.ID = r.thin(p)
	nBind, nBuf, nLinks, nPass := r.u32(p+0x10), r.u32(p+0x28), r.u32(p+0x38), r.u32(p+0x50)
	r.align(8)
	bufs := r.take(nBuf, 0x18)
	r.align(8)
	passes := r.take(nPass, r.passSize)
	if nLinks != 0 {
		r.align(8)
		r.take(nLinks, 0x18) // meaning unknown
	}
	r.align(8)
	binds := r.take(nBind, 0xc)
	if r.err != nil {
		return
	}
	for i := range int(nBuf) {
		q := bufs + i*0x18
		r.align(8)
		v.ConstantBuffers = append(v.ConstantBuffers, ConstantBuffer{Size: r.u32(q + 0x10), Variables: r.variables(r.u32(q + 8))})
	}
	for i := range int(nPass) {
		q := passes + i*r.passSize
		r.align(8)
		v.Passes = append(v.Passes, Pass{Layer: r.thin(q), DebugFlag: r.thin(q + 4), Variables: r.variables(r.u32(q + r.passList))})
		if r.err != nil {
			return
		}
	}
	for i := range int(nBind) {
		q := binds + i*0xc
		v.Bindings = append(v.Bindings, Binding{Name: r.thin(q), Kind: BindingKind(r.u32(q + 4)), Offset: r.u32(q + 8)})
	}
	// the constant buffers come in the order of their bindings
	for i, n := 0, 0; i < len(v.Bindings) && n < len(v.ConstantBuffers); i++ {
		if v.Bindings[i].Kind < BindingTexture {
			v.ConstantBuffers[n].Name = v.Bindings[i].Name
			n++
		}
	}
	return
}

// conditions reads n shader names whose headers start at p. alignEach: libraries align the data
// of every name, materials only the first.
func (r *gpuReader) conditions(n uint32, p int, alignEach bool) []NamedShader {
	var l []NamedShader
	for i := range int(n) {
		q := p + i*0x18
		if alignEach {
			r.align(8)
		}
		s := NamedShader{Name: r.thin(q)}
		nCtx := r.u32(q + 0x10)
		ctxs := r.take(nCtx, 0x18)
		if r.err != nil {
			return nil
		}
		for j := range int(nCtx) {
			c := ctxs + j*0x18
			ctx := ShaderContext{Name: r.thin(c)}
			nRule := r.u32(c + 0x10)
			rules := r.take(nRule, 0x18)
			if r.err != nil {
				return nil
			}
			for k := range int(nRule) {
				e := rules + k*0x18
				size := r.u32(e + 0x10)
				at := r.take(size, 1)
				if r.err != nil {
					return nil
				}
				ctx.Conditions = append(ctx.Conditions, Condition{Variant: r.thin(e), Expression: bytes.Clone(r.data[at : at+int(size)])})
			}
			s.Contexts = append(s.Contexts, ctx)
		}
		l = append(l, s)
	}
	return l
}

func (r *gpuReader) resources(n uint32) []ResourceSlot {
	at := r.take(n, 0x10)
	r.align(8)
	if r.err != nil {
		return nil
	}
	var l []ResourceSlot
	for i := range int(n) {
		p := at + i*0x10
		l = append(l, ResourceSlot{Name: r.thin(p), Kind: r.u32(p + 4), Register: r.u32(p + 8), Count: r.u32(p + 12)})
	}
	return l
}

// program reads the program whose header is at p into the pass.
func (r *gpuReader) program(p int, pass *Pass, variant *ShaderVariant) {
	r.align(8)
	nState := r.u32(p + 8)
	at := r.take(nState, 0x10)
	r.align(8)
	nSamp := r.u32(p + 0x18)
	samps := r.take(nSamp, 0x18)
	if r.err != nil {
		return
	}
	for i := range int(nState) {
		q := at + i*0x10
		pass.States = append(pass.States, RenderState{ID: int32(r.u32(q)), FromVariable: r.u32(q+4) == 1, Value: r.u32(q + 8)})
	}
	for i := range int(nSamp) {
		q := samps + i*0x18
		r.align(8)
		n := r.u32(q + 8)
		set := r.take(n, 0x10)
		if r.err != nil {
			return
		}
		s := SamplerState{Name: r.thin(q + 0x10)}
		for j := range int(n) {
			e := set + j*0x10
			s.Settings = append(s.Settings, SamplerSetting{ID: r.u32(e), FromVariable: r.u32(e+4) == 1, Value: r.u32(e + 8)})
		}
		pass.Samplers = append(pass.Samplers, s)
	}
	r.align(8)
	for k := range NumStages {
		q := p + 0x20 + int(k)*gpuStageSize
		size, id := r.u32(q+8), r.u32(q+0xc)
		s := &Shader{Stage: k, ID: id, variant: variant}
		// same id and size as a shader stored before: the code is not repeated
		if old := r.seen[[2]uint32{id, size}]; r.dedup && size != 0 && id != 0 && old != nil {
			s.Code, s.Shared = old.Code, true
		} else {
			at := r.take(size, 1)
			if r.err != nil {
				return
			}
			s.Code = r.data[at : at+int(size) : at+int(size)]
			r.seen[[2]uint32{id, size}] = s
		}
		r.align(4)
		idAt := r.take(1, 4)
		r.align(8)
		if s.ID == 0 {
			s.ID = r.u32(idAt)
		}
		nCB := r.u32(q + 0x18)
		cb := r.take(nCB, 0x10)
		r.align(8)
		if r.err != nil {
			return
		}
		for i := range int(nCB) {
			e := cb + i*0x10
			s.ConstantBuffers = append(s.ConstantBuffers, ConstantBufferSlot{Buffer: r.u32(e), Size: r.u32(e + 4), Register: r.u32(e + 8), Count: r.u32(e + 12)})
		}
		s.Textures = r.resources(r.u32(q + 0x28))
		s.Outputs = r.resources(r.u32(q + 0x38))
		nSmp := r.u32(q + 0x48)
		smp := r.take(nSmp, 0xc)
		r.align(8)
		if r.err != nil {
			return
		}
		for i := range int(nSmp) {
			e := smp + i*0xc
			s.Samplers = append(s.Samplers, SamplerSlot{Name: r.thin(e), Register: r.u32(e + 4), Count: r.u32(e + 8)})
		}
		if size != 0 {
			if !bytes.HasPrefix(s.Code, d3d.MAGIC[:]) {
				r.fail("no shader code where the counts put it (0x%x)", r.pos)
				return
			}
			pass.Stages[k] = s
		}
	}
	r.take(r.u32(p+0x218), 0x14) // variables of the program, meaning unknown
}

// programs reads the program block whose 0x60 byte header is at h.
func (r *gpuReader) programs(h int, set *ShaderSet) {
	if mode := r.u32(h + 0x58); mode&^2 != 0 {
		return // no programs stored
	}
	r.align(8)
	nBlock := r.u32(h + 8)
	blocks := r.take(nBlock, 0x10)
	if r.err == nil && int(nBlock) != len(set.Variants) {
		r.fail("%d program blocks for %d variants", nBlock, len(set.Variants))
	}
	if r.err != nil {
		return
	}
	for i := range set.Variants {
		v := &set.Variants[i]
		n := r.u32(blocks + i*0x10 + 8)
		r.align(8)
		progs := r.take(n, gpuProgramSize)
		if r.err == nil && int(n) != len(v.Passes) {
			r.fail("variant %d has %d programs for %d passes", i, n, len(v.Passes))
		}
		for j := range v.Passes {
			if r.err != nil {
				return
			}
			r.program(progs+j*gpuProgramSize, &v.Passes[j], v)
		}
	}
}

// endsAt reports a section that doesn't end where the file says it does.
func (r *gpuReader) endsAt(what string, end int) {
	if r.err != nil {
		return
	}
	if (r.pos+7)/8 != (end+7)/8 {
		r.fail("%s end at 0x%x, expected 0x%x", what, r.pos, end)
	}
}

// passLayouts are the known pass sizes and where the pass keeps its variable count, newest first.
var passLayouts = [][2]int{{0x410, 0x20}, {0x408, 0x18}}

// ParseGPU reads a material's own shaders from its gpu data.
func ParseGPU(data []byte) (*MaterialGPU, error) {
	if len(data) < gpuMaterialHeaderSize {
		return nil, fmt.Errorf("%w: file too short (%d bytes)", errGPU, len(data))
	}
	h := gpuReader{data: data}
	m := &MaterialGPU{Version: h.u32(0), Name: h.thin(4)}
	h.pos = int(h.u32(0xc))
	nCfg := h.u32(0x10)
	at := h.take(nCfg, 8)
	if h.err != nil {
		return nil, h.err
	}
	for i := range int(nCfg) {
		m.RenderConfigs = append(m.RenderConfigs, stingray.Hash{Value: binary.LittleEndian.Uint64(data[at+i*8:])})
	}
	progAt, progSize := int(h.u32(0x14)), int(h.u32(0x18))
	condAt, condSize := int(h.u32(0x1c)), int(h.u32(0x20))
	varAt, varSize := int(h.u32(0x24)), int(h.u32(0x28))

	var firstErr error
	for _, layout := range passLayouts {
		set := ShaderSet{}
		r := &gpuReader{data: data, passSize: layout[0], passList: layout[1], dedup: m.Version >= dedupVersion, seen: map[[2]uint32]*Shader{}}
		r.pos = varAt
		n := r.u32(varAt)
		r.take(1, 4)
		heads := r.take(n, gpuVariantSize)
		for i := 0; i < int(n) && r.err == nil; i++ {
			set.Variants = append(set.Variants, r.variant(heads+i*gpuVariantSize))
		}
		r.endsAt("shader variants", varAt+varSize)

		if r.err == nil {
			r.pos = condAt
			n = r.u32(condAt)
			r.take(1, 4)
			heads = r.take(n, gpuConditionSize)
			r.align(8)
			set.Shaders = r.conditions(n, heads, false)
			r.endsAt("conditions", condAt+condSize)
		}
		if r.err == nil {
			r.pos = progAt
			r.take(1, gpuProgramHeaderSize)
			r.programs(progAt, &set)
			r.endsAt("programs", progAt+progSize)
		}
		if r.err == nil {
			m.ShaderSet = set
			return m, nil
		}
		if firstErr == nil {
			firstErr = r.err
		}
	}
	return nil, firstErr
}

// ParseShaderLibrary reads the gpu data of a shader_library. The file has no version number, so
// each known layout is tried and only one that ends exactly at the end of the file is taken.
func ParseShaderLibrary(data []byte) (*ShaderLibrary, error) {
	if len(data) < gpuLibraryHeaderSize {
		return nil, fmt.Errorf("%w: file too short (%d bytes)", errGPU, len(data))
	}
	var firstErr error
	for _, dedup := range []bool{true, false} {
		for _, layout := range passLayouts {
			lib := &ShaderLibrary{}
			r := &gpuReader{data: data, pos: gpuLibraryHeaderSize, passSize: layout[0], passList: layout[1], dedup: dedup, seen: map[[2]uint32]*Shader{}}
			nVar, nCond := r.u32(8), r.u32(0x18)
			heads := r.take(nVar, gpuVariantSize)
			r.align(8)
			conds := r.take(nCond, gpuConditionSize)
			for i := 0; i < int(nVar) && r.err == nil; i++ {
				lib.Variants = append(lib.Variants, r.variant(heads+i*gpuVariantSize))
			}
			if r.err == nil {
				lib.Shaders = r.conditions(nCond, conds, true)
			}
			if r.err == nil {
				r.programs(0x28, &lib.ShaderSet)
			}
			r.endsAt("shader library", len(data))
			if r.err == nil {
				return lib, nil
			}
			if firstErr == nil {
				firstErr = r.err
			}
		}
	}
	return nil, firstErr
}

// LoadGPU reads a material's own shaders from its gpu data.
func LoadGPU(r io.Reader) (*MaterialGPU, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	return ParseGPU(data)
}

// ---- names ----

// DXBC parses the shader's code. Shaders of the live builds carry no names, so constant buffer
// values, textures and samplers get theirs from the tables beside the code: lookup turns a hashed
// name into text (nil = plain hashes).
func (s *Shader) DXBC(lookup func(stingray.ThinHash) string) (*d3d.DXBC, error) {
	d, err := d3d.ParseDXBC(bytes.NewReader(s.Code))
	if err != nil {
		return nil, err
	}
	if s.hasOwnNames() {
		return d, nil
	}
	if lookup == nil {
		lookup = func(h stingray.ThinHash) string { return h.String() }
	}
	d.ResourceDefinitions = s.resourceDefinitions(d, lookup)
	return d, nil
}

// hasOwnNames says whether the code still holds its resource definition chunk (builds of 2023 and
// some mods; the live builds strip it).
func (s *Shader) hasOwnNames() bool {
	if len(s.Code) < 32 {
		return false
	}
	n := binary.LittleEndian.Uint32(s.Code[28:])
	for i := range uint64(n) {
		at := 32 + i*4
		if at+4 > uint64(len(s.Code)) {
			return false
		}
		c := uint64(binary.LittleEndian.Uint32(s.Code[at:]))
		if c+4 <= uint64(len(s.Code)) && string(s.Code[c:c+4]) == "RDEF" {
			return true
		}
	}
	return false
}

// identifier makes a name usable in GLSL.
func identifier(name string) string {
	b := []byte(name)
	for i, c := range b {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_') {
			b[i] = '_'
		}
	}
	if len(b) == 0 || b[0] >= '0' && b[0] <= '9' {
		return "n_" + string(b)
	}
	return string(b)
}

// variableType turns a value's type number into the shader code reader's description.
func variableType(v ShaderVariable) d3dops.VariableType {
	t := d3dops.VariableType{Class: d3dops.SVC_SCALAR, Type: d3dops.SVT_FLOAT, Rows: 1, Cols: 1}
	switch v.Type {
	case 1, 2, 3:
		t.Class, t.Cols = d3dops.SVC_VECTOR, uint16(v.Type+1)
	case 4, 12:
		t.Class, t.Rows, t.Cols = d3dops.SVC_MATRIX_COLUMNS, 4, 4
	case 5:
		t.Type = d3dops.SVT_UINT
	case 7:
		t.Type = d3dops.SVT_BOOL
	}
	if v.Count > 1 {
		t.Elements = uint16(min(v.Count, math.MaxUint16))
	}
	return t
}

// resourceDefinitions builds the name table a shader without one would have had, from the
// register tables, the variant's constant buffers and the declarations in the code.
func (s *Shader) resourceDefinitions(d *d3d.DXBC, lookup func(stingray.ThinHash) string) d3d.RDEF {
	def := d3d.RDEF{Creator: "names from the material file", ProgramType: d.ShaderCode.ProgramType, Version: d.ShaderCode.Version}
	name := func(h stingray.ThinHash) string { return identifier(lookup(h)) }

	// The code addresses constant buffers by register, so the list must be in register order.
	setBuffer := func(reg uint32, cb d3dops.ConstantBuffer) {
		if reg > 64 {
			return
		}
		for uint32(len(def.ConstantBuffers)) <= reg {
			def.ConstantBuffers = append(def.ConstantBuffers, d3dops.ConstantBuffer{Name: fmt.Sprintf("cb%d", len(def.ConstantBuffers))})
		}
		def.ConstantBuffers[reg] = cb
	}
	type tex struct {
		dim d3dops.ShaderResourceViewDimension
		ret d3dops.ShaderResourceReturnType
	}
	declared := map[uint32]tex{}
	for _, op := range d.ShaderCode.Opcodes {
		switch op := op.(type) {
		case *d3dops.DclResource:
			if reg, dim, ret, ok := op.Declared(); ok {
				declared[reg] = tex{dim, ret}
			}
		case *d3dops.DclConstantBuffer:
			// a buffer no table names still gets one value that covers it
			if reg, n, ok := op.Declared(); ok {
				t := d3dops.VariableType{Class: d3dops.SVC_VECTOR, Type: d3dops.SVT_FLOAT, Rows: 1, Cols: 4, Elements: uint16(max(min(n, math.MaxUint16), 2))}
				setBuffer(reg, d3dops.ConstantBuffer{Name: fmt.Sprintf("cb%d", reg), Size: max(n, 2) * 16,
					Variables: []d3dops.Variable{{Name: fmt.Sprintf("cb%d_values", reg), Size: n * 16, Flags: d3dops.ShaderVariableFlags_Used, VariableType: t}}})
			}
		}
	}
	for _, slot := range s.ConstantBuffers {
		if s.variant == nil {
			continue
		}
		src := s.variant.BoundBuffer(slot)
		if src == nil || len(src.Variables) == 0 {
			continue
		}
		cb := d3dops.ConstantBuffer{Name: fmt.Sprintf("cb%d", slot.Register), Size: max(slot.Size, src.Size)}
		for _, v := range src.Variables {
			cb.Variables = append(cb.Variables, d3dops.Variable{Name: name(v.Name), BufferOffset: v.Offset, Size: v.Size, Flags: d3dops.ShaderVariableFlags_Used, VariableType: variableType(v)})
		}
		slices.SortStableFunc(cb.Variables, func(a, b d3dops.Variable) int { return cmp.Compare(a.BufferOffset, b.BufferOffset) })
		setBuffer(slot.Register, cb)
	}
	seen := map[string]bool{}
	for _, t := range s.Textures {
		n := name(t.Name)
		if seen[n] {
			n = fmt.Sprintf("%s_t%d", n, t.Register)
		}
		seen[n] = true
		dcl := declared[t.Register]
		def.ResourceBindings = append(def.ResourceBindings, d3dops.ResourceBinding{Name: n, InputType: d3dops.TEXTURE, ReturnType: dcl.ret, ViewDimension: dcl.dim, BindPoint: t.Register, BindCount: t.Count})
	}
	for _, t := range s.Samplers {
		def.ResourceBindings = append(def.ResourceBindings, d3dops.ResourceBinding{Name: name(t.Name), InputType: d3dops.SAMPLER, BindPoint: t.Register, BindCount: t.Count})
	}
	return def
}

var glslMutex sync.Mutex

// GLSL writes the shader as readable text with the file's names: for reading the formulas, it is
// not meant to run. Code the converter can't handle gives an error.
func (s *Shader) GLSL(lookup func(stingray.ThinHash) string) (text string, err error) {
	glslMutex.Lock() // the converter keeps state in package variables
	defer glslMutex.Unlock()
	d, err := s.DXBC(lookup)
	if err == nil {
		text, err = s.convert(d)
	}
	if err == nil || !s.hasOwnNames() {
		return text, err
	}
	// Some name tables of old builds can't be used as they are (about 1 in 100 shaders of
	// 2023): take the names from the material file, as for the live builds.
	d, err2 := d3d.ParseDXBC(bytes.NewReader(withoutNames(s.Code)))
	if err2 != nil {
		return "", err
	}
	if lookup == nil {
		lookup = func(h stingray.ThinHash) string { return h.String() }
	}
	d.ResourceDefinitions = s.resourceDefinitions(d, lookup)
	if text, err2 = s.convert(d); err2 != nil {
		return "", err
	}
	return text, nil
}

func (s *Shader) convert(d *d3d.DXBC) (text string, err error) {
	defer func() {
		if r := recover(); r != nil {
			text, err = "", fmt.Errorf("convert %v shader: %v", s.Stage, r)
		}
	}()
	if len(d.ShaderCode.Opcodes) == 0 {
		return "", fmt.Errorf("convert %v shader: code not readable", s.Stage)
	}
	return d.ToGLSL(), nil
}

// withoutNames returns the code with its resource definition chunk renamed, so that it is skipped.
func withoutNames(code []byte) []byte {
	return bytes.Replace(code, []byte("RDEF"), []byte("XDEF"), 1)
}
