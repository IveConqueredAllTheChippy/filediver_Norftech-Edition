// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package state_machine

// The parts of a state machine that LoadStateMachine skipped or could not name (FORK.md
// 171): conditional transitions, triggers, which clip weight and speed expression belong
// where, what a state writes to the pose, constraint targets, springy bones, and the counts
// of constraint, IK and ragdoll setups. Layout: docs/notes/stingray-animation.md.

import (
	"encoding/binary"
	"fmt"
	"math"
	"slices"

	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/animation"
)

// PickMode says how a state with several clips picks the next one.
type PickMode uint32

const (
	PickKeep     PickMode = 0 // keeps its clip while it loops
	PickNew      PickMode = 1 // picks again each time
	PickNoRepeat PickMode = 2 // picks again, never the same twice in a row
)

func (p PickMode) String() string {
	switch p {
	case PickKeep:
		return "keeps its clip while looping"
	case PickNoRepeat:
		return "never the same twice in a row"
	}
	return "picks again each time"
}

// MarkerKind says what a trigger does.
type MarkerKind uint32

const (
	MarkerGame  MarkerKind = 0 // sent to the game at its time
	MarkerEvent MarkerKind = 1 // fed to the state machine as an event at its time
	MarkerLeave MarkerKind = 2 // sent when the state is left
	MarkerEnter MarkerKind = 3 // sent when the state is entered
)

func (k MarkerKind) String() string {
	switch k {
	case MarkerGame:
		return "sent to the game"
	case MarkerEvent:
		return "fed back as an event"
	case MarkerLeave:
		return "sent on leaving"
	case MarkerEnter:
		return "sent on entering"
	}
	return fmt.Sprintf("kind %d", uint32(k))
}

func (k MarkerKind) MarshalText() ([]byte, error) { return []byte(k.String()), nil }

// Marker is a named trigger of a state.
type Marker struct {
	Time         float32           `json:"time"`
	Name         stingray.ThinHash `json:"-"`
	ResolvedName string            `json:"name"`
	Kind         MarkerKind        `json:"kind"`
}

// LinkRange is one branch of a conditional transition: Link is taken when the expression's
// value lies between Min and Max. OpenMin and OpenMax drop that end of the range.
type LinkRange struct {
	Link    Link    `json:"link"`
	Min     float32 `json:"min"`
	Max     float32 `json:"max"`
	OpenMin bool    `json:"open_min,omitempty"`
	OpenMax bool    `json:"open_max,omitempty"`
}

// Contains says whether the branch is taken for value v.
func (r LinkRange) Contains(v float32) bool {
	return (r.OpenMin || v >= r.Min) && (r.OpenMax || v <= r.Max)
}

// ConditionalLink is a transition that picks its target by the value of an expression: the
// first range that holds the value wins.
type ConditionalLink struct {
	Value  CustomBlendFunction `json:"value"`
	Ranges []LinkRange         `json:"ranges"`
}

// Pick returns the link for value v.
func (c ConditionalLink) Pick(v float32) (Link, bool) {
	for _, r := range c.Ranges {
		if r.Contains(v) {
			return r.Link, true
		}
	}
	return Link{}, false
}

// Target is a named point that constraints aim at, with its default position.
type Target struct {
	Name         stingray.ThinHash `json:"-"`
	ResolvedName string            `json:"name"`
	Position     [3]float32        `json:"position"`
}

// SpringBone is a bone that swings by itself. The meaning of Values is only partly known.
type SpringBone struct {
	Bone   uint32     `json:"bone"`
	Values [9]float32 `json:"values"`
	Raw    [2]uint64  `json:"raw"`
}

type fileReader struct {
	b   []byte
	err error
}

func (f *fileReader) at(off uint32, n int) []byte {
	if f.err != nil {
		return make([]byte, n)
	}
	if n < 0 || uint64(off)+uint64(n) > uint64(len(f.b)) {
		f.err = fmt.Errorf("read of %d bytes at %#x is past the end (%#x)", n, off, len(f.b))
		return nil
	}
	return f.b[off:][:n]
}

func (f *fileReader) u32(off uint32) uint32 {
	b := f.at(off, 4)
	if f.err != nil {
		return 0
	}
	return binary.LittleEndian.Uint32(b)
}

func (f *fileReader) f32(off uint32) float32 { return math.Float32frombits(f.u32(off)) }

func (f *fileReader) u32s(off, n uint32) []uint32 {
	if f.err == nil && uint64(n)*4 > uint64(len(f.b)) {
		f.err = fmt.Errorf("list of %d entries at %#x is too long", n, off)
	}
	if f.err != nil || n == 0 {
		return nil
	}
	b := f.at(off, int(n)*4)
	if f.err != nil {
		return nil
	}
	out := make([]uint32, n)
	for i := range out {
		out[i] = binary.LittleEndian.Uint32(b[i*4:])
	}
	return out
}

// expression returns the postfix expression that starts at token idx of a state's tokens.
func expression(tokens []uint32, idx uint32, kind DriverType) (CustomBlendFunction, bool) {
	if uint64(idx) >= uint64(len(tokens)) {
		return CustomBlendFunction{}, false
	}
	t := tokens[idx:]
	end := slices.Index(t, uint32(Token_Stop))
	if end <= 0 {
		return CustomBlendFunction{}, false
	}
	return CustomBlendFunction{DriverType: kind, Postfix: t[:end]}, true
}

const conditionalBit = 0x80000000

func rawToLink(raw rawLink) Link {
	return Link{Index: raw.Index, BlendTime: raw.BlendTime, Type: raw.Type, Beat: raw.Beat}
}

// loadStateExtra fills in the parts of state s, stored at offset base, that need more than
// the plain lists.
func loadStateExtra(f *fileReader, base uint32, raw *rawState, events []rawAnimationEvent, links []rawLink, tokens []uint32, s *State) error {
	s.PickMode = PickMode(raw.Unk01)
	s.RootParts = animation.WriteParts(raw.Unk04[1])
	s.BoneParts = animation.WriteParts(raw.Unk05)

	for i := range raw.WeightIdIndexCount {
		o := base + raw.WeightIDIndexOffset + i*12
		s.Markers = append(s.Markers, Marker{
			Time: f.f32(o),
			Name: stingray.ThinHash{Value: f.u32(o + 4)},
			Kind: MarkerKind(f.u32(o + 8)),
		})
		if f.err != nil {
			return fmt.Errorf("triggers: %w", f.err)
		}
	}

	if raw.VectorCount > 0 && raw.VectorListOffset != 0 {
		list := base + raw.VectorListOffset
		offs := f.u32s(list+4, f.u32(list))
		for _, off := range offs {
			o := list + off
			var c ConditionalLink
			c.Value, _ = expression(tokens, f.u32(o), DriverType_Influence)
			n := f.u32(o + 4)
			for i := range n {
				e := o + 8 + i*16
				flags := f.u32(e + 12)
				if f.err != nil {
					break
				}
				r := LinkRange{
					Min: f.f32(e + 4), Max: f.f32(e + 8),
					OpenMin: flags&0xff != 0, OpenMax: flags>>8&0xff != 0,
					Link: Link{Index: 0xFFFFFFFF},
				}
				if l := f.u32(e); uint64(l) < uint64(len(links)) {
					r.Link = rawToLink(links[l])
				}
				c.Ranges = append(c.Ranges, r)
			}
			if f.err != nil {
				return fmt.Errorf("conditional transitions: %w", f.err)
			}
			s.ConditionalLinks = append(s.ConditionalLinks, c)
		}
	}
	for _, ev := range events {
		if ev.Index >= 0 {
			continue
		}
		// 0xFFFFFFFF stops the event without a transition
		if i := uint32(ev.Index) &^ conditionalBit; uint64(i) < uint64(len(s.ConditionalLinks)) {
			if s.ConditionalTransitions == nil {
				s.ConditionalTransitions = map[stingray.ThinHash]int{}
			}
			s.ConditionalTransitions[ev.EventName] = int(i)
		}
	}

	for _, idx := range f.u32s(base+raw.UnknownIntsOffset, raw.UnknownIntsCount) {
		fn, _ := expression(tokens, idx, DriverType_Influence)
		s.WeightFunctions = append(s.WeightFunctions, fn)
	}
	if fn, ok := expression(tokens, raw.Unk04[0], DriverType_PlaybackSpeed); ok {
		s.SpeedFunction = &fn
	}
	if f.err != nil {
		return fmt.Errorf("weight expressions: %w", f.err)
	}
	return nil
}

// loadExtra reads the header fields past LoadStateMachine's: targets, springy bones and the
// setup lists.
func loadExtra(b []byte, sm *StateMachine) error {
	f := &fileReader{b: b}
	h := f.u32s(0, 0x50/4)
	if f.err != nil {
		return f.err
	}
	if n, off := h[9], h[10]; n > 0 && off != 0 {
		names := f.u32s(off+4, n)
		for i, name := range names {
			o := off + 4 + n*4 + uint32(i)*12
			sm.Targets = append(sm.Targets, Target{
				Name:     stingray.ThinHash{Value: name},
				Position: [3]float32{f.f32(o), f.f32(o + 4), f.f32(o + 8)},
			})
		}
	}
	for i, dst := range []*int{&sm.ConstraintCount, &sm.IKSetupCount, &sm.RagdollSetupCount} {
		if size, off := h[11+2*i], h[12+2*i]; size > 0 && off != 0 {
			*dst = int(f.u32(off))
		}
	}
	if n, off := h[17], h[18]; n > 0 && off != 0 {
		for i := range n {
			o := off + i*0x38
			sb := SpringBone{Bone: f.u32(o)}
			for j := range sb.Values {
				sb.Values[j] = f.f32(o + 4 + uint32(j)*4)
			}
			raw := f.at(o+0x28, 16)
			if f.err != nil {
				break
			}
			sb.Raw = [2]uint64{binary.LittleEndian.Uint64(raw), binary.LittleEndian.Uint64(raw[8:])}
			sm.SpringBones = append(sm.SpringBones, sb)
		}
	}
	return f.err
}

// ClipParts returns, per clip, what the states that play it write to the pose together.
func (sm *StateMachine) ClipParts() map[stingray.Hash]animation.WriteParts {
	parts := map[stingray.Hash]animation.WriteParts{}
	for _, l := range sm.Layers {
		for _, s := range l.States {
			for _, a := range s.AnimationHashes {
				parts[a] |= s.BoneParts
			}
		}
	}
	return parts
}
