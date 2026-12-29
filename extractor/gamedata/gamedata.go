// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

// Package gamedata exports the file types that used to come out raw: fonts and texture
// atlases as pictures and tables, camera shakes in plain words, list files as .tsv and
// Havok data as .json (FORK.md 212-215).
package gamedata

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"path"
	"strings"

	"github.com/xypwn/filediver/extractor"
	extr_inspect "github.com/xypwn/filediver/extractor/inspect"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/camera_shake"
	"github.com/xypwn/filediver/stingray/font"
	"github.com/xypwn/filediver/stingray/havok"
	"github.com/xypwn/filediver/stingray/picture"
	"github.com/xypwn/filediver/stingray/tables"
	"github.com/xypwn/filediver/stingray/texture_atlas"
)

func writeFile(ctx *extractor.Context, suffix string, b []byte) error {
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

func writeJSON(ctx *extractor.Context, suffix string, v any) error {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return err
	}
	return writeFile(ctx, suffix, b.Bytes())
}

func writePNG(ctx *extractor.Context, suffix string, img image.Image) error {
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		return err
	}
	return writeFile(ctx, suffix, b.Bytes())
}

func names(ctx *extractor.Context) tables.Names {
	return tables.Names{Hash: ctx.LookupHash, Thin: ctx.LookupThinHash}
}

// Tables writes a list file as one .tsv per table. raw also runs, before it, for types that
// are only partly understood; a file that cannot be read comes out raw with the report.
func Tables(typ string, raw extractor.ExtractFunc, alwaysRaw bool) extractor.ExtractFunc {
	return func(ctx *extractor.Context) error {
		main, err := ctx.Read(ctx.FileID(), stingray.DataMain)
		if err != nil {
			return err
		}
		list, err := tables.Read(typ, main, names(ctx))
		if err != nil {
			ctx.Warnf("not read as a table (%v); writing the raw data and a report", err)
			return extr_inspect.WithReport(raw, typ)(ctx)
		}
		if alwaysRaw {
			if err := extr_inspect.WithReport(raw, typ)(ctx); err != nil {
				return err
			}
		}
		for _, t := range list {
			suffix := "." + typ + ".tsv"
			if len(list) > 1 {
				suffix = "." + typ + "." + t.Name + ".tsv"
			}
			out, err := ctx.CreateFile(suffix)
			if err != nil {
				return err
			}
			if err := t.WriteTSV(out); err != nil {
				out.Close()
				return err
			}
			if err := out.Close(); err != nil {
				return err
			}
		}
		return nil
	}
}

// Havok writes every Havok tagfile inside a file as JSON with all its fields named.
func Havok(typ string, raw extractor.ExtractFunc) extractor.ExtractFunc {
	return func(ctx *extractor.Context) error {
		main, err := ctx.Read(ctx.FileID(), stingray.DataMain)
		if err != nil {
			return err
		}
		n := 0
		for _, off := range havok.Find(main) {
			f, err := havok.Open(main, off)
			if err != nil {
				ctx.Warnf("Havok data at %#x left out: %v", off, err)
				continue
			}
			class := "data"
			if r, ok := f.Root(); ok {
				class = className(f.TypeName(r.Type))
			}
			out, err := ctx.CreateFile(fmt.Sprintf(".%v.%v-%v.json", typ, n, class))
			if err != nil {
				return err
			}
			if err := f.WriteJSON(out); err != nil {
				out.Close()
				return fmt.Errorf("Havok data at %#x: %w", off, err)
			}
			if err := out.Close(); err != nil {
				return err
			}
			n++
		}
		if n == 0 {
			return extr_inspect.WithReport(raw, typ)(ctx)
		}
		return nil
	}
}

// className makes a class name usable in a file name: hkArray<hknpMaterial,...> gives hknpMaterial.
func className(s string) string {
	if a, b, ok := strings.Cut(s, "<"); ok && a == "hkArray" {
		s, _, _ = strings.Cut(b, ",")
	}
	return strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' {
			return r
		}
		return -1
	}, s)
}

// Both runs two exports for one file.
func Both(a, b extractor.ExtractFunc) extractor.ExtractFunc {
	return func(ctx *extractor.Context) error {
		if err := a(ctx); err != nil {
			return err
		}
		return b(ctx)
	}
}

type jsonChannel struct {
	Channel   string  `json:"channel"`
	Strength  float32 `json:"strength"`
	Unit      string  `json:"unit"`
	Frequency float32 `json:"frequency_hz"`
	Wave      string  `json:"wave"`
	FromStart bool    `json:"starts_with_the_shake"`
}

type jsonEnvelope struct {
	Attack  float32 `json:"attack_s"`
	Decay   float32 `json:"decay_s"`
	Sustain float32 `json:"sustain_level"`
	Release float32 `json:"release_s"`
}

// CameraShake writes a camera shake as text in plain words and as JSON with every value.
func CameraShake(ctx *extractor.Context) error {
	main, err := ctx.Read(ctx.FileID(), stingray.DataMain)
	if err != nil {
		return err
	}
	s, err := camera_shake.Load(main)
	if err != nil {
		return err
	}
	name := ctx.LookupHash(ctx.FileID().Name)
	if err := writeFile(ctx, ".camera_shake.txt", []byte(name+"\n\n"+strings.Join(s.Describe(), "\n")+"\n")); err != nil {
		return err
	}
	var out struct {
		Name        string        `json:"name"`
		Description []string      `json:"description"`
		Channels    []jsonChannel `json:"channels"`
		Envelope    jsonEnvelope  `json:"envelope"`
		Length      float32       `json:"length_s"`
		Falloff     float32       `json:"distance_falloff_power"`
		TurnTo      bool          `json:"turned_toward_source"`
		Endless     bool          `json:"endless"`
		Delay       bool          `json:"delayed_by_speed_of_sound"`
		Rumble      struct {
			Mode   uint32         `json:"mode"`
			Motors []jsonEnvelope `json:"envelopes"`
			Pulse  [2]float32     `json:"pulse_hz"`
			Phase  [2]float32     `json:"phase"`
			Power  [2]float32     `json:"strength"`
		} `json:"controller_rumble"`
	}
	env := func(e camera_shake.Envelope) jsonEnvelope { return jsonEnvelope(e) }
	out.Name, out.Description, out.Envelope, out.Length, out.Falloff = name, s.Describe(), env(s.Envelope), s.Length, s.Falloff
	out.TurnTo, out.Endless, out.Delay = s.TurnToSource != 0, s.Endless != 0, s.DelayByDistance != 0
	for i, c := range s.Channels {
		unit := "radians"
		if i >= 3 {
			unit = "metres"
		}
		out.Channels = append(out.Channels, jsonChannel{camera_shake.ChannelNames[i], c.Strength, unit, c.Frequency, c.Wave.String(), c.FromStart == 1})
	}
	r := s.Rumble
	out.Rumble.Mode, out.Rumble.Pulse, out.Rumble.Phase, out.Rumble.Power = r.Mode, r.PulseFrequency, r.Phase, r.Strength
	out.Rumble.Motors = []jsonEnvelope{env(r.Envelopes[0]), env(r.Envelopes[1])}
	return writeJSON(ctx, ".camera_shake.json", out)
}

type jsonGlyph struct {
	Char    string  `json:"char"`
	Code    int32   `json:"code"`
	X       float32 `json:"x"`
	Y       float32 `json:"y"`
	W       float32 `json:"width"`
	H       float32 `json:"height"`
	XOff    float32 `json:"x_offset"`
	YOff    float32 `json:"y_offset"`
	Advance float32 `json:"advance"`
}

// Font writes a font as a picture of all letters (.png), an AngelCode BMFont table that game
// engines and font tools open (.fnt) and a full list (.json); with the setting on, also one
// picture per character.
func Font(ctx *extractor.Context) error {
	id := ctx.FileID()
	main, err := ctx.Read(id, stingray.DataMain)
	if err != nil {
		return err
	}
	f, err := font.Load(main)
	if f == nil {
		return err
	}
	if err != nil {
		ctx.Warnf("%v", err)
	}
	name := ctx.Hashes()[id.Name]
	var img *image.NRGBA
	texture, field := "", false
	if len(f.Glyphs) > 0 {
		if h, err := picture.FontTexture(ctx.Read, id.Name, name, f); err != nil {
			ctx.Warnf("%v; writing only the character table", err)
		} else if raw, err := picture.Texture(ctx.Read, h); err != nil {
			ctx.Warnf("the font's picture did not read: %v", err)
		} else {
			texture = ctx.LookupHash(h)
			img, field = picture.Letters(raw, texture)
		}
	}
	out := struct {
		Name       string      `json:"name"`
		Texture    string      `json:"texture"`
		Field      bool        `json:"texture_is_distance_field"`
		Size       float32     `json:"size"`
		LineHeight float32     `json:"line_height"`
		Width      int         `json:"picture_width"`
		Height     int         `json:"picture_height"`
		Glyphs     []jsonGlyph `json:"characters"`
		Kerning    []any       `json:"kerning"`
	}{ctx.LookupHash(id.Name), texture, field, f.Size, f.LineHeight, f.Width, f.Height, []jsonGlyph{}, []any{}}
	for _, g := range f.Glyphs {
		out.Glyphs = append(out.Glyphs, jsonGlyph{string(g.Rune), g.Rune, g.X, g.Y, g.Width, g.Height, g.XOff, g.YOff, g.Advance})
	}
	for _, k := range f.Kerning {
		out.Kerning = append(out.Kerning, struct {
			Left     string  `json:"left"`
			Right    string  `json:"right"`
			Distance float32 `json:"distance"`
		}{string(k.Left), string(k.Right), k.Distance})
	}
	if err := writeJSON(ctx, ".font.json", out); err != nil {
		return err
	}
	if len(f.Glyphs) == 0 {
		return nil // a placeholder; the real letters are in the font of a language
	}
	short := path.Base(ctx.LookupHash(id.Name))
	if err := writeFile(ctx, ".fnt", BMFont(f, short, short+".font.png")); err != nil {
		return err
	}
	if img == nil {
		return nil
	}
	if err := writePNG(ctx, ".font.png", img); err != nil {
		return err
	}
	if !ctx.Config().Font.Characters {
		return nil
	}
	for _, g := range f.Glyphs {
		r := image.Rect(int(g.X), int(g.Y), int(g.X+g.Width), int(g.Y+g.Height)).Intersect(img.Rect)
		if r.Empty() {
			continue
		}
		if err := writePNG(ctx, fmt.Sprintf(".font/U+%04X.png", g.Rune), img.SubImage(r)); err != nil {
			return err
		}
	}
	return nil
}

// BMFont gives a font's table in AngelCode's text format.
func BMFont(f *font.Font, face, page string) []byte {
	var b bytes.Buffer
	n := func(v float32) string { return fmt.Sprint(int(roundHalfUp(v))) }
	base := f.Base()
	fmt.Fprintf(&b, "info face=%q size=%v bold=0 italic=0 charset=\"\" unicode=1 stretchH=100 smooth=1 aa=1 padding=0,0,0,0 spacing=0,0\n", face, n(f.Size))
	fmt.Fprintf(&b, "common lineHeight=%v base=%v scaleW=%v scaleH=%v pages=1 packed=0\n", n(f.LineHeight), n(base), f.Width, f.Height)
	fmt.Fprintf(&b, "page id=0 file=%q\nchars count=%v\n", page, len(f.Glyphs))
	for _, g := range f.Glyphs {
		fmt.Fprintf(&b, "char id=%v x=%v y=%v width=%v height=%v xoffset=%v yoffset=%v xadvance=%v page=0 chnl=15\n",
			g.Rune, n(g.X), n(g.Y), n(g.Width), n(g.Height), n(g.XOff), n(base+g.YOff), n(g.Advance))
	}
	if len(f.Kerning) > 0 {
		fmt.Fprintf(&b, "kernings count=%v\n", len(f.Kerning))
		for _, k := range f.Kerning {
			fmt.Fprintf(&b, "kerning first=%v second=%v amount=%v\n", k.Left, k.Right, n(k.Distance))
		}
	}
	return b.Bytes()
}

func roundHalfUp(v float32) float32 {
	if v < 0 {
		return -float32(int(-v + 0.5))
	}
	return float32(int(v + 0.5))
}

// Atlas writes every small picture of a texture atlas as its own .png and a list of them.
func Atlas(ctx *extractor.Context) error {
	main, err := ctx.Read(ctx.FileID(), stingray.DataMain)
	if err != nil {
		return err
	}
	pics, err := texture_atlas.Load(main)
	if err != nil {
		return err
	}
	var list bytes.Buffer
	list.WriteString("picture\ttexture\twidth\theight\tx\ty\tfile\n")
	textures := map[stingray.Hash]*image.NRGBA{}
	taken := map[string]bool{}
	for i, p := range pics {
		if err := ctx.Ctx().Err(); err != nil {
			return err
		}
		img, ok := textures[p.Atlas]
		if !ok {
			img, err = picture.Texture(ctx.Read, p.Atlas)
			if err != nil {
				ctx.Warnf("texture %v: %v", ctx.LookupHash(p.Atlas), err)
			}
			textures[p.Atlas] = img
		}
		file, x, y := "", "", ""
		if img != nil {
			r := p.Rect(img.Rect.Size())
			x, y = fmt.Sprint(r.Min.X), fmt.Sprint(r.Min.Y)
			if !r.Empty() {
				file = path.Base(ctx.LookupHash(p.Name))
				if taken[strings.ToLower(file)] {
					file += "-" + p.Name.String()
				}
				taken[strings.ToLower(file)] = true
				if err := writePNG(ctx, ".texture_atlas/"+file+".png", img.SubImage(r)); err != nil {
					return err
				}
				file += ".png"
			}
		}
		fmt.Fprintf(&list, "%v\t%v\t%v\t%v\t%v\t%v\t%v\n", ctx.LookupHash(p.Name), ctx.LookupHash(p.Atlas), p.Width, p.Height, x, y, file)
		if i%50 == 0 {
			ctx.Statusf("Cutting out pictures %v/%v", i, len(pics))
		}
	}
	return writeFile(ctx, ".texture_atlas.tsv", list.Bytes())
}
