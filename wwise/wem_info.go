// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package wwise

import (
	"encoding/binary"
	"errors"
	"fmt"
	"time"
)

// WemInfo is what a .wem header says about the sound, without decoding it.
type WemInfo struct {
	Codec      uint16 // 0xFFFF Wwise Vorbis, 0xFFFE/0x0001 PCM
	Channels   int
	SampleRate int
	Samples    int // per channel
}

func (w WemInfo) Duration() time.Duration {
	if w.SampleRate == 0 {
		return 0
	}
	return time.Duration(float64(w.Samples) / float64(w.SampleRate) * float64(time.Second))
}

// ReadWemInfo reads a .wem header from the start of the file. b may be only
// a prefix of the file (a few KB are enough): chunk sizes are not checked
// against its length, only the fmt chunk must be inside b.
func ReadWemInfo(b []byte) (WemInfo, error) {
	if len(b) < 12 {
		return WemInfo{}, errors.New("wem: too short")
	}
	var endian binary.ByteOrder
	switch string(b[:4]) {
	case "RIFF":
		endian = binary.LittleEndian
	case "RIFX":
		endian = binary.BigEndian
	default:
		return WemInfo{}, fmt.Errorf("wem: bad magic %q", b[:4])
	}
	if string(b[8:12]) != "WAVE" {
		return WemInfo{}, errors.New("wem: RIFF type not WAVE")
	}
	var (
		fmtOff, fmtSize int
		dataSize        int
		haveData        bool
	)
	for p := 12; p+8 <= len(b); {
		typ := string(b[p : p+4])
		sz := int(endian.Uint32(b[p+4:]))
		switch typ {
		case "fmt ":
			fmtOff, fmtSize = p+8, sz
		case "data":
			dataSize, haveData = sz, true
		}
		if typ == "data" {
			break
		}
		p += 8 + sz
	}
	if fmtOff == 0 || fmtSize < 0x10 || fmtOff+min(fmtSize, 0x42) > len(b) {
		return WemInfo{}, errors.New("wem: no fmt chunk in the data read")
	}
	f := b[fmtOff:]
	info := WemInfo{
		Codec:      endian.Uint16(f[0:]),
		Channels:   int(endian.Uint16(f[2:])),
		SampleRate: int(endian.Uint32(f[4:])),
	}
	switch info.Codec {
	case 0xFFFF:
		if fmtSize < 0x1c {
			return info, errors.New("wem: short vorbis fmt chunk")
		}
		info.Samples = int(int32(endian.Uint32(f[0x18:])))
	case 0xFFFE, 0x0001:
		bits := int(endian.Uint16(f[14:]))
		if !haveData {
			return info, errors.New("wem: PCM without data size")
		}
		frame := info.Channels * bits / 8 // bytes per sample frame
		if frame <= 0 {
			return info, fmt.Errorf("wem: unsupported PCM layout (%d channels, %d bits)", info.Channels, bits)
		}
		info.Samples = dataSize / frame
	default:
		return info, fmt.Errorf("wem: unknown codec 0x%04x", info.Codec)
	}
	return info, nil
}
