// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package picture

import (
	"bufio"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/font"
	"github.com/xypwn/filediver/stingray/texture_atlas"
)

func TestLetters(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 3, 1))
	copy(img.Pix, []uint8{0, 255, 10, 10, 255, 200, 10, 200, 128, 0, 255, 128})
	out, ok := Letters(img, "content/fonts/x_msdf")
	if !ok || out.Pix[3] != 0 || out.Pix[7] != 255 || out.Pix[11] != 128 {
		t.Errorf("%v %v", ok, out.Pix)
	}
}

// TestGameFiles finds and cuts up the pictures of every font and atlas in
// PICTURE_TEST_DIR/<type hash>/<name hash>[.stream|.gpu] (own files, never in the repository).
func TestGameFiles(t *testing.T) {
	dir := os.Getenv("PICTURE_TEST_DIR")
	if dir == "" {
		t.Skip("PICTURE_TEST_DIR not set")
	}
	read := func(id stingray.FileID, part stingray.DataType) ([]byte, error) {
		return os.ReadFile(filepath.Join(dir, fmt.Sprintf("%016x", id.Type.Value), fmt.Sprintf("%016x", id.Name.Value)) + [3]string{"", ".stream", ".gpu"}[part])
	}
	names := map[stingray.Hash]string{}
	if f, err := os.Open("../../hashes/hashes.txt"); err == nil {
		for s := bufio.NewScanner(f); s.Scan(); {
			names[stingray.Sum(s.Text())] = s.Text()
		}
		f.Close()
	}
	list := func(typ string) (out []stingray.Hash) {
		files, _ := filepath.Glob(filepath.Join(dir, fmt.Sprintf("%016x", stingray.Sum(typ).Value), "*"))
		for _, f := range files {
			var h stingray.Hash
			fmt.Sscanf(filepath.Base(f), "%x", &h.Value)
			out = append(out, h)
		}
		return out
	}
	for _, h := range list("font") {
		b, err := read(stingray.NewFileID(h, stingray.Sum("font")), stingray.DataMain)
		if err != nil {
			t.Fatal(err)
		}
		f, err := font.Load(b)
		if err != nil {
			t.Error(h, err)
			continue
		}
		tex, err := FontTexture(read, h, names[h], f)
		if err != nil {
			t.Error(names[h], h, f.Width, f.Height, err)
			continue
		}
		img, err := Texture(read, tex)
		if err != nil {
			t.Error(names[h], err)
			continue
		}
		pic, field := Letters(img, names[tex])
		if field != isDistanceField(img) {
			t.Errorf("%v: distance field by name %v, by content %v", names[h], field, !field)
		}
		outside, empty := 0, 0
		for _, g := range f.Glyphs {
			r := image.Rect(int(g.X), int(g.Y), int(g.X+g.Width), int(g.Y+g.Height))
			if !r.In(pic.Rect) {
				outside++
			}
			ink := false
			for y := r.Min.Y; y < r.Max.Y && !ink; y++ {
				for x := r.Min.X; x < r.Max.X; x++ {
					if pic.NRGBAAt(x, y).A > 100 {
						ink = true
						break
					}
				}
			}
			if !ink {
				empty++
			}
		}
		t.Logf("%v: %v x %v, %v glyphs, %v outside, %v without ink, distance field %v, base %v line %v asc %v", names[h], f.Width, f.Height, len(f.Glyphs), outside, empty, field, f.Base(), f.LineHeight, f.Ascent)
		if outside > 0 {
			t.Error("glyphs outside the picture")
		}
		if out := os.Getenv("PICTURE_TEST_OUT"); out != "" {
			w, _ := os.Create(filepath.Join(out, h.String()+".png"))
			png.Encode(w, pic)
			w.Close()
		}
	}
	for _, h := range list("texture_atlas") {
		b, _ := read(stingray.NewFileID(h, stingray.Sum("texture_atlas")), stingray.DataMain)
		pics, err := texture_atlas.Load(b)
		if err != nil {
			t.Fatal(err)
		}
		sizes, bad, named := map[stingray.Hash]image.Point{}, 0, 0
		for _, p := range pics {
			if _, ok := sizes[p.Atlas]; !ok {
				w, h := textureSize(read, p.Atlas)
				sizes[p.Atlas] = image.Pt(w, h)
			}
			if s := p.Rect(sizes[p.Atlas]).Size(); s != image.Pt(p.Width, p.Height) {
				bad++
			}
			if names[p.Name] != "" {
				named++
			}
		}
		t.Logf("%v: %v pictures in %v textures, %v of another size, %v named", names[h], len(pics), len(sizes), bad, named)
	}
}
