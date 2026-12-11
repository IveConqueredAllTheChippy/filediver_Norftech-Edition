// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package main

import (
	"context"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/xypwn/filediver/decals"
	"github.com/xypwn/filediver/stingray"
)

func TestGridFileTile(t *testing.T) {
	n := stingray.Sum("content/x")
	lv, pf := gridFileTile(stingray.NewFileID(n, levelTypeHash)), gridFileTile(stingray.NewFileID(n, prefabTypeHash))
	if lv == pf || lv == n {
		t.Fatal("tiles of one name must differ by type")
	}
}

func TestScaleNRGBA(t *testing.T) {
	src := image.NewNRGBA(image.Rect(0, 0, 1000, 10))
	for x := range 1000 {
		for y := range 10 {
			src.SetNRGBA(x, y, color.NRGBA{200, 100, 50, 255})
		}
	}
	out := scaleNRGBA(src, 256)
	if b := out.Bounds(); b.Dx() > 256 || b.Dx() < 200 || b.Dy() < 1 {
		t.Fatalf("size %v", b)
	}
	if c := out.NRGBAAt(0, 0); c != (color.NRGBA{200, 100, 50, 255}) {
		t.Fatalf("colour %v", c)
	}
	if small := scaleNRGBA(image.NewNRGBA(image.Rect(0, 0, 16, 16)), 256); small.Bounds().Dx() != 16 {
		t.Fatal("small pictures keep their size")
	}
}

// TestDecalsRealData reads a game data folder (FILEDIVER_TEST_DATA): finds its
// decal sheets and decodes each one's tile picture.
func TestDecalsRealData(t *testing.T) {
	dir := os.Getenv("FILEDIVER_TEST_DATA")
	if dir == "" {
		t.Skip("FILEDIVER_TEST_DATA not set")
	}
	dd, err := stingray.OpenDataDir(context.Background(), dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	idx, err := decals.Scan(context.Background(), dd.Files, ddReader(dd), decals.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(idx.Sheets) == 0 {
		t.Fatal("no decal sheets")
	}
	for _, s := range idx.Sheets {
		img, err := decodeTextureThumb(dd, stingray.NewFileID(s.Texture, textureTypeHash), decalTileSize)
		if err != nil {
			t.Errorf("%v: %v", s.Texture, err)
			continue
		}
		t.Logf("%v: %v, %d materials, %d units", s.Texture, img.Bounds().Size(), len(s.Materials), len(s.Units))
		if out := os.Getenv("FILEDIVER_TEST_OUT"); out != "" {
			f, err := os.Create(filepath.Join(out, s.Texture.String()+".png"))
			if err == nil {
				png.Encode(f, img)
				f.Close()
			}
		}
	}
}
