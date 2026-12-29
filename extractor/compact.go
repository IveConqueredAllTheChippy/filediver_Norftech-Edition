// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package extractor

import (
	"cmp"
	"slices"

	"github.com/qmuntal/gltf"
)

// compactDocument drops the parts of the buffers no mesh uses (fork, FORK.md 157). Many units
// share one geometry file, and the exporter copies all of it for each: the destroyer's units
// came out with 12 GB of other units' geometry in all. Accessors and buffer views keep their numbers;
// unused ones become empty.
func compactDocument(doc *gltf.Document) {
	used := make([]bool, len(doc.Accessors))
	mark := func(i uint32) {
		if int(i) < len(used) {
			used[i] = true
		}
	}
	for _, m := range doc.Meshes {
		for _, p := range m.Primitives {
			for _, a := range p.Attributes {
				mark(a)
			}
			if p.Indices != nil {
				mark(*p.Indices)
			}
			for _, t := range p.Targets {
				for _, a := range t {
					mark(a)
				}
			}
		}
	}
	for _, s := range doc.Skins {
		if s.InverseBindMatrices != nil {
			mark(*s.InverseBindMatrices)
		}
	}
	for _, a := range doc.Animations {
		for _, s := range a.Samplers {
			mark(s.Input)
			mark(s.Output)
		}
	}

	whole := make([]bool, len(doc.BufferViews)) // pictures and what this does not know
	for _, i := range doc.Images {
		if i.BufferView != nil && int(*i.BufferView) < len(whole) {
			whole[*i.BufferView] = true
		}
	}
	type span struct{ from, to uint32 }
	spans := make([][]span, len(doc.BufferViews))
	for i, a := range doc.Accessors {
		if a.Sparse != nil {
			return
		}
		if !used[i] || a.BufferView == nil || int(*a.BufferView) >= len(spans) || a.Count == 0 {
			continue
		}
		view := doc.BufferViews[*a.BufferView]
		size := gltf.SizeOfElement(a.ComponentType, a.Type)
		stride := max(view.ByteStride, 0)
		s := span{a.ByteOffset, a.ByteOffset + size*a.Count}
		if stride != 0 { // whole vertices
			s = span{a.ByteOffset / stride * stride, (a.ByteOffset/stride + a.Count) * stride}
		}
		s.from &^= 3
		s.to = min((s.to+3)&^3, view.ByteLength)
		if s.from >= s.to {
			return // not what the exporter writes; leave everything as it is
		}
		spans[*a.BufferView] = append(spans[*a.BufferView], s)
	}
	var before, after uint64
	for i, v := range doc.BufferViews {
		if len(spans[i]) != 0 && (v.ByteStride%4 != 0 || v.ByteOffset%4 != 0) {
			whole[i] = true
		}
		if whole[i] {
			spans[i] = []span{{0, v.ByteLength}}
		}
		slices.SortFunc(spans[i], func(a, b span) int { return cmp.Compare(a.from, b.from) })
		var joined []span
		for _, s := range spans[i] {
			if n := len(joined); n > 0 && s.from <= joined[n-1].to {
				joined[n-1].to = max(joined[n-1].to, s.to)
			} else {
				joined = append(joined, s)
			}
		}
		spans[i] = joined
		before += uint64(v.ByteLength)
		for _, s := range joined {
			after += uint64(s.to - s.from)
		}
	}
	if after == before || len(doc.Buffers) == 0 {
		return
	}
	for _, v := range doc.BufferViews {
		if int(v.Buffer) >= len(doc.Buffers) || uint64(v.ByteOffset)+uint64(v.ByteLength) > uint64(len(doc.Buffers[v.Buffer].Data)) {
			return
		}
	}

	moved := make([][]uint32, len(spans)) // where each span starts now
	order := make([]int, len(doc.BufferViews))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int {
		return cmp.Compare(doc.BufferViews[a].ByteOffset, doc.BufferViews[b].ByteOffset)
	})
	packed := make([][]byte, len(doc.Buffers))
	for i := range packed {
		packed[i] = make([]byte, 0, min(after+uint64(4*len(order))+4, uint64(len(doc.Buffers[i].Data))+4))
		packed[i] = append(packed[i], 0, 0, 0, 0) // for the empty views
	}
	for _, i := range order {
		v := doc.BufferViews[i]
		if len(spans[i]) == 0 {
			v.ByteOffset, v.ByteLength, v.ByteStride = 0, 4, 0
			continue
		}
		data := doc.Buffers[v.Buffer].Data[v.ByteOffset:][:v.ByteLength]
		out := packed[v.Buffer]
		for len(out)%4 != 0 {
			out = append(out, 0)
		}
		start := uint32(len(out))
		for _, s := range spans[i] {
			moved[i] = append(moved[i], uint32(len(out))-start)
			out = append(out, data[s.from:s.to]...)
		}
		packed[v.Buffer] = out
		v.ByteOffset, v.ByteLength = start, uint32(len(out))-start
	}
	for i, a := range doc.Accessors {
		if a.BufferView == nil {
			continue
		}
		if !used[i] {
			a.BufferView, a.ByteOffset, a.Count = nil, 0, 1
			continue
		}
		n := int(*a.BufferView)
		for k := len(spans[n]) - 1; k >= 0; k-- {
			if s := spans[n][k]; a.ByteOffset >= s.from {
				a.ByteOffset += moved[n][k] - s.from
				break
			}
		}
	}
	for i, b := range doc.Buffers {
		b.Data, b.ByteLength = packed[i], uint32(len(packed[i]))
	}
}
