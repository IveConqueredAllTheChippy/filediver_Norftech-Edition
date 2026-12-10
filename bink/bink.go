// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

// Package bink reads the container of RAD Bink 1 (.bik) and Bink 2 (.bk2)
// videos: the header, the audio track list and the frame index. It does not
// decode pictures or sound.
//
// Its main use is [AudioOnly], which copies one audio track out of a video
// (Bink 1 or Bink 2) into a small Bink 1 container that FFmpeg can decode.
// FFmpeg has no Bink 2 picture decoder and its demuxer does not know the
// newer Bink 2 header revisions, but the audio packets inside are the same
// Bink audio that FFmpeg decodes.
//
// Container layout (both versions; see also
// https://wiki.multimedia.cx/index.php/Bink_Container):
//
//	0  magic "BIK"/"KB2" + revision letter
//	4  file size - 8
//	8  frame count
//	12 largest frame size
//	16 frame count (again)
//	20 width, 24 height
//	28 fps numerator, 32 fps denominator
//	36 video flags
//	40 audio track count (n)
//	44 revision dependent extra fields (0 to a few bytes)
//	   n * u32 max decoded audio size
//	   n * (u16 sample rate, u16 audio flags)
//	   n * u32 track id
//	   (frames + 1) * u32 frame offsets (bit 0 = keyframe); last = file size
//	frames: for each audio track u32 size + packet, then the picture data
//
// The size of the extra fields differs between revisions and is not
// documented for the newest Bink 2 ones, so [Parse] finds it by checking
// which choice gives a consistent frame index.
package bink

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"time"
)

// Audio flags of a track (0x4000 is "16 bits", which no reader here needs).
const (
	AudioFlagStereo = 0x2000
	audioFlagUseDCT = 0x1000
)

type AudioTrack struct {
	MaxDecodedSize uint32
	SampleRate     uint16
	Flags          uint16
	ID             uint32
}

// Channels is 2 for stereo tracks, else 1.
func (t AudioTrack) Channels() int {
	if t.Flags&AudioFlagStereo != 0 {
		return 2
	}
	return 1
}

type Header struct {
	Magic        [4]byte
	Version      int  // 1 (BIK) or 2 (KB2)
	Revision     byte // the 4th magic byte, e.g. 'i' or 'n'
	Frames       int
	LargestFrame uint32
	Width        int
	Height       int
	FPSNum       uint32
	FPSDen       uint32
	VideoFlags   uint32
	ExtraSize    int // bytes of revision-specific fields after the track count
	Audio        []AudioTrack
	// Offsets holds Frames+1 frame start offsets (keyframe bit cleared); the
	// last one is the end of the last frame.
	Offsets  []uint32
	Keyframe []bool
}

// FrameTime is the duration of one frame.
func (h *Header) FrameTime() time.Duration {
	if h.FPSNum == 0 {
		return 0
	}
	return time.Duration(float64(time.Second) * float64(h.FPSDen) / float64(h.FPSNum))
}

// Duration is the length of the whole video.
func (h *Header) Duration() time.Duration {
	return time.Duration(h.Frames) * h.FrameTime()
}

// IsBink reports whether b starts like a Bink 1 or Bink 2 file.
func IsBink(b []byte) bool {
	return len(b) >= 4 && (bytes.HasPrefix(b, []byte("BIK")) || bytes.HasPrefix(b, []byte("KB2")))
}

const fixedHeaderSize = 44

// ParseBasic reads the fixed part of the header (everything up to and
// including the audio track count). It needs only the first 44 bytes, so it
// works on a file prefix; Audio, Offsets and ExtraSize stay empty.
func ParseBasic(b []byte) (*Header, int, error) {
	if len(b) < fixedHeaderSize {
		return nil, 0, errors.New("bink: file too short")
	}
	if !IsBink(b) {
		return nil, 0, fmt.Errorf("bink: unknown magic %q", b[:4])
	}
	le := binary.LittleEndian
	h := &Header{
		Revision:     b[3],
		Frames:       int(le.Uint32(b[8:])),
		LargestFrame: le.Uint32(b[12:]),
		Width:        int(le.Uint32(b[20:])),
		Height:       int(le.Uint32(b[24:])),
		FPSNum:       le.Uint32(b[28:]),
		FPSDen:       le.Uint32(b[32:]),
		VideoFlags:   le.Uint32(b[36:]),
	}
	copy(h.Magic[:], b[:4])
	h.Version = 1
	if b[0] == 'K' {
		h.Version = 2
	}
	numAudio := int(le.Uint32(b[40:]))
	if h.Frames <= 0 || h.Frames > 1_000_000 {
		return nil, 0, fmt.Errorf("bink: bad frame count %v", h.Frames)
	}
	if h.FPSNum == 0 || h.FPSDen == 0 {
		return nil, 0, errors.New("bink: bad frame rate")
	}
	if numAudio > 256 {
		return nil, 0, fmt.Errorf("bink: bad audio track count %v", numAudio)
	}
	return h, numAudio, nil
}

// Parse reads the whole header and the frame index. b must hold the whole
// file (the frame index is checked against its size).
func Parse(b []byte) (*Header, error) {
	h, numAudio, err := ParseBasic(b)
	if err != nil {
		return nil, err
	}
	// Known extra sizes first: 0 for old revisions, 4 for BIKk/KB2i-k.
	// Newer Bink 2 revisions are found by trying.
	// The first frame normally starts right after the index; a few bytes
	// of padding are only accepted when no layout fits exactly.
	var lastErr error
	for _, slack := range []int{0, 16} {
		for _, extra := range []int{0, 4, 8, 2, 6, 12, 16, 20, 24} {
			if err := parseRest(h, b, numAudio, extra, slack); err != nil {
				lastErr = err
				continue
			}
			return h, nil
		}
	}
	return nil, fmt.Errorf("bink: no consistent header layout for revision %q: %w", h.Magic[:], lastErr)
}

func parseRest(h *Header, b []byte, numAudio, extra, slack int) error {
	le := binary.LittleEndian
	pos := fixedHeaderSize + extra
	need := pos + 12*numAudio + 4*(h.Frames+1)
	if need > len(b) {
		return errors.New("header longer than file")
	}
	tracks := make([]AudioTrack, numAudio)
	for i := range tracks {
		tracks[i].MaxDecodedSize = le.Uint32(b[pos:])
		pos += 4
	}
	for i := range tracks {
		tracks[i].SampleRate = le.Uint16(b[pos:])
		tracks[i].Flags = le.Uint16(b[pos+2:])
		pos += 4
		if tracks[i].SampleRate < 1000 {
			return fmt.Errorf("odd sample rate %v", tracks[i].SampleRate)
		}
	}
	for i := range tracks {
		tracks[i].ID = le.Uint32(b[pos:])
		pos += 4
	}
	offsets := make([]uint32, h.Frames+1)
	keys := make([]bool, h.Frames+1)
	for i := range offsets {
		v := le.Uint32(b[pos:])
		pos += 4
		offsets[i] = v &^ 1
		keys[i] = v&1 != 0
	}
	// The last entry is the file size in some files and the end of the
	// last frame in others; both must lie inside the data.
	if int(offsets[0]) < pos || int(offsets[0]) > pos+slack {
		return fmt.Errorf("first frame at %v, header ends at %v", offsets[0], pos)
	}
	for i := 1; i < len(offsets); i++ {
		if offsets[i] <= offsets[i-1] {
			return fmt.Errorf("frame index not increasing at frame %v", i)
		}
	}
	if int(offsets[h.Frames]) > len(b) {
		return fmt.Errorf("frame index ends at %v, past the file end %v", offsets[h.Frames], len(b))
	}
	// Every frame must start with one size field per audio track that fits.
	for i := 0; i < h.Frames; i++ {
		p, end := int(offsets[i]), int(offsets[i+1])
		for t := 0; t < numAudio; t++ {
			if p+4 > end {
				return fmt.Errorf("frame %v: audio size field past frame end", i)
			}
			sz := int(le.Uint32(b[p:]))
			p += 4 + sz
			if p > end {
				return fmt.Errorf("frame %v: audio packet past frame end", i)
			}
		}
	}
	h.ExtraSize = extra
	h.Audio = tracks
	h.Offsets = offsets
	h.Keyframe = keys
	return nil
}

// AudioPacket returns track t's audio packet of frame i (nil if the frame
// carries none for that track).
func (h *Header) AudioPacket(b []byte, i, t int) []byte {
	le := binary.LittleEndian
	p := int(h.Offsets[i])
	for k := 0; k <= t; k++ {
		sz := int(le.Uint32(b[p:]))
		p += 4
		if k == t {
			if sz < 4 {
				return nil
			}
			return b[p : p+sz]
		}
		p += sz
	}
	return nil
}

// AudioOnly copies audio track t of frames startFrame.. into a new Bink 1
// ("BIKi") container with a 4-byte empty picture per frame. Decode it with
// FFmpeg's bink demuxer, audio stream only (-map 0:a:0).
func AudioOnly(b []byte, h *Header, t, startFrame int) ([]byte, error) {
	if t < 0 || t >= len(h.Audio) {
		return nil, fmt.Errorf("bink: no audio track %v", t)
	}
	if startFrame < 0 || startFrame >= h.Frames {
		return nil, fmt.Errorf("bink: start frame %v out of range", startFrame)
	}
	n := h.Frames - startFrame
	tr := h.Audio[t]
	hdrSize := fixedHeaderSize + 12 + 4*(n+1)
	const dummyPicture = 4

	var body bytes.Buffer
	offsets := make([]uint32, n+1)
	largest := uint32(0)
	for i := 0; i < n; i++ {
		offsets[i] = uint32(hdrSize + body.Len())
		pkt := h.AudioPacket(b, startFrame+i, t)
		var sz [4]byte
		binary.LittleEndian.PutUint32(sz[:], uint32(len(pkt)))
		body.Write(sz[:])
		body.Write(pkt)
		body.Write(make([]byte, dummyPicture))
		largest = max(largest, uint32(4+len(pkt)+dummyPicture))
	}
	offsets[n] = uint32(hdrSize + body.Len())
	total := hdrSize + body.Len()

	out := make([]byte, 0, total)
	le := binary.LittleEndian
	out = append(out, 'B', 'I', 'K', 'i')
	out = le.AppendUint32(out, uint32(total-8))
	out = le.AppendUint32(out, uint32(n))
	out = le.AppendUint32(out, largest)
	out = le.AppendUint32(out, uint32(n))
	out = le.AppendUint32(out, uint32(h.Width))
	out = le.AppendUint32(out, uint32(h.Height))
	out = le.AppendUint32(out, h.FPSNum)
	out = le.AppendUint32(out, h.FPSDen)
	out = le.AppendUint32(out, 0) // video flags
	out = le.AppendUint32(out, 1) // one audio track
	out = le.AppendUint32(out, tr.MaxDecodedSize)
	out = le.AppendUint16(out, tr.SampleRate)
	out = le.AppendUint16(out, tr.Flags)
	out = le.AppendUint32(out, tr.ID)
	for i, o := range offsets {
		if i == 0 {
			o |= 1 // keyframe
		}
		out = le.AppendUint32(out, o)
	}
	out = append(out, body.Bytes()...)
	return out, nil
}
