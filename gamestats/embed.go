// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package gamestats

import (
	"bytes"
	"compress/gzip"
	_ "embed"
)

// stats-history.tsv.gz: the catalogues of every archived build from 2024-02-08 on, led by the
// August 2023 pre-release build ("gamestats cat -game ... -save"), as plain text (value runs
// per stat), made locally with "gamestats cats" and "gamestats merge -linkids -resolve". It
// holds stats only, no table and no key, so users need neither the key nor an archive to
// compare past builds.
//
//go:embed data/stats-history.tsv.gz
var embeddedHistory []byte

// EmbeddedHistory loads the shipped history (about a second; call it in the background).
func EmbeddedHistory() (*History, error) {
	zr, err := gzip.NewReader(bytes.NewReader(embeddedHistory))
	if err != nil {
		return nil, err
	}
	return ReadHistory(zr)
}
