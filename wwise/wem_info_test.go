// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package wwise

import (
	"bytes"
	"encoding/binary"
	"testing"
	"time"
)

func TestReadWemInfoPCMPrefix(t *testing.T) {
	b := pcmWem(48000, 2|1<<8|3<<12, 0)
	// Only a prefix is read in practice.
	info, err := ReadWemInfo(b[:64])
	if err != nil {
		t.Fatal(err)
	}
	if info.Channels != 2 || info.SampleRate != 48000 || info.Samples != 48000 || info.Duration() != time.Second {
		t.Fatalf("got %+v %v", info, info.Duration())
	}
}

func TestReadWemInfoPCMBadBits(t *testing.T) {
	// 1..7 bits per sample with one channel used to divide by zero.
	for _, bits := range []uint16{1, 7} {
		b := pcmWem(16, 0, 0)
		binary.LittleEndian.PutUint16(b[22:], 1)    // channels
		binary.LittleEndian.PutUint16(b[34:], bits) // bits per sample
		if _, err := ReadWemInfo(b); err == nil {
			t.Fatalf("bits %d: want error", bits)
		}
	}
}

func TestReadWemInfoVorbis(t *testing.T) {
	le := binary.LittleEndian
	fmtc := make([]byte, 0x42)
	le.PutUint16(fmtc[0:], 0xFFFF)
	le.PutUint16(fmtc[2:], 2)
	le.PutUint32(fmtc[4:], 48000)
	le.PutUint32(fmtc[0x18:], 96000) // sample count
	var b []byte
	b = append(b, "RIFF"...)
	b = le.AppendUint32(b, 1000)
	b = append(b, "WAVE"...)
	b = append(b, "fmt "...)
	b = le.AppendUint32(b, uint32(len(fmtc)))
	b = append(b, fmtc...)
	b = append(b, "data"...)
	b = le.AppendUint32(b, 900)
	info, err := ReadWemInfo(b)
	if err != nil {
		t.Fatal(err)
	}
	if info.Duration() != 2*time.Second || info.Codec != 0xFFFF {
		t.Fatalf("got %+v", info)
	}
}

func TestReadHircAndFNV(t *testing.T) {
	// FNV-1 32 of "a" (multiply, then xor), case-insensitive as Wwise.
	if FNV1Hash32("a") != 0x050c5d7e || FNV1Hash32("A") != FNV1Hash32("a") {
		t.Fatalf("fnv1 of a = %#x", FNV1Hash32("a"))
	}
	le := binary.LittleEndian
	// Bank v154: one Sound (stream source 1234), one Action, one Event.
	var hirc []byte
	obj := func(typ byte, id uint32, body []byte) {
		hirc = append(hirc, typ)
		hirc = le.AppendUint32(hirc, uint32(4+len(body)))
		hirc = le.AppendUint32(hirc, id)
		hirc = append(hirc, body...)
	}
	var snd []byte
	snd = le.AppendUint32(snd, 0x00040001)
	snd = append(snd, 2)
	snd = le.AppendUint32(snd, 1234)
	snd = le.AppendUint32(snd, 0)
	snd = le.AppendUint32(snd, 0)
	snd = append(snd, 0x80)
	obj(0x02, 10, snd)
	var act []byte
	act = le.AppendUint16(act, 0x0403)
	act = le.AppendUint32(act, 10)
	act = append(act, 0)
	obj(0x03, 20, act)
	ev := []byte{1}
	ev = le.AppendUint32(ev, 20)
	obj(0x04, FNV1Hash32("play_x"), ev)
	body := le.AppendUint32(nil, 3)
	body = append(body, hirc...)
	var bnk []byte
	bnk = append(bnk, "BKHD"...)
	bnk = le.AppendUint32(bnk, 8)
	bnk = le.AppendUint32(bnk, 154)
	bnk = le.AppendUint32(bnk, 1)
	bnk = append(bnk, "HIRC"...)
	bnk = le.AppendUint32(bnk, uint32(len(body)))
	bnk = append(bnk, body...)
	h, err := ReadHirc(bytesReader(bnk), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(h.Entries) != 3 {
		t.Fatalf("entries %v", len(h.Entries))
	}
	if src := h.Sources(h.Entries[0]); len(src) != 1 || src[0].SourceID != 1234 || src[0].StreamType != 2 {
		t.Fatalf("sources %+v", src)
	}
	if typ, target, ok := h.Action(h.Entries[1]); !ok || typ != 0x0403 || target != 10 {
		t.Fatalf("action %v %v %v", typ, target, ok)
	}
	if acts := h.EventActions(h.Entries[2]); len(acts) != 1 || acts[0] != 20 {
		t.Fatalf("event actions %v", acts)
	}
}

func bytesReader(b []byte) *bytes.Reader { return bytes.NewReader(b) }
