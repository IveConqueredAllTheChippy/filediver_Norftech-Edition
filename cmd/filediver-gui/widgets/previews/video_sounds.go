// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package previews

import (
	"fmt"
	"time"

	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/videosound"
)

// findVideoSounds lists Wwise sounds of the video's length (FORK.md item 73;
// how and why: package videosound).
func findVideoSounds(ix *videosound.Index, dd *stingray.DataDir, lookupHash func(stingray.Hash) string, d time.Duration, all bool, progress func(string)) []VideoSound {
	var out []VideoSound
	for _, m := range ix.Find(dd, lookupHash, d, all, progress) {
		m := m
		where := "stream " + lookupHash(m.Stream.Name)
		if m.Stream == (stingray.FileID{}) {
			where = "inside the bank"
		}
		out = append(out, VideoSound{
			Title: fmt.Sprintf("Wwise %v %v (%+.3f s)", m.Bank, m.SourceID, m.Diff.Seconds()),
			Note: fmt.Sprintf("Found by length: this Wwise sound is %.3f s long, the video %.3f s (%+.3f s).\nBank %v, sound object %v, source %v, %v channel(s), %v.\nNo file names the sound of a video, so a sound of the same length may also be a different one.",
				m.Duration.Seconds(), d.Seconds(), m.Diff.Seconds(), m.Bank, m.Object, m.SourceID, m.Channels, where),
			Track: -1,
			Wem:   func() ([]byte, error) { return m.Source.Wem(dd) },
		})
	}
	return out
}
