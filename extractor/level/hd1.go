// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package level

import (
	"strings"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/qmuntal/gltf"

	"github.com/xypwn/filediver/extractor"
	"github.com/xypwn/filediver/stingray/level"
)

// The parts of levels that only the first Helldivers game has (FORK.md 252).

type SimpleExtra struct {
	Settings   map[string]any    `json:"settings"`
	ObjectSets []level.ObjectSet `json:"object_sets"`
	Triggers   []SimpleBox       `json:"triggers"`
	Areas      []level.Area      `json:"areas"`
	Routes     []SimpleRoute     `json:"routes"`
	Sounds     []SimpleSound     `json:"sounds"`
}

type SimpleBox struct {
	Name        string     `json:"name"`
	Matrix      mgl32.Mat4 `json:"matrix"`
	HalfExtents mgl32.Vec3 `json:"half_extents"`
}

type SimpleRoute struct {
	Name   string       `json:"name"`
	Points []mgl32.Vec3 `json:"points"`
}

type SimpleSound struct {
	Event       string      `json:"event"`
	Matrix      mgl32.Mat4  `json:"matrix"`
	Radius      float32     `json:"radius"`
	HalfExtents *mgl32.Vec3 `json:"half_extents,omitempty"`
	Range       float32     `json:"range"`
}

func toSimpleExtra(ctx *extractor.Context, e *level.Extra) *SimpleExtra {
	if e == nil {
		return nil
	}
	res := &SimpleExtra{Settings: make(map[string]any), ObjectSets: e.ObjectSets, Areas: e.Areas}
	for _, entry := range e.Settings {
		res.Settings[entry.Key(ctx.LookupThinHash)] = entry.Value()
	}
	for _, b := range e.Boxes {
		res.Triggers = append(res.Triggers, SimpleBox{Name: ctx.LookupThinHash(b.Name), Matrix: b.Matrix, HalfExtents: b.HalfExtents})
	}
	for _, r := range e.Routes {
		res.Routes = append(res.Routes, SimpleRoute{Name: ctx.LookupThinHash(r.Name), Points: r.Points})
	}
	for _, s := range e.Sounds {
		res.Sounds = append(res.Sounds, SimpleSound{
			Event: ctx.LookupThinHash(s.Event), Matrix: s.Matrix, Radius: s.Radius, HalfExtents: s.HalfExtents, Range: s.Range,
		})
	}
	return res
}

// outline is a line drawing in the level's own axes (up is z), as in Blender.
type outline struct {
	Name  string         `json:"name"`
	Lines [][]mgl32.Vec3 `json:"lines"`
}

func levelOutlines(ctx *extractor.Context, e *level.Extra) map[string][]outline {
	res := make(map[string][]outline)
	for _, b := range e.Boxes {
		res["Triggers"] = append(res["Triggers"], outline{ctx.LookupThinHash(b.Name), b.Outline()})
	}
	for _, a := range e.Areas {
		if lines := a.Outline(); lines != nil {
			res["Areas"] = append(res["Areas"], outline{"area", lines})
		}
	}
	for _, r := range e.Routes {
		if len(r.Points) > 0 {
			res["Routes"] = append(res["Routes"], outline{ctx.LookupThinHash(r.Name), [][]mgl32.Vec3{r.Points}})
		}
	}
	for _, s := range e.Sounds {
		res["Sounds"] = append(res["Sounds"], outline{ctx.LookupThinHash(s.Event), s.Outline()})
	}
	return res
}

// levelGroups returns the node that a level's unit goes under: the level's own, or, in levels
// of the first game, a node for the object sets it is in, or one for what players never see.
// The Blender importer makes collections of them and hides those the game would not draw.
func levelGroups(ctx *extractor.Context, doc *gltf.Document, levelNode uint32, data *level.Level) func(unit int) uint32 {
	if data.Extra == nil {
		return func(int) uint32 { return levelNode }
	}
	if outlines := levelOutlines(ctx, data.Extra); len(outlines) > 0 {
		if extras, ok := doc.Nodes[levelNode].Extras.(map[string]any); ok {
			extras["level_outlines"] = outlines
		}
	}
	time, other := data.Extra.Default()
	groups := make(map[string]uint32)
	return func(unit int) uint32 {
		name := data.Extra.SetsOf(unit)
		hidden := name != ""
		for _, set := range strings.Split(name, " + ") {
			if set != "" && (set == time || set == other) {
				hidden = false
			}
		}
		if level.IsHidden(ctx.LookupHash(data.Units[unit].Path())) {
			name, hidden = "Not drawn by the game", true
		}
		if name == "" {
			return levelNode
		}
		node, ok := groups[name]
		if !ok {
			node = uint32(len(doc.Nodes))
			groups[name] = node
			extras := map[string]any{"node": node, "level_group": name}
			if hidden {
				extras["level_group_hidden"] = 1
			}
			doc.Nodes = append(doc.Nodes, &gltf.Node{Name: name, Extras: extras})
			doc.Nodes[levelNode].Children = append(doc.Nodes[levelNode].Children, node)
		}
		return node
	}
}
