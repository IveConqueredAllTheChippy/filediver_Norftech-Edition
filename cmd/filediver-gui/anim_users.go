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
			b, err := dd.Read(id, stingray.DataMain)
			if err != nil {
				continue
			}
			ui, err := unit.LoadInfo(bytes.NewReader(b))
			if err != nil || ui.StateMachine.Value == 0 {
				continue
			}
			smUnits[ui.StateMachine] = append(smUnits[ui.StateMachine], id.Name)
		}
		byAnim := map[stingray.Hash][]stingray.Hash{}
		animated := map[stingray.Hash]bool{}
		for sm, us := range smUnits {
			b, err := dd.Read(stingray.NewFileID(sm, stateMachineTypeHash), stingray.DataMain)
			if err != nil {
				continue
			}
			s, err := state_machine.LoadStateMachine(bytes.NewReader(b))
			if err != nil {
				continue
			}
			seen := map[stingray.Hash]bool{}
			for _, l := range s.Layers {
				for _, st := range l.States {
					for _, h := range st.AnimationHashes {
						if seen[h] {
							continue
						}
						seen[h] = true
						byAnim[h] = append(byAnim[h], us...)
					}
				}
			}
			if len(seen) > 0 {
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
