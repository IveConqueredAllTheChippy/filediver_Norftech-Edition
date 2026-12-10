// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

// Package lebuf is a bounds-checked little-endian reader over a byte slice,
// for parsers that read fields at offsets of untrusted data.
package lebuf

import (
	"encoding/binary"
	"errors"
	"math"
)

// ErrShort is returned for a read past the end of the data.
var ErrShort = errors.New("file ends early")

// Buf reads fields at byte offsets; every read checks its bounds.
type Buf []byte

// Ok tells whether n bytes at off are inside b.
func (b Buf) Ok(off, n int) bool { return off >= 0 && n >= 0 && off+n <= len(b) && off+n >= off }

func (b Buf) U32(off int) (uint32, error) {
	if !b.Ok(off, 4) {
		return 0, ErrShort
	}
	return binary.LittleEndian.Uint32(b[off:]), nil
}

// U32BE reads a big-endian uint32.
func (b Buf) U32BE(off int) (uint32, error) {
	if !b.Ok(off, 4) {
		return 0, ErrShort
	}
	return binary.BigEndian.Uint32(b[off:]), nil
}

func (b Buf) U64(off int) (uint64, error) {
	if !b.Ok(off, 8) {
		return 0, ErrShort
	}
	return binary.LittleEndian.Uint64(b[off:]), nil
}

func (b Buf) F32(off int) (float32, error) {
	v, err := b.U32(off)
	return math.Float32frombits(v), err
}
