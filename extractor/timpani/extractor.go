// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

// Package timpani exports the sounds of the first Helldivers game.
package timpani

import (
	"github.com/xypwn/filediver/extractor"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/timpani"
)

// ExtractBank writes a bank's sounds into a folder, as the game
// stores them: .ogg, or .wav for the uncompressed ones.
func ExtractBank(ctx *extractor.Context) error {
	main, err := ctx.Read(ctx.FileID(), stingray.DataMain)
	if err != nil {
		return err
	}
	var stream []byte
	if ctx.Exists(ctx.FileID(), stingray.DataStream) {
		if stream, err = ctx.Read(ctx.FileID(), stingray.DataStream); err != nil {
			return err
		}
	}
	sounds, err := timpani.LoadBank(main, stream)
	if err != nil {
		return err
	}
	for i := range sounds {
		if err := writeSound(ctx, &sounds[i]); err != nil {
			return err
		}
	}
	return nil
}

func writeSound(ctx *extractor.Context, s *timpani.Sound) error {
	out, err := ctx.CreateFile(".timpani_bank.dir/" + ctx.LookupHash(s.Name) + s.Ext())
	if err != nil {
		return err
	}
	if _, err := s.WriteTo(out); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}
