// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package vehicle_scene

// Helldivers 1: the diver is another unit, its events are not named after the vehicle,
// and the vehicles' seats are listed in the game's scripts instead of following a naming
// scheme.

import (
	"bytes"
	"strings"

	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/hd1"
	"github.com/xypwn/filediver/stingray/state_machine"
	"github.com/xypwn/filediver/stingray/unit"
)

// AvatarOf returns the diver dummy unit of the game that read reads from (Avatar if it has none).
func AvatarOf(read ReadFunc) stingray.Hash {
	if _, err := read(stingray.NewFileID(Avatar, typeUnit), stingray.DataMain); err == nil {
		return Avatar
	}
	if _, err := read(stingray.NewFileID(hd1.Avatar, typeUnit), stingray.DataMain); err == nil {
		return hd1.Avatar
	}
	return Avatar
}

// IsAvatar reports whether a unit is the diver dummy of either game.
func IsAvatar(u stingray.Hash) bool { return u == Avatar || u == hd1.Avatar }

// hd1Clip is a diver event and the event that the vehicle gets at the same time, if any.
type hd1Clip struct {
	diver, vehicle string
	slide          float32 // Clip.Slide: enter_time, or exit_time as a negative number
}

type hd1Seat struct {
	node  string // attach_node
	door  string // enter_node, "" if not known
	clips []hd1Clip
}

type hd1Vehicle struct {
	short string
	units []string
	seats []hd1Seat
}

// hd1Vehicles is what the vehicles' settings in the game's scripts say about their seats.
var hd1Vehicles = []hd1Vehicle{
	{"bike", []string{"gameobject_bike_01"}, []hd1Seat{
		{"j_character_main_seat", "j_character_main_attach", []hd1Clip{
			{"enter_bike_side", "enter_bike_side", 2}, {"bike_idle", "idle", 0}, {"lean_left", "lean_left", 0}, {"lean_right", "", 0},
			{"exit_bike_side", "exit_apc_front", -1.2},
		}},
		{"j_character_secondary_seat", "j_character_secondary_attach", []hd1Clip{{"enter_bike_back", "enter_apc_back", 1}, {"exit_bike_back", "exit_apc_back", -1.1}}},
	}},
	{"apc", []string{"gameobject_infantryvehicle", "gameobject_infantryvehicle_cannon"}, []hd1Seat{
		{"seat_driver", "enter_driver", []hd1Clip{{"enter_apc_front", "enter_apc_front", 2}, {"exit_apc_right", "exit_apc_front", -0.9}}},
		{"seat_gunner", "enter_gunner", []hd1Clip{{"enter_apc_back", "enter_apc_back", 2}, {"exit_apc_back", "exit_apc_back", -0.9}}},
		{"seat_passenger_1", "enter_passenger_1", []hd1Clip{{"enter_apc_right", "enter_apc_right", 2}, {"exit_apc_right", "exit_apc_right", -0.9}}},
		{"seat_passenger_2", "enter_passenger_2", []hd1Clip{{"enter_apc_right", "enter_apc_left", 2}, {"exit_apc_right", "exit_apc_left", -0.9}}},
	}},
	{"tankdestroyer", []string{"gameobject_tankdestroyer_01"}, []hd1Seat{
		{"j_front_enter_attach", "j_front_enter", []hd1Clip{{"enter_apc_front", "enter_apc_front", 2}, {"exit_apc_right", "exit_apc_front", -0.9}}},
		{"j_back_enter_attach", "j_back_enter", []hd1Clip{{"enter_apc_back", "enter_apc_back", 2}, {"exit_apc_back", "exit_apc_back", -0.9}}},
	}},
	{"mechsuit", []string{"gameobject_mechsuit_01", "gameobject_mechsuit_02", "gameobject_mechsuit_03", "gameobject_mechsuit_autocannon_01"}, []hd1Seat{
		{"j_character_attach", "j_character_climb_in", []hd1Clip{{"enter_mechsuit", "", 1.13333}, {"exit_mechsuit", "", -0.666}}},
	}},
	{"mannable_turret", []string{"gameobject_mannable_turret_01"}, []hd1Seat{
		{"j_character_attach", "j_character_climb_in", []hd1Clip{{"enter_mannable_turret", "mount", 0.8}, {"mannable_turret_idle", "idle", 0}, {"exit_mannable_turret", "dismount", -0.666}}},
	}},
	{"dropship", []string{"shuttle_01"}, []hd1Seat{
		{"j_left_character_climb_in", "", []hd1Clip{{"enter_dropship_left", "", 0}}},
		{"j_right_character_climb_in", "", []hd1Clip{{"enter_dropship_right", "", 0}}},
	}},
	{"hellpod", []string{"gameobject_hellpod_menu"}, []hd1Seat{
		{"j_character_attach", "j_character_climb_in", []hd1Clip{{"climb_in_to_pod", "", 3}, {"climb_out_of_pod", "", -2.4}}},
	}},
}

// inspectHD1 fills in the seats and the diver clips.
func inspectHD1(read ReadFunc, info *Info, ui *unit.Info) error {
	info.Seats, info.DiverClips = nil, nil
	var v *hd1Vehicle
	for i := range hd1Vehicles {
		for _, name := range hd1Vehicles[i].units {
			if stingray.Sum("gameobjects/"+name) == info.Vehicle {
				v = &hd1Vehicles[i]
			}
		}
	}
	if v == nil {
		return nil
	}
	info.Short = v.short

	ab, err := read(stingray.NewFileID(hd1.Avatar, typeUnit), stingray.DataMain)
	if err != nil {
		return err
	}
	ai, err := unit.LoadInfo(bytes.NewReader(ab))
	if err != nil {
		return err
	}
	diver, err := loadSM(read, ai.StateMachine)
	if err != nil {
		return err
	}
	own, _ := loadSM(read, ui.StateMachine) // nil if the vehicle has none

	nodes := map[stingray.ThinHash]bool{}
	for _, b := range ui.Bones {
		nodes[b.NameHash] = true
	}
	seats := map[hd1Clip][]int{}
	var order []hd1Clip
	for _, s := range v.seats {
		node := stingray.Sum(s.node).Thin()
		if !nodes[node] {
			continue
		}
		for _, c := range s.clips {
			if seats[c] == nil {
				order = append(order, c)
			}
			seats[c] = append(seats[c], len(info.Seats))
		}
		seat := Seat{Name: s.node, Node: node}
		if door := stingray.Sum(s.door).Thin(); nodes[door] {
			seat.Door = door
		}
		info.Seats = append(info.Seats, seat)
	}
	uses := map[string]int{}
	for _, c := range order {
		uses[c.diver]++
	}
	for _, c := range order {
		anim := eventClip(diver, c.diver)
		if anim.Value == 0 {
			continue
		}
		clip := Clip{Anim: anim, Label: c.diver, Event: c.diver, Group: v.short, Length: clipLength(read, anim), Seats: seats[c], Slide: c.slide}
		if uses[c.diver] > 1 { // the same clip on two seats, with another door
			clip.Label += " | " + strings.TrimPrefix(info.Seats[seats[c][0]].Name, "seat_")
		}
		if own != nil && c.vehicle != "" {
			clip.With = eventClip(own, c.vehicle)
		}
		info.DiverClips = append(info.DiverClips, clip)
	}
	return nil
}

// eventClip returns the first clip of the state that an event leads to.
func eventClip(sm *state_machine.StateMachine, event string) stingray.Hash {
	ev := stingray.Sum(event).Thin()
	for _, l := range sm.Layers {
		for _, s := range l.States {
			link, ok := s.StateTransitions[ev]
			if !ok || int64(link.Index) >= int64(len(l.States)) {
				continue
			}
			if to := l.States[link.Index].AnimationHashes; len(to) > 0 {
				return to[0]
			}
		}
	}
	return stingray.Hash{}
}
