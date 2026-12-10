// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package bink

import (
	"bytes"
	"encoding/binary"
	"testing"
	"time"
)

// makeBink builds a small container with the given magic, extra header bytes
// and one stereo audio track whose packet in frame i is 8 bytes of value i.
func makeBink(magic string, extra int, frames int) []byte {
	le := binary.LittleEndian
	hdr := fixedHeaderSize + extra + 12 + 4*(frames+1)
	var body bytes.Buffer
	offs := make([]uint32, frames+1)
	for i := 0; i < frames; i++ {
		offs[i] = uint32(hdr + body.Len())
		body.Write(le.AppendUint32(nil, 8))
		body.Write(bytes.Repeat([]byte{byte(i + 1)}, 8))
		body.Write([]byte("PICTURE!"))
	}
	offs[frames] = uint32(hdr + body.Len())
	var b []byte
	b = append(b, magic...)
	b = le.AppendUint32(b, uint32(hdr+body.Len()-8))
	b = le.AppendUint32(b, uint32(frames))
	b = le.AppendUint32(b, 20)
	b = le.AppendUint32(b, uint32(frames))
	b = le.AppendUint32(b, 64)
	b = le.AppendUint32(b, 32)
	b = le.AppendUint32(b, 30)
	b = le.AppendUint32(b, 1)
	b = le.AppendUint32(b, 0)
	b = le.AppendUint32(b, 1)
	b = append(b, make([]byte, extra)...)
	b = le.AppendUint32(b, 4096)
	b = le.AppendUint16(b, 48000)
	b = le.AppendUint16(b, AudioFlagStereo|AudioFlagUseDCT)
	b = le.AppendUint32(b, 7)
	for i, o := range offs {
		if i == 0 {
			o |= 1
		}
		b = le.AppendUint32(b, o)
	}
	return append(b, body.Bytes()...)
}

func TestParseAndAudioOnly(t *testing.T) {
	for _, tc := range []struct {
		magic string
		extra int
	}{{"BIKi", 0}, {"BIKk", 4}, {"KB2n", 4}, {"KB2z", 8}} {
		b := makeBink(tc.magic, tc.extra, 5)
		h, err := Parse(b)
		if err != nil {
			t.Fatalf("%v: %v", tc.magic, err)
		}
		if h.ExtraSize != tc.extra || len(h.Audio) != 1 || h.Audio[0].SampleRate != 48000 || h.Audio[0].Channels() != 2 {
			t.Fatalf("%v: bad header %+v", tc.magic, h)
		}
		if got := h.AudioPacket(b, 3, 0); !bytes.Equal(got, bytes.Repeat([]byte{4}, 8)) {
			t.Fatalf("%v: packet 3 = %v", tc.magic, got)
		}
		a, err := AudioOnly(b, h, 0, 2)
		if err != nil {
			t.Fatal(err)
		}
		h2, err := Parse(a)
		if err != nil {
			t.Fatalf("%v: audio-only copy does not parse: %v", tc.magic, err)
		}
		if string(h2.Magic[:]) != "BIKi" || h2.Frames != 3 || h2.Audio[0].Flags != h.Audio[0].Flags {
			t.Fatalf("%v: bad copy header %+v", tc.magic, h2)
		}
		if got := h2.AudioPacket(a, 0, 0); !bytes.Equal(got, bytes.Repeat([]byte{3}, 8)) {
			t.Fatalf("%v: copy packet 0 = %v", tc.magic, got)
		}
	}
}

func TestParseNoAudioKB2n(t *testing.T) {
	// Real 8.0.0 header shape: KB2n, 4 extra bytes, no audio.
	le := binary.LittleEndian
	frames := 3
	hdr := fixedHeaderSize + 4 + 4*(frames+1)
	var b []byte
	b = append(b, "KB2n"...)
	b = le.AppendUint32(b, 0)
	b = le.AppendUint32(b, uint32(frames))
	b = le.AppendUint32(b, 10)
	b = le.AppendUint32(b, uint32(frames))
	b = le.AppendUint32(b, 1920)
	b = le.AppendUint32(b, 1080)
	b = le.AppendUint32(b, 30)
	b = le.AppendUint32(b, 1)
	b = le.AppendUint32(b, 0x40012)
	b = le.AppendUint32(b, 0)
	b = le.AppendUint32(b, 0x87e90500)
	for i := 0; i <= frames; i++ {
		v := uint32(hdr + 10*i)
		if i == 0 {
			v |= 1
		}
		b = le.AppendUint32(b, v)
	}
	b = append(b, make([]byte, 10*frames)...)
	h, err := Parse(b)
	if err != nil {
		t.Fatal(err)
	}
	if h.ExtraSize != 4 || h.Duration().Round(time.Millisecond) != 100*time.Millisecond {
		t.Fatalf("bad header %+v %v", h, h.Duration())
	}
}
