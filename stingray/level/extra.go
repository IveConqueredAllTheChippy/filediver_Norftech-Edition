// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package level

import (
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
