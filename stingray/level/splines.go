// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package level

import (
	"encoding/binary"
	"fmt"
	"io"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/damaged"
)

// The splines and trigger boxes of Helldivers 2 levels (FORK.md 268). Levels of the first
// game have theirs in Level.Extra, as Routes and Boxes.

// Spline is a curve through the level that the game moves things along. The points are cubic
// Bezier ones: a point on the curve, two that pull at it, the next point on the curve and so on.
type Spline struct {
	Name   stingray.ThinHash
	Points []mgl32.Vec3
}

// Line returns points on the curve, with the given number of pieces between two of its points.
func (s Spline) Line(pieces int) (line []mgl32.Vec3) {
	if len(s.Points) == 0 {
		return nil
	}
	line = append(line, s.Points[0])
	for i := 0; i+3 < len(s.Points); i += 3 {
		for k := 1; k <= pieces; k++ {
			line = append(line, mgl32.CubicBezierCurve3D(float32(k)/float32(pieces), s.Points[i], s.Points[i+1], s.Points[i+2], s.Points[i+3]))
		}
	}
	return line
}

// TriggerBox is a box that starts a node of the level's flow when somebody enters it.
type TriggerBox struct {
	Matrix      mgl32.Mat4
	HalfExtents mgl32.Vec3
	FlowNode    uint32
}

// Outline returns the edges of the box.
func (b TriggerBox) Outline() [][]mgl32.Vec3 { return boxOutline(b.Matrix, b.HalfExtents) }

func readSplines(r io.ReadSeeker, count, offset uint32) ([]Spline, error) {
	if count == 0 {
		return nil, nil
	}
	if _, err := r.Seek(int64(offset), io.SeekStart); err != nil {
		return nil, fmt.Errorf("seek splines: %v", err)
	}
	damaged.Check(r, uint64(count), 8)
	res := make([]Spline, count)
	for i := range res {
		var head struct {
			Name  stingray.ThinHash
			Count uint32
		}
		if err := binary.Read(r, binary.LittleEndian, &head); err != nil {
			return nil, fmt.Errorf("read spline: %v", err)
		}
		res[i] = Spline{Name: head.Name, Points: damaged.Make[mgl32.Vec3](r, head.Count)}
		if err := binary.Read(r, binary.LittleEndian, res[i].Points); err != nil {
			return nil, fmt.Errorf("read spline points: %v", err)
		}
	}
	return res, nil
}

func readTriggerBoxes(r io.ReadSeeker, count, offset uint32) ([]TriggerBox, error) {
	if count == 0 {
		return nil, nil
	}
	if _, err := r.Seek(int64(offset), io.SeekStart); err != nil {
		return nil, fmt.Errorf("seek trigger boxes: %v", err)
	}
	res := damaged.Make[TriggerBox](r, count)
	if err := binary.Read(r, binary.LittleEndian, res); err != nil {
		return nil, fmt.Errorf("read trigger boxes: %v", err)
	}
	return res, nil
}
