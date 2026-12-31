// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package level

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/xypwn/filediver/stingray"
)

func TestSplinesAndTriggerBoxes(t *testing.T) {
	want := []Spline{
		{stingray.ThinHash{Value: 1}, []mgl32.Vec3{{0, 0, 0}, {0, 0, 0}, {6, 0, 3}, {6, 0, 3}}},
		{stingray.ThinHash{Value: 2}, []mgl32.Vec3{{1, 2, 3}}},
	}
	box := TriggerBox{Matrix: mgl32.Translate3D(1, 2, 3), HalfExtents: mgl32.Vec3{1, 2, 3}, FlowNode: 190}
	raw := RawLevel{}
	var b bytes.Buffer
	size := uint32(binary.Size(raw))
	put := func(v any) {
		if err := binary.Write(&b, binary.LittleEndian, v); err != nil {
			t.Fatal(err)
		}
	}
	raw.TriggerBoxCount, raw.TriggerBoxOffset = 1, size
	raw.SplineCount, raw.SplineOffset = 2, size+uint32(binary.Size(box))
	put(raw)
	put(box)
	for _, s := range want {
		put(s.Name)
		put(uint32(len(s.Points)))
		put(s.Points)
	}
	head := b.Bytes()
	for off, n := range map[int]uint32{0x2c: 1, 0x30: size, 0x50: 2} { // where the game has them
		if got := binary.LittleEndian.Uint32(head[off:]); got != n {
			t.Errorf("header at %#x: %d, not %d", off, got, n)
		}
	}
	if binary.Size(box) != 0x50 {
		t.Errorf("a trigger box has %#x bytes", binary.Size(box))
	}
	r := bytes.NewReader(head)
	splines, err := readSplines(r, raw.SplineCount, raw.SplineOffset)
	if err != nil || len(splines) != 2 || splines[0].Name != want[0].Name || len(splines[0].Points) != 4 || splines[1].Points[0] != want[1].Points[0] {
		t.Fatal(splines, err)
	}
	line := splines[0].Line(2)
	if len(line) != 3 || line[0] != (mgl32.Vec3{0, 0, 0}) || !line[1].ApproxEqual(mgl32.Vec3{3, 0, 1.5}) || !line[2].ApproxEqual(mgl32.Vec3{6, 0, 3}) {
		t.Error(line)
	}
	if got := splines[1].Line(8); len(got) != 1 {
		t.Error(got)
	}
	boxes, err := readTriggerBoxes(r, raw.TriggerBoxCount, raw.TriggerBoxOffset)
	if err != nil || len(boxes) != 1 || boxes[0] != box || len(boxes[0].Outline()) != 12 {
		t.Error(boxes, err)
	}
}

// LEVEL_TEST_DIR is a folder of raw .level main files.
func TestSplineFiles(t *testing.T) {
	dir := os.Getenv("LEVEL_TEST_DIR")
	if dir == "" {
		t.Skip("LEVEL_TEST_DIR is not set")
	}
	files, _ := filepath.Glob(filepath.Join(dir, "*level*"))
	n, points, boxes := 0, 0, 0
	for _, p := range files {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		l, err := LoadLevel(bytes.NewReader(b), nil)
		if err != nil {
			t.Logf("%s: %v", p, err)
			continue
		}
		for _, s := range l.Splines {
			n, points = n+1, points+len(s.Points)
			if len(s.Points)%3 != 1 {
				t.Errorf("%s: %v has %d points", p, s.Name, len(s.Points))
			}
		}
		for _, x := range l.TriggerBoxes {
			boxes++
			t.Log(p, x)
		}
	}
	t.Logf("%d files, %d splines, %d points, %d boxes", len(files), n, points, boxes)
}
