// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package wwise

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"strings"
)

// HIRC object types beyond the ones in bnk.go.
const (
	BnkHircObjectRanSeqCntr    BnkHircObjectType = 0x05
	BnkHircObjectSwitchCntr    BnkHircObjectType = 0x06
	BnkHircObjectLayerCntr     BnkHircObjectType = 0x09
	BnkHircObjectMusicSegment  BnkHircObjectType = 0x0A
	BnkHircObjectMusicTrack    BnkHircObjectType = 0x0B
	BnkHircObjectMusicSwitch   BnkHircObjectType = 0x0C
	BnkHircObjectMusicRanSeq   BnkHircObjectType = 0x0D
	bnkHircSourceDataSizeV150  int               = 4 + 1 + 4 + 4 + 1
	bnkHircSourceDataSizeLater int               = 4 + 1 + 4 + 4 + 4 + 1
)

// HircEntry is one raw HIRC object: its type, ID and body (after the ID).
type HircEntry struct {
	Type BnkHircObjectType
	ID   uint32
	Body []byte
}

// HircSource is a media source of a Sound or MusicTrack object.
type HircSource struct {
	PluginID   uint32
	StreamType uint8  // 0 in bank data, 1 prefetch + stream, 2 stream
	SourceID   uint32 // the .wem ID: a wwise_stream named <bank dir>/<SourceID>, or a DIDX entry
	InMemSize  uint32
	Bits       uint8
}

// Hirc is the raw object list of a sound bank.
type Hirc struct {
	Version uint32
	Entries []HircEntry
}

// ReadHirc reads all HIRC objects of a raw .bnk (as returned by stingray's
// OpenRawBnk). bkhdKey is the same optional XOR key as for [OpenBnk].
func ReadHirc(r io.Reader, bkhdKey *BkhdXorKey) (*Hirc, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	return ParseHirc(data, bkhdKey)
}

// ParseHirc is [ReadHirc] on a raw .bnk already in memory. The entries'
// bodies point into data.
func ParseHirc(data []byte, bkhdKey *BkhdXorKey) (*Hirc, error) {
	if len(data) < 16 || string(data[:4]) != "BKHD" {
		return nil, errors.New("wwise: missing BKHD")
	}
	le := binary.LittleEndian
	h := &Hirc{Version: le.Uint32(data[8:])}
	if bkhdKey != nil {
		h.Version ^= bkhdKey.Version
	}
	for p := 0; p+8 <= len(data); {
		typ := string(data[p : p+4])
		sz := int(le.Uint32(data[p+4:]))
		body := p + 8
		if body+sz > len(data) {
			return nil, fmt.Errorf("wwise: chunk %q past end", typ)
		}
		if typ == "HIRC" {
			if err := h.readEntries(data[body : body+sz]); err != nil {
				return nil, err
			}
		}
		p = body + sz
	}
	return h, nil
}

func (h *Hirc) readEntries(b []byte) error {
	le := binary.LittleEndian
	if len(b) < 4 {
		return errors.New("wwise: short HIRC")
	}
	n := int(le.Uint32(b))
	p := 4
	for i := 0; i < n; i++ {
		if p+9 > len(b) {
			return fmt.Errorf("wwise: HIRC object %v past end", i)
		}
		typ := BnkHircObjectType(b[p])
		size := int(le.Uint32(b[p+1:]))
		id := le.Uint32(b[p+5:])
		if size < 4 || p+5+size > len(b) {
			return fmt.Errorf("wwise: HIRC object %v has bad size %v", i, size)
		}
		h.Entries = append(h.Entries, HircEntry{Type: typ, ID: id, Body: b[p+9 : p+5+size]})
		p += 5 + size
	}
	return nil
}

func (h *Hirc) sourceSize() int {
	if h.Version <= 150 {
		return bnkHircSourceDataSizeV150
	}
	return bnkHircSourceDataSizeLater
}

func (h *Hirc) readSource(b []byte) (HircSource, bool) {
	le := binary.LittleEndian
	if len(b) < h.sourceSize() {
		return HircSource{}, false
	}
	s := HircSource{PluginID: le.Uint32(b), StreamType: b[4], SourceID: le.Uint32(b[5:])}
	if h.Version <= 150 {
		s.InMemSize = le.Uint32(b[9:])
		s.Bits = b[13]
	} else {
		s.InMemSize = le.Uint32(b[13:])
		s.Bits = b[17]
	}
	return s, true
}

// Sources lists the media sources of a Sound or MusicTrack entry.
func (h *Hirc) Sources(e HircEntry) []HircSource {
	switch e.Type {
	case BnkHircObjectSound:
		if s, ok := h.readSource(e.Body); ok {
			return []HircSource{s}
		}
	case BnkHircObjectMusicTrack:
		b := e.Body
		if len(b) < 5 {
			return nil
		}
		// uFlags (u8), then numSources (u32)
		n := int(binary.LittleEndian.Uint32(b[1:]))
		p := 5
		var out []HircSource
		for i := 0; i < n && i < 4096; i++ {
			s, ok := h.readSource(b[p:])
			if !ok {
				break
			}
			out = append(out, s)
			p += h.sourceSize()
		}
		return out
	}
	return nil
}

// EventActions returns the action IDs of an Event entry.
func (h *Hirc) EventActions(e HircEntry) []uint32 {
	if e.Type != BnkHircObjectEvent {
		return nil
	}
	b := e.Body
	var n, p int
	if h.Version <= 122 {
		if len(b) < 4 {
			return nil
		}
		n, p = int(binary.LittleEndian.Uint32(b)), 4
	} else {
		// variable length count, 7 bits per byte, high bit = more
		for p < len(b) {
			c := b[p]
			p++
			n = n<<7 | int(c&0x7f)
			if c&0x80 == 0 {
				break
			}
		}
	}
	var out []uint32
	for i := 0; i < n && p+4 <= len(b); i++ {
		out = append(out, binary.LittleEndian.Uint32(b[p:]))
		p += 4
	}
	return out
}

// Action returns an Action entry's type (0x0403 = play) and target object.
func (h *Hirc) Action(e HircEntry) (typ uint16, target uint32, ok bool) {
	if e.Type != BnkHircObjectAction || len(e.Body) < 6 {
		return 0, 0, false
	}
	return binary.LittleEndian.Uint16(e.Body), binary.LittleEndian.Uint32(e.Body[2:]), true
}

// FNV1Hash32 is Wwise's ID hash for names (events, buses etc.): FNV-1, 32
// bits, of the lower-case name.
func FNV1Hash32(name string) uint32 {
	h := uint32(2166136261)
	for _, c := range []byte(strings.ToLower(name)) {
		h *= 16777619
		h ^= uint32(c)
	}
	return h
}
