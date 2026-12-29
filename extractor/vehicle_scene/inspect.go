// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

// Package vehicle_scene finds the animations that belong to a unit (its own state machine clips,
// clips in its animations folder that the state machine does not link, and the diver clips the
// avatar's state machine plays for it) and exports the unit with diver dummies placed on its
// seats, each carrying the chosen clips, as one glTF/glb. Built for vehicles, works for any unit.
package vehicle_scene

import (
	"bytes"
	"fmt"
	"sort"
	"strings"

	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/animation"
	"github.com/xypwn/filediver/stingray/hd1"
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
	Anim     stingray.Hash
	Label    string  // display name
	Event    string  // diver clips: the state machine event that plays it
	Group    string  // "vehicle" (the unit's own), "loose" (in its folder, not linked), "<short>" (diver clip named after the unit) or "generic"
	Length   float32 // seconds, 0 if unreadable
	Seats    []int   // diver clips: indices into Info.Seats it most likely belongs to
	State    string  // own clips: the state machine state that first plays it ("layer/state")
	Loop     bool    // own clips: that state loops
	Additive bool    // own clips: that state is additive
	// Events are the animation events that lead to a state playing an own clip. The game
	// sends one event to a vehicle and to the parts mounted on it (see [MatchingClip]).
	Events []stingray.ThinHash
	With   stingray.Hash // diver clips: the unit's own clip that plays along (0: found by name)
	// Slide is how many seconds the game takes to move the diver from the seat's door to the
	// seat while the clip plays, less than 0 for out again. 0: the clip itself moves them.
	Slide float32
}

// Blend is a blend state of the unit's state machine: several clips mixed by weights.
type Blend struct {
	State   string    // "layer/state"
	Clips   []int     // indices into Info.VehicleClips
	Weights []float32 // default weights (the state's own, or the first clip alone), one per clip
	Formula []string  // the state's blend functions as text, if any
	// Own is the state's weight formula over Info.Vars (nil: none, or not understood).
	Own *BlendFormula
}

// Seat is a node of the vehicle a diver sits on.
type Seat struct {
	Name string
	Node stingray.ThinHash
	Door stingray.ThinHash // node where a diver gets in, for clips with Slide (0: none)
}

// Info is what Inspect finds for a vehicle.
type Info struct {
	Vehicle      stingray.Hash
	Avatar       stingray.Hash // the diver unit of this game
	Short        string        // event prefix used for diver clips, e.g. "lav", "frv"
	VehicleClips []Clip
	DiverClips   []Clip
	Seats        []Seat
	Blends       []Blend
	// Vars are the animation variables of the unit's state machine (the blend formulas'
	// inputs), with their defaults and the range the formulas look at.
	Vars []BlendVar
	// LooseClips are animations in the unit's animation(s) folder that its state machine
	// does not link; filled by [FindLooseClips].
	LooseClips []Clip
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
	info, err := InspectUnit(read, lookupHash, lookupThin, vehicle)
	if err != nil {
		return nil, err
	}
	if info.Avatar != Avatar {
		return info, nil // Helldivers 1: done above (inspectHD1)
	}
	return info.inspectDivers(read, lookupThin)
}

// InspectUnit is Inspect without the diver clips: the unit's seats, clips and blends.
func InspectUnit(read ReadFunc, lookupHash func(stingray.Hash) string, lookupThin func(stingray.ThinHash) string, vehicle stingray.Hash) (*Info, error) {
	ub, err := read(stingray.NewFileID(vehicle, typeUnit), stingray.DataMain)
	if err != nil {
		return nil, fmt.Errorf("vehicle unit: %w", err)
	}
	ui, err := unit.LoadInfo(bytes.NewReader(ub))
	if err != nil {
		return nil, fmt.Errorf("vehicle unit: %w", err)
	}
	info := &Info{Vehicle: vehicle, Avatar: AvatarOf(read)}
	isHD1 := info.Avatar != Avatar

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

	// the unit's own clips (from its state machine), with the state that plays each
	if ui.StateMachine.Value != 0 {
		if sm, err := loadSM(read, ui.StateMachine); err == nil {
			for i, n := range sm.AnimationVariableNames {
				v := BlendVar{Name: lookupThin(n)}
				if i < len(sm.AnimationVariableValues) {
					v.Default = sm.AnimationVariableValues[i]
				}
				v.Min, v.Max = v.Default, v.Default
				info.Vars = append(info.Vars, v)
			}
			idx := map[stingray.Hash]int{}
			for li, l := range sm.Layers {
				var events [][]stingray.ThinHash
				if isHD1 {
					events = hd1.StateEvents(l)
				}
				for si, s := range l.States {
					state := stateLabel(li, si, s, lookupHash)
					eventLabel := ""
					if isHD1 {
						if eventLabel = hd1.EventLabel(events[si], lookupThin); eventLabel != "" {
							state = fmt.Sprintf("layer %d / %v", li+1, eventLabel)
						}
					}
					var members []int
					for _, h := range s.AnimationHashes {
						i, ok := idx[h]
						if !ok {
							i = len(info.VehicleClips)
							idx[h] = i
							label := shortAnimName(lookupHash(h))
							if isHD1 && strings.HasPrefix(label, "0x") {
								label = hd1.ClipLabel(h, eventLabel)
							}
							info.VehicleClips = append(info.VehicleClips, Clip{Anim: h, Label: label, Group: "vehicle", Length: clipLength(read, h), State: state, Loop: s.Loop, Additive: s.Additive})
						}
						members = append(members, i)
					}
					if s.Type == state_machine.StateType_Blend && len(members) > 1 {
						b := Blend{State: state, Clips: members}
						if len(s.AnimationWeights) == len(members) {
							b.Weights = append([]float32(nil), s.AnimationWeights...)
						}
						for _, f := range s.CustomBlendFuncDefinition {
							if t, err := f.MarshalText(); err == nil {
								b.Formula = append(b.Formula, f.DriverType.String()+": "+string(t))
							}
						}
						exprs := splitBlendFuncs(s.CustomBlendFuncDefinition)
						b.Own = newBlendFormula(exprs, len(members))
						if b.Own != nil {
							widenRanges(info.Vars, b.Own.Weights)
						}
						info.Blends = append(info.Blends, b)
					}
				}
			}
			for h, evs := range clipEvents(sm) {
				if i, ok := idx[h]; ok {
					info.VehicleClips[i].Events = evs
				}
			}
			// named clips first, then by name; keep blend indices valid
			order := make([]int, len(info.VehicleClips))
			for i := range order {
				order[i] = i
			}
			sort.SliceStable(order, func(i, j int) bool {
				a, b := info.VehicleClips[order[i]].Label, info.VehicleClips[order[j]].Label
				if ua, ub := strings.HasPrefix(a, "0x"), strings.HasPrefix(b, "0x"); ua != ub {
					return ub
				}
				return a < b
			})
			newIdx := make([]int, len(order))
			sorted := make([]Clip, len(order))
			for n, o := range order {
				newIdx[o] = n
				sorted[n] = info.VehicleClips[o]
			}
			info.VehicleClips = sorted
			for bi := range info.Blends {
				for k, c := range info.Blends[bi].Clips {
					info.Blends[bi].Clips[k] = newIdx[c]
				}
				if len(info.Blends[bi].Weights) != len(info.Blends[bi].Clips) {
					// no weights stored: start with the first clip alone (an even mix of a
					// directional walk blend cancels out)
					info.Blends[bi].Weights = make([]float32, len(info.Blends[bi].Clips))
					info.Blends[bi].Weights[0] = 1
				}
			}
		}
	}

	if isHD1 {
		return info, inspectHD1(read, info, ui)
	}
	return info, nil
}

// inspectDivers adds the diver clips: avatar state machine events named after the vehicle.
func (info *Info) inspectDivers(read ReadFunc, lookupThin func(stingray.ThinHash) string) (*Info, error) {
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
	if len(info.Seats) > 0 {
		// generic vehicle clips only mean something for units a diver sits in
		groups = append(groups, struct{ prefix, group string }{"vehicle_", "generic"})
	}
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
					if len(c.Seats) == 0 && len(info.Seats) == 1 && g.group != "generic" {
						c.Seats = []int{0} // one seat (an exosuit): every clip named after the unit is its
					}
					info.DiverClips = append(info.DiverClips, c)
				}
			}
		}
	}
	return info, nil
}

func stateLabel(layer, state int, s state_machine.State, lookupHash func(stingray.Hash) string) string {
	n := s.ResolvedName
	if n == "" && s.Name.Value != 0 {
		n = lookupHash(s.Name)
	}
	if n == "" {
		n = fmt.Sprintf("state %d", state+1)
	}
	return fmt.Sprintf("layer %d / %v", layer+1, n)
}

// FindLooseClips fills info.LooseClips with the animations in the unit's own "animation" or
// "animations" folder (next to the unit file) that its state machine does not link.
// anims lists every animation file of the build.
func FindLooseClips(read ReadFunc, lookupHash func(stingray.Hash) string, info *Info, anims []stingray.Hash) {
	info.LooseClips = nil
	unitPath := strings.ReplaceAll(lookupHash(info.Vehicle), "\\", "/")
	i := strings.LastIndex(unitPath, "/")
	if i < 0 || strings.HasPrefix(unitPath, "0x") {
		return
	}
	dir := strings.ToLower(unitPath[:i+1])
	linked := map[stingray.Hash]bool{}
	for _, c := range info.VehicleClips {
		linked[c.Anim] = true
	}
	for _, h := range anims {
		if linked[h] {
			continue
		}
		n := strings.ToLower(strings.ReplaceAll(lookupHash(h), "\\", "/"))
		rest, ok := strings.CutPrefix(n, dir)
		if !ok {
			continue
		}
		if !strings.HasPrefix(rest, "animation/") && !strings.HasPrefix(rest, "animations/") {
			continue
		}
		info.LooseClips = append(info.LooseClips, Clip{Anim: h, Label: shortAnimName(lookupHash(h)), Group: "loose", Length: clipLength(read, h)})
	}
	sort.Slice(info.LooseClips, func(i, j int) bool { return info.LooseClips[i].Label < info.LooseClips[j].Label })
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

// GuessSeats picks the seats a clip or event suffix ("enter_driver", "exit_back_left", "idle") points at.
func GuessSeats(suffix string, seats []Seat) []int { return guessSeats(suffix, seats) }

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
