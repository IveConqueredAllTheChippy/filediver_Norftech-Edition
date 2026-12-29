// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package hd1

import (
	"bytes"
	"encoding/binary"
	"encoding/gob"
	"fmt"
	"strings"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/level"
	stingray_package "github.com/xypwn/filediver/stingray/package"
	senv "github.com/xypwn/filediver/stingray/shading_environment"
)

// hd1LevelHeaderSize is where a level's units begin.
const hd1LevelHeaderSize = 0x98

// convertLevel keeps the placed units (with their materials), scattered plants (as
// units), the particle effects and the units' script data. What Helldivers 2 has no
// place for goes into a level.Extra: object sets, trigger boxes, areas, routes, sounds
// and settings. The first game has no prefabs, trees or entities in levels. Not read:
// the logic (flow) and the navigation mesh.
func convertLevel(d *stingray.DataDir, name stingray.Hash, raw []byte) ([]byte, error) {
	r := &reader{b: raw}
	var hdr [hd1LevelHeaderSize / 4]uint32
	for i := range hdr {
		hdr[i] = r.u32()
	}
	var (
		numUnits, numData, dataOffset = hdr[1], hdr[2], hdr[3]
		numParticles, particleOffset  = hdr[15], hdr[16]
	)
	// list moves r to a list of n items of the given size.
	list := func(offset, n uint32, size int) int {
		if r.err == nil && (uint64(offset) > uint64(len(raw)) || uint64(n)*uint64(size) > uint64(len(raw))-uint64(offset)) {
			r.err = errTruncated
		}
		if r.err != nil {
			return 0
		}
		r.pos = int(offset)
		return int(n)
	}
	transform := func() (t stingray.Transform) {
		for i := range t.PositionVec {
			t.PositionVec[i] = r.f32()
		}
		for i := range t.RotationVec {
			t.RotationVec[i] = r.f32()
		}
		for i := range t.ScaleVec {
			t.ScaleVec[i] = r.f32()
		}
		return t
	}

	units := make([]level.Unit, list(hd1LevelHeaderSize, numUnits, 72))
	overrides := make(map[int][]level.Material)
	for i := range units {
		u := &units[i]
		u.UUID.Value = r.u64()
		u.Hash.Value = r.u64()
		file := stingray.Hash{Value: r.u64()} // material file that replaces the unit's own
		u.Name = u.UUID
		u.Transform = transform()
		r.u64()
		if d != nil && file.Value != 0 {
			for _, slot := range d.HD1MaterialSlots[file] {
				overrides[i] = append(overrides[i], level.Material{Slot: slot, Path: d.HD1SubMaterial(file, slot)})
			}
		}
	}

	particles := make([]level.Particle, list(particleOffset, numParticles, 56))
	for i := range particles {
		p := &particles[i]
		p.Hash.Value = r.u64()
		p.Transform = transform()
		p.UnkInts = [2]uint32{r.u32(), r.u32()}
	}

	// Each unit's script data is laid out as in Helldivers 2.
	extra := level.Extra{}
	metadata := func() (entry level.MetadataEntry) {
		r.pos = (r.pos + 3) &^ 3
		for range r.count(4) {
			entry.VariableNames = append(entry.VariableNames, r.thin())
		}
		entry.Type = level.LevelMetadataType(r.u32())
		switch entry.Type {
		case level.LevelMetadata_string:
			entry.ValueString = strings.TrimRight(string(r.bytes(r.count(1))), "\x00")
		case level.LevelMetadata_float32:
			entry.ValueFloat = r.f32()
		default:
			entry.ValueUint = r.u32()
		}
		return entry
	}
	type data struct {
		index int
		bytes []byte
	}
	var datas []data
	if numData != 0 {
		offsets := make([]uint32, list(dataOffset, numUnits, 4))
		for i := range offsets {
			offsets[i] = r.u32()
		}
		for i, o := range offsets {
			if o == 0 || r.err != nil {
				continue
			}
			list(o, 1, 4)
			for range r.count(16) {
				metadata()
			}
			if r.err == nil {
				datas = append(datas, data{i, raw[o:r.pos]})
			}
		}
	}
	if hdr[14] != 0 {
		list(hdr[14], 1, 4)
		for range r.count(16) {
			extra.Settings = append(extra.Settings, metadata())
		}
	}

	matrix := func() (m mgl32.Mat4) {
		for i := range m {
			m[i] = r.f32()
		}
		return m
	}
	vec3 := func() mgl32.Vec3 { return mgl32.Vec3{r.f32(), r.f32(), r.f32()} }
	for i := range uint32(list(hdr[10], hdr[9], 88)) {
		r.pos = int(hdr[10] + 88*i)
		box := level.Box{Matrix: matrix(), HalfExtents: vec3()}
		r.u32()
		r.u32() // "static"
		box.Name = r.thin()
		extra.Boxes = append(extra.Boxes, box)
	}
	for range list(hdr[18], hdr[17], 8) {
		route := level.Route{Name: r.thin()}
		for range r.count(12) {
			route.Points = append(route.Points, vec3())
		}
		extra.Routes = append(extra.Routes, route)
	}
	for range list(hdr[20], hdr[19], 172) {
		start := r.pos
		area := level.Area{Matrix: matrix()}
		vec3() // lowest corner
		area.Height = vec3()[2]
		matrix() // the matrix' inverse
		r.u64()
		numTriangles, trianglesOffset, numPoints := r.u32(), r.u32(), r.count(8)
		for range numPoints {
			area.Points = append(area.Points, mgl32.Vec2{r.f32(), r.f32()})
		}
		if r.err == nil {
			r.pos = start + int(trianglesOffset)
			r.bytes(16 * int(min(numTriangles, uint32(len(raw))/16+1)))
		}
		extra.Areas = append(extra.Areas, area)
	}
	if offset := hdr[32]; offset != 0 {
		list(offset, 1, 4)
		for range r.count(108) {
			sound := level.Sound{Event: r.thin(), Matrix: matrix()}
			isBox, size := r.u32() != 0, vec3()
			if isBox {
				sound.HalfExtents = &size
			} else {
				sound.Radius = size[0]
			}
			sound.Range = r.f32()
			r.bytes(20)
			extra.Sounds = append(extra.Sounds, sound)
		}
	}
	if offset := hdr[31]; offset != 0 { // plants and small things scattered over the ground
		type kind struct {
			unit            stingray.Hash
			count, instance uint32
		}
		list(offset, 1, 4)
		kinds := make([]kind, r.count(48))
		for i := range kinds {
			kinds[i].unit.Value = r.u64()
			r.bytes(32)
			kinds[i].count, kinds[i].instance = r.u32(), r.u32()
		}
		for i, k := range kinds {
			for j := range list(offset+k.instance, k.count, 32) {
				u := level.Unit{UUID: stingray.Sum(fmt.Sprintf("%v scattered %v %v", name, i, j)), Hash: k.unit}
				u.Name = u.UUID
				u.PositionVec = vec3()
				r.u32() // the unit whose ground it stands on
				u.RotationVec = mgl32.Vec4{r.f32(), r.f32(), r.f32(), r.f32()}
				u.ScaleVec = mgl32.Vec3{1, 1, 1}
				if r.err == nil {
					units = append(units, u)
				}
			}
		}
	}
	setOffsets := make([]uint32, list(hdr[24], hdr[23], 4))
	for i := range setOffsets {
		setOffsets[i] = r.u32()
	}
	setIndex := make(map[stingray.ThinHash]int)
	for i, o := range setOffsets {
		if list(o, 1, 1); r.err != nil {
			break
		}
		text, _, _ := bytes.Cut(raw[o:], []byte{0})
		extra.ObjectSets = append(extra.ObjectSets, level.ObjectSet{Name: string(text)})
		setIndex[stingray.Sum(string(text)).Thin()] = i
	}
	// members calls add for each object set that each of n things is in.
	members := func(offset, n uint32, add func(set *level.ObjectSet, thing int)) {
		if len(setIndex) == 0 || offset == 0 {
			return
		}
		for i := range uint32(list(offset, n, 8)) {
			r.pos = int(offset + 8*i)
			num, o := r.u32(), r.u32()
			for range list(o, num, 4) {
				if set, ok := setIndex[r.thin()]; ok {
					add(&extra.ObjectSets[set], int(i))
				}
			}
		}
	}
	members(hdr[25], numUnits, func(set *level.ObjectSet, i int) { set.Units = append(set.Units, i) })
	members(hdr[26], numParticles, func(set *level.ObjectSet, i int) { set.Particles = append(set.Particles, i) })
	if r.err != nil {
		return nil, r.err
	}

	numUnits = uint32(len(units)) // with the scattered ones
	var w writer
	out := level.RawLevel{Magic: level.ExtraMagic, UnitCount: numUnits, Name: name}
	w.put(out)
	for _, u := range units {
		w.put(u)
	}
	out.MetadataOffset = w.reserve(len(units))
	out.DataCount = numUnits
	for _, data := range datas {
		w.align(4)
		w.set(out.MetadataOffset+4*uint32(data.index), w.len())
		w.b = append(w.b, data.bytes...)
	}
	if len(particles) > 0 {
		w.align(4)
		out.ParticleCount, out.ParticleOffset = numParticles, w.len()
		for _, p := range particles {
			w.put(p)
		}
	}
	if len(overrides) > 0 {
		w.align(4)
		out.MaterialOffset = w.len()
		w.u32(uint32(len(overrides)))
		for i := range units {
			if o := overrides[i]; len(o) > 0 {
				w.u32(uint32(i), uint32(len(o)))
				w.put(o)
			}
		}
	}
	var extraData bytes.Buffer
	if err := gob.NewEncoder(&extraData).Encode(extra); err != nil {
		return nil, err
	}
	out.UnkCount01 = uint64(w.len())
	w.b = append(w.b, extraData.Bytes()...)
	if _, err := binary.Encode(w.b, binary.LittleEndian, out); err != nil {
		return nil, err
	}
	return w.b, nil
}

// convertPackage drops the package's list of file variants.
func convertPackage(raw []byte) ([]byte, error) {
	r := &reader{b: raw}
	n := r.count(20)
	var w writer
	w.put(stingray_package.Header{FileCount: uint32(n)})
	for range n {
		w.u64(r.u64()) // type
		w.u64(r.u64()) // name
		r.bytes(4 * r.count(4))
	}
	return w.b, r.err
}

// convertShadingEnvironment keeps the variables and their default values.
func convertShadingEnvironment(raw []byte) ([]byte, error) {
	r := &reader{b: raw}
	magic, material := r.u32(), r.u64()
	infos := make([]senv.VariableInfo1, r.count(16))
	for i := range infos {
		infos[i] = senv.VariableInfo1{
			ContainerType: senv.VariableContainerType(r.u32()),
			Unk1:          r.u32(),
			Name:          r.thin(),
			Offset:        r.u32(),
		}
	}
	type defaults struct {
		name         stingray.ThinHash
		data, floats []byte
	}
	sets := make([]defaults, r.count(12))
	for i := range sets {
		sets[i].name = r.thin()
		sets[i].data = r.bytes(r.count(1))
		sets[i].floats = r.bytes(4 * r.count(4))
	}
	for range r.count(12) { // links between variables
		r.bytes(12)
	}
	byName := make(map[stingray.ThinHash]senv.VariableInfo2)
	for range r.count(16) {
		info := senv.VariableInfo2{
			GlobalIndex:   r.u32(),
			GroupIndex:    r.u32(),
			ContainerType: senv.VariableContainerType(r.u32()),
			Name:          r.thin(),
		}
		byName[info.Name] = info
	}
	if r.err != nil {
		return nil, r.err
	}

	var w writer
	w.u32(magic, 0)
	w.u64(material)
	const none = ^uint32(0)
	infos1 := w.reserve(4)
	setList := w.reserve(4)
	unknown := w.reserve(4)
	infos2 := w.reserve(2)
	w.set(infos1, uint32(len(infos)))
	w.set(infos1+4, w.len())
	w.put(infos)
	w.set(infos2, uint32(len(infos)))
	w.set(infos2+4, w.len())
	for _, info := range infos {
		info2, ok := byName[info.Name]
		if !ok {
			info2 = senv.VariableInfo2{GlobalIndex: none, GroupIndex: none, ContainerType: info.ContainerType, Name: info.Name}
		}
		w.put(info2)
	}
	w.set(unknown+4, w.len())
	w.set(setList, uint32(len(sets)))
	w.set(setList+4, w.len())
	entries := w.reserve(8 * len(sets))
	for i, s := range sets {
		e := entries + 32*uint32(i)
		w.set(e, s.name.Value)
		w.set(e+8, uint32(len(s.data)))
		w.set(e+12, w.len())
		w.b = append(w.b, s.data...)
		w.align(4)
		w.set(e+24, uint32(len(s.floats)/4))
		w.set(e+28, w.len())
		w.b = append(w.b, s.floats...)
	}
	return w.b, nil
}
