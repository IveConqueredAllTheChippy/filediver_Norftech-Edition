// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

// Package vehicle_scene finds the animations that belong to a vehicle (its own clips and the
// diver clips the avatar's state machine plays for it) and exports the vehicle with diver
// dummies placed on its seats, each carrying the chosen clips, as one glTF/glb.
package vehicle_scene

import (
	"bytes"
	"fmt"
	"sort"
	"strings"

	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/animation"
	"github.com/xypwn/filediver/stingray/state_machine"
	"github.com/xypwn/filediver/stingray/unit"
)

// Avatar is the diver dummy unit used for seat previews.
var Avatar = stingray.Sum("content/fac_helldivers/cha_avatar/avatar_helldiver")

var (
	typeUnit         = stingray.Sum("unit")
	typeStateMachine = stingray.Sum("state_machine")
	typeAnimation    = stingray.Sum("animation")
)

// Clip is one animation file.
type Clip struct {
	Anim   stingray.Hash
	Label  string  // display name
	Event  string  // diver clips: the state machine event that plays it
	Group  string  // "vehicle", "<short>" (vehicle-specific diver clip) or "generic"
	Length float32 // seconds, 0 if unreadable
	Seats  []int   // diver clips: indices into Info.Seats it most likely belongs to
}

// Seat is a node of the vehicle a diver sits on.
type Seat struct {
	Name string
	Node stingray.ThinHash
}

// Info is what Inspect finds for a vehicle.
type Info struct {
	Vehicle      stingray.Hash
	Short        string // event prefix used for diver clips, e.g. "lav", "frv"
	VehicleClips []Clip
	DiverClips   []Clip
	Seats        []Seat
}

// ReadFunc reads one part of a game file.
type ReadFunc func(id stingray.FileID, typ stingray.DataType) ([]byte, error)

func loadSM(read ReadFunc, h stingray.Hash) (*state_machine.StateMachine, error) {
	b, err := read(stingray.NewFileID(h, typeStateMachine), stingray.DataMain)
	if err != nil {
		return nil, err
	}
	return state_machine.LoadStateMachine(bytes.NewReader(b))
}

func clipLength(read ReadFunc, h stingray.Hash) float32 {
	b, err := read(stingray.NewFileID(h, typeAnimation), stingray.DataMain)
	if err != nil {
		return 0
	}
	a, err := animation.LoadAnimation(bytes.NewReader(b))
	if err != nil {
		return 0
	}
	return a.Header.AnimationLength
}

// seat node name candidates: attach_<pos>, <l|r>_attach_<pos>_<front|rear>, ...
func seatCandidates() []string {
	pos := []string{"driver", "gunner", "passenger", "commander", "boot", "rear", "front", "mg", "turret", "pilot", "copilot", "standing"}
	sfx := []string{"", "_l", "_r", "_left", "_right", "_front", "_rear", "_back", "_1", "_2", "_3", "_4", "_01", "_02", "_03", "_04"}
	var out []string
	for _, p := range pos {
		for _, s := range sfx {
			out = append(out, "attach_"+p+s, "seat_"+p+s)
			for _, side := range []string{"l_", "r_", "left_", "right_"} {
				out = append(out, side+"attach_"+p+s)
			}
		}
	}
	return out
}

// non-seat attach points to leave out
var notSeat = []string{"turret", "weapon", "gun_mount", "mg_mount", "light", "fx", "camera", "hose", "cable", "wheel"}

// Inspect lists a vehicle unit's own clips, the avatar clips its events name, and its seat nodes.
func Inspect(read ReadFunc, lookupHash func(stingray.Hash) string, lookupThin func(stingray.ThinHash) string, vehicle stingray.Hash) (*Info, error) {
	ub, err := read(stingray.NewFileID(vehicle, typeUnit), stingray.DataMain)
	if err != nil {
		return nil, fmt.Errorf("vehicle unit: %w", err)
	}
	ui, err := unit.LoadInfo(bytes.NewReader(ub))
	if err != nil {
		return nil, fmt.Errorf("vehicle unit: %w", err)
	}
	info := &Info{Vehicle: vehicle}

	// short name: last path component ("lav", "frv_supply", ...)
	full := lookupHash(vehicle)
	if i := strings.LastIndex(full, "/"); i >= 0 {
		info.Short = full[i+1:]
	} else {
		info.Short = full
	}

	// seats
	cand := map[stingray.ThinHash]string{}
	for _, c := range seatCandidates() {
		cand[stingray.Sum(c).Thin()] = c
	}
	seen := map[stingray.ThinHash]bool{}
	for _, b := range ui.Bones {
		name, ok := cand[b.NameHash]
		if !ok {
			n := lookupThin(b.NameHash)
			if strings.Contains(n, "attach") || strings.HasPrefix(n, "seat_") {
				name, ok = n, true
			}
		}
		if !ok || seen[b.NameHash] {
			continue
		}
		skip := false
		for _, ns := range notSeat {
			if strings.Contains(name, ns) {
				skip = true
			}
		}
		if skip {
			continue
		}
		seen[b.NameHash] = true
		info.Seats = append(info.Seats, Seat{Name: name, Node: b.NameHash})
	}
	sort.Slice(info.Seats, func(i, j int) bool { return seatOrder(info.Seats[i].Name) < seatOrder(info.Seats[j].Name) })

	// vehicle's own clips (from its state machine)
	if ui.StateMachine.Value != 0 {
		if sm, err := loadSM(read, ui.StateMachine); err == nil {
			have := map[stingray.Hash]bool{}
			for _, l := range sm.Layers {
				for _, s := range l.States {
					for _, h := range s.AnimationHashes {
						if have[h] {
							continue
						}
						have[h] = true
						info.VehicleClips = append(info.VehicleClips, Clip{Anim: h, Label: shortAnimName(lookupHash(h)), Group: "vehicle", Length: clipLength(read, h)})
					}
				}
			}
			sort.Slice(info.VehicleClips, func(i, j int) bool {
				a, b := info.VehicleClips[i].Label, info.VehicleClips[j].Label
				if ua, ub := strings.HasPrefix(a, "0x"), strings.HasPrefix(b, "0x"); ua != ub {
					return ub // named clips first
				}
				return a < b
			})
		}
	}

	// diver clips: avatar state machine events named after the vehicle
	ab, err := read(stingray.NewFileID(Avatar, typeUnit), stingray.DataMain)
	if err != nil {
		return info, nil // no avatar in this game version: vehicle clips only
	}
	ai, err := unit.LoadInfo(bytes.NewReader(ab))
	if err != nil || ai.StateMachine.Value == 0 {
		return info, nil
	}
	asm, err := loadSM(read, ai.StateMachine)
	if err != nil {
		return info, nil
	}
	type tgt struct{ layer, state uint32 }
	byEvent := map[string]map[tgt]bool{}
	for li, l := range asm.Layers {
		for _, s := range l.States {
			for ev, link := range s.StateTransitions {
				n := lookupThin(ev)
				if strings.HasPrefix(n, "0x") || n == "" {
					continue
				}
				if byEvent[n] == nil {
					byEvent[n] = map[tgt]bool{}
				}
				byEvent[n][tgt{uint32(li), link.Index}] = true
			}
		}
	}
	// prefix: the longest of "<short>", "<short minus last _part>", ... that names any event
	prefix := ""
	for p := info.Short; p != ""; {
		for ev := range byEvent {
			if strings.HasPrefix(ev, p+"_") {
				prefix = p
				break
			}
		}
		if prefix != "" {
			break
		}
		i := strings.LastIndex(p, "_")
		if i < 0 {
			break
		}
		p = p[:i]
	}
	groups := []struct{ prefix, group string }{}
	if prefix != "" {
		info.Short = prefix
		groups = append(groups, struct{ prefix, group string }{prefix + "_", prefix})
	}
	groups = append(groups, struct{ prefix, group string }{"vehicle_", "generic"})
	have := map[stingray.Hash]bool{}
	for _, g := range groups {
		var evs []string
		for ev := range byEvent {
			if strings.HasPrefix(ev, g.prefix) {
				evs = append(evs, ev)
			}
		}
		sort.Strings(evs)
		for _, ev := range evs {
			var ts []tgt
			for t := range byEvent[ev] {
				ts = append(ts, t)
			}
			sort.Slice(ts, func(i, j int) bool {
				return ts[i].layer < ts[j].layer || ts[i].layer == ts[j].layer && ts[i].state < ts[j].state
			})
			n := 0
			for _, t := range ts {
				if int(t.layer) >= len(asm.Layers) || int(t.state) >= len(asm.Layers[t.layer].States) {
					continue
				}
				for _, h := range asm.Layers[t.layer].States[t.state].AnimationHashes {
					if have[h] {
						continue
					}
					have[h] = true
					label := ev
					if n > 0 {
						label = fmt.Sprintf("%v (%d)", ev, n+1)
					}
					n++
					c := Clip{Anim: h, Label: label, Event: ev, Group: g.group, Length: clipLength(read, h)}
					c.Seats = guessSeats(strings.TrimPrefix(ev, g.prefix), info.Seats)
					info.DiverClips = append(info.DiverClips, c)
				}
			}
		}
	}
	return info, nil
}

func shortAnimName(n string) string {
	if i := strings.Index(n, "/animation"); i >= 0 {
		if j := strings.LastIndex(n[:i], "/"); j >= 0 {
			return n[j+1:]
		}
	}
	return n
}

func seatOrder(n string) string {
	for i, k := range []string{"driver", "pilot", "gunner", "commander", "front", "passenger", "rear", "boot"} {
		if strings.Contains(n, k) {
			return fmt.Sprintf("%d%v", i, n)
		}
	}
	return "9" + n
}

func hasSide(n, side string) bool {
	s := side[:1]
	return strings.HasPrefix(n, s+"_") || strings.HasSuffix(n, "_"+s) || strings.Contains(n, "_"+side) || strings.HasPrefix(n, side+"_")
}

// guessSeats picks the seats an event suffix ("enter_driver", "exit_back_left", "idle") points at.
func guessSeats(suffix string, seats []Seat) []int {
	tok := map[string]bool{}
	for _, t := range strings.Split(suffix, "_") {
		tok[t] = true
	}
	score := func(n string) int {
		s := 0
		for _, k := range []string{"driver", "gunner", "passenger", "commander", "boot", "pilot"} {
			if tok[k] && strings.Contains(n, k) {
				s += 4
			}
		}
		if (tok["rear"] || tok["back"]) && (strings.Contains(n, "rear") || strings.Contains(n, "back") || strings.Contains(n, "passenger") && !strings.Contains(n, "front")) {
			s += 2
		}
		if tok["front"] && (strings.Contains(n, "front") || strings.Contains(n, "driver")) {
			s += 2
		}
		for _, side := range []string{"left", "right"} {
			if tok[side] {
				if hasSide(n, side) {
					s += 2
				} else if hasSide(n, map[string]string{"left": "right", "right": "left"}[side]) {
					s -= 3
				}
			}
		}
		// front_left on a left-hand-drive vehicle is the driver
		if tok["front"] && tok["left"] && strings.Contains(n, "driver") {
			s += 3
		}
		return s
	}
	best := 0
	for _, st := range seats {
		if v := score(st.Name); v > best {
			best = v
		}
	}
	var out []int
	if best > 0 {
		for i, st := range seats {
			if score(st.Name) == best {
				out = append(out, i)
			}
		}
	}
	// a tie without a side in the event: prefer seats without a side suffix (attach_gunner over
	// attach_gunner_l / _r), if there are any
	if len(out) > 1 && !tok["left"] && !tok["right"] {
		var plain []int
		for _, i := range out {
			if !hasSide(seats[i].Name, "left") && !hasSide(seats[i].Name, "right") {
				plain = append(plain, i)
			}
		}
		if len(plain) > 0 {
			out = plain
		}
	}
	return out
}
