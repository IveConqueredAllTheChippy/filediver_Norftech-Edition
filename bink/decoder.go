// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package bink

// Picture decoding for Bink 2 (FORK.md 100). FFmpeg has no Bink 2 video decoder, so
// pictures come from a decoder linked into the program; Bink 1 still goes through FFmpeg.

import (
	"context"
	"errors"
)

// VideoDecoder decodes the pictures of one Bink 2 video, frame after frame. A decoder is
// used from one goroutine at a time.
type VideoDecoder interface {
	// Size is the picture size in pixels.
	Size() (w, h int)
	// Frames is the number of frames.
	Frames() int
	// Seek moves to the nearest keyframe at or before frame n and gives its index k; the
	// next Next call gives frame k.
	Seek(n int) (int, error)
	// Next decodes the next frame (the first after a fresh open) into rgb (w*h*3 bytes,
	// top row first). It gives io.EOF after the last frame.
	Next(rgb []byte) error
	Close()
}

// OpenBink2 opens a Bink 2 file (the whole file, from its KB2 magic) for picture decoding.
// It is nil when no Bink 2 decoder is linked into the program.
var OpenBink2 func(file []byte) (VideoDecoder, error)

// ErrNoBink2Decoder is given when a Bink 2 picture is asked for without a linked decoder.
var ErrNoBink2Decoder = errors.New("no Bink 2 picture decoder in this build")

// FrameReader reads decoded frames as one stream of RGBA pictures of w x h (scaled from the
// video's size by nearest pixel), starting at frame start: what an FFmpeg rawvideo pipe gives.
type FrameReader struct {
	dec    VideoDecoder
	w, h   int
	sw, sh int
	rgb    []byte
	frame  []byte // the current frame as RGBA w x h
	pos    int    // read position in frame
	skip   int    // frames still to decode and drop before start
	ctx    context.Context
	err    error
}

// SetContext stops the dropping of frames before start (which can take a while after a
// seek far from a keyframe) once ctx is done.
func (r *FrameReader) SetContext(ctx context.Context) { r.ctx = ctx }

// NewFrameReader starts reading at frame start: it seeks to the keyframe before it and drops
// the frames in between. alpha is written as 255.
func NewFrameReader(dec VideoDecoder, w, h, start int) (*FrameReader, error) {
	sw, sh := dec.Size()
	if sw <= 0 || sh <= 0 || w <= 0 || h <= 0 {
		return nil, errors.New("bink: bad picture size")
	}
	r := &FrameReader{dec: dec, w: w, h: h, sw: sw, sh: sh, rgb: make([]byte, sw*sh*3), frame: make([]byte, w*h*4)}
	r.pos = len(r.frame) // nothing decoded yet
	if start > 0 {
		k, err := dec.Seek(start)
		if err != nil {
			return nil, err
		}
		r.skip = start - k
	}
	return r, nil
}

// convert scales the decoded RGB picture into the RGBA frame.
func (r *FrameReader) convert() {
	for y := 0; y < r.h; y++ {
		sy := y * r.sh / r.h
		src := r.rgb[sy*r.sw*3:]
		dst := r.frame[y*r.w*4:]
		for x := 0; x < r.w; x++ {
			sx := x * r.sw / r.w * 3
			d := dst[x*4:]
			d[0], d[1], d[2], d[3] = src[sx], src[sx+1], src[sx+2], 255
		}
	}
}

func (r *FrameReader) decode() error {
	if err := r.dec.Next(r.rgb); err != nil {
		return err
	}
	r.convert()
	r.pos = 0
	return nil
}

// Read gives the RGBA bytes of the frames in order; io.EOF after the last frame.
func (r *FrameReader) Read(p []byte) (int, error) {
	if r.err != nil {
		return 0, r.err
	}
	n := 0
	for n < len(p) {
		if r.pos >= len(r.frame) {
			for ; r.skip > 0; r.skip-- {
				if r.ctx != nil && r.ctx.Err() != nil {
					r.err = r.ctx.Err()
					return n, r.err
				}
				if err := r.dec.Next(r.rgb); err != nil {
					r.err = err
					return n, r.err
				}
			}
			if err := r.decode(); err != nil {
				r.err = err
				return n, err
			}
		}
		c := copy(p[n:], r.frame[r.pos:])
		r.pos += c
		n += c
	}
	return n, nil
}
