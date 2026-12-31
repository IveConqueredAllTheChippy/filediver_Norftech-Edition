// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package plainlook

import (
	"fmt"
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/xypwn/filediver/extractor"
	"github.com/xypwn/filediver/extractor/entity"
	extr_material "github.com/xypwn/filediver/extractor/material"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/unit/material"
)

// spot is a place on a surface.
type spot struct {
	pos    mgl32.Vec3 // metres, z up
	normal mgl32.Vec3
	uv     [2]mgl32.Vec2 // the model's own layouts
	// along are the directions uv[0] grows in.
	along [2]mgl32.Vec3
	pixel float32 // metres of one baked pixel
	uvPix float32 // how much of uv[0] one baked pixel covers
}

// look is what a spot looks like.
type look struct {
	color            mgl32.Vec3 // linear
	normal           mgl32.Vec3
	rough, metal, ao float32
}

// surface works out what a material looks like at a spot.
type surface interface{ at(s *spot) look }

// source is a material's values and pictures.
type source struct {
	ctx      *extractor.Context
	mat      *material.Material
	dirt     func() []float32 // the planet's colour of dirt, nil without a planet
	pictures map[stingray.Hash]picture
}

func (s *source) has(slots ...string) bool {
	for _, slot := range slots {
		if h, ok := s.mat.Textures[stingray.Sum(slot).Thin()]; !ok || h.Value == 0 {
			return false
		}
	}
	return true
}

func (s *source) values(name string) []float32 {
	if name == "dirt_color" && s.dirt != nil {
		if d := s.dirt(); d != nil {
			return d
		}
	}
	return s.mat.Settings[stingray.Sum(name).Thin()]
}

func (s *source) num(name string) float32 {
	if v := s.values(name); len(v) > 0 {
		return v[0]
	}
	return 0
}

func (s *source) vec(name string) (out mgl32.Vec3) {
	copy(out[:], s.values(name))
	return
}

func (s *source) picture(slot string) (picture, error) {
	h, ok := s.mat.Textures[stingray.Sum(slot).Thin()]
	if !ok {
		return nil, fmt.Errorf("it has no %v", slot)
	}
	if p, ok := s.pictures[h]; ok {
		return p, nil
	}
	p, err := loadPicture(s.ctx, h)
	if err == nil {
		s.pictures[h] = p
	}
	return p, err
}

func (s *source) load(into map[string]*picture) error {
	for slot, p := range into {
		var err error
		if *p, err = s.picture(slot); err != nil {
			return err
		}
	}
	return nil
}

// base says whether the material is made from one of the game's base materials.
func (s *source) base(names ...string) bool {
	for _, n := range names {
		if s.mat.BaseMaterial == stingray.Sum("content/art_shared/base_shaders/"+n) {
			return true
		}
	}
	return false
}

// surfaceOf finds the rules for a material; nil when there are none.
func surfaceOf(s *source, grade Grade) (surface, error) {
	switch familyOf(s) {
	case rocks:
		return newRock(s, grade)
	case buildings:
		return newBuilding(s)
	case kits:
		return newKit(s)
	}
	return nil, nil
}

type family int

const (
	none family = iota
	rocks
	buildings
	kits
)

func familyOf(s *source) family {
	switch {
	case s.has("base_normal_ao_dirt", "triplanar_detail_albedo", "triplanar_detail_data", "detail_mask_"):
		return rocks
	case s.has("texture_lut", "Detail_Data", "NAC", "surface_data_array"):
		return buildings
	case s.has("pattern_data", "surface_data_array") && s.values("secondary_color") != nil:
		return kits
	}
	return none
}

func sat(v float32) float32 { return min(max(v, 0), 1) }

func smooth(v float32) float32 { return (3 - 2*v) * v * v }

func mixv(a, b mgl32.Vec3, t float32) mgl32.Vec3 { return a.Add(b.Sub(a).Mul(t)) }

func clampv(v mgl32.Vec3) mgl32.Vec3 { return mgl32.Vec3{sat(v[0]), sat(v[1]), sat(v[2])} }

func powf(v, e float32) float32 { return float32(math.Pow(float64(v), float64(e))) }

func powv(v mgl32.Vec3, e float32) mgl32.Vec3 {
	return mgl32.Vec3{powf(mgl32.Abs(v[0]), e), powf(mgl32.Abs(v[1]), e), powf(mgl32.Abs(v[2]), e)}
}

func rgb(c color4) mgl32.Vec3 { return mgl32.Vec3{c[0], c[1], c[2]} }

func normal(v mgl32.Vec3) mgl32.Vec3 {
	if l := v.Len(); l > 1e-6 {
		return v.Mul(1 / l)
	}
	return mgl32.Vec3{0, 0, 1}
}

// facing is the axis a surface faces most, as the game picks it.
func facing(n mgl32.Vec3) int {
	x, y, z := mgl32.Abs(n[0]), mgl32.Abs(n[1]), mgl32.Abs(n[2])
	switch {
	case y < x && z < x:
		return 0
	case y >= x && z < y:
		return 1
	}
	return 2
}

// boxUV is where a picture laid on from the side a surface faces is read, in metres.
func boxUV(p mgl32.Vec3, axis int) [2]float32 {
	switch axis {
	case 0:
		return [2]float32{p[1], p[2]}
	case 1:
		return [2]float32{p[0], p[2]}
	}
	return [2]float32{p[0], p[1]}
}

// boxBend is the slope of a normal picture laid on from that side, as a direction. The green
// channel points against v.
func boxBend(x, y float32, axis int) mgl32.Vec3 {
	switch axis {
	case 0:
		return mgl32.Vec3{0, x, -y}
	case 1:
		return mgl32.Vec3{x, 0, -y}
	}
	return mgl32.Vec3{x, -y, 0}
}

func scale(uv [2]float32, by float32) [2]float32 { return [2]float32{uv[0] * by, uv[1] * by} }

// slopes turns the two channels of a normal picture into slopes.
func slopes(r, g float32) (x, y float32) {
	x, y = 2*r-1, 2*g-1
	z := float32(math.Sqrt(float64(max(1-x*x-y*y, 0.01))))
	return x / z, y / z
}

// bend is a normal picture's slope laid along the model's own layout.
func (s *spot) bend(x, y float32) mgl32.Vec3 { return s.along[0].Mul(x).Sub(s.along[1].Mul(y)) }

// rock is the game's rocks: three ground pictures laid on from the sides and blended by the
// rock's own mask, dirt in its hollows, and moss or snow on top.
type rock struct {
	grade                                   Grade
	base, mask, albedo, data, cover, covNAR picture
	snowy, ice                              bool

	tiler, dirtColor, bottomTint, topTint, snowColor                        mgl32.Vec3
	albedoIntensity, baseAO, baseNormal, detailNormal, tilerAO, vertexShare float32
	flatten                                                                 float32
	bottomDirt, topDirt, dirtMin, dirtMax                                   float32
	dirtAO, dirtAOSharp, dirtDetailAO, dirtDetailSharp, dirtMask            float32
	dirtMetal, dirtRough, dirtRoughBlend                                    float32
	group, group2, groupCover                                               float32
	upDistance, upCurve                                                     float32
	coverage, coverHeight, coverCurve, coverNormal, coverOnDirt, coverThick float32
	coverTiling, coverAO, coverAOCut, snowRough, snowLayer                  float32
}

func newRock(s *source, grade Grade) (surface, error) {
	r := &rock{grade: grade, snowy: s.base("rock_snow") && material.SnowOnRocks(s.ctx.OverrideAsset), ice: s.base("rock_ice")}
	if err := s.load(map[string]*picture{
		"base_normal_ao_dirt": &r.base, "detail_mask_": &r.mask,
		"triplanar_detail_albedo": &r.albedo, "triplanar_detail_data": &r.data,
	}); err != nil {
		return nil, err
	}
	if r.snowy {
		r.cover, _ = loadPicture(s.ctx, stingray.Sum("content/env_shared_arctic/assets/textures/snow_pnrb_array"))
		snow := entity.GetSnowSettings(s.ctx)
		copy(r.snowColor[:], snow[stingray.Sum("snow_base_color").Thin()])
		if r.snowColor.Len() == 0 {
			r.snowColor = mgl32.Vec3{0.8, 0.85, 0.9}
		}
	} else if s.has("weathering_albedo", "weathering_nar") {
		if err := s.load(map[string]*picture{"weathering_albedo": &r.cover, "weathering_nar": &r.covNAR}); err != nil {
			r.cover = nil
		}
	}
	r.tiler, r.dirtColor, r.bottomTint, r.topTint = s.vec("triplanar_detail_tiler"), s.vec("dirt_color"), s.vec("bottom_color_tint"), s.vec("top_color_tint")
	for name, v := range map[string]*float32{
		"albedo_intensity": &r.albedoIntensity, "base_ao_intensity": &r.baseAO, "base_normal_intensity": &r.baseNormal,
		"triplanar_normal_intensity": &r.detailNormal, "tiler_ao_intensity": &r.tilerAO, "triplanar_vertex_normal_lerp": &r.vertexShare,
		"heightmap_normals": &r.flatten, "bottom_dirt_value": &r.bottomDirt, "top_dirt_value": &r.topDirt,
		"gradient_dirt_minheight": &r.dirtMin, "gradient_dirt_maxheight": &r.dirtMax, "dirt_ao": &r.dirtAO,
		"dirt_ao_sharpness": &r.dirtAOSharp, "dirt_detail_ao": &r.dirtDetailAO, "dirt_detail_sharpness": &r.dirtDetailSharp,
		"dirt_detail_mask": &r.dirtMask, "dirt_metallic": &r.dirtMetal, "dirt_roughness": &r.dirtRough,
		"dirt_roughness_blend": &r.dirtRoughBlend, "grading_group_id": &r.group, "grading_secondary_group_id": &r.group2,
		"grading_group_id_weathering": &r.groupCover, "up_fade_distance": &r.upDistance, "up_fade_curve": &r.upCurve,
		"weathering_coverage": &r.coverage, "weathering_height": &r.coverHeight,
		"weathering_height_curve": &r.coverCurve, "weathering_normal_mult": &r.coverNormal, "weathering_on_dirt_amount": &r.coverOnDirt,
		"weathering_thickness": &r.coverThick, "weathering_tiling": &r.coverTiling, "weathering_ao_amount": &r.coverAO,
		"weathering_ao_cutoff": &r.coverAOCut, "snow_roughness": &r.snowRough, "snow_index0": &r.snowLayer,
	} {
		*v = s.num(name)
	}
	if v := entity.GetSnowSettings(s.ctx)[stingray.Sum("snow_roughness").Thin()]; r.snowy && len(v) > 0 {
		r.snowRough = v[0]
	}
	return r, nil
}

func over(v, by float32) float32 {
	if mgl32.Abs(by) < 1e-4 {
		by = 1e-4
	}
	return sat(v / by)
}

func (r *rock) at(s *spot) look {
	up := mgl32.Vec3{0, 0, 1}
	smoothed := normal(mixv(s.normal, up, r.flatten))
	nad := r.base.at(0, s.uv[0], s.uvPix)
	mask := r.mask.at(0, s.uv[0], s.uvPix)
	own := s.bend(slopes(nad[0], nad[1])).Mul(r.baseNormal)
	face := normal(mixv(smoothed.Add(own), s.normal, r.vertexShare))
	axis := facing(face)
	at := boxUV(s.pos, axis)

	var albedo, data [3]color4
	for i := range 3 {
		uv, step := scale(at, r.tiler[i]), s.pixel*r.tiler[i]
		albedo[i], data[i] = light(r.albedo.at(i, uv, step)), r.data.at(i, uv, step)
	}
	// how much of the second and third ground there is, by the mask and their heights
	d := mask[0]
	m := (2*d*d - 3*d + 2) * 2 * d
	second := sat((2*m+albedo[1][3]-albedo[0][3]-2)*1.5 + 0.5)
	height := d*(albedo[1][3]-albedo[0][3]) + albedo[0][3]
	d = mask[1]
	m = (2*d*d - 3*d + 2) * 2 * d
	third := sat((m+albedo[2][3]-1-(height+1-m))*1.5 + 0.5)
	var ground, detail color4
	for k := range 4 {
		ground[k] = albedo[0][k] + second*(albedo[1][k]-albedo[0][k])
		ground[k] += third * (albedo[2][k] - ground[k])
		detail[k] = data[0][k] + second*(data[1][k]-data[0][k])
		detail[k] += third * (data[2][k] - detail[k])
	}
	fine := boxBend2(detail[0], detail[1], axis)
	bent := fine.Sub(face.Mul(fine.Dot(face))).Mul(r.detailNormal).Add(own)

	color := rgb(ground).Mul(r.albedoIntensity)
	z := s.pos[2]
	low := float32(0)
	if r.dirtMin != r.dirtMax {
		low = smooth(sat((z - r.dirtMax) / (r.dirtMin - r.dirtMax)))
	}
	dirtValue := low*(r.bottomDirt-r.topDirt) + r.topDirt
	least := min(dirtValue, 0)
	hollow := smooth(over(sat(sat(1-detail[2]+least)-(1-r.dirtDetailAO)), 1-r.dirtDetailSharp))
	half := min(powf(detail[2]*0.5, 4), 1)
	deep := smooth(over(max(sat(1+least-nad[2]-half)-sat(1-r.dirtAO), 0), 1-r.dirtAOSharp)) * min(max(1-r.dirtAO, 1), 4)
	dirt := max(hollow, deep, sat(dirtValue), nad[3]*r.dirtMask)

	rough := dirt*r.dirtRoughBlend*(r.dirtRough-detail[3]) + detail[3]
	color = mixv(color, powv(r.dirtColor, 2.2), max(dirt, 0.001))
	high := powf(sat(z/max(r.upDistance, 0.001)), max(r.upCurve, 0.001))
	tint := mixv(r.bottomTint, r.topTint, high)
	color = mgl32.Vec3{color[0] * tint[0], color[1] * tint[1], color[2] * tint[2]}
	ao := (r.tilerAO*(detail[2]-1) + 1) * (r.baseAO*(nad[2]-1) + 1)
	color = mixv(r.grade.of(color, r.group), r.grade.of(color, r.group2), nad[3])
	color = mixv(color, r.dirtColor, dirt*r.dirtMetal)

	amount := sat(r.coverage)
	if r.coverHeight <= 99.9 {
		amount *= powf(1-sat(z/max(r.coverHeight, 0.001)), max(r.coverCurve, 0.001))
	}
	n := normal(smoothed.Add(bent))
	if amount > 0 && r.cover != nil {
		upward := min(max(s.normal[2], -0.05), 1) + 0.05
		settled := sat((2.5*(upward/1.05-(1-powf(amount, 0.7))) - 0.1) / 1.1)
		settled = sat((1-sat(dirt*r.coverOnDirt+settled))*r.coverThick - r.coverThick + 1)
		n = normal(mixv(s.normal, n, settled))
		top := sat(2.5 * ((min(max(n[2], -0.125), 1)+0.125)/1.125 - (1 - amount*amount)) / (amount*amount + 0.001))
		inHollows := sat((1-ao)*r.coverAO*sat(n[2]) - r.coverAOCut)
		if c := sat(inHollows + dirt*r.coverOnDirt + top); c > 0 {
			side := facing(n)
			uv, step := scale(boxUV(s.pos, side), r.coverTiling), s.pixel*r.coverTiling
			if r.snowy {
				p := r.cover.at(int(r.snowLayer), uv, step)
				f := boxBend2(p[0], p[1], side)
				f = f.Sub(n.Mul(f.Dot(n)))
				color = mixv(color, clampv(powv(r.snowColor, p[2]+1)), c)
				rough = mix(rough, r.snowRough, c)
				n = normal(mixv(n, normal(n.Add(f)), c*c))
				ao += c * 0.5 * (1 - ao)
			} else {
				t, nar := light(r.cover.at(0, uv, step)), r.covNAR.at(0, uv, step)
				f := boxBend2(nar[0], nar[1], side)
				f = normal(f.Sub(n.Mul(f.Dot(n))).Mul(r.coverNormal).Add(n))
				color = mixv(color, r.grade.of(rgb(t), r.groupCover), c)
				rough = mix(rough, nar[3], c)
				n = normal(mixv(n, f, c))
				ao = min(c*(nar[2]-1)+1, ao)
			}
		}
	}
	return look{clampv(color), n, sat(rough)*0.955 + 0.045, 0, sat(ao)}
}

func boxBend2(r, g float32, axis int) mgl32.Vec3 {
	x, y := slopes(r, g)
	return boxBend(x, y, axis)
}

func mix(a, b, t float32) float32 { return a + (b-a)*t }

// building is the game's houses and props: eight materials in one, picked by the row of the
// model's layout, coloured from a table, with a surface laid on from the sides, wear and signs.
type building struct {
	table, detail, nac, surfaces, signs                                      picture
	onlySigns                                                                bool
	signUV                                                                   int
	parts                                                                    [8]part
	signTint, wearColor                                                      mgl32.Vec3
	signMetal, signMetalBlend, signRough, signRoughBlend, signWear           float32
	detailTile, surfaceTile                                                  float32
	wearMetal, wearMultiply, wearPower, wearRough, wearRoughBlend, wearShift float32
}

type part struct {
	color                                                            color4
	metal, rough, layer, layerNormal, layerRough, layerValue, tiling float32
	roughParts                                                       [4]float32
	wear                                                             mgl32.Vec3
}

func newBuilding(s *source) (surface, error) {
	b := &building{onlySigns: s.base("m_colonies_master_decal_only")}
	if err := s.load(map[string]*picture{"texture_lut": &b.table, "Detail_Data": &b.detail, "NAC": &b.nac, "surface_data_array": &b.surfaces}); err != nil {
		return nil, err
	}
	if s.has("decal_sheet") {
		b.signs, _ = s.picture("decal_sheet")
	}
	if uv, err := extr_material.BuildingDecalUV(s.ctx, s.mat); err == nil {
		b.signUV = int(min(uv, 1))
	}
	b.signTint, b.wearColor = s.vec("decal_color_tint"), s.vec("wear_colour")
	for name, v := range map[string]*float32{
		"decal_metallic": &b.signMetal, "decal_metallic_blend": &b.signMetalBlend, "decal_roughness": &b.signRough,
		"decal_roughness_blend": &b.signRoughBlend, "decal_wear": &b.signWear, "global_detail_tile": &b.detailTile,
		"global_surface_tile": &b.surfaceTile, "wear_metallic_shift": &b.wearMetal, "wear_multiply": &b.wearMultiply,
		"wear_power": &b.wearPower, "wear_roughness": &b.wearRough, "wear_roughness_blend": &b.wearRoughBlend, "wear_shift": &b.wearShift,
	} {
		*v = s.num(name)
	}
	for _, v := range []*float32{&b.detailTile, &b.surfaceTile} {
		if *v == 0 {
			*v = 1
		}
	}
	for i := range b.parts {
		p, name := &b.parts[i], fmt.Sprintf("material_%d_", i+1)
		p.metal, p.rough, p.layer = s.num(name+"metallic"), s.num(name+"roughness_base"), s.num(name+"surface")
		p.layerNormal, p.layerRough, p.layerValue = s.num(name+"surface_normal"), s.num(name+"surface_roughness"), s.num(name+"surface_value")
		p.wear, p.tiling = s.vec(name+"wear_cavity_edge"), s.num(fmt.Sprintf("material_%02d_tile_multiplier", i+1))
		copy(p.roughParts[:], s.values(name+"roughness_build_up"))
	}
	b.paint(0)
	return b, nil
}

// columns is how many sets of colours the table has.
func (b *building) columns() int { return b.table[0][0].w }

// paint takes the parts' colours from a column of the table.
func (b *building) paint(column int) {
	t := b.table[0][0]
	for i := range b.parts {
		o := 4 * (min(i*t.h/8, t.h-1)*t.w + column)
		for k := range 4 {
			b.parts[i].color[k] = float32(t.pix[o+k]) / 255
		}
	}
}

// column is the set of colours a house gets that stands at x, y in the game's axes: the sets
// follow each other every 150 metres to the north-east (FORK.md 269). Sets that are the same
// count as the first of them.
func (b *building) column(x, y float32) int {
	n := b.columns()
	u := float64(x+y) / 150
	c := max(min(int((u-math.Floor(u))*float64(n)), n-1), 0) // a broken place has no number
	at := *b
	at.paint(c)
	for i := range c {
		other := *b
		if other.paint(i); other.parts == at.parts {
			return i
		}
	}
	return c
}

func (b *building) at(s *spot) look {
	row := int(math.Floor(float64(s.uv[0][1])))
	p := &b.parts[min(max(4-row, 0), 7)]
	axis := facing(s.normal)
	at := scale(boxUV(s.pos, axis), p.tiling)
	top := color4{0.5, 0.5, 0.5, 0.5}
	if n := int(math.RoundToEven(float64(p.layer))) - 1; n >= 0 {
		top = b.surfaces.at(n, scale(at, 1/b.surfaceTile), s.pixel*p.tiling/b.surfaceTile)
	}
	d := b.detail.at(0, scale(at, 1/b.detailTile), s.pixel*p.tiling/b.detailTile)
	for k := range d {
		d[k] = d[k]*2 - 1
	}
	nac := b.nac.at(0, s.uv[0], s.uvPix)
	tx, ty := slopes(top[0], top[1])
	bent := s.bend(slopes(nac[0], nac[1])).Add(boxBend(tx, ty, axis).Mul(p.layerNormal))

	color := mgl32.Vec3{p.color[0], p.color[1], p.color[2]}
	edge, hollow := sat(nac[3]*2-1), sat((1-nac[3])*2-1)
	x, y, z := 1-p.wear[0]*p.roughParts[0]*d[0], 1-p.wear[0]*p.roughParts[1]*d[1], 1-p.wear[0]*p.roughParts[3]*d[3]
	color = color.Mul(x * y * x * z * (p.wear[1]*hollow + 1) * (p.wear[2]*edge + 1))
	lift := 2 * p.layerValue * (top[2] - 0.5)
	color = clampv(color.Add(mgl32.Vec3{lift, lift, lift}))
	rough := p.rough + 2*p.layerRough*(top[3]-0.5)
	for k := range 4 {
		rough += d[k] * p.roughParts[k]
	}
	rough = sat(rough)
	metal := p.metal
	if b.signs != nil {
		uv := s.uv[b.signUV]
		if b.onlySigns {
			uv = s.uv[0]
		}
		if uv[0] >= 0 && uv[1] >= 0 && uv[0] <= 1 && uv[1] <= 1 {
			t := b.signs.at(0, uv, s.uvPix)
			a := sat(t[3] - b.signWear*max(rough*2-1, 0))
			sign := mgl32.Vec3{t[0] * b.signTint[0], t[1] * b.signTint[1], t[2] * b.signTint[2]}
			color = mixv(color, sign, a)
			metal = mix(metal, b.signMetal, b.signMetalBlend*a)
			bent = bent.Mul(1 - a)
			rough = mix(rough, b.signRough, a*b.signRoughBlend)
		}
	}
	worn := sat(powf(rough, b.wearPower)*b.wearMultiply+b.wearShift) * p.color[3]
	color = clampv(mixv(color, b.wearColor, worn))
	rough = sat(mix(rough, b.wearRough, worn*b.wearRoughBlend))*0.955 + 0.045
	return look{color, normal(s.normal.Add(bent)), rough, sat(worn*b.wearMetal + metal), sat(nac[2])}
}

// kit is the pieces platforms and walls are built from: three colours by the height of a
// surface picture, laid on from the sides together with a pattern. The rules are those of
// surfaceKit in surface.frag (FORK.md 168).
type kit struct {
	pattern, surfaces                                              picture
	color, second, third                                           mgl32.Vec3
	patternTiling, surfaceTiling, tint, rough, roughPat, roughSurf float32
	layer                                                          int
}

func newKit(s *source) (surface, error) {
	k := &kit{color: s.vec("base_color"), second: s.vec("secondary_color"), third: s.vec("tertiary_color")}
	k.patternTiling, k.surfaceTiling, k.tint = s.num("pattern_tiling"), s.num("surface_tiling"), s.num("pattern_value_tint")
	k.rough, k.roughPat, k.roughSurf = s.num("base_roughness"), s.num("roughness_pattern"), s.num("roughness_surface")
	k.layer = int(math.RoundToEven(float64(s.num("material_surface"))))
	return k, s.load(map[string]*picture{"pattern_data": &k.pattern, "surface_data_array": &k.surfaces})
}

func (k *kit) at(s *spot) look {
	axis := facing(s.normal)
	at := boxUV(mgl32.Vec3{s.pos[0], -s.pos[1], -s.pos[2]}, axis)
	p := k.pattern.at(0, scale(at, k.patternTiling), s.pixel*k.patternTiling)
	t := k.surfaces.at(k.layer, scale(at, k.surfaceTiling), s.pixel*k.surfaceTiling)
	height, grain := t[2]*2-1, p[3]*2-1
	color := mixv(mixv(k.color, k.second, sat(height)), k.third, sat(-height))
	lift := 0.25 * grain * k.tint
	color = clampv(color.Add(mgl32.Vec3{lift, lift, lift}))
	x, y := (p[0]+t[0]-1)*2, (p[1]+t[1]-1)*2
	var bent mgl32.Vec3
	switch axis {
	case 0:
		bent = mgl32.Vec3{0, -x, y}
	case 1:
		bent = mgl32.Vec3{x, 0, y}
	default:
		bent = mgl32.Vec3{x, y, 0}
	}
	return look{color, normal(s.normal.Mul(2).Add(bent)), sat(k.rough + grain*k.roughPat + (t[3]*2-1)*k.roughSurf), 0, p[2] * p[2]}
}
