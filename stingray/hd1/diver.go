// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package hd1

// The player character. The game animates one unit without a visible model, the
// avatar, and hangs a body, a helmet and a cape onto it, each a unit with the
// avatar's bones but without animations. Read on their own, neither shows an
// animated Helldiver, so:
//
//   - units that follow another unit's skeleton name that unit's state machine
//     (and bones, whose order the clips use) as their own, and
//   - the avatar shows the starting outfit instead of its collision capsule.
//
// Some enemies (elites, special soldiers) have the same bones file as a sibling
// with animations. They get the sibling's state machine in the same way.

import (
	"encoding/binary"
	"fmt"
	"slices"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/xypwn/filediver/stingray"
)

// Avatar is the unit with the Helldiver's skeleton and animations.
var Avatar = stingray.Sum("characters/helldiver_private_01/helldiver_private_01")

// avatarOutfit is what the avatar is shown with.
var avatarOutfit = []stingray.Hash{
	stingray.Sum("characters/helldiver_private_01/helldiver_default_male_01"),
	stingray.Sum("characters/helldiver_private_01/helldiver_default_helmet_01"),
	stingray.Sum("characters/helldiver_private_01/helldiver_default_cape_01"),
}

// animators are the skeletons that have animations.
type animators struct {
	avatar   map[stingray.ThinHash]bool      // the avatar's bones, nil if there is no avatar
	siblings map[stingray.Hash]stingray.Hash // units without a state machine -> the unit with one that has the same bones
}

// boneList returns the names of the bones in a bones file, as stored.
func boneList(d *stingray.DataDir, name stingray.Hash) []byte {
	raw, err := d.ReadRaw(stingray.FileID{Type: typeBones, Name: name}, stingray.DataMain)
	if err != nil {
		return nil
	}
	r := &reader{b: raw}
	n, _ := r.u32(), r.u32()
	if uint64(n)*4 > uint64(len(raw)) {
		return nil
	}
	return r.bytes(4 * int(n))
}

func loadAnimators(d *stingray.DataDir) *animators {
	return d.HD1Once("animators", func() any {
		a := &animators{siblings: make(map[stingray.Hash]stingray.Hash)}
		animated := make(map[string][]stingray.Hash) // by list of bones
		var without []stingray.Hash
		lists := make(map[stingray.Hash]string)
		for id := range d.Files {
			if id.Type != typeBones {
				continue
			}
			list := boneList(d, id.Name)
			if len(list) == 0 {
				continue
			}
			lists[id.Name] = string(list)
			if len(d.Files[stingray.FileID{Type: typeStateMachine, Name: id.Name}]) > 0 {
				animated[string(list)] = append(animated[string(list)], id.Name)
			} else {
				without = append(without, id.Name)
			}
		}
		if list := lists[Avatar]; list != "" && len(animated[list]) > 0 {
			a.avatar = make(map[stingray.ThinHash]bool)
			for i := 0; i < len(list); i += 4 {
				a.avatar[stingray.ThinHash{Value: binary.LittleEndian.Uint32([]byte(list[i:]))}] = true
			}
		}
		for _, name := range without {
			// Bones in the same order, so the clips fit. With more than
			// one to choose from there is no telling which is meant.
			if from := animated[lists[name]]; len(from) == 1 && len(lists[name]) >= 4*4 {
				a.siblings[name] = from[0]
			}
		}
		return a
	}).(*animators)
}

// animatedBy returns the unit whose skeleton and animations a
// unit without a state machine follows in the game, if there is one.
func (u *unitData) animatedBy(d *stingray.DataDir, name stingray.Hash) (stingray.Hash, bool) {
	a := loadAnimators(d)
	// Other characters share some names with the avatar, but not this one.
	if len(a.avatar) > 0 && u.node(stingray.Sum("boss").Thin()) >= 0 && u.followAvatar(a.avatar) {
		return Avatar, true
	}
	from, ok := a.siblings[name]
	return from, ok
}

// followAvatar makes the skins use only the avatar's bones and reports whether that
// works. Two bodies have a few bones more, which follow their parents.
func (u *unitData) followAvatar(avatar map[stingray.ThinHash]bool) bool {
	world := func(node int) mgl32.Mat4 {
		var m mgl32.Mat4
		r := &reader{b: u.worlds[64*node:]}
		for i := range m {
			m[i] = r.f32()
		}
		return m
	}
	bones, extra := 0, 0
	skins := slices.Clone(u.skins)
	for si, s := range skins {
		nodes, invBind := slices.Clone(s.nodes), slices.Clone(s.invBind)
		for i, n := range nodes {
			if int(n) >= u.numNodes {
				return false
			}
			bones++
			if avatar[u.nodeName(int(n))] {
				continue
			}
			extra++
			to := int(n)
			for !avatar[u.nodeName(to)] {
				parent := int(binary.LittleEndian.Uint16(u.parents[4*to+2:]))
				if parent >= to { // the root, parents come first
					return false
				}
				to = parent
			}
			var bind mgl32.Mat4
			r := &reader{b: invBind[64*i:]}
			for j := range bind {
				bind[j] = r.f32()
			}
			bind = world(to).Inv().Mul4(world(int(n))).Mul4(bind)
			var w writer
			for _, v := range bind {
				w.f32(v)
			}
			copy(invBind[64*i:], w.b)
			nodes[i] = uint32(to)
		}
		skins[si].nodes, skins[si].invBind = nodes, invBind
	}
	if bones == 0 || 10*extra > bones {
		return false
	}
	u.skins = skins
	return true
}

func (u *unitData) nodeName(i int) stingray.ThinHash {
	return stingray.ThinHash{Value: binary.LittleEndian.Uint32(u.names[4*i:])}
}

// node returns the index of the node with a name, or -1.
func (u *unitData) node(name stingray.ThinHash) int {
	for i := range u.numNodes {
		if u.nodeName(i) == name {
			return i
		}
	}
	return -1
}

// dress replaces the avatar's meshes with those of the starting outfit. It returns
// the material file for each slot of the outfit. If something is missing
// (in a folder with only some of the bundles), the avatar stays as it is.
func (u *unitData) dress(d *stingray.DataDir) (map[stingray.ThinHash]stingray.Hash, error) {
	var geometries []geometry
	var skins []skin
	var meshes []meshObject // with the index of the skin in place of the game's number
	materials := make(map[stingray.ThinHash]stingray.Hash)
	for _, name := range avatarOutfit {
		raw, err := d.ReadRaw(stingray.FileID{Type: typeUnit, Name: name}, stingray.DataMain)
		if err != nil {
			return nil, fmt.Errorf("outfit %v: %w", name, err)
		}
		part, err := parseUnit(raw)
		if err != nil {
			return nil, fmt.Errorf("outfit %v: %w", name, err)
		}
		drawn, _ := part.drawnMeshes()
		for _, m := range drawn {
			si := part.skin(m)
			if si < 0 {
				return nil, fmt.Errorf("outfit %v: mesh without a skin", name)
			}
			s := part.skins[si]
			nodes := make([]uint32, len(s.nodes))
			for i, n := range s.nodes {
				if int(n) >= part.numNodes {
					return nil, fmt.Errorf("outfit %v: skin uses node %v of %v", name, n, part.numNodes)
				}
				node := u.node(part.nodeName(int(n)))
				if node < 0 {
					return nil, fmt.Errorf("outfit %v: the avatar has no node %v", name, part.nodeName(int(n)))
				}
				nodes[i] = uint32(node)
			}
			s.nodes = nodes
			g := part.geometries[m.Geometry-1]
			geometries, skins = append(geometries, g), append(skins, s)
			meshes = append(meshes, meshObject{Name: m.Name, Geometry: uint32(len(geometries)), Flags: m.Flags})
			for _, slot := range g.materials {
				materials[stingray.Sum(slot).Thin()] = part.material
			}
		}
	}
	for i := range meshes {
		meshes[i].Skin = uint32(len(geometries) + 1 + i)
	}
	u.geometries, u.skins, u.meshes = geometries, skins, meshes
	return materials, nil
}
