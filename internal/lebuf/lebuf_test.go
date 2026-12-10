// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package lebuf

import (
	"errors"
	"math"
	"testing"
)

func TestBuf(t *testing.T) {
	b := Buf{1, 0, 0, 0, 0, 0, 0x80, 0x3f}
	if v, err := b.U32(0); v != 1 || err != nil {
		t.Fatal(v, err)
	}
	if v, err := b.U32BE(0); v != 0x01000000 || err != nil {
		t.Fatal(v, err)
	}
	if v, err := b.F32(4); v != 1 || err != nil {
		t.Fatal(v, err)
	}
	if v, err := b.U64(0); v != 0x3f80000000000001 || err != nil {
		t.Fatal(v, err)
	}
	for _, off := range []int{-1, 5, math.MaxInt - 2} {
		if _, err := b.U32(off); !errors.Is(err, ErrShort) {
			t.Fatalf("U32(%d): %v", off, err)
		}
	}
	if _, err := b.U64(1); !errors.Is(err, ErrShort) {
		t.Fatal(err)
	}
}
