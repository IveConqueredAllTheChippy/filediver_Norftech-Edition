// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package level

import (
	"math"
	"strings"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/xypwn/filediver/stingray"
)

// ExtraMagic marks a level with an Extra: a gob at the end of the file, from the offset
// in RawLevel.UnkCount01 on. Only the converted levels of the first game have one.
const ExtraMagic = 0x31444c48 // "HLD1"

// Extra is what levels of the first Helldivers game have and those of the second don't,
// or have in a form that isn't known yet (FORK.md 251).
type Extra struct {
	ObjectSets []ObjectSet
	Settings   []MetadataEntry // shading environment and other values of the level
	Boxes      []Box
	Areas      []Area
	Routes     []Route
	Sounds     []Sound
}

// ObjectSet is one of a level's variations. The game shows one set for the time of day and
// one for the enemy; if there is none for the enemy, one of the others.
type ObjectSet struct {
	Name      string
	Units     []int // indices into Level.Units
	Particles []int // indices into Level.Particles
}

// Box is an invisible physics box that notices who enters it.
type Box struct {
	Name        stingray.ThinHash
	Matrix      mgl32.Mat4
	HalfExtents mgl32.Vec3
}

// Area is a piece of ground in which the game picks random places.
type Area struct {
	Matrix mgl32.Mat4
	Points []mgl32.Vec2
	Height float32
}

// Route is a line through the level, like a convoy's.
type Route struct {
	Name   stingray.ThinHash
	Points []mgl32.Vec3
}

// Sound is a sound that plays at a place: around a point, or in a box.
type Sound struct {
	Event       stingray.ThinHash
	Matrix      mgl32.Mat4
	Radius      float32
	HalfExtents *mgl32.Vec3 `json:",omitempty"` // set for boxes, whose Radius is 0
	Range       float32     // how far outside it can still be heard
}

// SetsOf returns the names of the object sets a unit is in, joined by " + ".
func (e *Extra) SetsOf(unit int) string {
	if e == nil {
		return ""
	}
	var names []string
	for _, set := range e.ObjectSets {
		for _, i := range set.Units {
			if i == unit {
				names = append(names, set.Name)
			}
		}
	}
	return strings.Join(names, " + ")
}

var (
	timesOfDay = []string{"[day]", "[dawn]", "[dusk]", "[night]"}
	enemies    = []string{"[bugs]", "[bug]", "[cyborgs]", "[illuminates]"}
)

// IsHidden says whether a unit of the first game (by its name) is one that the exporter
// hides: a helper, a box that stands for a decal or an effect, or the editor's sky.
func IsHidden(unitName string) bool {
	return IsHelper(unitName) || unitName == HD1DecalBox || unitName == HD1EffectBox ||
		strings.HasPrefix(unitName, "core/editor_slave/units/skydome/")
}

// Units of the first game without a known name: boxes that show what is drawn inside them,
// a decal on the ground and an effect.
const (
	HD1DecalBox  = "0xc73a286bb9bbe78f"
	HD1EffectBox = "0x60c3b1a2aa00d8bf"
)

// Default returns the names of the sets that are shown first ("" for none): the day's, and
// the first of the others that has anything in it.
func (e *Extra) Default() (time, other string) {
	times, others := e.ObjectSetChoices()
	for _, set := range times {
		if strings.Contains(set.Name, "[day]") {
			time = set.Name
			break
		}
	}
	for _, set := range others {
		if len(set.Units) > 0 {
			other = set.Name
			break
		}
	}
	return time, other
}

// Outline returns the edges of the box.
func (b Box) Outline() [][]mgl32.Vec3 { return boxOutline(b.Matrix, b.HalfExtents) }

func boxOutline(m mgl32.Mat4, half mgl32.Vec3) (lines [][]mgl32.Vec3) {
	var corners [8]mgl32.Vec3
	for i := range corners {
		p := half
		for bit := range 3 {
			if i>>bit&1 == 0 {
				p[bit] = -p[bit]
			}
		}
		corners[i] = m.Mul4x1(p.Vec4(1)).Vec3()
	}
	for i := range corners {
		for bit := range 3 {
			if j := i | 1<<bit; j != i {
				lines = append(lines, []mgl32.Vec3{corners[i], corners[j]})
			}
		}
	}
	return lines
}

// Outline returns the edges of the area, at the bottom, at the top and in between.
func (a Area) Outline() (lines [][]mgl32.Vec3) {
	if len(a.Points) == 0 {
		return nil
	}
	at := func(i int, z float32) mgl32.Vec3 {
		p := a.Points[i%len(a.Points)]
		return a.Matrix.Mul4x1(mgl32.Vec4{p[0], p[1], z, 1}).Vec3()
	}
	var bottom, top []mgl32.Vec3
	for i := range len(a.Points) + 1 {
		bottom, top = append(bottom, at(i, 0)), append(top, at(i, a.Height))
	}
	for i := range a.Points {
		lines = append(lines, []mgl32.Vec3{bottom[i], top[i]})
	}
	return append(lines, bottom, top)
}

// Outline returns the edges of the sound's box, or three circles around its middle.
func (s Sound) Outline() (lines [][]mgl32.Vec3) {
	if s.HalfExtents != nil {
		return boxOutline(s.Matrix, *s.HalfExtents)
	}
	const steps = 32
	radius := max(s.Radius, 0.1)
	for axis := range 3 {
		var circle []mgl32.Vec3
		for i := range steps + 1 {
			sin, cos := math.Sincos(2 * math.Pi * float64(i) / steps)
			p := s.Matrix.Col(3).Vec3()
			p[axis] += float32(sin) * radius
			p[(axis+1)%3] += float32(cos) * radius
			circle = append(circle, p)
		}
		lines = append(lines, circle)
	}
	return lines
}

// IsHelper says whether a unit of the first game (by its name) is one that players never
// see: a box that notices who enters it, a marker for the game's logic, a light or a camera.
func IsHelper(unitName string) bool {
	for _, prefix := range []string{
		"gameobjects_spec/triggerbox_", "gameobjects_spec/generic_marker",
		"gameobjects_spec/gameobject_generic_research_marker", "core/units/light", "core/units/camera",
	} {
		if strings.HasPrefix(unitName, prefix) {
			return true
		}
	}
	return false
}

func hasAny(name string, tags []string) bool {
	for _, tag := range tags {
		if strings.Contains(name, tag) {
			return true
		}
	}
	return false
}

// ObjectSetChoices returns the sets for the time of day and all others (enemies first),
// of which the game shows one each, and leaves out those it never shows.
func (e *Extra) ObjectSetChoices() (times, others []ObjectSet) {
	if e == nil {
		return nil, nil
	}
	var plain []ObjectSet
	for _, set := range e.ObjectSets {
		switch {
		case strings.HasPrefix(set.Name, "_"):
		case hasAny(set.Name, timesOfDay):
			times = append(times, set)
		case hasAny(set.Name, enemies):
			others = append(others, set)
		default:
			plain = append(plain, set)
		}
	}
	return times, append(others, plain...)
}
