// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package inspect

import (
	"bytes"
	"encoding/binary"
	"math"
	"math/rand"
	"os"
	"strings"
	"testing"

	"github.com/xypwn/filediver/stingray"
)

func reportText(t *testing.T, r *Report) string {
	t.Helper()
	var sb strings.Builder
	if err := r.WriteText(&sb); err != nil {
		t.Fatal(err)
	}
	return sb.String()
}

func testLookup(names ...string) Lookup {
	h := map[stingray.Hash]string{}
	th := map[stingray.ThinHash]string{}
	for _, n := range names {
		h[stingray.Sum(n)] = n
		th[stingray.Sum(n).Thin()] = n
	}
	return Lookup{
		Hash: func(x stingray.Hash) (string, bool) { s, ok := h[x]; return s, ok },
		Thin: func(x stingray.ThinHash) (string, bool) { s, ok := th[x]; return s, ok },
	}
}

func TestLua(t *testing.T) {
	chunk, err := os.ReadFile("testdata/sample.luac")
	if err != nil {
		t.Fatal(err)
	}
	// The game puts an 8-byte Stingray header before the chunk.
	main := append([]byte{1, 0, 0, 0, 0, 0, 0, 0}, chunk...)
	if LuaChunkStart(main) != 8 {
		t.Fatalf("chunk start %v", LuaChunkStart(main))
	}
	id := stingray.FileID{Name: stingray.Sum("scripts/sample"), Type: stingray.Sum("lua")}
	r := Inspect(id, "lua", [3][]byte{main, nil, nil}, testLookup("scripts/sample"))
	txt := reportText(t, r)
	for _, want := range []string{
		"Lua 5.1", `"hello "`, "GETGLOBAL R", "print", "lines 2-7", "msg (pc", "FORLOOP", "3.5", "scripts/sample.lua",
	} {
		if !strings.Contains(txt, want) {
			t.Errorf("missing %q in:\n%v", want, txt)
		}
	}
	if len(r.Notes) != 0 {
		t.Errorf("notes: %v", r.Notes)
	}
	// Cut short: keeps what was read and says it stopped.
	r = Inspect(id, "lua", [3][]byte{main[:len(main)-40], nil, nil}, Lookup{})
	if len(r.Notes) == 0 || !strings.Contains(r.Notes[0], "stopped early") {
		t.Errorf("want a stopped-early note, got %v", r.Notes)
	}
}

func putF(b []byte, off int, f float32) { binary.LittleEndian.PutUint32(b[off:], math.Float32bits(f)) }
func putU(b []byte, off int, v uint32)  { binary.LittleEndian.PutUint32(b[off:], v) }

func TestPhysics(t *testing.T) {
	b := make([]byte, 0x800)
	binary.LittleEndian.PutUint64(b[8:], stingray.Sum("content/vehicles/frv").Value)
	// Actors block at 0x100: one actor at +0x20 with one shape.
	ar := 0x100
	putU(b, 0x4c, uint32(ar))
	copy(b[ar:], "AR  ")
	putU(b, ar+4, 1)
	putU(b, ar+8, 0x20)
	a := ar + 0x20
	putU(b, a, uint32(stingray.Sum("chassis").Thin().Value))
	putF(b, a+0x10, 3000)
	putU(b, a+0x38, 1)
	putU(b, a+0x3c, 0x60) // shape at actor+0x60
	s := a + 0x60
	putU(b, s, 2)
	putU(b, s+4, uint32(stingray.Sum("metal").Thin().Value))
	for i := 0; i < 4; i++ {
		putF(b, s+0x10+4*(i*4+i), 1)
	}
	putF(b, s+0x10+48, 1.5)
	putU(b, s+0x88, 64)
	// Vehicle parts.
	copy(b[0x400:], "VRE ")
	putF(b, 0x400+24, 6500)
	putF(b, 0x400+28, 750)
	copy(b[0x480:], "VRT ")
	putU(b, 0x480+52, 3)
	putF(b, 0x480+56, 3.2)
	putF(b, 0x480+60, 1.9)
	putF(b, 0x480+64, 1.1)
	m := 0x600
	putF(b, m, 3000)
	copy(b[m+4:], massMarker)
	putF(b, m+56, 0.25)

	id := stingray.FileID{Name: stingray.Sum("content/vehicles/frv"), Type: stingray.Sum("physics")}
	r := Inspect(id, "physics", [3][]byte{b, nil, nil}, testLookup("content/vehicles/frv", "chassis"))
	txt := reportText(t, r)
	for _, want := range []string{
		"own name: content/vehicles/frv", "actor 0: chassis", "mass: 3000", "shape 0: capsule", "material: metal",
		"position: 1.5, 0, 0", "top rpm: 6500", "peak torque: 750", "ratios: 3.2, 1.9, 1.1",
		"chassis mass: 3000", "centre of mass", "with mass: 1 actors, 3000 total",
	} {
		if !strings.Contains(txt, want) {
			t.Errorf("missing %q in:\n%v", want, txt)
		}
	}
}

func havokSec(tag string, body []byte) []byte {
	out := make([]byte, 8, 8+len(body))
	binary.BigEndian.PutUint32(out, uint32(8+len(body))|0x40000000)
	copy(out[4:], tag)
	return append(out, body...)
}

func TestHavokInPhysics(t *testing.T) {
	typ := havokSec("TYPE", append(
		havokSec("TST1", []byte("hknpConvexPolytopeShape\x00hkReferencedObject\x00\x00\x00")),
		havokSec("FST1", []byte("vertices\x00planes\x00"))...))
	tag := havokSec("TAG0", append(append(havokSec("SDKV", []byte("20180100")), havokSec("DATA", make([]byte, 16))...), typ...))
	main := append(make([]byte, 64), append([]byte("SH  \x00\x00\x00\x00"), tag...)...)
	id := stingray.FileID{Name: stingray.Sum("x"), Type: stingray.Sum("physics")}
	txt := reportText(t, Inspect(id, "physics", [3][]byte{main, nil, nil}, Lookup{}))
	for _, want := range []string{"SDK 20180100", "Havok classes: hknpConvexPolytopeShape, hkReferencedObject", "FST1 (field names): 2 names", "planes"} {
		if !strings.Contains(txt, want) {
			t.Errorf("missing %q in:\n%v", want, txt)
		}
	}
}

func TestGenericNeverFails(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	lk := testLookup("content/fx/smoke", "smoke_puff")
	for _, typ := range []string{"particles", "physics", "lua", "wwise_dep", "font", "shader_library"} {
		for size := 0; size < 600; size += 37 {
			b := make([]byte, size)
			rng.Read(b)
			id := stingray.FileID{Name: stingray.Sum("a"), Type: stingray.Sum(typ)}
			r := Inspect(id, typ, [3][]byte{b, b, nil}, lk)
			if r == nil || len(r.Readable) == 0 {
				t.Fatalf("%v size %v: empty report", typ, size)
			}
		}
	}
	// Names and text in an unknown type.
	b := make([]byte, 64)
	binary.LittleEndian.PutUint64(b[8:], stingray.Sum("content/fx/smoke").Value)
	putU(b, 20, stingray.Sum("smoke_puff").Thin().Value)
	copy(b[32:], "emitter_main\x00")
	putF(b, 48, 2.5)
	id := stingray.FileID{Name: stingray.Sum("a"), Type: stingray.Sum("particles")}
	r := Inspect(id, "particles", [3][]byte{b, nil, nil}, lk)
	txt := reportText(t, r)
	for _, want := range []string{"file name: content/fx/smoke", "thin name: smoke_puff", `"emitter_main"`, "f32 2.5", "name content/fx/smoke"} {
		if !strings.Contains(txt, want) {
			t.Errorf("missing %q in:\n%v", want, txt)
		}
	}
}

func TestWwiseDepAndDXBC(t *testing.T) {
	path := "content/audio/weapons"
	b := []byte{0xa5, 0xf4, 0xa3, 'x', 0, 0, 0, 0}
	putU(b, 4, uint32(len(path)+1))
	b = append(append(b, path...), 0)
	id := stingray.FileID{Name: stingray.Sum("a"), Type: stingray.Sum("wwise_dep")}
	txt := reportText(t, Inspect(id, "wwise_dep", [3][]byte{b, nil, nil}, testLookup(path)))
	if !strings.Contains(txt, "Wwise bank: content/audio/weapons") || !strings.Contains(txt, "weapons.wwise_bank") {
		t.Errorf("wwise_dep:\n%v", txt)
	}

	d := make([]byte, 32+8+16)
	copy(d, "DXBC")
	putU(d, 20, 1)
	putU(d, 24, uint32(len(d)))
	putU(d, 28, 1)
	putU(d, 32, 36)
	copy(d[36:], "SHEX")
	putU(d, 44, 0x00000050) // pixel shader 5.0
	main := append(make([]byte, 16), d...)
	id.Type = stingray.Sum("shader_library")
	txt = reportText(t, Inspect(id, "shader_library", [3][]byte{main, nil, nil}, Lookup{}))
	if !strings.Contains(txt, "pixel shader model 5.0") {
		t.Errorf("dxbc:\n%v", txt)
	}
}

func BenchmarkInspect8MB(b *testing.B) {
	data := make([]byte, 8<<20)
	rand.New(rand.NewSource(2)).Read(data)
	lk := testLookup("a", "b")
	id := stingray.FileID{Name: stingray.Sum("a"), Type: stingray.Sum("particles")}
	for i := 0; i < b.N; i++ {
		Inspect(id, "particles", [3][]byte{data, nil, nil}, lk)
	}
}

var _ = bytes.Index

func TestExtraThinWithoutLookup(t *testing.T) {
	h := stingray.Sum("grenade").Thin()
	if got := (Lookup{}).ThinName(h); got != "grenade" {
		t.Fatalf("no Thin lookup: %v", got)
	}
}

func TestFindTagsPerTagCap(t *testing.T) {
	// One tag filling the file must not hide the others.
	b := append(bytes.Repeat([]byte("AR  "), maxTagsEach+10), "VR  "...)
	tags := findTags(b, []string{"AR  ", "VR  "})
	if len(tags) != maxTagsEach+1 || tags[len(tags)-1].tag != "VR  " {
		t.Fatalf("%d tags, last %+v", len(tags), tags[len(tags)-1])
	}
}
