// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package wwise

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"math"
	"testing"
)

// pcmWem builds a Wwise-style PCM stream (format 0xFFFE, fmt size 0x18) with
// a sine on the left channel and its negation on the right.
func pcmWem(frames int, layoutField uint32, pad int) []byte {
	var data bytes.Buffer
	for i := 0; i < frames; i++ {
		v := int16(math.Sin(float64(i)/10) * 16000)
		binary.Write(&data, binary.LittleEndian, v)
		binary.Write(&data, binary.LittleEndian, -v)
	}
	var fmtc bytes.Buffer
	binary.Write(&fmtc, binary.LittleEndian, struct {
		Format, Channels uint16
		Rate, Avg        uint32
		Block, Bits      uint16
		Extra, Unused    uint16
		Layout           uint32
	}{0xFFFE, 2, 48000, 48000 * 4, 4, 16, 6, 0, layoutField})
	var b bytes.Buffer
	b.WriteString("RIFF")
	binary.Write(&b, binary.LittleEndian, uint32(4+8+fmtc.Len()+8+data.Len()))
	b.WriteString("WAVE")
	b.WriteString("fmt ")
	binary.Write(&b, binary.LittleEndian, uint32(fmtc.Len()))
	b.Write(fmtc.Bytes())
	b.WriteString("data")
	binary.Write(&b, binary.LittleEndian, uint32(data.Len()))
	b.Write(data.Bytes())
	b.Write(make([]byte, pad))
	return b.Bytes()
}

func TestPCMWem(t *testing.T) {
	for _, tc := range []struct {
		name   string
		layout uint32
		pad    int
	}{
		{"packed stereo layout", 2 | 1<<8 | 3<<12, 0},
		{"no layout", 0, 0},
		{"padded file", 2 | 1<<8 | 3<<12, 16},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const frames = 10000
			w, err := OpenWem(bytes.NewReader(pcmWem(frames, tc.layout, tc.pad)))
			if err != nil {
				t.Fatal(err)
			}
			if !w.isPCM() || w.Channels() != 2 || w.SampleRate() != 48000 {
				t.Fatalf("pcm %v ch %v rate %v", w.isPCM(), w.Channels(), w.SampleRate())
			}
			if w.ChannelLayout() != ChannelLayout(SpeakerFL|SpeakerFR) {
				t.Fatalf("layout %v", w.ChannelLayout())
			}
			var all []float32
			for {
				s, err := w.Decode()
				if errors.Is(err, io.EOF) {
					break
				}
				if err != nil {
					t.Fatal(err)
				}
				if len(s) > w.BufferSize() {
					t.Fatalf("decode returned %v > buffer size %v", len(s), w.BufferSize())
				}
				all = append(all, s...)
			}
			if len(all) != 2*frames {
				t.Fatalf("got %v samples, want %v", len(all), 2*frames)
			}
			want := float32(int16(math.Sin(15.7)*16000)) / 32768
			if all[2*157] != want || all[2*157+1] != -want {
				t.Fatalf("sample 157: %v %v, want %v", all[2*157], all[2*157+1], want)
			}
		})
	}
}
