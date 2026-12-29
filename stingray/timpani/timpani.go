// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

// Package timpani reads Bitsquid's own sound banks (timpani_bank), which the
// first Helldivers game uses instead of Wwise.
//
// A bank is a list of sounds, each PCM or Ogg Vorbis. The start of
// each Vorbis sound is in the main data, the rest in the stream data.
package timpani

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"slices"

	"github.com/jfreymuth/vorbis"

	"github.com/xypwn/filediver/stingray"
)

type entry struct {
	Name         stingray.Hash
	Offset       uint32
	Size         uint32
	StreamOffset uint32
	StreamSize   uint32
}

type soundHeader struct {
	HeaderSize uint32
	DataSize   uint32 // in the main data
	NumSamples uint32 // per channel
	_          [36]byte
	// WAVEFORMATEX; the format fields are 0 for Vorbis (and ByteRate isn't the uncompressed rate)
	Format        uint16
	NumChannels   uint16
	SampleRate    uint32
	ByteRate      uint32
	BlockAlign    uint16
	BitsPerSample uint16
	_             [4]byte
}

// Sound is one sound of a bank.
type Sound struct {
	Name   stingray.Hash
	Vorbis bool // Data is an Ogg Vorbis file, else 16-bit PCM

	numChannels int // PCM only
	sampleRate  int // PCM only
	data        []byte
}

var oggMagic = []byte("OggS")

// LoadBank reads a bank from its main and stream data. The sounds share memory with main and stream.
func LoadBank(main, stream []byte) ([]Sound, error) {
	r := bytes.NewReader(main)
	var count [2]uint32
	if err := binary.Read(r, binary.LittleEndian, &count); err != nil {
		return nil, err
	}
	entrySize := binary.Size(entry{})
	if uint64(count[0])*uint64(entrySize) > uint64(r.Len()) {
		return nil, fmt.Errorf("timpani bank: bad sound count %v", count[0])
	}
	entries := make([]entry, count[0])
	if err := binary.Read(r, binary.LittleEndian, entries); err != nil {
		return nil, err
	}
	sounds := make([]Sound, len(entries))
	for i, e := range entries {
		s, err := loadSound(e, main, stream)
		if err != nil {
			return nil, fmt.Errorf("timpani bank: sound %v: %w", e.Name, err)
		}
		sounds[i] = s
	}
	return sounds, nil
}

func slice(b []byte, offset, size uint32) ([]byte, error) {
	if uint64(offset)+uint64(size) > uint64(len(b)) {
		return nil, io.ErrUnexpectedEOF
	}
	return b[offset : offset+size : offset+size], nil
}

func loadSound(e entry, main, stream []byte) (Sound, error) {
	b, err := slice(main, e.Offset, e.Size)
	if err != nil {
		return Sound{}, err
	}
	var hdr soundHeader
	if err := binary.Read(bytes.NewReader(b), binary.LittleEndian, &hdr); err != nil {
		return Sound{}, err
	}
	if b, err = slice(b, hdr.HeaderSize, hdr.DataSize); err != nil {
		return Sound{}, err
	}
	rest, err := slice(stream, e.StreamOffset, e.StreamSize)
	if err != nil {
		return Sound{}, err
	}
	if len(rest) > 0 {
		b = slices.Concat(b, rest)
	}
	s := Sound{Name: e.Name, data: b}
	if bytes.HasPrefix(b, oggMagic) {
		s.Vorbis = true
		return s, nil
	}
	if hdr.Format != 1 || hdr.BitsPerSample != 16 || hdr.NumChannels == 0 || hdr.SampleRate == 0 {
		return Sound{}, fmt.Errorf("unknown sound format %v with %v bits", hdr.Format, hdr.BitsPerSample)
	}
	s.numChannels = int(hdr.NumChannels)
	s.sampleRate = int(hdr.SampleRate)
	return s, nil
}

// Ext is the file name extension for what WriteTo writes.
func (s *Sound) Ext() string {
	if s.Vorbis {
		return ".ogg"
	}
	return ".wav"
}

// WriteTo writes the sound as an .ogg or .wav file, without converting it.
func (s *Sound) WriteTo(w io.Writer) (int64, error) {
	var hdr []byte
	if !s.Vorbis {
		hdr = append(hdr, "RIFF"...)
		hdr = binary.LittleEndian.AppendUint32(hdr, uint32(36+len(s.data)))
		hdr = append(hdr, "WAVEfmt "...)
		hdr = binary.LittleEndian.AppendUint32(hdr, 16)
		hdr = binary.LittleEndian.AppendUint16(hdr, 1)
		hdr = binary.LittleEndian.AppendUint16(hdr, uint16(s.numChannels))
		hdr = binary.LittleEndian.AppendUint32(hdr, uint32(s.sampleRate))
		hdr = binary.LittleEndian.AppendUint32(hdr, uint32(s.sampleRate*s.numChannels*2))
		hdr = binary.LittleEndian.AppendUint16(hdr, uint16(s.numChannels*2))
		hdr = binary.LittleEndian.AppendUint16(hdr, 16)
		hdr = append(hdr, "data"...)
		hdr = binary.LittleEndian.AppendUint32(hdr, uint32(len(s.data)))
	}
	n, err := w.Write(hdr)
	if err != nil {
		return int64(n), err
	}
	m, err := w.Write(s.data)
	return int64(n + m), err
}

// Decoder turns a sound into interleaved samples.
type Decoder struct {
	numChannels, sampleRate int

	pcm []byte // PCM

	packets [][]byte // Vorbis
	vorbis  vorbis.Decoder
}

func (d *Decoder) Channels() int   { return d.numChannels }
func (d *Decoder) SampleRate() int { return d.sampleRate }

// NewDecoder starts decoding the sound.
func (s *Sound) NewDecoder() (*Decoder, error) {
	if !s.Vorbis {
		return &Decoder{numChannels: s.numChannels, sampleRate: s.sampleRate, pcm: s.data}, nil
	}
	packets, err := oggPackets(s.data)
	if err != nil {
		return nil, err
	}
	d := &Decoder{packets: packets}
	for !d.vorbis.HeadersRead() {
		if len(d.packets) == 0 {
			return nil, errors.New("vorbis headers missing")
		}
		if err := d.vorbis.ReadHeader(d.packets[0]); err != nil {
			return nil, err
		}
		d.packets = d.packets[1:]
	}
	d.numChannels, d.sampleRate = d.vorbis.Channels(), d.vorbis.SampleRate()
	return d, nil
}

// Decode returns the next samples, or io.EOF at the end.
func (d *Decoder) Decode() ([]float32, error) {
	if d.pcm != nil {
		n := min(len(d.pcm)/2, 4096*d.numChannels)
		n -= n % d.numChannels
		if n == 0 {
			return nil, io.EOF
		}
		res := make([]float32, n)
		for i := range res {
			res[i] = float32(int16(binary.LittleEndian.Uint16(d.pcm[2*i:]))) / 32768
		}
		d.pcm = d.pcm[2*n:]
		return res, nil
	}
	if len(d.packets) == 0 {
		return nil, io.EOF
	}
	p := d.packets[0]
	d.packets = d.packets[1:]
	return d.vorbis.Decode(p)
}

// oggPackets takes the packets out of an Ogg file with a single stream.
func oggPackets(b []byte) ([][]byte, error) {
	var packets [][]byte
	var packet []byte
	for len(b) > 0 {
		if len(b) < 27 || !bytes.HasPrefix(b, oggMagic) {
			return nil, errors.New("bad ogg page")
		}
		numSegments := int(b[26])
		if len(b) < 27+numSegments {
			return nil, io.ErrUnexpectedEOF
		}
		segments := b[27 : 27+numSegments]
		b = b[27+numSegments:]
		for _, size := range segments {
			if int(size) > len(b) {
				return nil, io.ErrUnexpectedEOF
			}
			packet = append(packet, b[:size]...)
			b = b[size:]
			if size < 255 {
				packets = append(packets, packet)
				packet = nil
			}
		}
	}
	return packets, nil
}
