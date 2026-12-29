// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package vehicle_scene

import (
	"bytes"
	"fmt"
	"slices"
	"strings"

	"github.com/qmuntal/gltf"
	"github.com/xypwn/filediver/extractor"
	extr_animation "github.com/xypwn/filediver/extractor/animation"
	extr_material "github.com/xypwn/filediver/extractor/material"
	extr_unit "github.com/xypwn/filediver/extractor/unit"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/unit"
)

// Diver is one diver dummy to place on a seat.
type Diver struct {
	Seat  Seat
	Clips []Clip
}

// Options say what goes into the scene.
type Options struct {
	VehicleClips []Clip
	Divers       []Diver
}

// cancels the Y-up conversion the diver's root bone already carries, once it hangs under a
// vehicle node that carries it too: rotation of +90 degrees about X.
var uncvt = [4]float32{0.70710678, 0, 0, 0.70710678}

// Export returns an extractor for the vehicle unit (the context's file) that writes
// <vehicle>.vehicle_scene.<format> with the chosen vehicle clips and seated divers.
func Export(opts Options) extractor.ExtractFunc {
	return func(ctx *extractor.Context) error {
		cfg := ctx.Config()
		quiet := cfg
		quiet.Model.EnableAnimations = false // clips are added below, by choice
		quiet.Model.EnableAnimationController = false
		quiet.Model.NoBones = false

		imgOpts, err := extr_material.GetImageOpts(ctx)
		if err != nil {
			return err
		}
		doc := extractor.GetDocument(ctx, nil)

		// vehicle
		vctx := ctx.WithConfig(quiet)
		v0 := len(doc.Nodes)
		ctx.Statusf("vehicle model")
		if err := extr_unit.ConvertOpts(vctx, imgOpts, doc); err != nil {
			return fmt.Errorf("vehicle: %w", err)
		}
		vscope := rangeSet(v0, len(doc.Nodes))
		vinfo, err := unitInfo(ctx, ctx.FileID())
		if err != nil {
			return err
		}
		vbones, err := extr_unit.LoadBoneMap(vctx, vinfo)
		if err != nil {
			return fmt.Errorf("vehicle bones: %w", err)
		}
		for _, c := range opts.VehicleClips {
			ctx.Statusf("vehicle clip %v", c.Label)
			if _, err := extr_animation.AddAnimationScoped(vctx, doc, vbones, c.Anim, vscope, "vehicle | "+c.Label); err != nil {
				ctx.Warnf("vehicle clip %v: %v", c.Label, err)
			}
		}

		if len(opts.Divers) > 0 {
			did := stingray.NewFileID(AvatarOf(ctx.Read), typeUnit)
			dctx := ctx.WithFileID(did).WithConfig(quiet)
			d0, s0 := len(doc.Nodes), len(doc.Skins)
			sceneBefore := len(doc.Scenes[0].Nodes)
			ctx.Statusf("diver model")
			if err := extr_unit.ConvertOpts(dctx, imgOpts, doc); err != nil {
				return fmt.Errorf("diver: %w", err)
			}
			if len(doc.Scenes[0].Nodes) <= sceneBefore {
				return fmt.Errorf("diver: no root node added")
			}
			top := doc.Scenes[0].Nodes[len(doc.Scenes[0].Nodes)-1]
			doc.Scenes[0].Nodes = doc.Scenes[0].Nodes[:sceneBefore]
			dinfo, err := unitInfo(ctx, did)
			if err != nil {
				return err
			}
			dbones, err := extr_unit.LoadBoneMap(dctx, dinfo)
			if err != nil {
				return fmt.Errorf("diver bones: %w", err)
			}
			diverSkins := map[uint32]bool{}
			for s := s0; s < len(doc.Skins); s++ {
				diverSkins[uint32(s)] = true
			}
			reach := subtree(doc, top)
			if missing := len(doc.Nodes) - d0 - len(reach); missing > 0 {
				ctx.Warnf("diver: %d nodes not under its root, left out of copies", missing)
			}

			for i, d := range opts.Divers {
				root, scope := top, reach
				if i > 0 {
					root, scope = cloneSubtree(doc, top, diverSkins)
				}
				var way uint32 // 0: none
				seat, ok := findNode(doc, vscope, d.Seat)
				if !ok {
					ctx.Warnf("seat %v not found in the vehicle; diver %d left at the origin", d.Seat.Name, i+1)
					doc.Scenes[0].Nodes = append(doc.Scenes[0].Nodes, root)
				} else {
					if slices.ContainsFunc(d.Clips, func(c Clip) bool { return slides(d.Seat, c) }) {
						// a node between seat and diver, for the way from the door
						way = uint32(len(doc.Nodes))
						doc.Nodes = append(doc.Nodes, &gltf.Node{Name: "way | " + d.Seat.Name})
						doc.Nodes[seat].Children = append(doc.Nodes[seat].Children, way)
						seat = way
					}
					doc.Nodes[seat].Children = append(doc.Nodes[seat].Children, root)
					doc.Nodes[root].Rotation = uncvt
				}
				doc.Nodes[root].Name = "diver | " + d.Seat.Name
				for _, c := range d.Clips {
					ctx.Statusf("diver %v: %v", d.Seat.Name, c.Label)
					anim, err := extr_animation.AddAnimationScoped(dctx, doc, dbones, c.Anim, scope, d.Seat.Name+" | "+c.Label)
					if err != nil {
						ctx.Warnf("diver clip %v: %v", c.Label, err)
					} else if way != 0 && slides(d.Seat, c) {
						slideAnimation(doc, anim, way, vinfo.Bones, d.Seat, c)
					}
				}
			}
		}

		return extractor.SaveDocument(ctx, doc, "vehicle_scene", cfg.Model.Format)
	}
}

func unitInfo(ctx *extractor.Context, id stingray.FileID) (*unit.Info, error) {
	b, err := ctx.Read(id, stingray.DataMain)
	if err != nil {
		return nil, err
	}
	return unit.LoadInfo(bytes.NewReader(b))
}

func rangeSet(a, b int) map[uint32]bool {
	m := map[uint32]bool{}
	for i := a; i < b; i++ {
		m[uint32(i)] = true
	}
	return m
}

func subtree(doc *gltf.Document, root uint32) map[uint32]bool {
	m := map[uint32]bool{}
	var walk func(n uint32)
	walk = func(n uint32) {
		if m[n] {
			return
		}
		m[n] = true
		for _, c := range doc.Nodes[n].Children {
			walk(c)
		}
	}
	walk(root)
	return m
}

func findNode(doc *gltf.Document, scope map[uint32]bool, s Seat) (uint32, bool) {
	alt := fmt.Sprintf("Bone_%08x", s.Node.Value)
	for n := range scope {
		name := doc.Nodes[n].Name
		if name == s.Name || name == alt || strings.EqualFold(name, s.Name) {
			return n, true
		}
	}
	return 0, false
}

// cloneSubtree copies root and everything under it; skinned nodes get copies of their skins
// with joints pointing at the copied bones (meshes and bind matrices are shared).
func cloneSubtree(doc *gltf.Document, root uint32, skins map[uint32]bool) (uint32, map[uint32]bool) {
	nodes := subtree(doc, root)
	remap := map[uint32]uint32{}
	order := make([]uint32, 0, len(nodes))
	var walk func(n uint32)
	walk = func(n uint32) {
		order = append(order, n)
		for _, c := range doc.Nodes[n].Children {
			walk(c)
		}
	}
	walk(root)
	for _, n := range order {
		cp := *doc.Nodes[n]
		cp.Children = nil
		remap[n] = uint32(len(doc.Nodes))
		doc.Nodes = append(doc.Nodes, &cp)
	}
	for _, n := range order {
		for _, c := range doc.Nodes[n].Children {
			doc.Nodes[remap[n]].Children = append(doc.Nodes[remap[n]].Children, remap[c])
		}
	}
	skinRemap := map[uint32]uint32{}
	for s := range skins {
		sk := *doc.Skins[s]
		sk.Joints = make([]uint32, len(doc.Skins[s].Joints))
		for i, j := range doc.Skins[s].Joints {
			if r, ok := remap[j]; ok {
				sk.Joints[i] = r
			} else {
				sk.Joints[i] = j
			}
		}
		if sk.Skeleton != nil {
			if r, ok := remap[*sk.Skeleton]; ok {
				sk.Skeleton = gltf.Index(r)
			}
		}
		skinRemap[s] = uint32(len(doc.Skins))
		doc.Skins = append(doc.Skins, &sk)
	}
	scope := map[uint32]bool{}
	for _, n := range order {
		nn := remap[n]
		scope[nn] = true
		if doc.Nodes[nn].Skin != nil {
			if r, ok := skinRemap[*doc.Nodes[nn].Skin]; ok {
				doc.Nodes[nn].Skin = gltf.Index(r)
			}
		}
	}
	return remap[root], scope
}
