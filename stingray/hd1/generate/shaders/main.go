// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

// Command shaders writes stingray/hd1/shaders.txt (FORK.md 133): which shader file the
// materials of the first Helldivers game mean, and how each one is drawn.
//
//	go run ./stingray/hd1/generate/shaders "...\Helldivers\contents" stingray/hd1/shaders.txt
package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"log"
	"os"
	"slices"
	"strings"

	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/hd1"
	"github.com/xypwn/filediver/stingray/unit/material"
)

const header = `// Shaders of the first Helldivers game: the number its materials use, the shader file,
// how it is drawn (opaque, cutout, alpha, glow), and what else it does: tint (by vertex
// colours), water, projector (a box that lays its map on what is inside), and move_*
// (maps that move). See generate/shaders.
`

var le = binary.LittleEndian

// Render states in a shader file, 13 bytes each: number, flag, value, 0.
const (
	stateCull     = 0x00
	stateFirst    = 0x1c // the list always begins with this one
	stateBlend    = 0x1e
	stateBlendDst = 0x2e
)

func main() {
	log.SetFlags(0)
	if len(os.Args) != 3 {
		log.Fatal("usage: shaders <contents folder> <output file>")
	}
	d, err := stingray.OpenDataDir(context.Background(), os.Args[1], nil)
	if err != nil {
		log.Fatal(err)
	}
	if !d.IsHD1 {
		log.Fatal("not a Helldivers 1 data directory")
	}
	used := make(map[uint32]bool)
	var libs []stingray.FileID
	for id := range d.Files {
		switch id.Type {
		case stingray.Sum("material"):
			b, err := d.Read(id, stingray.DataMain)
			if err != nil {
				log.Fatal(err)
			}
			m, err := material.LoadMain(bytes.NewReader(b))
			if err != nil {
				log.Fatal(err)
			}
			used[hd1.ShaderNumber(m.BaseMaterial)] = true
		case stingray.Sum("shader_library"):
			libs = append(libs, id)
		}
	}
	delete(used, 0) // one material file is empty
	var lines []string
	for _, id := range libs {
		b, err := d.Read(id, stingray.DataMain)
		if err != nil {
			log.Fatal(err)
		}
		for i := 0; i+4 <= min(len(b), 4200); i++ {
			if s := le.Uint32(b[i:]); used[s] {
				lines = append(lines, strings.Join(append([]string{fmt.Sprintf("%08x %016x %v", s, id.Name.Value, kind(b))}, traits(b)...), " "))
				delete(used, s)
			}
		}
	}
	slices.Sort(lines)
	if err := os.WriteFile(os.Args[2], []byte(header+strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		log.Fatal(err)
	}
	fmt.Printf("%v shaders, %v not found\n", len(lines), len(used))
}

// kind says how a shader file's first pass is drawn.
func kind(b []byte) string {
	if isWater(b) {
		return "alpha" // it draws what is below it itself
	}
	states := renderStates(b)
	if states[stateBlend] != 0 {
		// The "additive" shaders blend normally, but draw with an opacity of 0. They are
		// the only ones to draw back faces first.
		if states[stateBlendDst] == 2 || states[stateCull] == 2 {
			return "glow"
		}
		return "alpha"
	}
	if discards(b) {
		return "cutout"
	}
	return "opaque"
}

// isWater says whether a shader file draws a water surface.
func isWater(b []byte) bool { return bytes.Contains(b, []byte("color_extinction\x00")) }

// isProjector says whether a shader file lays a decal on what is inside of a box.
func isProjector(b []byte) bool {
	return bytes.Contains(b, []byte("bounding_volume\x00")) && bytes.Contains(b, []byte("inv_world\x00")) &&
		bytes.Contains(b, []byte("__tex_depth\x00"))
}

// renderStates returns the first list of render states.
func renderStates(b []byte) map[uint32]uint32 {
	if i := bytes.Index(b, []byte("DXBC")); i >= 0 {
		b = b[:i]
	}
next:
	for p := 4; p+13 <= len(b); p++ {
		if le.Uint32(b[p:]) != stateFirst || b[p+4] != 0 {
			continue
		}
		n := int(le.Uint32(b[p-4:]))
		if n < 20 || n > 80 || p+13*n > len(b) {
			continue
		}
		res := make(map[uint32]uint32)
		for i := range n {
			rec := b[p+13*i:]
			if le.Uint32(rec) > 300 || rec[4] > 1 {
				continue next
			}
			res[le.Uint32(rec)] = le.Uint32(rec[5:])
		}
		return res
	}
	return nil
}

// discards says whether the first pixel shader leaves out pixels.
func discards(b []byte) bool {
	for {
		i := bytes.Index(b, []byte("DXBC"))
		if i < 0 || i+32 > len(b) {
			return false
		}
		b = b[i:]
		size, chunks := int(le.Uint32(b[24:])), int(le.Uint32(b[28:]))
		if size < 32 || size > len(b) || 32+4*chunks > size {
			b = b[4:]
			continue
		}
		for c := range chunks {
			off := int(le.Uint32(b[32+4*c:]))
			if off+8 > size || string(b[off:off+4]) != "SHDR" {
				continue
			}
			code := b[off+8 : min(size, off+8+int(le.Uint32(b[off+4:])))]
			if len(code) < 8 || le.Uint32(code)>>16 != 0 { // not a pixel shader
				continue
			}
			for p := 8; p+4 <= len(code); {
				op := le.Uint32(code[p:])
				if op&0x7ff == 13 {
					return true
				}
				n := int(op >> 24 & 0x7f)
				if op&0x7ff == 53 && p+8 <= len(code) { // a block of numbers
					n = int(le.Uint32(code[p+4:]))
				}
				p += 4 * max(n, 1)
			}
			return false
		}
		b = b[size:]
	}
}
