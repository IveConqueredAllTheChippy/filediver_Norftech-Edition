// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package hd1

import (
	"encoding/binary"
	"fmt"

	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/unit/material"
)

// MaterialVersion is the version number in Helldivers 1's material files,
// which Helldivers 2's never have.
const MaterialVersion = 10

type materialVariable struct{ Type, Count, Name, Offset uint32 }

type materialSlot struct {
	name      stingray.ThinHash
	shader    stingray.ThinHash
	channels  []uint32
	textures  []uint64
	variables []materialVariable
	data      []byte
}

// parseMaterial reads a material file. One file holds the materials
// of all the slots of a unit.
func parseMaterial(b []byte) ([]materialSlot, error) {
	r := &reader{b: b}
	if v := r.u32(); v != MaterialVersion {
		return nil, fmt.Errorf("unknown material version %v", v)
	}
	var slots []materialSlot
	for range r.count(32) {
		s := materialSlot{name: r.thin(), shader: r.thin()}
		r.u64()
		for range r.count(12) {
			s.channels = append(s.channels, r.u32())
			s.textures = append(s.textures, r.u64())
		}
		for range r.count(8) { // shader contexts
			r.u32()
			r.u32()
		}
		for range r.count(16) {
			s.variables = append(s.variables, materialVariable{r.u32(), r.u32(), r.u32(), r.u32()})
		}
		s.data = r.bytes(r.count(1))
		if r.err != nil {
			return nil, fmt.Errorf("slot %v: %w", len(slots), r.err)
		}
		slots = append(slots, s)
	}
	return slots, r.err
}

// convertMaterial returns one slot of a material file as a material of its own.
func convertMaterial(raw []byte, idx int) ([]byte, error) {
	slots, err := parseMaterial(raw)
	if err != nil {
		return nil, err
	}
	if len(slots) == 0 {
		slots = append(slots, materialSlot{}) // one file in the game is empty
	}
	if idx >= len(slots) {
		return nil, fmt.Errorf("slot %v of %v", idx, len(slots))
	}
	s := &slots[idx]

	var w writer
	hdr := material.Header{
		Version:      MaterialVersion,
		Kind:         material.KindMaterial,
		Unk01:        [4]uint8{0x18},
		BaseMaterial: shaderFile(s.shader),
		NumTextures:  uint32(len(s.channels)),
		NumSettings:  uint32(len(s.variables)),
	}
	w.put(hdr)
	w.u32(s.channels...)
	for _, t := range s.textures {
		w.u64(t)
	}
	for _, v := range s.variables {
		def := material.SettingDefinition{
			Type:   material.SettingsType(v.Type),
			Count:  v.Count,
			Usage:  stingray.ThinHash{Value: v.Name},
			Offset: v.Offset,
			Stride: 4,
		}
		if v.Type <= 3 {
			def.Stride = 4 * (v.Type + 1)
		}
		w.put(def)
	}
	w.b = append(w.b, s.data...)
	hdr.SectionMainSize = w.len() - 0x18
	hb, err := binary.Append(nil, binary.LittleEndian, hdr)
	if err != nil {
		return nil, err
	}
	copy(w.b, hb)
	return w.b, nil
}
