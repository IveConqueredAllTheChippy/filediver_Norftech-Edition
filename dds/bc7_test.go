// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package dds

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"image/color"
	"math/rand/v2"
	"testing"
)

// bc7Noise gives random blocks, every kind (mode) in turn.
func bc7Noise(w, h int, seed uint64) []byte {
	r := rand.New(rand.NewPCG(seed, 7))
	b := make([]byte, 16*((w+3)/4)*((h+3)/4))
	for i := range b {
		b[i] = byte(r.Uint32())
	}
	for i := 0; i < len(b); i += 16 {
		m := (i / 16) % 8
		b[i] = b[i]&^byte(1<<(m+1)-1) | byte(1<<m)
	}
	return b
}

// The sums are from the decoder before FORK.md 291, which went pixel by pixel on one core.
func TestBC7(t *testing.T) {
	info := Info{ColorModel: color.NRGBAModel}
	for _, c := range []struct {
		w, h int
		sum  string
	}{
		{1, 1, "c29f727810043d75fb94159b606997cad9dba87ec480dea9b7ae6ba7799aafc1"},
		{5, 7, "047dee47fa5e148a3586135fa2b3e167eae5e05d631aa5706866c78ef4e9116c"},
		{64, 64, "082c6e77a5e055cd91195a5c0eb4fa4c02ae64e9ab1d903a5274b56f14d884d7"},
		{130, 257, "80b43a3b0fab3c70611df7949ffb2c95150fdaa4bd2c89f5de91547e6e4e9f54"},
		{1024, 1024, "81c70ecfe9691a5ef658aa8c649d79cfe74c73d4fa760d11005d007406fed992"},
	} {
		in, out := bc7Noise(c.w, c.h, uint64(c.w)), make([]byte, 4*c.w*c.h)
		raw, err := DecompressBC7(out, bytes.NewReader(in), c.w, c.h, info)
		if err != nil || !bytes.Equal(raw, in) {
			t.Errorf("%dx%d: %v", c.w, c.h, err)
		}
		if s := fmt.Sprintf("%x", sha256.Sum256(out)); s != c.sum {
			t.Errorf("%dx%d: other pixels than before", c.w, c.h)
		}
	}
	out := make([]byte, 4*256*256)
	bad := bc7Noise(256, 256, 1)
	if _, err := DecompressBC7(out, bytes.NewReader(bad[:999]), 256, 256, info); err == nil {
		t.Error("a picture that stops early is no error")
	}
	bad[16*2000] = 0
	if _, err := DecompressBC7(out, bytes.NewReader(bad), 256, 256, info); err == nil {
		t.Error("a broken block is no error")
	}
}

func BenchmarkBC7(b *testing.B) {
	in, out := bc7Noise(2048, 2048, 3), make([]byte, 4*2048*2048)
	for b.Loop() {
		DecompressBC7(out, bytes.NewReader(in), 2048, 2048, Info{ColorModel: color.NRGBAModel})
	}
}
