// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package previews

import (
	"bytes"
	"io"
	"sync/atomic"

	"github.com/ebitengine/oto/v3"
	"github.com/xypwn/filediver/cmd/filediver-gui/ioutils"
)

// pcmBytesPerSample is one sample frame of the players' PCM: float32 stereo, the
// format of the oto context.
const pcmBytesPerSample = 4 * 2

// pcmPlayer plays one buffer of interleaved stereo float32 PCM (the Wwise sound
// preview and the sound of a video).
type pcmPlayer struct {
	*oto.Player
	read *atomic.Int64 // bytes the player has read so far
}

// newPCMPlayer makes a paused player for pcm. read counts the bytes it reads; the
// caller may keep it to know the position after the player is gone.
func newPCMPlayer(ctx *oto.Context, pcm []byte, read *atomic.Int64, bufferSize int) *pcmPlayer {
	p := ctx.NewPlayer(ioutils.NewTrackingReadSeeker(bytes.NewReader(pcm), read))
	p.SetBufferSize(bufferSize)
	return &pcmPlayer{Player: p, read: read}
}

// position returns the byte offset being heard: what was read minus what is still
// buffered.
func (p *pcmPlayer) position() int64 {
	return p.read.Load() - int64(p.BufferedSize())
}

// seek moves to byte offset pos, rounded down to a whole sample frame.
func (p *pcmPlayer) seek(pos int64) error {
	pos = max(pos, 0) / pcmBytesPerSample * pcmBytesPerSample
	_, err := p.Seek(pos, io.SeekStart)
	return err
}

// setVolume sets the volume from a 0-100 percentage; muted plays silence.
func (p *pcmPlayer) setVolume(percent float32, muted bool) {
	v := float64(percent / 100)
	if muted {
		v = 0
	}
	p.SetVolume(v)
}
