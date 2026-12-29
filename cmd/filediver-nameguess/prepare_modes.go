// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package main

// Preparing the thin-hash and Wwise modes: which 32-bit hashes each file of the build uses
// (bones, animation events and variables, entity settings, level variables) and which Wwise
// events each sound bank holds. The same file kinds as Filediver's
// cmd/tools/filediver-dump-hashes-for-hash-cracker are read, but every hash keeps the file it
// came from: names are guessed from the other, named hashes of the same file.

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/xypwn/filediver/hashes"
	"github.com/xypwn/filediver/nameguess"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/animation"
	"github.com/xypwn/filediver/stingray/entity"
	"github.com/xypwn/filediver/stingray/level"
	"github.com/xypwn/filediver/stingray/shading_environment"
	"github.com/xypwn/filediver/stingray/state_machine"
	"github.com/xypwn/filediver/stingray/unit"
	stingray_wwise "github.com/xypwn/filediver/stingray/wwise"
	"github.com/xypwn/filediver/wwise"
)

// thinRef is one 32-bit hash used by a file.
type thinRef struct {
	file uint64 // file name hash
	kind string // bone, light, material, beat, anim_event, anim_var, component, category, setting, shading_var, level_var, level_ref
	hash uint32
}

// collectThinRefs reads the build's files that refer to things by thin hash.
func collectThinRefs(ctx context.Context, dd *stingray.DataDir, logf func(string, ...any)) []thinRef {
	seen := map[thinRef]bool{}
	var out []thinRef
	add := func(f stingray.FileID, kind string, h uint32) {
		r := thinRef{f.Name.Value, kind, h}
		if h != 0 && !seen[r] {
			seen[r] = true
			out = append(out, r)
		}
	}
	ids := make([]stingray.FileID, 0, len(dd.Files))
	for id := range dd.Files {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, k int) bool {
		if ids[i].Name.Value != ids[k].Name.Value {
			return ids[i].Name.Value < ids[k].Name.Value
		}
		return ids[i].Type.Value < ids[k].Type.Value
	})
	read, bad := 0, 0
	for _, id := range ids {
		if ctx.Err() != nil {
			break
		}
		var load func(b []byte) error
		switch id.Type {
		case stingray.Sum("unit"):
			load = func(b []byte) error {
				info, err := unit.LoadInfo(bytes.NewReader(b))
				if err != nil {
					return err
				}
				for _, bone := range info.Bones {
					add(id, "bone", bone.NameHash.Value)
				}
				for _, l := range info.Lights {
					add(id, "light", l.NameHash.Value)
				}
				for m := range info.Materials {
					add(id, "material", m.Value)
				}
				return nil
			}
		case stingray.Sum("animation"):
			load = func(b []byte) error {
				clip, err := animation.LoadAnimation(bytes.NewReader(b))
				if err != nil {
					return err
				}
				for _, beat := range clip.Header.Beats {
					add(id, "beat", beat.Name.Value)
				}
				return nil
			}
		case stingray.Sum("state_machine"):
			load = func(b []byte) error {
				sm, err := state_machine.LoadStateMachine(bytes.NewReader(b))
				if err != nil {
					return err
				}
				for _, e := range sm.AnimationEventHashes {
					add(id, "anim_event", e.Value)
				}
				for _, v := range sm.AnimationVariableNames {
					add(id, "anim_var", v.Value)
				}
				return nil
			}
		case stingray.Sum("entity"):
			load = func(b []byte) error {
				ent, err := entity.LoadEntity(bytes.NewReader(b), nil)
				if err != nil {
					return err
				}
				for _, info := range ent.Infos {
					for _, h := range info.ComponentThinHashes {
						add(id, "component", h.Value)
					}
					for _, c := range info.Components {
						if c.ComponentHeader != nil {
							for _, h := range c.CategoryNames {
								add(id, "category", h.Value)
							}
						}
						if c.ComponentData != nil {
							for _, h := range c.SettingNames {
								add(id, "setting", h.Value)
							}
						}
					}
				}
				return nil
			}
		case stingray.Sum("shading_environment"):
			load = func(b []byte) error {
				se, err := shading_environment.LoadShadingEnvironment(bytes.NewReader(b))
				if err != nil {
					return err
				}
				for _, v := range se.Variables {
					add(id, "shading_var", v.Name.Value)
				}
				return nil
			}
		case stingray.Sum("level"):
			load = func(b []byte) error {
				lv, err := level.LoadLevel(bytes.NewReader(b), nil)
				if err != nil {
					return err
				}
				for _, md := range lv.Metadata {
					for _, e := range md {
						for _, n := range e.VariableNames {
							add(id, "level_var", n.Value)
						}
					}
				}
				for _, rs := range [][]level.HashIndexRange{lv.PrefabHashIndexRange, lv.UnitHashIndexRange, lv.ParticleHashIndexRange,
					lv.UnkHashIndexRange2, lv.UnkHashIndexRange3, lv.EmbeddedPrefabHashIndexRange, lv.UnkHashIndexRange5} {
					for _, r := range rs {
						add(id, "level_ref", r.Hash.Value)
					}
				}
				return nil
			}
		default:
			continue
		}
		b, err := dd.Read(id, stingray.DataMain)
		if err == nil {
			err = load(b)
		}
		if err != nil {
			bad++
			continue
		}
		read++
		if read%5000 == 0 {
			logf("thin hashes: %d files read, %d hashes so far", read, len(out))
		}
	}
	logf("thin hashes: %d files read (%d could not be read), %d hash uses", read, bad, len(out))
	return out
}

// wwiseEvent is one event of a sound bank.
type wwiseEvent struct {
	bank uint64 // bank file name hash
	id   uint32
}

// collectWwiseEvents reads the event ids of every sound bank of the build.
func collectWwiseEvents(ctx context.Context, dd *stingray.DataDir, logf func(string, ...any)) []wwiseEvent {
	var out []wwiseEvent
	seen := map[wwiseEvent]bool{}
	read, bad := 0, 0
	for id := range dd.Files {
		if ctx.Err() != nil {
			break
		}
		if id.Type != stingray.Sum("wwise_bank") {
			continue
		}
		b, err := dd.Read(id, stingray.DataMain)
		if err != nil {
			bad++
			continue
		}
		bnk, err := stingray_wwise.OpenBnk(bytes.NewReader(b))
		if err != nil {
			bad++
			continue
		}
		read++
		for _, o := range bnk.HircObjects {
			if o.Header.Type == wwise.BnkHircObjectEvent {
				e := wwiseEvent{id.Name.Value, o.Header.ObjectID}
				if !seen[e] {
					seen[e] = true
					out = append(out, e)
				}
			}
		}
	}
	sort.Slice(out, func(i, k int) bool {
		if out[i].bank != out[k].bank {
			return out[i].bank < out[k].bank
		}
		return out[i].id < out[k].id
	})
	logf("Wwise: %d sound banks read (%d could not be read), %d events", read, bad, len(out))
	return out
}

// soundLookupFile is the hash_lookup file that maps the game's own sound keys to Wwise ids.
// A key is the thin hash of the lower-case Wwise name (events, switches and states).
var soundLookupFile = stingray.NewFileID(stingray.Hash{Value: 0xb9ee36888ef19818}, stingray.Sum("hash_lookup"))

// parseSoundLookup reads the sound lookup file: a table of {key, Wwise id} slots, then the
// same pairs as {Wwise id, key}; each table is a u32 slot count and its slots, a zero slot is
// empty. It returns Wwise id -> key, or an error when the two tables do not mirror each other.
func parseSoundLookup(b []byte) (map[uint32]uint32, error) {
	table := func() (map[uint32]uint32, error) {
		if len(b) < 4 {
			return nil, errors.New("sound lookup: too short")
		}
		n := uint64(binary.LittleEndian.Uint32(b))
		if uint64(len(b)-4) < 8*n {
			return nil, errors.New("sound lookup: table runs past the end")
		}
		out := map[uint32]uint32{}
		for i := range n {
			k, v := binary.LittleEndian.Uint32(b[4+8*i:]), binary.LittleEndian.Uint32(b[8+8*i:])
			if k != 0 || v != 0 {
				out[k] = v
			}
		}
		b = b[4+8*n:]
		return out, nil
	}
	byKey, err := table()
	if err != nil {
		return nil, err
	}
	byID, err := table()
	if err != nil {
		return nil, err
	}
	for id, key := range byID {
		if byKey[key] != id {
			return nil, fmt.Errorf("sound lookup: %08x is not in both tables", id)
		}
	}
	if len(byID) == 0 {
		return nil, errors.New("sound lookup: empty")
	}
	return byID, nil
}

// knownThinNames are Filediver's thin names plus every thin name earlier jobs found.
func knownThinNames(jobsDir string) []string {
	names := hashes.ParseHashes(hashes.ThinHashes)
	names = append(names, nameguess.FoundThinNames(jobsDir)...)
	return names
}

// prepareModes writes the extra data of the thin-hash and Wwise modes into data/.
func prepareModes(ctx context.Context, jobDir string, j *nameguess.Job, dd *stingray.DataDir, logf func(string, ...any)) error {
	dataDir := filepath.Join(jobDir, "data")
	if err := writeLines(filepath.Join(dataDir, "thin-known.txt"), "# Known thin names: Filediver's hashes/thinhashes.txt (BSD licence) and names found by earlier jobs", func(w func(string)) {
		seen := map[string]bool{}
		ns := knownThinNames(filepath.Dir(jobDir))
		sort.Strings(ns)
		for _, s := range ns {
			if !seen[s] {
				seen[s] = true
				w(s)
			}
		}
	}); err != nil {
		return err
	}
	refs := collectThinRefs(ctx, dd, logf)
	if err := writeLines(filepath.Join(dataDir, "thin-refs.txt"), "# <file name hash> <kind> <thin hash> for every 32-bit hash a file uses", func(w func(string)) {
		for _, r := range refs {
			w(fmt.Sprintf("%016x %s %08x", r.file, r.kind, r.hash))
		}
	}); err != nil {
		return err
	}
	if j.Mode == nameguess.ModeWwise {
		evs := collectWwiseEvents(ctx, dd, logf)
		if err := writeLines(filepath.Join(dataDir, "wwise-events.txt"), "# <sound bank file name hash> <event id> for every event of every sound bank", func(w func(string)) {
			for _, e := range evs {
				w(fmt.Sprintf("%016x %d", e.bank, e.id))
			}
		}); err != nil {
			return err
		}
		var lookup map[uint32]uint32
		b, err := dd.Read(soundLookupFile, stingray.DataMain)
		if err == nil {
			lookup, err = parseSoundLookup(b)
		}
		if err != nil {
			logf("Wwise: no second hash for the sound names in this build (%v)", err)
		} else {
			logf("Wwise: the build's sound lookup has a second hash for %d names", len(lookup))
		}
		if err := writeLines(filepath.Join(dataDir, "wwise-lookup.txt"), "# <Wwise id> <thin hash of the same name> for every sound, switch and state in the build's sound lookup", func(w func(string)) {
			for _, id := range slices.Sorted(maps.Keys(lookup)) {
				w(fmt.Sprintf("%d %08x", id, lookup[id]))
			}
		}); err != nil {
			return err
		}
	}
	return ctx.Err()
}

// tokens splits a name into its words (lower case, letters and digits).
func tokens(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9')
	})
}
