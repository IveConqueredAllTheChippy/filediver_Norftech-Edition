// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package wwise

import (
	"encoding/binary"
	"slices"
	"testing"
)

func TestEventSources(t *testing.T) {
	le := binary.LittleEndian
	h := &Hirc{Version: 154}
	sound := func(id, source, parent uint32, parentOff int) HircEntry {
		b := make([]byte, 40)
		le.PutUint32(b[5:], source)
		le.PutUint32(b[h.sourceSize()+parentOff:], parent)
		return HircEntry{Type: BnkHircObjectSound, ID: id, Body: b}
	}
	cntr := make([]byte, 30)
	action := make([]byte, 10)
	le.PutUint16(action, ActionTypePlay)
	le.PutUint32(action[2:], 100)
	stop := make([]byte, 10)
	le.PutUint16(stop, ActionTypeStop)
	le.PutUint32(stop[2:], 100)
	h.Entries = []HircEntry{
		{Type: BnkHircObjectRanSeqCntr, ID: 100, Body: cntr},
		sound(1, 1001, 100, 8),
		sound(2, 1002, 100, 12), // with FX settings the parent is 4 bytes later
		sound(3, 1003, 999, 8),  // other parent
		{Type: BnkHircObjectAction, ID: 50, Body: action},
		{Type: BnkHircObjectAction, ID: 51, Body: stop},
		{Type: BnkHircObjectEvent, ID: 0xabc, Body: []byte{1, 50, 0, 0, 0}},
		{Type: BnkHircObjectEvent, ID: 0xdef, Body: []byte{1, 51, 0, 0, 0}},
	}
	es := h.EventSources()
	got := es[0xabc]
	slices.Sort(got)
	if !slices.Equal(got, []uint32{1001, 1002}) {
		t.Fatalf("play event: %v", got)
	}
	if s, ok := es[0xdef]; !ok || len(s) != 0 {
		t.Fatalf("stop event: %v %v", s, ok)
	}
}
