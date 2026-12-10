// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package main

// Which units play an animation: a one-time background scan of the build's units and their
// state machines (idea from mrbluehi's evil-ai-filediver, written here from scratch), plus a
// quick guess from the clip's path (".../<unit folder>/animation(s)/<clip>" -> the units in
// that folder).

import (
	"bytes"
	"context"
	"slices"
	"strings"
	"sync"

	vs "github.com/xypwn/filediver/extractor/vehicle_scene"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/state_machine"
	"github.com/xypwn/filediver/stingray/unit"
)

type animUsers struct {
	mu       sync.Mutex
	dd       *stingray.DataDir
	done     bool
	progress int
	total    int
	byAnim   map[stingray.Hash][]stingray.Hash // animation -> units
	animated map[stingray.Hash]bool            // units whose state machine plays at least one clip
}

var stateMachineTypeHash = stingray.Sum("state_machine")

func (a *guiApp) startAnimUsersScan(dd *stingray.DataDir) {
	u := &a.animations.users
	u.mu.Lock()
	if u.dd == dd {
		u.mu.Unlock()
		return
	}
	u.dd, u.done, u.progress, u.total, u.byAnim, u.animated = dd, false, 0, 0, nil, nil
	u.mu.Unlock()
	ctx := a.ctx
	go func() {
		var units []stingray.FileID
		for id := range dd.Files {
			if id.Type == unitTypeHash {
				units = append(units, id)
			}
		}
		u.mu.Lock()
		u.total = len(units)
		u.mu.Unlock()
		smUnits := map[stingray.Hash][]stingray.Hash{}
		for i, id := range units {
			if ctx.Err() != nil {
				return
			}
			if i%256 == 0 {
				u.mu.Lock()
				if u.dd != dd {
					u.mu.Unlock()
					return
				}
				u.progress = i
				u.mu.Unlock()
			}
			if sm, ok := unitStateMachine(dd, id.Name); ok {
				smUnits[sm] = append(smUnits[sm], id.Name)
			}
		}
		byAnim := map[stingray.Hash][]stingray.Hash{}
		animated := map[stingray.Hash]bool{}
		for sm, us := range smUnits {
			clips := stateMachineClips(dd, sm)
			for _, h := range clips {
				byAnim[h] = append(byAnim[h], us...)
			}
			if len(clips) > 0 {
				for _, x := range us {
					animated[x] = true
				}
			}
		}
		// the diver first, then by hash, so lists are stable
		for h := range byAnim {
			slices.SortFunc(byAnim[h], func(a, b stingray.Hash) int {
				if a == vs.Avatar {
					return -1
				}
				if b == vs.Avatar {
					return 1
				}
				return a.Cmp(b)
			})
		}
		u.mu.Lock()
		defer u.mu.Unlock()
		if u.dd != dd {
			return
		}
		u.byAnim, u.animated, u.done, u.progress = byAnim, animated, true, len(units)
	}()
}

// unitStateMachine is the state machine a unit names (ok false: none, or
// the unit does not load).
func unitStateMachine(dd *stingray.DataDir, id stingray.Hash) (stingray.Hash, bool) {
	b, err := dd.Read(stingray.NewFileID(id, unitTypeHash), stingray.DataMain)
	if err != nil {
		return stingray.Hash{}, false
	}
	ui, err := unit.LoadInfo(bytes.NewReader(b))
	if err != nil || ui.StateMachine.Value == 0 {
		return stingray.Hash{}, false
	}
	return ui.StateMachine, true
}

// stateMachineClips lists the clips a state machine plays, each once (nil
// if it does not load).
func stateMachineClips(dd *stingray.DataDir, sm stingray.Hash) []stingray.Hash {
	b, err := dd.Read(stingray.NewFileID(sm, stateMachineTypeHash), stingray.DataMain)
	if err != nil {
		return nil
	}
	s, err := state_machine.LoadStateMachine(bytes.NewReader(b))
	if err != nil {
		return nil
	}
	var out []stingray.Hash
	seen := map[stingray.Hash]bool{}
	for _, l := range s.Layers {
		for _, st := range l.States {
			for _, h := range st.AnimationHashes {
				if !seen[h] {
					seen[h] = true
					out = append(out, h)
				}
			}
		}
	}
	return out
}

// animatedUnits reports which of units (all from dd) have a state machine
// that plays at least one clip. Each state machine is read once. progress
// (may be nil) is called now and then with the number of units done.
func animatedUnits(ctx context.Context, dd *stingray.DataDir, units []stingray.Hash, progress func(done int)) map[stingray.Hash]bool {
	out := map[stingray.Hash]bool{}
	plays := map[stingray.Hash]bool{}
	for i, id := range units {
		if ctx.Err() != nil {
			return out
		}
		if progress != nil && i%64 == 0 {
			progress(i)
		}
		sm, ok := unitStateMachine(dd, id)
		if !ok {
			continue
		}
		p, known := plays[sm]
		if !known {
			p = len(stateMachineClips(dd, sm)) > 0
			plays[sm] = p
		}
		if p {
			out[id] = true
		}
	}
	if progress != nil {
		progress(len(units))
	}
	return out
}

// ownerGuesses lists the units in the folder above a clip's animation(s) folder.
func ownerGuesses(lookupHash func(stingray.Hash) string, dd *stingray.DataDir, clip stingray.Hash) []stingray.Hash {
	p := strings.ToLower(strings.ReplaceAll(lookupHash(clip), "\\", "/"))
	i := strings.Index(p, "/animation")
	if i <= 0 {
		return nil
	}
	dir := p[:i+1]
	var out []stingray.Hash
	// the usual layout: <dir>/<last folder name>.unit
	if j := strings.LastIndex(dir[:len(dir)-1], "/"); j >= 0 {
		cand := stingray.Sum(dir + dir[j+1:len(dir)-1])
		if _, ok := dd.Files[stingray.NewFileID(cand, unitTypeHash)]; ok {
			out = append(out, cand)
		}
	}
	if len(out) == 0 && strings.HasPrefix(dir, "content/fac_helldivers/cha_avatar/") {
		out = append(out, vs.Avatar)
	}
	return out
}
