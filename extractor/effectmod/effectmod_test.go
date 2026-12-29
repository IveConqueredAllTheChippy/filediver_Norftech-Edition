// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package effectmod

import (
	"bytes"
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/xypwn/filediver/dds"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/unit/texture"
)

func near(a, b mgl32.Vec3) bool {
	for i := range a {
		if math.Abs(float64(a[i]-b[i])) > 0.02*math.Max(1, float64(b[i])) {
			return false
		}
	}
	return true
}

func TestColors(t *testing.T) {
	for _, c := range []struct {
		name     string
		change   func(*Change)
		from, to mgl32.Vec3
	}{
		{"nothing", func(*Change) {}, mgl32.Vec3{200, 3, 0.1}, mgl32.Vec3{200, 3, 0.1}},
		{"red to green", func(c *Change) { c.Hue = 120 }, mgl32.Vec3{5000, 0, 0}, mgl32.Vec3{0, 5000, 0}},
		{"backwards past 0", func(c *Change) { c.Hue = -120 }, mgl32.Vec3{1, 0, 0}, mgl32.Vec3{0, 0, 1}},
		{"orange by half", func(c *Change) { c.Hue = 180 }, mgl32.Vec3{1, 0.5, 0}, mgl32.Vec3{0, 0.5, 1}},
		{"grey has no hue", func(c *Change) { c.Hue = 77 }, mgl32.Vec3{0.3, 0.3, 0.3}, mgl32.Vec3{0.3, 0.3, 0.3}},
		{"one colour", func(c *Change) { c.Colored, c.Color = true, mgl32.Vec3{0, 0.5, 0.5} }, mgl32.Vec3{8, 0, 1}, mgl32.Vec3{0, 8, 8}},
		{"white stays", func(c *Change) { c.Colored, c.Color = true, mgl32.Vec3{0, 0, 1} }, mgl32.Vec3{9, 9, 9}, mgl32.Vec3{9, 9, 9}},
		{"white too", func(c *Change) { c.Colored, c.White, c.Color = true, true, mgl32.Vec3{0, 0, 1} }, mgl32.Vec3{9, 9, 9}, mgl32.Vec3{0, 0, 9}},
		{"grey", func(c *Change) { c.Saturation = 0 }, mgl32.Vec3{4, 2, 1}, mgl32.Vec3{4, 4, 4}},
		{"black", func(c *Change) { c.Hue = 10 }, mgl32.Vec3{}, mgl32.Vec3{}},
	} {
		change := New()
		c.change(&change)
		if got := change.Apply(c.from); !near(got, c.to) {
			t.Errorf("%v: %v became %v, want %v", c.name, c.from, got, c.to)
		}
	}
	if !New().None() || New().Text() != "nothing changed" {
		t.Error("the change that changes nothing says otherwise")
	}
}

// A ramp has to come back as it was written, and changed.
func TestRamp(t *testing.T) {
	id := stingray.Sum("ramp")
	pix := []byte{0, 0, 0, 255, 255, 0, 0, 255, 255, 128, 0, 200, 255, 255, 255, 255}
	change := New()
	change.Hue = 120
	b := &builder{change: change, mod: &Mod{}, copies: map[stingray.Hash]stingray.Hash{}, get: func(_ stingray.FileID, typ stingray.DataType) ([]byte, bool, error) {
		switch typ {
		case stingray.DataMain:
			return rowHeader(4), true, nil
		case stingray.DataGPU:
			return pix, true, nil
		}
		return nil, false, nil
	}}
	to, err := b.ramp(id)
	if err != nil {
		t.Fatal(err)
	}
	if to == id || len(b.mod.Files) != 1 || b.mod.Files[0].ID.Name != to {
		t.Fatal("there is no copy")
	}
	r := bytes.NewReader(append(rowHeader(4), b.mod.Files[0].Parts[stingray.DataGPU]...))
	if _, err := texture.DecodeInfo(r); err != nil {
		t.Fatal(err)
	}
	img, err := dds.Decode(r, false)
	if err != nil {
		t.Fatal(err)
	}
	for x, want := range [][4]uint32{{0, 0, 0, 255}, {0, 255, 0, 255}, {0, 255, 128, 200}, {255, 255, 255, 255}} {
		if at := img.Bounds(); at.Dx() != 4 || at.Dy() != 1 {
			t.Fatal(at)
		}
		got := b.mod.Files[0].Parts[stingray.DataGPU][4*x : 4*x+4]
		for i := range want {
			if d := int(got[i]) - int(want[i]); d < -1 || d > 1 {
				t.Errorf("colour %v is %v, want %v", x, got, want)
				break
			}
		}
	}
}
