// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package soundinfo

import (
	"math"
	"testing"

	"github.com/xypwn/filediver/extractor/inspect"
)

func TestDescribe(t *testing.T) {
	row := func(radius, lo, hi float32, loop, flat uint32) *inspect.WwiseMetaRow {
		return &inspect.WwiseMetaRow{MaxRadius: radius, DurationMin: lo, DurationMax: hi, Flags: [3]uint32{loop, flat, 0}}
	}
	for _, c := range []struct {
		info *inspect.WwiseMetaRow
		want string
	}{
		{nil, ""},
		{row(45, 1.5, 1.5, 0, 0), "heard up to 45 m away, 1.5 s"},
		{row(45, 3, 1, 0, 0), "heard up to 45 m away, 1.0 to 3.0 s"},
		{row(64, 0.41, 0.44, 0, 0), "heard up to 64 m away, 0.4 s"},
		{row(120, 0, 0, 1, 0), "heard up to 120 m away, loops"},
		{row(math.MaxFloat32, 2, 2, 0, 1), "2D (not placed in the world), 2.0 s"},
		{row(80, 2, 4, 2, 0), "heard up to 80 m away, 2.0 to 4.0 s, partly loops"},
		{row(math.MaxFloat32, 0, 0, 0, 0), ""},
	} {
		if got := (Event{Info: c.info}).Describe(); got != c.want {
			t.Errorf("%+v: got %q, want %q", c.info, got, c.want)
		}
	}
	if got := (Event{ID: 0xab}).Label(); got != "event 000000ab" {
		t.Error(got)
	}
}
