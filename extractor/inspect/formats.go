// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package inspect

// Real export formats for types that had none (FORK.md 102). Each also writes the
// readable report, so nothing that was in the report export is lost.

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"

	"github.com/xypwn/filediver/extractor"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/config"
)

func writeBytes(ctx *extractor.Context, suffix string, b []byte) error {
	out, err := ctx.CreateFile(suffix)
	if err != nil {
		return err
	}
	if _, err := out.Write(b); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// ExtractConfigJSON writes a compiled config / render_config as indented JSON (.TYPE.json),
// keys in the file's order. A file that does not read as a config tree falls back to the
// raw data and the report.
func ExtractConfigJSON(typ string) extractor.ExtractFunc {
	return func(ctx *extractor.Context) error {
		main, err := ctx.Read(ctx.FileID(), stingray.DataMain)
		if err != nil {
			return err
		}
		v, err := config.Decode(main)
		if err != nil {
			return ExtractRawWithReport(typ)(ctx)
		}
		js, err := config.MarshalIndent(v)
		if err != nil {
			return err
		}
		return writeBytes(ctx, "."+typ+".json", append(js, '\n'))
	}
}

// Cursor reads a mouse_cursor: width u32, height u32, two zero words, the pixel byte count
// u32, then width x height RGBA pixels.
func Cursor(main []byte) (*image.NRGBA, error) {
	if len(main) < 20 {
		return nil, errors.New("too short for a cursor")
	}
	w := binary.LittleEndian.Uint32(main)
	h := binary.LittleEndian.Uint32(main[4:])
	n := binary.LittleEndian.Uint32(main[16:])
	if w == 0 || h == 0 || w > 1024 || h > 1024 || uint64(n) != uint64(w)*uint64(h)*4 || len(main) < 20+int(n) {
		return nil, fmt.Errorf("unexpected cursor header %vx%v, %v bytes", w, h, n)
	}
	img := image.NewNRGBA(image.Rect(0, 0, int(w), int(h)))
	copy(img.Pix, main[20:20+n])
	return img, nil
}

// ExtractCursorPNG writes a mouse_cursor as .png.
func ExtractCursorPNG(ctx *extractor.Context) error {
	main, err := ctx.Read(ctx.FileID(), stingray.DataMain)
	if err != nil {
		return err
	}
	img, err := Cursor(main)
	if err != nil {
		return ExtractRawWithReport("mouse_cursor")(ctx)
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		return err
	}
	return writeBytes(ctx, ".png", b.Bytes())
}

// EmbeddedFont is one TrueType / OpenType font found inside a file.
type EmbeddedFont struct {
	Offset int
	Data   []byte
	OTF    bool // CFF outlines ("OTTO"); else TrueType
}

// FindFonts finds whole sfnt fonts (TrueType 0x00010000 or OpenType "OTTO") in b: a
// header whose table directory is sorted, in bounds and holds a head table. The font's
// length is the end of its furthest table.
func FindFonts(b []byte) []EmbeddedFont {
	var out []EmbeddedFont
	for off := 0; off+12 <= len(b); off += 4 {
		tag := binary.BigEndian.Uint32(b[off:])
		if tag != 0x00010000 && tag != 0x4f54544f { // "OTTO"
			continue
		}
		n := int(binary.BigEndian.Uint16(b[off+4:]))
		if n < 4 || n > 64 || off+12+16*n > len(b) {
			continue
		}
		end, ok, head := 0, true, false
		prev := ""
		for i := 0; i < n && ok; i++ {
			e := b[off+12+16*i:]
			name := string(e[:4])
			for _, c := range []byte(name) {
				if c < 0x20 || c > 0x7e {
					ok = false
				}
			}
			if name <= prev {
				ok = false // tables are sorted by tag
			}
			prev = name
			head = head || name == "head"
			to := int(binary.BigEndian.Uint32(e[8:]))
			tl := int(binary.BigEndian.Uint32(e[12:]))
			if to < 12+16*n || tl < 0 || off+to+tl > len(b) || to+tl < to {
				ok = false
			}
			end = max(end, to+tl)
		}
		if !ok || !head {
			continue
		}
		out = append(out, EmbeddedFont{Offset: off, Data: b[off : off+end], OTF: tag == 0x4f54544f})
		off += (end &^ 3) - 4 // skip past this font
	}
	return out
}

// ExtractRuntimeFont writes every TrueType / OpenType font inside a runtime_font as .N.ttf or
// .N.otf, plus the report.
func ExtractRuntimeFont(ctx *extractor.Context) error {
	main, err := ctx.Read(ctx.FileID(), stingray.DataMain)
	if err != nil {
		return err
	}
	fonts := FindFonts(main)
	for i, f := range fonts {
		ext := ".ttf"
		if f.OTF {
			ext = ".otf"
		}
		if err := writeBytes(ctx, fmt.Sprintf(".%d%v", i, ext), f.Data); err != nil {
			return err
		}
	}
	if len(fonts) == 0 {
		return ExtractRawWithReport("runtime_font")(ctx)
	}
	return writeReport(ctx, "runtime_font")
}

// FindDXBC finds whole DXBC shader containers ("DXBC", 16-byte checksum, u32 1, u32 total size).
func FindDXBC(b []byte) [][]byte {
	var out [][]byte
	for off := 0; off+32 <= len(b); {
		i := bytes.Index(b[off:], []byte("DXBC"))
		if i < 0 {
			break
		}
		at := off + i
		if at+32 <= len(b) && binary.LittleEndian.Uint32(b[at+20:]) == 1 {
			size := int(binary.LittleEndian.Uint32(b[at+24:]))
			if size >= 32 && at+size <= len(b) {
				out = append(out, b[at:at+size])
				off = at + size
				continue
			}
		}
		off = at + 4
	}
	return out
}

// ExtractShaderLibrary writes the raw data, every DXBC shader inside it as .N.dxbc (for
// outside disassemblers such as the DirectX shader compiler), and the report.
func ExtractShaderLibrary(raw extractor.ExtractFunc, typ string) extractor.ExtractFunc {
	return func(ctx *extractor.Context) error {
		if err := raw(ctx); err != nil {
			return fmt.Errorf("raw data: %w", err)
		}
		n := 0
		for _, part := range []stingray.DataType{stingray.DataMain, stingray.DataGPU, stingray.DataStream} {
			if !ctx.Exists(ctx.FileID(), part) {
				continue
			}
			b, err := ctx.Read(ctx.FileID(), part)
			if err != nil {
				return err
			}
			for _, sh := range FindDXBC(b) {
				if err := writeBytes(ctx, fmt.Sprintf(".%d.dxbc", n), sh); err != nil {
					return err
				}
				n++
			}
		}
		return writeReport(ctx, typ)
	}
}

// ExtractWwiseDepJSON writes a wwise_dep (the sound bank a file links to) as JSON.
func ExtractWwiseDepJSON(ctx *extractor.Context) error {
	main, err := ctx.Read(ctx.FileID(), stingray.DataMain)
	if err != nil {
		return err
	}
	if len(main) < 9 {
		return ExtractRawWithReport("wwise_dep")(ctx)
	}
	l := int(binary.LittleEndian.Uint32(main[4:]))
	if l < 1 || 8+l > len(main) {
		return ExtractRawWithReport("wwise_dep")(ctx)
	}
	path := string(bytes.TrimRight(main[8:8+l], "\x00"))
	out := struct {
		Bank     string `json:"bank"`
		BankFile string `json:"bank_file"`
	}{path, stingray.Sum(path).String() + ".wwise_bank"}
	if name, ok := ctx.Hashes()[stingray.Sum(path)]; ok {
		out.BankFile = name + ".wwise_bank"
	}
	js, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		return err
	}
	return writeBytes(ctx, ".wwise_dep.json", append(js, '\n'))
}
