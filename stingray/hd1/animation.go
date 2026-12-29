// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package hd1

import (
	"bytes"
	"encoding/binary"
	"fmt"

	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/animation"
	"github.com/xypwn/filediver/stingray/state_machine"
)

const (
	animInitialPacked   = 1 // position 3x16 bit, rotation 32 bit
	animInitialUnpacked = 6 // position 3 floats, rotation 4 floats
)

const (
	animKeyEvent    = 2
	animKeyEnd      = 3
	animKeyPosition = 4
	animKeyRotation = 5
)

// convertAnimation changes the header (no scales, one compression mode for all
// bones) and the uncompressed keys (16-bit bone index). Compressed keys are the
// same in both games.
//
// Clips made to be added onto another pose start at scale 0 in Helldivers 2 (see
// [animation.Animation.IsAdditive]). Here only the state machines know (see clipUses).
//
// rest is the rest pose of the bones, for those that the clip leaves to the
// game's physics (see avatarRest). It may be nil.
func convertAnimation(raw []byte, additive bool, rest []boneRest) ([]byte, error) {
	r := &reader{b: raw}
	version := r.u32()
	numBones := r.u32()
	length := r.u32()
	size := r.u32()
	r.u32()
	mode := r.u16()
	if r.err != nil {
		return nil, r.err
	}
	var boneSize int
	switch mode {
	case animInitialPacked:
		boneSize = 10
	case animInitialUnpacked:
		boneSize = 28
	default:
		return nil, fmt.Errorf("unknown initial pose format %v", mode)
	}
	if uint64(numBones)*uint64(boneSize) > uint64(len(raw)) {
		return nil, errTruncated
	}
	initial := r.bytes(int(numBones) * boneSize)
	var still []bool // bones that get their rest pose
	if !additive && len(rest) == int(numBones) {
		still = physicsBones(initial, mode, raw[r.pos:], rest)
	}

	var keys writer
	type beat struct{ time, name uint32 }
	var beats []beat
	for done := false; !done; {
		kind := r.u16()
		if r.err != nil {
			return nil, r.err
		}
		switch kind >> 14 {
		case 2, 3: // position, rotation
			n := 2 + 6
			if kind>>14 == 3 {
				n = 2 + 4
			}
			key := r.bytes(n)
			if kind&0xf == 0 && len(key) > 0 && binary.LittleEndian.Uint16(key) == 0 {
				continue // repeats the initial pose, and two keys at one time make the preview divide by 0
			}
			if bone := int(kind&0x3ff0) >> 4; bone < len(still) && still[bone] {
				continue
			}
			keys.u16(kind)
			keys.b = append(keys.b, key...)
			continue
		case 1:
			return nil, fmt.Errorf("unknown key %#x", kind)
		}
		switch kind {
		case animKeyEvent:
			name, time := r.u32(), r.u32()
			beats = append(beats, beat{time, name})
			keys.u16(kind)
			keys.u32(name, time)
		case animKeyEnd:
			keys.u16(kind)
			done = true
		case animKeyPosition, animKeyRotation:
			bone := r.u16()
			n := 4 + 12
			if kind == animKeyRotation {
				n = 4 + 16
			}
			key := r.bytes(n)
			if len(key) > 0 && binary.LittleEndian.Uint32(key) == 0 || int(bone) < len(still) && still[bone] {
				continue
			}
			keys.u16(kind)
			keys.u32(uint32(bone))
			keys.b = append(keys.b, key...)
		default:
			return nil, fmt.Errorf("unknown key %#x", kind)
		}
	}
	if r.err != nil {
		return nil, r.err
	}

	var w writer
	w.u32(version, numBones, length, size, 0, uint32(len(beats)))
	for _, b := range beats {
		w.u32(b.time, b.name)
	}
	w.u16(0)
	// Three bits per bone: whether its position, rotation and scale are packed.
	flags := make([]byte, (3*int(numBones)+15)/16*2)
	if mode == animInitialPacked {
		for i := range 3 * int(numBones) {
			if bone := i / 3; i%3 == 2 || still != nil && still[bone] {
				continue // scales are written as floats: 1 has no exact packed form
			}
			flags[i/8] |= 1 << (i % 8)
		}
	}
	w.b = append(w.b, flags...)
	for i := range int(numBones) {
		if still != nil && still[i] {
			w.put(rest[i])
		} else {
			w.b = append(w.b, initial[i*boneSize:(i+1)*boneSize]...)
		}
		scale := float32(1)
		if additive {
			scale = 0
		}
		for range 3 {
			w.f32(scale)
		}
	}
	w.b = append(w.b, keys.b...)
	w.u32(w.len() + 4)
	return w.b, nil
}

// clipUse is what the state machines tell about a clip.
type clipUse struct {
	additive bool // added onto other clips
	avatar   bool // played by the Helldivers
	unit     stingray.Hash
	events   []stingray.ThinHash // that start it in that unit
}

// clipUses returns how the game's state machines use their clips.
func clipUses(d *stingray.DataDir) map[stingray.Hash]clipUse {
	if d == nil {
		return nil
	}
	return d.HD1Once("clips", func() any {
		clips := make(map[stingray.Hash]clipUse)
		for id := range d.Files {
			if id.Type != typeStateMachine {
				continue
			}
			b, err := d.Read(id, stingray.DataMain)
			if err != nil {
				continue // reported when the file itself is opened
			}
			sm, err := state_machine.LoadStateMachine(bytes.NewReader(b))
			if err != nil {
				continue
			}
			for _, layer := range sm.Layers {
				events := StateEvents(layer)
				for i, state := range layer.States {
					for _, clip := range state.AnimationHashes {
						use := clips[clip]
						use.additive = use.additive || state.Additive
						use.avatar = use.avatar || id.Name == Avatar
						// The files come in random order, the name must not depend on it.
						if use.unit.Value == 0 || use.unit != Avatar && (id.Name == Avatar || id.Name.Value < use.unit.Value) {
							use.unit, use.events = id.Name, nil
						}
						if use.unit == id.Name && len(use.events) == 0 {
							use.events = events[i]
						}
						clips[clip] = use
					}
				}
			}
		}
		return clips
	}).(map[stingray.Hash]clipUse)
}

// convertBones adds the list of detail level distances, which Helldivers 1 does not have.
func convertBones(raw []byte) ([]byte, error) {
	r := &reader{b: raw}
	numBones, numLODs := r.u32(), r.u32()
	if r.err == nil && 4*(uint64(numBones)+uint64(numLODs)) > uint64(len(raw)-r.pos) {
		return nil, errTruncated
	}
	var w writer
	w.u32(numBones, numLODs)
	w.reserve(int(numLODs))
	w.b = append(w.b, raw[r.pos:]...)
	return w.b, r.err
}

type smState struct {
	name                 uint64
	typ                  uint32
	anims                []uint64
	weights              []uint32
	unk01                uint32
	loop, additive       uint8
	links                [][5]uint32 // event, state, blend time, type, beat
	markers              [][3]uint32 // time, name, kind
	endEvent, endTime    uint32
	blendTokens          []uint32
	tokenOffsets         []uint32
	unk04, unk05         uint32
	mask                 uint32
	values               []uint32
	blendVariable, group uint32
	unk07                uint32
}

type smLayer struct {
	states       []smState
	defaultState uint32
}

func parseState(r *reader) smState {
	var s smState
	s.name = r.u64()
	s.typ = r.u32()
	for range r.count(8) {
		s.anims = append(s.anims, r.u64())
	}
	s.weights = r.u32s()
	s.unk01 = r.u32()
	s.loop, s.additive = r.u8(), r.u8()
	r.bytes(3)
	for range r.count(20) {
		s.links = append(s.links, [5]uint32{r.u32(), r.u32(), r.u32(), r.u32(), r.u32()})
	}
	for range r.count(12) {
		s.markers = append(s.markers, [3]uint32{r.u32(), r.u32(), r.u32()})
	}
	s.endEvent, s.endTime = r.u32(), r.u32()
	s.blendTokens = r.u32s()
	s.tokenOffsets = r.u32s()
	s.unk04, s.unk05, s.mask = r.u32(), r.u32(), r.u32()
	s.values = r.u32s()
	s.blendVariable, s.group, s.unk07 = r.u32(), r.u32(), r.u32()
	return s
}

// convertStateMachine rewrites the packed lists as Helldivers 2's lists with offsets.
func convertStateMachine(raw []byte) ([]byte, error) {
	r := &reader{b: raw}
	var layers []smLayer
	for range r.count(8) {
		var l smLayer
		for range r.count(64) {
			l.states = append(l.states, parseState(r))
			if r.err != nil {
				return nil, fmt.Errorf("layer %v, state %v: %w", len(layers), len(l.states)-1, r.err)
			}
		}
		l.defaultState = r.u32()
		layers = append(layers, l)
	}
	events := r.u32s()
	varNames, varValues := r.u32s(), r.u32s()
	if r.err != nil {
		return nil, r.err
	}
	if len(varNames) != len(varValues) {
		return nil, fmt.Errorf("%v variables with %v values", len(varNames), len(varValues))
	}
	masks := parseBlendMasks(r)

	var w writer
	hdr := w.reserve(0x50 / 4)
	// list writes the count and offset (from base) of the list that starts at the end of w.
	list := func(field uint32, count int, base uint32) {
		w.set(field, uint32(count))
		if count > 0 {
			w.set(field+4, w.len()-base)
		}
	}

	groups := w.len()
	list(hdr+4, len(layers), 0)
	w.u32(uint32(len(layers)))
	layerOffsets := w.reserve(len(layers))
	for i, l := range layers {
		w.align(8)
		layer := w.len()
		w.set(layerOffsets+4*uint32(i), layer-groups)
		w.u32(0, l.defaultState, uint32(len(l.states)))
		stateOffsets := w.reserve(len(l.states))
		for j := range l.states {
			w.align(8)
			w.set(stateOffsets+4*uint32(j), w.len()-layer)
			l.states[j].write(&w)
		}
	}

	w.align(8)
	list(hdr+12, len(events), 0)
	w.u32(events...)
	w.align(8)
	list(hdr+20, len(varNames), 0)
	w.u32(varNames...)
	w.u32(varValues...)
	if len(masks) > 0 {
		w.align(8)
		base := w.len()
		list(hdr+28, len(masks), 0)
		w.u32(uint32(len(masks)))
		offsets := w.reserve(len(masks))
		for i, m := range masks {
			w.set(offsets+4*uint32(i), w.len()-base)
			w.u32(uint32(len(m)))
			w.u32(m...)
		}
	}
	return w.b, nil
}

// parseBlendMasks reads the per bone blend weights, which follow the variables:
// the number of masks and bones, then a float per mask and bone. Returns nil if
// the data doesn't look like that, as playing the animations works without.
func parseBlendMasks(r *reader) [][]uint32 {
	numMasks, numBones := r.u32(), r.u32()
	if r.err != nil || uint64(numMasks)*uint64(numBones)*4 > uint64(len(r.b)-r.pos) {
		return nil
	}
	masks := make([][]uint32, numMasks)
	for i := range masks {
		for range numBones {
			masks[i] = append(masks[i], r.u32())
		}
	}
	return masks
}

func (s *smState) write(w *writer) {
	start := w.len()
	w.u64(s.name)
	w.u32(s.typ)
	lists := map[string]uint32{}
	field := func(name string) { lists[name] = w.reserve(2) }
	begin := func(name string, count int) {
		if count == 0 {
			return
		}
		w.align(8)
		w.set(lists[name], uint32(count))
		w.set(lists[name]+4, w.len()-start)
	}
	field("anims")
	field("weights")
	w.u32(s.unk01, uint32(s.loop), uint32(s.additive))
	field("events")
	field("links")
	field("vectors")
	field("weight ids")
	w.u32(s.endEvent, s.endTime)
	field("blend tokens")
	field("token offsets")
	parts := animation.WriteParts(s.unk05)
	if parts == 0 { // always: states write whatever a clip has, and no clip has scales
		parts = animation.WritePosition | animation.WriteRotation
	}
	w.u32(s.unk04, 0, uint32(parts), s.mask)
	field("values")
	w.u32(s.blendVariable, s.group, s.unk07, 0)
	field("ints")
	field("int float pairs")

	begin("anims", len(s.anims))
	for _, a := range s.anims {
		w.u64(a)
	}
	begin("weights", len(s.weights))
	w.u32(s.weights...)
	begin("events", len(s.links))
	for i, l := range s.links {
		index := uint32(i)
		if int32(l[1]) < 0 {
			index = l[1] // the event does nothing in this state
		}
		w.u32(l[0], index)
	}
	begin("links", len(s.links))
	for _, l := range s.links {
		w.u32(l[1:]...)
	}
	begin("weight ids", len(s.markers))
	for _, m := range s.markers {
		w.u32(m[:]...)
	}
	begin("blend tokens", len(s.blendTokens))
	w.u32(s.blendTokens...)
	begin("token offsets", len(s.tokenOffsets))
	w.u32(s.tokenOffsets...)
	begin("values", len(s.values))
	w.u32(s.values...)
}
