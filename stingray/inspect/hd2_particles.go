// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package inspect

import (
	"fmt"
	"math"
	"strings"

	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/particles"
)

// Helldivers 2's particle effects (FORK.md 182).

func decodeParticlesHD2(e *particles.Effect, lk Lookup) []*Node {
	duration := "until the game stops it"
	if !e.Endless() {
		duration = FormatFloat(e.Lifetime) + " s"
		if e.LifetimeMin != e.Lifetime {
			duration = FormatFloat(e.LifetimeMin) + " to " + duration
		}
	}
	nodes := []*Node{N("Duration", duration)}
	if e.MaxPlaying > 0 {
		nodes = append(nodes, N("At once", fmt.Sprintf("%v at most", e.MaxPlaying)))
	}
	if e.MaxDistance > 0 {
		nodes = append(nodes, N("Seen up to", FormatFloat(e.MaxDistance)+" m away"))
	}
	if e.Replacement.Value != 0 {
		nodes = append(nodes, N("Simpler version", lk.HashName(e.Replacement)))
	}
	if len(e.Variables) > 0 {
		vars := N("Values set by the game", fmt.Sprint(len(e.Variables)))
		for _, v := range e.Variables {
			vars.Add(N(lk.ThinName(v.Name), floatsText(v.Value[:])))
		}
		nodes = append(nodes, vars)
	}
	if len(e.Names) > 0 {
		names := N("Names", fmt.Sprint(len(e.Names)))
		for _, n := range e.Names {
			names.Add(N(lk.ThinName(n), ""))
		}
		nodes = append(nodes, names)
	}
	total := uint32(0)
	systems := N("Systems", "")
	for i := range e.Systems {
		s := &e.Systems[i]
		total += s.MaxParticles
		n := N(fmt.Sprintf("System %v", i+1), fmt.Sprintf("up to %v particles", s.MaxParticles))
		n.Offset = int64(s.FileOffset)
		var kinds []string
		for k := range s.Visualizers {
			v := &s.Visualizers[k]
			kinds = append(kinds, v.Type.String())
			n.Add(visualizerHD2(s, v, lk))
		}
		if s.MaxParticles == 0 {
			n.Value = "switched off"
		}
		if len(kinds) > 0 {
			n.Value += ": " + strings.Join(kinds, ", ")
		}
		if s.Collides {
			n.Add(N("Bounces off things", ""))
		}
		n.Add(N("Position", floatsText(s.Transform[12:15])))
		n.Add(particleOps("New particles", s.Init, initOpNamesHD2), particleOps("Every frame", s.Sim, simOpNamesHD2))
		systems.Add(n)
	}
	systems.Value = fmt.Sprintf("%v, up to %v particles", len(e.Systems), total)
	return append(nodes, systems)
}

func visualizerHD2(s *particles.System, v *particles.Visualizer, lk Lookup) *Node {
	n := N("Shown as", v.Type.String())
	n.Offset = int64(s.FileOffset + v.FileOffset)
	if v.Type == particles.Mesh {
		n.Add(N("Model", lk.HashName(v.Unit)))
		if v.UnitMesh.Value != 0 {
			n.Add(N("Part of the model", lk.ThinName(v.UnitMesh)))
		}
	}
	if v.UnitMaterial != (stingray.Hash{}) {
		n.Add(N("Material", lk.HashName(v.UnitMaterial)))
	}
	if v.Type == particles.Light {
		l := v.Light
		n.Add(N("Light", fmt.Sprintf("brightness x%v, fades from %v to %v x its size", FormatFloat(l.Intensity), FormatFloat(l.FalloffStart), FormatFloat(l.FalloffEnd))))
		if l.Kind == particles.LightSpot {
			n.Add(N("Cone", fmt.Sprintf("%.0f to %.0f degrees", l.InnerAngle*180/math.Pi, l.OuterAngle*180/math.Pi)))
		}
	}
	for _, key := range v.ColorKeys() {
		c := N(fmt.Sprintf("Colour at %.0f%%", key.At*100), colorText(key.Color))
		n.Add(c)
	}
	return n.Add(particleOps("Values", v.Ops, visOpNamesHD2))
}

// colorText writes a colour that may be brighter than white as one of the screen and a factor.
func colorText(c [3]float32) string {
	top := max(c[0], c[1], c[2])
	if !(top > 0) {
		return "black"
	}
	var b [3]uint8
	for i := range b {
		b[i] = uint8(max(c[i], 0)/max(top, 1)*255 + 0.5)
	}
	s := fmt.Sprintf("#%02x%02x%02x", b[0], b[1], b[2])
	if top > 1 {
		s += " x " + FormatFloat(top)
	}
	return s
}

var (
	initOpNamesHD2 = map[uint32]string{
		particles.InitHD2Zero: "zero", particles.InitHD2Random: "random number", particles.InitHD2ConeVelocity: "velocity in a cone",
		particles.InitHD2Sphere: "on a sphere", particles.InitHD2Box: "in a box", particles.InitHD2BoxOnGround: "in a box, on the ground",
		particles.InitHD2Frame: "random whole number", particles.InitHD2ZeroVector: "no velocity", particles.InitHD2Copy: "copy",
		particles.InitHD2BoxVelocity: "velocity in a box", particles.InitHD2Axes: "random plane", particles.InitHD2Direction: "random direction",
		particles.InitHD2Cylinder: "in a cylinder", particles.InitHD2CylinderOnGround: "in a cylinder, on the ground",
		particles.InitHD2Radial: "velocity outwards", particles.InitHD2BetweenVariables: "between two of the game's values",
		particles.InitHD2Number: "number", particles.InitHD2FixedDirection: "direction", particles.InitHD2ConeDirection: "direction in a cone",
		particles.InitHD2Counter: "count", particles.InitHD2Orientation: "random orientation", particles.InitHD2OrientationSpin: "random orientation and spin",
		particles.InitHD2CountUp: "count in steps", particles.InitHD2SphereOverTime: "on a growing sphere",
	}
	simOpNamesHD2 = map[uint32]string{
		particles.SimHD2Age: "age", particles.SimHD2Move: "move", particles.SimHD2MoveCurve: "move with a speed curve",
		particles.SimHD2Accelerate: "gravity", particles.SimHD2Frame: "play pictures", particles.SimHD2Spin: "spin",
		particles.SimHD2EmitPerSecond: "emit from particles, per second", particles.SimHD2EmitPerMetre: "leave a trail",
		particles.SimHD2EmitRate: "emit per second", particles.SimHD2EmitBurst: "emit bursts", particles.SimHD2EmitMoved: "emit when the effect moves",
		particles.SimHD2Follow: "follow the effect", particles.SimHD2Beam: "stretch between two of the game's values",
		particles.SimHD2FromVariable: "take a value of the game", particles.SimHD2Multiply: "multiply", particles.SimHD2Orbit: "circle",
		particles.SimHD2SampleWind: "feel the wind", particles.SimHD2ApplyWind: "drift with the wind", particles.SimHD2Drag: "slow down",
		particles.SimHD2SpinAxes: "turn", particles.SimHD2FaceVelocity: "face where it goes", particles.SimHD2CollisionReact: "react to a hit",
		particles.SimHD2EmitOnEvent: "emit when the game says so", particles.SimHD2Tumble: "tumble", particles.SimHD2ApplySpin: "apply spin",
		particles.SimHD2EmitTimeline: "emit from particles, at set times", particles.SimHD2MessageToGame: "tell the game",
	}
	visOpNamesHD2 = map[uint32]string{
		particles.VisHD2CopyVector: "vector", particles.VisHD2Constant: "constant", particles.VisHD2ConstantAll: "constant",
		particles.VisHD2Size: "size over life", particles.VisHD2Color: "colour and opacity over life", particles.VisHD2Copy: "number",
		particles.VisHD2Stretch: "stretch with speed", particles.VisHD2Direction: "direction", particles.VisHD2ColorLight: "colour over life",
		particles.VisHD2TurnAxes: "turn the axes", particles.VisHD2AgeLife: "age and life", particles.VisHD2ColorCurves: "colour from curves",
		particles.VisHD2Orientation: "orientation", particles.VisHD2FadeDistance: "fade with distance (guess)", particles.VisHD2FaceCamera: "face the camera (guess)",
	}
)
