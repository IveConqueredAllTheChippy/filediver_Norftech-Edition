// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package inspect

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"strings"

	"github.com/xypwn/filediver/stingray"
)

var errShort = errors.New("file ends early")

// buf is a bounds-checked little-endian reader over a byte slice.
type buf []byte

func (b buf) ok(off, n int) bool { return off >= 0 && n >= 0 && off+n <= len(b) && off+n >= off }

func (b buf) u8(off int) (uint8, error) {
	if !b.ok(off, 1) {
		return 0, errShort
	}
	return b[off], nil
}

func (b buf) u32(off int) (uint32, error) {
	if !b.ok(off, 4) {
		return 0, errShort
	}
	return binary.LittleEndian.Uint32(b[off:]), nil
}

func (b buf) u32be(off int) (uint32, error) {
	if !b.ok(off, 4) {
		return 0, errShort
	}
	return binary.BigEndian.Uint32(b[off:]), nil
}

func (b buf) u64(off int) (uint64, error) {
	if !b.ok(off, 8) {
		return 0, errShort
	}
	return binary.LittleEndian.Uint64(b[off:]), nil
}

func (b buf) f32(off int) (float32, error) {
	v, err := b.u32(off)
	return math.Float32frombits(v), err
}

// plausibleFloat tells whether bits look like a deliberate float value rather
// than an integer, a hash or padding.
func plausibleFloat(bits uint32) bool {
	if bits == 0 {
		return false
	}
	f := math.Float32frombits(bits)
	if math.IsNaN(float64(f)) || math.IsInf(float64(f), 0) {
		return false
	}
	a := math.Abs(float64(f))
	return a >= 1e-5 && a <= 1e7
}

// FormatFloat prints a float short.
func FormatFloat(f float32) string {
	if math.IsNaN(float64(f)) || math.IsInf(float64(f), 0) {
		return fmt.Sprint(f)
	}
	return strings.TrimSuffix(fmt.Sprintf("%.6g", f), ".000000")
}

// headerNode shows the first bytes as 32-bit rows, with every reading that
// makes sense: integer, float and any name the value resolves to.
func headerNode(main []byte, lk Lookup) *Node {
	b := buf(main)
	n := N("First bytes", fmt.Sprintf("%v rows of 4 bytes", min(headerRows, len(b)/4)))
	n.Note = "generic reading: number, float and name where one fits"
	for i := 0; i < headerRows && b.ok(i*4, 4); i++ {
		off := i * 4
		v, _ := b.u32(off)
		var parts []string
		parts = append(parts, fmt.Sprintf("%02x %02x %02x %02x", main[off], main[off+1], main[off+2], main[off+3]))
		parts = append(parts, fmt.Sprintf("u32 %v", v))
		if plausibleFloat(v) {
			parts = append(parts, "f32 "+FormatFloat(math.Float32frombits(v)))
		}
		if s := fourCC(main[off : off+4]); s != "" {
			parts = append(parts, fmt.Sprintf("text %q", s))
		}
		named := false
		if off%8 == 0 {
			if v64, err := b.u64(off); err == nil {
				if name, ok := lk.hash(stingray.Hash{Value: v64}); ok {
					parts = append(parts, "name "+name)
					named = true
				}
			}
		}
		// The upper half of a 64-bit name is also its thin hash: don't name it twice.
		if off%8 == 4 {
			if v64, err := b.u64(off - 4); err == nil {
				if _, ok := lk.hash(stingray.Hash{Value: v64}); ok {
					parts = append(parts, "(second half of the name above)")
					named = true
				}
			}
		}
		if name, ok := lk.thin(stingray.ThinHash{Value: v}); ok && v > 0xffff && !named {
			parts = append(parts, "thin name "+name)
		}
		n.Add(NO(off, fmt.Sprintf("+0x%02x", off), strings.Join(parts, "  |  ")))
	}
	return n
}

func fourCC(b []byte) string {
	for _, c := range b {
		if c < 0x20 || c > 0x7e {
			return ""
		}
	}
	letters := 0
	for _, c := range b {
		if (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') {
			letters++
		}
	}
	if letters < 2 {
		return ""
	}
	return string(b)
}

func isText(c byte) bool { return (c >= 0x20 && c <= 0x7e) || c == '\t' }

// scanStrings finds runs of printable ASCII.
func scanStrings(b []byte, part stingray.DataType, limit int) []Found {
	var out []Found
	if limit <= 0 {
		return nil
	}
	start := -1
	flush := func(end int) {
		if start < 0 {
			return
		}
		if end-start >= minStrLen {
			s := b[start:end]
			letters := 0
			for _, c := range s {
				if (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') {
					letters++
				}
			}
			// Skip runs that are mostly symbols or digits: those are numbers seen as text.
			if letters*2 >= len(s) {
				if len(s) > 400 {
					s = s[:400]
				}
				out = append(out, Found{Part: part, Offset: int64(start), Text: string(s)})
			}
		}
		start = -1
	}
	for i, c := range b {
		if isText(c) {
			if start < 0 {
				start = i
			}
			continue
		}
		flush(i)
		if len(out) >= limit {
			return out
		}
	}
	flush(len(b))
	return out
}

// scanNames tries every 4-byte position as a 64-bit and a 32-bit hash.
func scanNames(b []byte, lk Lookup, limit int) []Found {
	var out []Found
	for off := 0; off+4 <= len(b) && len(out) < limit; off += 4 {
		if off+8 <= len(b) && lk.Hash != nil {
			v := binary.LittleEndian.Uint64(b[off:])
			// Both halves zero-ish values are counters and offsets, not hashes.
			if v>>32 != 0 && v&0xffffffff != 0 {
				if name, ok := lk.Hash(stingray.Hash{Value: v}); ok {
					out = append(out, Found{Part: stingray.DataMain, Offset: int64(off), Text: name, Kind: "file name"})
					off += 4
					continue
				}
			}
		}
		v := binary.LittleEndian.Uint32(b[off:])
		if v > 0xffff {
			if name, ok := lk.thin(stingray.ThinHash{Value: v}); ok {
				out = append(out, Found{Part: stingray.DataMain, Offset: int64(off), Text: name, Kind: "thin name"})
			}
		}
	}
	return out
}

type signature struct {
	magic string
	what  string
	read  func(b []byte, off int) *Node // optional detail
}

var signatures = []signature{
	{"TAG0", "Havok tagfile", nil}, // handled by havokNodes with the size word before it
	{"\x1bLua", "Lua bytecode", nil},
	{"RIFF", "RIFF container (Wwise audio)", nil},
	{"BKHD", "Wwise sound bank header", nil},
	{"DXBC", "DirectX shader bytecode", dxbcNode},
	{"DXIL", "DirectX shader (DXIL) part", nil},
	{"KB2", "Bink 2 video", nil},
	{"BIK", "Bink video", nil},
	{"DDS ", "DDS texture", nil},
	{"OggS", "Ogg stream", nil},
	{"\x89PNG", "PNG image", nil},
	{"PK\x03\x04", "Zip archive", nil},
	{"OTTO", "OpenType font", nil},
	{"<?xml", "XML text", nil},
}

// signatureNodes lists embedded known formats in all parts. Havok tagfiles
// get their own tree.
func signatureNodes(data [3][]byte) *Node {
	root := N("Known formats inside", "")
	for part, b := range data {
		if len(b) > ScanLimit*4 {
			b = b[:ScanLimit*4]
		}
		for _, sig := range signatures {
			pos := 0
			count := 0
			for count < 64 {
				i := bytes.Index(b[pos:], []byte(sig.magic))
				if i < 0 {
					break
				}
				off := pos + i
				pos = off + len(sig.magic)
				if sig.magic == "TAG0" {
					if part == int(stingray.DataMain) || part == int(stingray.DataStream) {
						if hn := havokNode(b, off-4); hn != nil {
							hn.Label = fmt.Sprintf("Havok tagfile (%v data)", partName(stingray.DataType(part)))
							if part != int(stingray.DataMain) {
								hn.Offset = -1
								hn.Value += fmt.Sprintf(" at %v+0x%x", partName(stingray.DataType(part)), off-4)
							}
							root.Add(hn)
							count++
						}
					}
					continue
				}
				var n *Node
				if sig.read != nil {
					n = sig.read(b, off)
				}
				if n == nil {
					n = N(sig.what, "")
				}
				if part == int(stingray.DataMain) {
					n.Offset = int64(off)
				} else {
					n.Value = strings.TrimSpace(n.Value + fmt.Sprintf(" (%v data +0x%x)", partName(stingray.DataType(part)), off))
				}
				root.Add(n)
				count++
			}
		}
	}
	if len(root.Children) == 0 {
		return nil
	}
	root.Value = fmt.Sprintf("%v found", len(root.Children))
	return root
}

// dxbcNode reads a DXBC container: total size and its chunk list (RDEF, ISGN, SHEX...).
func dxbcNode(raw []byte, off int) *Node {
	b := buf(raw)
	total, err := b.u32(off + 24)
	if err != nil {
		return nil
	}
	count, err := b.u32(off + 28)
	if err != nil || count > 64 {
		return nil
	}
	n := N("DirectX shader bytecode", fmt.Sprintf("%v, %v chunks", sizeText(int(total)), count))
	var kinds []string
	for i := 0; i < int(count); i++ {
		co, err := b.u32(off + 32 + 4*i)
		if err != nil || !b.ok(off+int(co), 4) {
			break
		}
		cc := string(raw[off+int(co) : off+int(co)+4])
		kinds = append(kinds, cc)
		if cc == "SHEX" || cc == "SHDR" {
			if ver, err := b.u32(off + int(co) + 8); err == nil {
				kind := map[uint32]string{0: "pixel", 1: "vertex", 2: "geometry", 3: "hull", 4: "domain", 5: "compute"}[ver>>16]
				if kind == "" {
					kind = "unknown"
				}
				n.Value += fmt.Sprintf(", %v shader model %v.%v", kind, (ver>>4)&0xf, ver&0xf)
			}
		}
	}
	n.Add(N("chunks", strings.Join(kinds, " ")))
	return n
}

// extraThin are names known to appear inside physics files (hub AGP-08) and
// other material/filter ids, in case the thin hash list lacks them.
var extraThin = func() map[stingray.ThinHash]string {
	m := map[stingray.ThinHash]string{}
	for _, s := range []string{
		"stratagem_ball", "grenade", "throwable", "keyframed", "metal", "player_mover", "mover_prone",
		"default", "static", "dynamic", "character", "vehicle", "ragdoll", "projectile", "debris",
		"wood", "stone", "concrete", "flesh", "dirt", "sand", "snow", "ice", "water", "glass", "rubber",
		"mover", "hitbox", "trigger", "kinematic",
	} {
		m[stingray.Sum(s).Thin()] = s
	}
	return m
}()
