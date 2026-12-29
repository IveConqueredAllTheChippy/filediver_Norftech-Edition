// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

// Package effectmod recolours, resizes and otherwise changes Helldivers 2's particle
// effects, as files for an asset mod (FORK.md 183).
//
// An effect's colours are in up to three places: in the effect itself, in the settings of
// its materials, and in a small ramp texture that turns heat into the colours of fire. The
// last two are shared with other effects, so the changed effect gets copies of its own.
package effectmod

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"image/color"
	"math"
	"path"
	"slices"
	"strings"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/xypwn/filediver/dds"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/particles"
	"github.com/xypwn/filediver/stingray/patch"
	"github.com/xypwn/filediver/stingray/unit/material"
	"github.com/xypwn/filediver/stingray/unit/texture"
)

// Change is what the user picks. Start from New.
type Change struct {
	Hue        float32    // degrees to turn all colours by
	Colored    bool       // give everything the hue of Color instead
	Color      mgl32.Vec3 // 0..1, as on the screen
	White      bool       // with Colored: also what has little colour of its own
	Saturation float32
	Brightness float32
	Opacity    float32
	Size       float32
	Amount     float32
}

// New returns a change that changes nothing.
func New() Change {
	return Change{Color: mgl32.Vec3{0.2, 0.5, 1}, Saturation: 1, Brightness: 1, Opacity: 1, Size: 1, Amount: 1}
}

func (c Change) recolors() bool { return c.Hue != 0 || c.Colored || c.Saturation != 1 }

// None tells whether the change changes nothing.
func (c Change) None() bool {
	return !c.recolors() && c.Brightness == 1 && c.Opacity == 1 && c.Size == 1 && c.Amount == 1
}

// Text describes the change in one line.
func (c Change) Text() string {
	var parts []string
	if c.Colored {
		s := fmt.Sprintf("colour #%02x%02x%02x", to8(c.Color[0]), to8(c.Color[1]), to8(c.Color[2]))
		if c.White {
			s += ", white parts too"
		}
		parts = append(parts, s)
	} else if c.Hue != 0 {
		parts = append(parts, fmt.Sprintf("hue %+.0f degrees", c.Hue))
	}
	for _, f := range []struct {
		name  string
		value float32
	}{{"saturation", c.Saturation}, {"brightness", c.Brightness}, {"opacity", c.Opacity}, {"size", c.Size}, {"amount", c.Amount}} {
		if f.value != 1 {
			parts = append(parts, fmt.Sprintf("%v x%.3g", f.name, f.value))
		}
	}
	if len(parts) == 0 {
		return "nothing changed"
	}
	return strings.Join(parts, ", ")
}

func to8(x float32) uint8 { return uint8(mgl32.Clamp(x, 0, 1)*255 + 0.5) }

// Apply changes one colour. The brightest of its three parts stays what it is.
func (c Change) Apply(rgb mgl32.Vec3) mgl32.Vec3 {
	top := max(rgb[0], rgb[1], rgb[2])
	if !(top > 0) || math.IsInf(float64(top), 0) || !c.recolors() {
		return rgb
	}
	for i := range rgb {
		rgb[i] = max(rgb[i], 0) / top
	}
	sat := 1 - min(rgb[0], rgb[1], rgb[2])
	if c.Colored {
		target := c.Color
		if t := max(target[0], target[1], target[2]); t > 0 {
			target = target.Mul(1 / t)
		} else {
			target = mgl32.Vec3{1, 1, 1}
		}
		amount := min(1, sat*1.5)
		if c.White {
			amount = 1
		}
		rgb = mgl32.Vec3{1, 1, 1}.Mul(1 - amount).Add(target.Mul(amount))
	} else if c.Hue != 0 && sat > 0 {
		rgb = hueColor(hue(rgb)+float64(c.Hue), sat)
	}
	for i := range rgb {
		rgb[i] = max(0, 1+(rgb[i]-1)*c.Saturation)
	}
	return rgb.Mul(top)
}

// hue returns 0 to 360 of a colour whose brightest part is 1.
func hue(c mgl32.Vec3) float64 {
	d := float64(1 - min(c[0], c[1], c[2]))
	r, g, b := float64(c[0]), float64(c[1]), float64(c[2])
	switch {
	case c[0] >= c[1] && c[0] >= c[2]:
		return 60 * math.Mod((g-b)/d+6, 6)
	case c[1] >= c[2]:
		return 60 * ((b-r)/d + 2)
	default:
		return 60 * ((r-g)/d + 4)
	}
}

func hueColor(h float64, sat float32) (c mgl32.Vec3) {
	h = math.Mod(math.Mod(h, 360)+360, 360) / 60
	for i, at := range [3]float64{0, 2, 4} {
		d := math.Abs(h - at)
		d = min(d, 6-d)
		c[i] = 1 - sat*float32(mgl32.Clamp(float32(d-1), 0, 1))
	}
	return c
}

type GetResourceFunc = func(id stingray.FileID, typ stingray.DataType) (data []byte, exists bool, err error)

// Names of material settings, as in the game's effect materials.
var (
	colorSettings = thin("smoke_color", "smoke_color_secondary", "sss_color", "color_tint", "color", "tint", "Tint", "tint_01",
		"tint_02", "end_color", "base_color", "burn_color", "inner_glow_color", "emissive_color", "emissive_color_01",
		"backside_color", "underlight_color", "fuzz_color", "color_base", "color_rim", "sss_tint", "emissive_tint",
		"flicker_color", "color_main", "color_01", "color_02", "color_outer", "color_end", "color_start", "color_fade",
		"color_full", "bottom_color_tint", "top_color_tint", "explosion_center", "gradient_color_01", "gradient_color_02",
		"subsurface_color", "color_low", "color_high")
	glowSettings = thin("emissive_mult", "emissive_intensity", "emissiveness_base", "intensity", "color_intensity", "emissive")
	rampSlots    = thin("lut_emissive", "color_lut", "gradient_map")
)

func thin(names ...string) (t []stingray.ThinHash) {
	for _, n := range names {
		t = append(t, stingray.Sum(n).Thin())
	}
	return t
}

// ColorIsData tells whether a material takes something else from the colour of a particle.
// Smoke and explosions read heat, a mix of two colours, and brightness from it.
func ColorIsData(m *material.Material, baseName string) bool {
	for _, n := range thin("use_particle_color", "particle_color") {
		if v := m.Settings[n]; len(v) > 0 {
			return v[0] == 0
		}
	}
	base := path.Base(baseName)
	return strings.Contains(base, "smoke_frameblend") || strings.Contains(base, "explosion_frameblend")
}

// Mod is a changed effect with everything it needs.
type Mod struct {
	Files  []patch.File
	Effect *particles.Effect // the changed one
	// Notes say what could not be changed.
	Notes []string
}

type builder struct {
	change   Change
	get      GetResourceFunc
	lookup   func(stingray.Hash) string
	mod      *Mod
	copies   map[stingray.Hash]stingray.Hash // materials and ramps; to themselves if nothing changes
	keep     map[stingray.Hash]bool          // materials whose particles' colours aren't colours
	pictures int
}

// Build changes an effect. skip leaves out systems, and may be nil.
func Build(id stingray.Hash, main []byte, change Change, skip func(system int) bool, get GetResourceFunc, lookup func(stingray.Hash) string) (*Mod, error) {
	b := &builder{change: change, get: get, lookup: lookup, mod: &Mod{}, copies: map[stingray.Hash]stingray.Hash{}, keep: map[stingray.Hash]bool{}}
	e, err := particles.Load(main)
	if err != nil {
		return nil, err
	}
	for i := range e.Systems {
		if skip != nil && skip(i) {
			continue
		}
		for k := range e.Systems[i].Visualizers {
			v := &e.Systems[i].Visualizers[k]
			if v.Type == particles.Light {
				continue
			}
			if err := b.material(v.UnitMaterial); err != nil {
				return nil, fmt.Errorf("system %v: %w", i+1, err)
			}
		}
	}
	edit := particles.Edit{
		Brightness: change.Brightness, Opacity: change.Opacity, Size: change.Size, Amount: change.Amount, Skip: skip,
		Materials: map[stingray.Hash]stingray.Hash{},
		KeepColor: func(s, v int) bool { return b.keep[e.Systems[s].Visualizers[v].UnitMaterial] },
	}
	if change.recolors() {
		edit.Color = change.Apply
	}
	for from, to := range b.copies {
		if from != to {
			edit.Materials[from] = to
		}
	}
	changed, err := e.Apply(main, edit)
	if err != nil {
		return nil, err
	}
	if b.mod.Effect, err = particles.Load(changed); err != nil {
		return nil, err
	}
	if b.pictures > 0 {
		b.mod.note(fmt.Sprintf("%v of its materials show a coloured picture; that is only tinted", b.pictures))
	}
	if change.Size != 1 {
		b.mod.note("how far something moves can still depend on wind, drag and what the game sets")
	}
	b.mod.add(id, "particles", changed)
	return b.mod, nil
}

func (m *Mod) note(s string) {
	if !slices.Contains(m.Notes, s) {
		m.Notes = append(m.Notes, s)
	}
}

func (m *Mod) add(name stingray.Hash, typ string, main []byte) *patch.File {
	m.Files = append(m.Files, patch.File{ID: stingray.NewFileID(name, stingray.Sum(typ))})
	f := &m.Files[len(m.Files)-1]
	f.Parts[stingray.DataMain] = main
	return f
}

// newName names a changed copy, so that the same change always gives the same name.
func (b *builder) newName(of stingray.Hash) stingray.Hash {
	return stingray.Sum(fmt.Sprintf("filediver/effectmod/%016x/%v", of.Value, b.change)) // not Text, which rounds
}

func (b *builder) material(id stingray.Hash) error {
	if _, ok := b.copies[id]; ok || id.Value == 0 {
		return nil
	}
	b.copies[id] = id
	file := stingray.NewFileID(id, stingray.Sum("material"))
	main, ok, err := b.get(file, stingray.DataMain)
	if err != nil {
		return fmt.Errorf("material %v: %w", b.lookup(id), err)
	}
	if !ok {
		b.mod.note(fmt.Sprintf("the material %v is missing, so its colours stay", b.lookup(id)))
		return nil
	}
	m, err := material.LoadMain(bytes.NewReader(main))
	if err != nil {
		return fmt.Errorf("material %v: %w", b.lookup(id), err)
	}
	base := m.BaseMaterial
	if base.Value == 0 {
		b.mod.note(fmt.Sprintf("%v is a base shader, so its own colours stay", b.lookup(id)))
		return nil
	}
	b.keep[id] = ColorIsData(m, b.lookup(base))
	brightness := float32(1)
	if b.keep[id] {
		brightness = b.change.Brightness
	}
	if !b.change.recolors() && brightness == 1 {
		return nil
	}
	places, err := findMaterialPlaces(main)
	if err != nil {
		return fmt.Errorf("material %v: %w", b.lookup(id), err)
	}
	out, changed := slices.Clone(main), false
	put := func(at int, v float32) {
		if bits := math.Float32bits(v); bits != binary.LittleEndian.Uint32(out[at:]) {
			binary.LittleEndian.PutUint32(out[at:], bits)
			changed = true
		}
	}
	for _, name := range colorSettings {
		at, v := places.settings[name], m.Settings[name]
		if at == 0 || len(v) < 3 {
			continue
		}
		for i, x := range b.change.Apply(mgl32.Vec3{v[0], v[1], v[2]}) {
			put(at+4*i, x)
		}
	}
	if brightness != 1 {
		for _, name := range glowSettings {
			if at, v := places.settings[name], m.Settings[name]; at != 0 && len(v) == 1 {
				put(at, v[0]*brightness)
			}
		}
	}
	if b.change.recolors() {
		for _, slot := range rampSlots {
			from := m.Textures[slot]
			if from.Value == 0 || !rampUsed(m, slot) {
				continue
			}
			to, err := b.ramp(from)
			if err != nil {
				b.mod.note(fmt.Sprintf("the colours of %v stay: %v", b.lookup(from), err))
			} else if to != from {
				binary.LittleEndian.PutUint64(out[places.textures[slot]:], to.Value)
				changed = true
			}
		}
		if v := m.Settings[stingray.Sum("texture_is_grayscale").Thin()]; m.Textures[stingray.Sum("base_color").Thin()].Value != 0 && (len(v) == 0 || v[0] == 0) {
			b.pictures++
		}
	}
	if !changed {
		return nil
	}
	name := b.newName(id)
	f := b.mod.add(name, "material", out)
	for _, t := range []stingray.DataType{stingray.DataStream, stingray.DataGPU} {
		if f.Parts[t], _, err = b.get(file, t); err != nil {
			return fmt.Errorf("material %v: %w", b.lookup(id), err)
		}
	}
	b.copies[id] = name
	return nil
}

// rampUsed tells whether a material that could use a ramp does.
func rampUsed(m *material.Material, slot stingray.ThinHash) bool {
	if slot == rampSlots[0] {
		return true
	}
	for _, n := range thin("use_lut_color", "use_lut") {
		if v := m.Settings[n]; len(v) > 0 {
			return v[0] != 0
		}
	}
	return true
}

type materialPlaces struct {
	textures, settings map[stingray.ThinHash]int
}

// findMaterialPlaces finds where a material's textures and settings are in its file.
func findMaterialPlaces(main []byte) (materialPlaces, error) {
	p := materialPlaces{map[stingray.ThinHash]int{}, map[stingray.ThinHash]int{}}
	var h material.Header
	r := bytes.NewReader(main)
	if err := binary.Read(r, binary.LittleEndian, &h); err != nil {
		return p, err
	}
	at := len(main) - r.Len()
	short := errors.New("it ends early")
	nt, ns := int(h.NumTextures), int(h.NumSettings)
	if nt > len(main)/12 || ns > len(main)/20 || at+12*nt+20*ns > len(main) {
		return p, short
	}
	for i := range nt {
		p.textures[stingray.ThinHash{Value: binary.LittleEndian.Uint32(main[at+4*i:])}] = at + 4*nt + 8*i
	}
	at += 12 * nt
	defs := make([]material.SettingDefinition, ns)
	if err := binary.Read(bytes.NewReader(main[at:]), binary.LittleEndian, defs); err != nil {
		return p, err
	}
	at += 20 * ns
	for _, d := range defs {
		size := map[material.SettingsType]int{material.SettingTypeScalar: 4, material.SettingTypeVector2: 8, material.SettingTypeVector3: 12, material.SettingTypeVector4: 16}[d.Type]
		if size == 0 {
			continue // a list
		}
		if o := at + int(d.Offset); o+size <= len(main) {
			p.settings[d.Usage] = o
		} else {
			return p, short
		}
	}
	return p, nil
}

// ramp returns a changed copy of a texture that is one row of colours.
func (b *builder) ramp(id stingray.Hash) (stingray.Hash, error) {
	if to, ok := b.copies[id]; ok {
		return to, nil
	}
	b.copies[id] = id
	var data []byte
	for t := range stingray.NumDataType {
		part, _, err := b.get(stingray.NewFileID(id, stingray.Sum("texture")), t)
		if err != nil {
			return id, err
		}
		data = append(data, part...)
	}
	if len(data) == 0 {
		return id, errors.New("it is missing")
	}
	r := bytes.NewReader(data)
	if _, err := texture.DecodeInfo(r); err != nil {
		return id, err
	}
	img, err := dds.Decode(r, false)
	if err != nil {
		return id, err
	}
	bounds := img.Bounds()
	if bounds.Empty() || bounds.Dx() < 4*bounds.Dy() && bounds.Dx()*bounds.Dy() > 1 {
		return id, errors.New("it isn't a row of colours")
	}
	width := max(bounds.Dx(), 4)
	pix, changed := make([]byte, 0, 4*width), false
	for x := range width {
		c := color.NRGBAModel.Convert(img.At(bounds.Min.X+min(x, bounds.Dx()-1), bounds.Min.Y+bounds.Dy()/2)).(color.NRGBA)
		to := b.change.Apply(mgl32.Vec3{float32(c.R) / 255, float32(c.G) / 255, float32(c.B) / 255})
		n := color.NRGBA{to8(to[0]), to8(to[1]), to8(to[2]), c.A}
		changed = changed || n != c
		pix = append(pix, n.R, n.G, n.B, n.A)
	}
	if !changed {
		return id, nil
	}
	to := b.newName(id)
	f := b.mod.add(to, "texture", rowHeader(width))
	f.Parts[stingray.DataGPU] = pix
	b.copies[id] = to
	return to, nil
}

// rowHeader is the main part of a texture that is one row of uncompressed colours, as the
// game's own ramps have it.
func rowHeader(width int) []byte {
	const wrapper, ddsHeader = 0xc0, 148
	h := make([]byte, wrapper+ddsHeader)
	put := func(word int, v uint32) { binary.LittleEndian.PutUint32(h[4*word:], v) }
	put(2, 0xffffffff) // nothing is streamed
	d := wrapper / 4
	put(d, 0x20534444)        // "DDS "
	put(d+1, 124)             // size
	put(d+2, 0x1007)          // has a size and a format
	put(d+3, 1)               // height
	put(d+4, uint32(width))   //
	put(d+5, uint32(4*width)) // bytes in a row
	put(d+7, 1)               // mipmaps
	put(d+19, 32)             // size of the format
	put(d+20, 4)              // the format is a code:
	put(d+21, 0x30315844)     // "DX10"
	put(d+27, 0x1000)         // a texture
	put(d+32, 28)             // R8G8B8A8, not sRGB
	put(d+33, 3)              // 2D
	put(d+35, 1)              // one of it
	return h
}
