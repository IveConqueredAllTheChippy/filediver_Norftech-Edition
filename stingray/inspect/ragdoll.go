// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package inspect

import (
	"fmt"
	"math"
	"strings"

	"github.com/xypwn/filediver/stingray/ragdoll"
)

func init() {
	register("ragdoll_profile", "Ragdoll: bodies, weights and joint limits", decodeRagdoll)
}

func decodeRagdoll(main []byte, lk Lookup) ([]*Node, error) {
	r, err := ragdoll.Load(main)
	if r == nil {
		return nil, err
	}
	bodyName := func(i int) string {
		b := r.Bodies[i]
		if b.Bone.Value == 0 {
			return b.Name
		}
		return lk.ThinName(b.Bone)
	}
	nodes := []*Node{N("Summary", fmt.Sprintf("%d bodies, %d joints, %.0f kg together", len(r.Bodies), len(r.Joints), r.Mass()))}
	if err != nil {
		nodes = append(nodes, N("Not everything reads", err.Error()))
	}
	profiles := make([]string, len(r.Profiles))
	for i, p := range r.Profiles {
		profiles[i] = lk.ThinName(p)
	}
	nodes = append(nodes, N("Profiles", strings.Join(profiles, ", ")))

	bodies := N("Bodies", fmt.Sprint(len(r.Bodies)))
	for i, b := range r.Bodies {
		var shapes []string
		for j := range b.Solids {
			s := &b.Solids[j]
			lo, hi := s.Bounds()
			d := hi.Sub(lo)
			shapes = append(shapes, fmt.Sprintf("%v %.2f x %.2f x %.2f m", s.Kind, d[0], d[1], d[2]))
		}
		n := N(bodyName(i), fmt.Sprintf("%.1f kg, %s", b.Mass, strings.Join(shapes, ", ")))
		n.Add(N("Havok name", b.Name))
		n.Add(N("Unit node", fmt.Sprint(b.Node)))
		n.Add(N("Friction", FormatFloat(b.Friction)))
		n.Add(N("Bounce", FormatFloat(b.Bounce)))
		p := b.Pose.Col(3)
		n.Add(N("At rest at", fmt.Sprintf("%.3f, %.3f, %.3f m", p[0], p[1], p[2])))
		bodies.Add(n)
	}
	nodes = append(nodes, bodies)

	joints := N("Joints", fmt.Sprint(len(r.Joints)))
	deg := func(v float32) string { return fmt.Sprintf("%.0f°", v*180/math.Pi) }
	for _, j := range r.Joints {
		v := j.Kind.String()
		n := N(bodyName(j.Child)+" on "+bodyName(j.Parent), "")
		switch j.Kind {
		case ragdoll.JointRagdoll:
			v += fmt.Sprintf(", swings %s, twists %s to %s", deg(j.Cone), deg(j.Twist.Min), deg(j.Twist.Max))
			n.Add(N("Swing cone", deg(j.Cone)+" to every side"))
			n.Add(N("Cone cut flat", deg(j.Plane.Min)+" to "+deg(j.Plane.Max)+" about the second axis"))
			n.Add(N("Twist", deg(j.Twist.Min)+" to "+deg(j.Twist.Max)))
		case ragdoll.JointHinge:
			v += fmt.Sprintf(", turns %s to %s", deg(j.Twist.Min), deg(j.Twist.Max))
		}
		if j.Friction > 0 {
			n.Add(N("Friction", FormatFloat(j.Friction)+" N m"))
		}
		if j.Breakable {
			v += ", can break"
			n.Add(N("Breaks at", FormatFloat(j.BreakForce)))
		}
		n.Value = v
		joints.Add(n)
	}
	return append(nodes, joints), nil
}
