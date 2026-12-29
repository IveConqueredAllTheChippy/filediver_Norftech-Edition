// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package inspect

import (
	"fmt"
	"strings"

	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/bitmapfont"
	"github.com/xypwn/filediver/stingray/particles"
)

// Readers for types whose Helldivers 1 files are understood, but not Helldivers 2's
// (FORK.md 130, 131). Particle effects are understood in both (182).
var hd1Decoders = map[stingray.Hash]struct {
	name    string
	version uint32
	fn      Decoder
}{
	stingray.Sum("particles"): {"Particle effect", particles.Version, decodeParticles},
	stingray.Sum("font"):      {"Bitmap font", bitmapfont.Version, decodeBitmapFont},
}

func decodeBitmapFont(main []byte, _ Lookup) ([]*Node, error) {
	font, err := bitmapfont.Load(main)
	if err != nil {
		return nil, err
	}
	chars := N("Characters", fmt.Sprint(len(font.Glyphs)))
	for _, g := range font.Glyphs {
		chars.Add(N(fmt.Sprintf("U+%04X %q", g.Char, g.Char), fmt.Sprintf("at (%v, %v), size (%v, %v), offset (%v, %v), advance %v", g.X, g.Y, g.W, g.H, g.XOffset, g.YOffset, g.Advance)))
	}
	kerning := N("Kerning pairs", fmt.Sprint(len(font.Kerning)))
	for _, k := range font.Kerning {
		kerning.Add(N(fmt.Sprintf("%q %q", k.First, k.Second), fmt.Sprint(k.Amount)))
	}
	return []*Node{
		N("Size", fmt.Sprint(font.Size)),
		N("Line height", fmt.Sprint(font.LineHeight)),
		N("Baseline", fmt.Sprint(font.Baseline)),
		N("Texture", fmt.Sprintf("%v x %v, the texture with the font's name", font.TextureWidth, font.TextureHeight)),
		chars, kerning,
	}, nil
}

func decodeParticles(main []byte, lk Lookup) ([]*Node, error) {
	e, err := particles.Load(main)
	if err != nil {
		return nil, err
	}
	if e.HD2 {
		return decodeParticlesHD2(e, lk), nil
	}
	duration := "endless"
	if !e.Endless() {
		duration = FormatFloat(e.Lifetime) + " s"
	}
	nodes := []*Node{N("Duration", duration)}
	if len(e.Variables) > 0 {
		vars := N("Variables", fmt.Sprint(len(e.Variables)))
		for _, v := range e.Variables {
			vars.Add(N(lk.ThinName(v.Name), floatsText(v.Value[:])))
		}
		nodes = append(nodes, vars)
	}
	for i := range e.Systems {
		s := &e.Systems[i]
		n := N(fmt.Sprintf("System %v", i+1), fmt.Sprintf("up to %v particles", s.MaxParticles))
		if s.MaxParticles > 0 {
			n.Add(N("Position", floatsText(s.Transform[12:15])), N("Radius", FormatFloat(s.Radius)))
			n.Add(particleOps("New particles", s.Init, initOpNames), particleOps("Every frame", s.Sim, simOpNames))
		}
		for _, v := range s.Visualizers {
			vis := N("Shown as", v.Type.String())
			switch v.Type {
			case particles.Billboard:
				vis.Add(N("Material slot", lk.ThinName(v.Material)))
			case particles.Mesh:
				vis.Add(N("Unit", lk.HashName(v.Unit)), N("Material", lk.HashName(v.UnitMaterial)))
			}
			vis.Add(particleOps("Values", v.Ops, visOpNames))
			n.Add(vis)
		}
		nodes = append(nodes, n)
	}
	return nodes, nil
}

var (
	initOpNames = map[uint32]string{
		particles.InitZero: "zero", particles.InitRandom: "random number", particles.InitConeVelocity: "velocity in a cone",
		particles.InitPoint: "at a point", particles.InitBox: "in a box", particles.InitFrame: "random texture tile",
		particles.InitZeroVector: "no velocity", particles.InitBoxVelocity: "velocity in a box", particles.InitAxes: "lies flat",
		particles.InitDirection: "direction", particles.InitCylinder: "in a cylinder", particles.InitRadial: "velocity outwards",
		particles.InitPoints: "on given points", particles.InitNumber: "number", particles.InitUp: "direction",
	}
	simOpNames = map[uint32]string{
		particles.SimAge: "age", particles.SimMove: "move", particles.SimMoveCurve: "move with a speed curve",
		particles.SimAccelerate: "gravity", particles.SimFrame: "animate the texture tile", particles.SimSpin: "spin",
		particles.SimAttract: "attract", particles.SimEmitRate: "emit per second", particles.SimEmitBurst: "emit bursts",
		particles.SimFollow: "follow the effect", particles.SimMoveCurveAxes: "move with a speed curve",
		particles.SimCollide: "collide", particles.SimCollisionReact: "bounce",
		particles.SimFieldSample: "vector field", particles.SimFieldApply: "push by the vector field",
	}
	visOpNames = map[uint32]string{
		particles.VisCopyVector: "vector", particles.VisConstant: "constant", particles.VisSize: "size over life",
		particles.VisFrame: "texture tile", particles.VisColor: "colour and opacity over life", particles.VisCopy: "number",
		particles.VisAlign: "along the velocity", particles.VisStretch: "stretch with speed", particles.VisColorLight: "colour over life",
	}
)

func particleOps(label string, ops []particles.Op, names map[uint32]string) *Node {
	n := N(label, fmt.Sprintf("%v operations", len(ops)))
	for _, op := range ops {
		name, ok := names[op.Type]
		if !ok {
			name = fmt.Sprintf("operation %v", op.Type)
		}
		args := op.Args
		more := ""
		if len(args) > 80 {
			args, more = args[:80], " ..."
		}
		text := make([]string, len(args))
		for i, a := range args {
			// Offsets and counts are whole numbers, everything else is a float.
			if a < 1<<16 {
				text[i] = fmt.Sprint(a)
			} else if a == ^uint32(0) {
				text[i] = "-1"
			} else {
				text[i] = FormatFloat(op.Float(i))
			}
		}
		n.Add(N(name, strings.Join(text, " ")+more))
	}
	return n
}
