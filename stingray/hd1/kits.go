// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package hd1

// Which units belong together, from the game's settings scripts (FORK.md 128): the
// armours, helmets and capes a Helldiver can wear, and the units mounted on another
// (vehicle guns, exosuit arms, the weapon in a Helldiver's hand).

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/hd1/script"
)

// HelldiverUnit is the unit with the skeleton and state machine everything a
// Helldiver wears and holds is linked to.
const HelldiverUnit = "characters/helldiver_private_01/helldiver_private_01"

var typeLua = stingray.Sum("lua")

// WearKind is where a piece is worn.
type WearKind int

const (
	WearBody WearKind = iota
	WearHelmet
	WearCape
	WearHeavyArmour // shown on top of the body with the perk
	WearTerrainBoots
)

// Wearable is one entry of the game's customization settings.
type Wearable struct {
	Kind         WearKind
	Index        int    // in the game's list, from 1
	Name         string // id of its text, like "cus_body_ranger"
	Male, Female string // unit paths; the same for pieces both can wear
	// Set is shared by the body, helmet and cape that belong together (from 1, 0: none).
	Set int
}

// Mount is a unit hanging from a node of another.
type Mount struct {
	Unit     string
	Name     string // of the mount: the node, numbered if it carries several units
	Node     string
	Offset   [3]float32 // metres
	Rotation [3]float32 // degrees around x, y and z
}

// Assembly is a unit and what is mounted on it.
type Assembly struct {
	Name   string // the unit's path, and which variant it is
	Unit   string
	Mounts []Mount
}

// Kits is what the settings scripts say.
type Kits struct {
	Wearables  []Wearable
	Assemblies []Assembly
}

// LoadKits runs the settings scripts of the game. unitName gives the path of a unit, if known:
// a unit's settings are in the lua file of the same name.
func LoadKits(d *stingray.DataDir, unitName func(stingray.Hash) (string, bool)) (*Kits, error) {
	k := &Kits{}
	var err error
	if k.Wearables, err = loadWearables(d); err != nil {
		return nil, fmt.Errorf("customization settings: %w", err)
	}
	has := func(unit string) bool {
		return unit != "" && len(d.Files[stingray.NewFileID(stingray.Sum(unit), typeUnit)]) > 0
	}
	// The bare unit of the game's Helldivers has no mesh. The armours have its nodes too.
	wearer := Assembly{Unit: HelldiverUnit}
	for _, w := range slices.Backward(k.Wearables) { // (ends with the first of each kind)
		switch w.Kind {
		case WearBody:
			wearer.Unit = w.Male
		case WearHelmet:
			wearer.Mounts = []Mount{{Name: "helmet", Unit: w.Male, Node: "root"}}
		}
	}
	for id := range d.Files {
		if id.Type != typeUnit || len(d.Files[stingray.NewFileID(id.Name, typeLua)]) == 0 {
			continue
		}
		name, ok := unitName(id.Name)
		if !ok {
			continue
		}
		b, err := d.Read(stingray.NewFileID(id.Name, typeLua), stingray.DataMain)
		if err != nil {
			continue
		}
		// A script that fails is one this can't make sense of: its unit has no assembly.
		res, err := script.NewEnv().Run(b)
		if settings, ok := res.(*script.Table); ok && err == nil {
			k.Assemblies = append(k.Assemblies, assembliesOf(name, settings, wearer, has)...)
		}
	}
	slices.SortFunc(k.Assemblies, func(a, b Assembly) int { return strings.Compare(a.Name, b.Name) })
	return k, nil
}

// runSettings runs a script that sets a global table, and returns the table.
func runSettings(d *stingray.DataDir, path, global string) (*script.Table, error) {
	b, err := d.Read(stingray.NewFileID(stingray.Sum(path), typeLua), stingray.DataMain)
	if err != nil {
		return nil, fmt.Errorf("%v: %w", path, err)
	}
	env := script.NewEnv()
	if _, err := env.Run(b); err != nil {
		return nil, fmt.Errorf("%v: %w", path, err)
	}
	t := env.Globals.Table(global)
	if t == nil {
		return nil, fmt.Errorf("%v does not set %v", path, global)
	}
	return t, nil
}

func loadWearables(d *stingray.DataDir) ([]Wearable, error) {
	settings, err := runSettings(d, "lua/settings/customization_settings", "CustomizationSettings")
	if err != nil {
		return nil, err
	}
	// Pieces unlocked together, each group once. They only help to pair pieces.
	var groups [][]string
	for _, src := range [][2]string{
		{"lua/settings/dlc_settings", "DlcSettings"},
		{"lua/settings/progression_settings", "ProgressionSettings"},
	} {
		t, err := runSettings(d, src[0], src[1])
		if err != nil {
			continue
		}
		t.Walk(func(t *script.Table) {
			list := t.Table("unlocks").Table("customization")
			var names []string
			for i := range list.Len() {
				if s, ok := list.Index(i + 1).(string); ok {
					names = append(names, s)
				}
			}
			if len(names) > 1 {
				groups = append(groups, names)
			}
		})
	}
	return wearables(settings, groups), nil
}

func wearables(settings *script.Table, unlockGroups [][]string) []Wearable {
	var res []Wearable
	for _, slot := range []struct {
		key  string
		kind WearKind
		name string // for lists without names: the text of the perk
	}{
		{"body", WearBody, ""}, {"helmet", WearHelmet, ""}, {"cape", WearCape, ""},
		{"heavy_armor", WearHeavyArmour, "perk_heavy_armor"},
		{"all_terrain_boots", WearTerrainBoots, "perk_all_terrain_boots"},
	} {
		list := settings.Table(slot.key)
		for _, k := range list.Keys() { // (not all lists start at 1)
			i, ok := k.(float64)
			if !ok {
				continue
			}
			item := list.Table(k)
			w := Wearable{Kind: slot.kind, Index: int(i), Name: item.String("name")}
			if w.Name == "" {
				w.Name = slot.name
			}
			w.Male, w.Female = item.String("unit_path"), item.String("unit_path")
			if m, f := item.Table("male").String("unit_path"), item.Table("female").String("unit_path"); m != "" || f != "" {
				w.Male, w.Female = m, f
			}
			if w.Male == "" && w.Female == "" {
				continue // "nothing worn"
			}
			res = append(res, w)
		}
	}
	pairSets(res, unlockGroups)
	return res
}

// theme is the part of a piece's name that all pieces of a set share.
func theme(name string) string {
	parts := strings.SplitN(name, "_", 3) // cus_body_ranger
	if len(parts) < 3 {
		return name
	}
	return parts[2]
}

// pairSets numbers the sets: a body with the helmet and the cape of the same name, else
// with the one that is unlocked together with it, if it is the only one left there.
func pairSets(list []Wearable, unlockGroups [][]string) {
	taken := make([]bool, len(list))
	match := func(body int, kind WearKind, fits func(Wearable) bool) bool { // the first that fits
		for i := range list {
			if !taken[i] && list[i].Kind == kind && fits(list[i]) {
				taken[i] = true
				list[i].Set = list[body].Set
				return true
			}
		}
		return false
	}
	type gap struct {
		body int
		kind WearKind
	}
	var gaps []gap
	for i := range list {
		if list[i].Kind != WearBody {
			continue
		}
		list[i].Set = list[i].Index
		for _, kind := range []WearKind{WearHelmet, WearCape} {
			if !match(i, kind, func(w Wearable) bool { return theme(w.Name) == theme(list[i].Name) }) {
				gaps = append(gaps, gap{i, kind})
			}
		}
	}
	for _, g := range gaps {
		for _, group := range unlockGroups {
			if !slices.Contains(group, list[g.body].Name) {
				continue
			}
			left := ""
			n := 0
			for i, w := range list {
				if !taken[i] && w.Kind == g.kind && slices.Contains(group, w.Name) {
					left = w.Name
					n++
				}
			}
			if n == 1 {
				match(g.body, g.kind, func(w Wearable) bool { return w.Name == left })
				break
			}
		}
	}
}

func vector(t *script.Table) (v [3]float32) {
	for i := range v {
		f, _ := t.Index(i + 1).(float64)
		v[i] = float32(f)
	}
	return v
}

// assembliesOf lists the assemblies in a unit's settings. wearer is a dressed Helldiver.
func assembliesOf(name string, s *script.Table, wearer Assembly, has func(unit string) bool) []Assembly {
	var res []Assembly
	add := func(suffix, base string, mounts []Mount) {
		mounts = slices.DeleteFunc(mounts, func(m Mount) bool { return !has(m.Unit) })
		if len(mounts) == 0 || !has(base) {
			return
		}
		seen := map[string]int{}
		for i := range mounts {
			m := &mounts[i]
			if m.Name != "" {
				continue
			}
			m.Name = m.Node
			if seen[m.Node]++; seen[m.Node] > 1 {
				m.Name = fmt.Sprintf("%v %v", m.Node, seen[m.Node])
			}
		}
		if n := len(res); n > 0 && res[n-1].Unit == base && slices.Equal(res[n-1].Mounts, mounts) {
			return
		}
		res = append(res, Assembly{Name: name + suffix, Unit: base, Mounts: mounts})
	}

	// Vehicles and exosuits: guns belong to seats, and an upgrade can bring others.
	seats := seatMounts(s.Table("seat_info"), nil)
	add("", name, flatten(seats))
	upgrades := s.Table("upgrade_info")
	for i := range upgrades.Len() {
		if t := upgrades.Table(float64(i + 1)).Table("seat_info"); t != nil {
			add(fmt.Sprintf("#upgrade_%v", i+1), name, flatten(seatMounts(t, seats)))
		}
	}

	// Bosses have a choice of weapons for each arm.
	slots := s.Table("boss_info").Table("attachment_info")
	most := 0
	for i := range slots.Len() {
		most = max(most, slots.Table(float64(i+1)).Table("attachments").Len())
	}
	for choice := range most {
		var mounts []Mount
		for i := range slots.Len() {
			slot := slots.Table(float64(i + 1))
			options := slot.Table("attachments")
			if n := options.Len(); n > 0 {
				mounts = append(mounts, Mount{
					Unit: options.Table(float64(min(choice, n-1) + 1)).String("unit_path"),
					Node: slot.String("attach_node"),
				})
			}
		}
		suffix := ""
		if choice > 0 {
			suffix = fmt.Sprintf("#weapons_%v", choice+1)
		}
		add(suffix, name, mounts)
	}

	// Objectives: what is defended stands on the unit.
	objective := s.Table("objective_info")
	defend := []Mount{{Unit: objective.String("spawn_defend_unit"), Node: objective.String("spawn_defend_unit_node")}}
	stages := objective.Table("stages")
	for i := range stages.Len() {
		units := stages.Table(float64(i + 1)).Table("spawn_defend_units")
		for j := range units.Len() {
			u := units.Table(float64(j + 1))
			defend = append(defend, Mount{Unit: u.String("unit_path"), Node: u.String("spawn_node")})
		}
	}
	add("", name, defend)

	// Weapons and backpacks, on the Helldiver who has them in use.
	// (Enemies' grenades have the same settings, but no Helldiver throws them.)
	if eq := s.Table("equipment_info"); eq.String("wield_node") != "" && has(name) && !strings.HasPrefix(name, "characters/") {
		rot := vector(eq.Table("wield_rotation")) // yaw, pitch, roll
		add(" on a Helldiver", wearer.Unit, append([]Mount{{
			Unit: name, Node: eq.String("wield_node"),
			Offset: vector(eq.Table("wield_offset")), Rotation: [3]float32{rot[1], rot[2], rot[0]},
		}}, wearer.Mounts...))
	}
	return res
}

// seatMounts returns the guns of each seat. Seats whose guns t does not give keep those in base.
func seatMounts(t *script.Table, base map[float64][]Mount) map[float64][]Mount {
	res := maps.Clone(base)
	if res == nil {
		res = map[float64][]Mount{}
	}
	for _, k := range t.Keys() {
		i, ok := k.(float64)
		if !ok {
			continue
		}
		seat := t.Table(k)
		weapons := []*script.Table{seat}
		list := seat.Table("seat_weapons")
		for j := range list.Len() {
			weapons = append(weapons, list.Table(float64(j+1)))
		}
		var mounts []Mount
		for _, w := range weapons {
			if unit := w.String("weapon_path"); unit != "" {
				mounts = append(mounts, Mount{Unit: unit, Node: w.String("weapon_attach_node")})
			}
		}
		if len(mounts) > 0 {
			res[i] = mounts
		}
	}
	return res
}

func flatten(seats map[float64][]Mount) []Mount {
	var res []Mount
	for _, k := range slices.SortedFunc(maps.Keys(seats), cmp.Compare[float64]) {
		res = append(res, seats[k]...)
	}
	return res
}
