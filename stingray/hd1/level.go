// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package hd1

import (
	"encoding/binary"

	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/level"
	stingray_package "github.com/xypwn/filediver/stingray/package"
	senv "github.com/xypwn/filediver/stingray/shading_environment"
)

// hd1LevelHeaderSize is where a level's units begin.
const hd1LevelHeaderSize = 0x98

// convertLevel keeps the placed units (with their materials), the particle
// effects and the units' script data. The first game has no prefabs, trees or
// entities in levels. Not read: the ground's paths, the logic (flow) and the
// themes' lists of objects.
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
				r.pos = (r.pos + 3) &^ 3
				r.bytes(4 * r.count(4))
				if r.u32() == uint32(level.LevelMetadata_string) {
					r.bytes(r.count(1))
				} else {
					r.u32()
				}
			}
			if r.err == nil {
				datas = append(datas, data{i, raw[o:r.pos]})
			}
		}
	}
	if r.err != nil {
		return nil, r.err
	}

	var w writer
	out := level.RawLevel{Magic: hdr[0], UnitCount: numUnits, Name: name}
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
