// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package bink

import (
	"io"
	"testing"
)

// fakeDecoder gives 4x2 frames whose red is the frame index; keyframes every 3 frames.
type fakeDecoder struct{ next, frames int }

func (f *fakeDecoder) Size() (int, int) { return 4, 2 }
func (f *fakeDecoder) Frames() int      { return f.frames }
func (f *fakeDecoder) Seek(n int) (int, error) {
	f.next = n / 3 * 3
	return f.next, nil
}
func (f *fakeDecoder) Next(rgb []byte) error {
	if f.next >= f.frames {
		return io.EOF
	}
	for i := 0; i < len(rgb); i += 3 {
		rgb[i], rgb[i+1], rgb[i+2] = byte(f.next), byte(i), 7
	}
	f.next++
	return nil
}
func (f *fakeDecoder) Close() {}

func TestFrameReader(t *testing.T) {
	r, err := NewFrameReader(&fakeDecoder{frames: 8}, 2, 1, 5)
	if err != nil {
		t.Fatal(err)
	}
	b, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	if len(b) != 3*2*4 { // frames 5, 6, 7 at 2x1 RGBA
		t.Fatalf("read %v bytes", len(b))
	}
	if b[0] != 5 || b[8] != 6 || b[16] != 7 || b[3] != 255 {
		t.Fatalf("frames %v", b)
	}
	if b[4+1] != 6 { // second pixel comes from source x 2 (rgb byte 6)
		t.Fatalf("scaling: %v", b[:8])
	}
}
