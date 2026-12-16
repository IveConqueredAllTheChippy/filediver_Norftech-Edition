// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

// Package bink2dec links the libbink2 decoder (LGPL-2.1-or-later, C files in this folder,
// see README.md) into the program and sets bink.OpenBink2 (FORK.md 100). Import it for its
// side effect.
package bink2dec

/*
// Upstream also builds with -fno-math-errno -fno-signed-zeros -ffp-contract=off, which cgo
// does not allow; on amd64 without -march there is no FMA, so contraction cannot happen.
#cgo CFLAGS: -std=c99 -O2 -w
#cgo !windows LDFLAGS: -lm -lpthread
#cgo windows LDFLAGS: -lm
#include <stdlib.h>
#include "bink2.h"
*/
import "C"

import (
	"errors"
	"fmt"
	"io"
	"unsafe"

	"github.com/xypwn/filediver/bink"
)

func init() { bink.OpenBink2 = Open }

const (
	stMore  = C.BINK2_MORE
	stLast  = C.BINK2_LAST
	stError = -1
)

type decoder struct {
	b       C.bink2
	mem     unsafe.Pointer // libbink2 reads from this C copy of the file; freed in Close
	w, h    int
	frames  int
	started bool // a frame has been decoded
	pending bool // Seek decoded a frame that Next has not given yet
	last    bool // the decoded frame is the last one
}

// Open opens a Bink 2 file held in memory.
func Open(file []byte) (bink.VideoDecoder, error) {
	if len(file) < 4 || string(file[:3]) != "KB2" {
		return nil, errors.New("bink2: not a Bink 2 file")
	}
	mem := C.CBytes(file)
	b := C.bink2_open_memory((*C.uchar)(mem), C.ulong(len(file)))
	if b == nil {
		C.free(mem)
		return nil, fmt.Errorf("bink2: libbink2 cannot open this KB2%c file", file[3])
	}
	var w, h, flags, frame, count C.ulong
	C.bink2_info_video(b, &w, &h, &flags)
	C.bink2_info_all(b, &frame, &count, nil)
	if w == 0 || h == 0 || count == 0 {
		C.bink2_close(b)
		C.free(mem)
		return nil, errors.New("bink2: video has no pictures")
	}
	C.bink2_enable_video(b, 1)
	for t := 0; t < 7; t++ { // pictures only; missing tracks give an error we ignore
		C.bink2_enable_audio(b, C.uchar(t), 0)
	}
	return &decoder{b: b, mem: mem, w: int(w), h: int(h), frames: int(count)}, nil
}

func (d *decoder) Size() (int, int) { return d.w, d.h }
func (d *decoder) Frames() int      { return d.frames }

func (d *decoder) Seek(n int) (int, error) {
	if d.b == nil {
		return 0, errors.New("bink2: decoder closed")
	}
	if n < 0 {
		n = 0
	}
	st := int(C.bink2_seek_keyframe(d.b, C.ulong(n)))
	if st == stError {
		d.started, d.pending = false, false
		return 0, errors.New("bink2: seek failed")
	}
	var frame C.ulong
	C.bink2_info_all(d.b, &frame, nil, nil)
	d.started, d.pending, d.last = true, true, st == stLast
	return int(frame), nil
}

func (d *decoder) Next(rgb []byte) error {
	if d.b == nil {
		return errors.New("bink2: decoder closed")
	}
	if d.pending {
		d.pending = false
		return d.copy(rgb)
	}
	if d.started && d.last {
		return io.EOF
	}
	var st int
	if !d.started {
		st = int(C.bink2_first(d.b))
		d.started = true
	} else {
		st = int(C.bink2_next(d.b))
	}
	switch st {
	case stMore, stLast:
		d.last = st == stLast
		return d.copy(rgb)
	case stError:
		return errors.New("bink2: frame decode failed")
	default: // decode_frame gives only MORE, LAST or ERROR
		return fmt.Errorf("bink2: unexpected decoder status %v", st)
	}
}

func (d *decoder) copy(rgb []byte) error {
	n := d.w * d.h * 3
	if len(rgb) < n {
		return errors.New("bink2: picture buffer too small")
	}
	p := C.bink2_get_video(d.b)
	if p == nil {
		return errors.New("bink2: frame not available")
	}
	copy(rgb[:n], unsafe.Slice((*byte)(unsafe.Pointer(p)), n))
	return nil
}

func (d *decoder) Close() {
	if d.b != nil {
		C.bink2_close(d.b)
		d.b = nil
	}
	if d.mem != nil {
		C.free(d.mem)
		d.mem = nil
	}
}
