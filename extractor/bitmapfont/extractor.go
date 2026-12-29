// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

// Package bitmapfont exports the bitmap fonts of Helldivers 1 (FORK.md 130).
package bitmapfont

import (
	"bytes"
	"fmt"
	"path/filepath"

	"github.com/xypwn/filediver/extractor"
	"github.com/xypwn/filediver/extractor/texture"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/bitmapfont"
)

// Extract writes a font as .font.fnt (BMFont text format) with its glyphs as .font.png.
func Extract(ctx *extractor.Context) error {
	id := ctx.FileID()
	b, err := ctx.Read(id, stingray.DataMain)
	if err != nil {
		return err
	}
	font, err := bitmapfont.Load(b)
	if err != nil {
		return err
	}
	picture, err := texture.ConvertToPNGData(ctx, stingray.NewFileID(id.Name, stingray.Sum("texture")))
	if err != nil {
		return fmt.Errorf("the font's texture: %w", err)
	}
	out, err := ctx.CreateFile(".font.png")
	if err != nil {
		return err
	}
	if _, err := out.Write(picture); err != nil {
		out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	name := ctx.LookupHash(id.Name)
	var fnt bytes.Buffer
	if err := font.WriteFNT(&fnt, name, filepath.Base(name)+".font.png"); err != nil {
		return err
	}
	out, err = ctx.CreateFile(".font.fnt")
	if err != nil {
		return err
	}
	defer out.Close()
	_, err = out.Write(fnt.Bytes())
	return err
}
