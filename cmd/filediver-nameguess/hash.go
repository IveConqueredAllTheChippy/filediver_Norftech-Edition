// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package main

import "encoding/binary"

const mmM uint64 = 0xc6a4a7935bd1e995

// murmur is MurmurHash64A with seed 0, as used by the game for names and types
// (checked against stingray/hash.go in xypwn/filediver).
func murmur(b []byte) uint64 {
	m := mmM
	h := uint64(len(b)) * m
	for len(b) >= 8 {
		k := binary.LittleEndian.Uint64(b)
		b = b[8:]
		k *= m
		k ^= k >> 47
		k *= m
		h ^= k
		h *= m
	}
	if len(b) > 0 {
		var t uint64
		for i := len(b) - 1; i >= 0; i-- {
			t = t<<8 | uint64(b[i])
		}
		h ^= t
		h *= m
	}
	h ^= h >> 47
	h *= m
	h ^= h >> 47
	return h
}

// targetSet is a fixed open-addressing set of target hashes with a small bitmap in front.
type targetSet struct {
	bits  []uint64
	bmask uint64
	slots []uint64
	smask uint64
	n     int
}

func newTargetSet(hs []uint64) *targetSet {
	sz := 1024
	for sz < len(hs)*4 {
		sz <<= 1
	}
	bsz := 1 << 16
	for bsz < len(hs)*12 {
		bsz <<= 1
	}
	t := &targetSet{bits: make([]uint64, bsz/64), bmask: uint64(bsz - 1), slots: make([]uint64, sz), smask: uint64(sz - 1)}
	for _, h := range hs {
		if h == 0 || t.has(h) {
			continue
		}
		t.bits[(h&t.bmask)>>6] |= 1 << (h & 63)
		s := slotOf(h) & t.smask
		for t.slots[s] != 0 {
			s = (s + 1) & t.smask
		}
		t.slots[s] = h
		t.n++
	}
	return t
}

// slotOf spreads hashes over the slots; 32-bit hashes (thin, FNV) have no high bits.
func slotOf(h uint64) uint64 { return (h * 0x9e3779b97f4a7c15) >> 24 }

func (t *targetSet) has(h uint64) bool {
	if t.bits[(h&t.bmask)>>6]&(1<<(h&63)) == 0 {
		return false
	}
	s := slotOf(h) & t.smask
	for {
		v := t.slots[s]
		if v == h {
			return true
		}
		if v == 0 {
			return false
		}
		s = (s + 1) & t.smask
	}
}

// Hash modes: what a candidate is hashed with and compared against the targets.
const (
	modeMurmur = 0 // MurmurHash64A: file, package and other 64-bit names
	modeThin   = 1 // upper 32 bits of MurmurHash64A ("thin" hashes: bones, events, settings)
	modeFNV    = 2 // FNV-1 32-bit: Wwise event and object ids
)

// fnv1 is the 32-bit FNV-1 hash Wwise uses for event names (of the lower-case name).
func fnv1(b []byte) uint64 {
	h := uint32(2166136261)
	for _, c := range b {
		h *= 16777619
		h ^= uint32(c)
	}
	return uint64(h)
}

// hashOf hashes a candidate the way the mode compares it.
func hashOf(mode int, b []byte) uint64 { return hashFunc(mode)(b) }

func thinMurmur(b []byte) uint64 { return murmur(b) >> 32 }

// hashFunc returns the hash a mode compares candidates by, so a loop can pick it once.
func hashFunc(mode int) func([]byte) uint64 {
	switch mode {
	case modeThin:
		return thinMurmur
	case modeFNV:
		return fnv1
	}
	return murmur
}
