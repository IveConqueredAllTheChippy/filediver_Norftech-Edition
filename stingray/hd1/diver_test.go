// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package hd1

import (
	"bytes"
	"os"
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/animation"
	"github.com/xypwn/filediver/stingray/unit"
)

// A clip with two bones at the origin of their parents, of which only the first stays there.
func TestConvertAnimationRestPose(t *testing.T) {
	var w writer
	w.u32(0, 2)
	w.f32(1)
	w.u32(0, 0)
	w.u16(animInitialPacked)
	origin := func() { w.u16(32767); w.u16(32767); w.u16(32767) }
	unturned := uint32(512<<2 | 512<<12 | 512<<22 | 3)
	for range 2 {
		origin()
		w.u32(unturned)
	}
	key := func(bone, time uint16) { w.u16(2<<14 | bone<<4); w.u16(time) }
	key(0, 1000)
	origin()
	key(1, 0) // at the start, as the initial pose
	origin()
	key(1, 1000)
	w.u16(40000)
	w.u16(32767)
	w.u16(32767)
	w.u16(animKeyEnd)

	rest := []boneRest{
		{[3]float32{1, 2, 3}, [4]float32{0, 1, 0, 0}},
		{[3]float32{4, 5, 6}, [4]float32{0, 0, 0, 1}},
	}
	b, err := convertAnimation(w.b, false, rest)
	if err != nil {
		t.Fatal(err)
	}
	a, err := animation.LoadAnimation(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	first, second := a.Header.InitialTransforms[0], a.Header.InitialTransforms[1]
	if first.Position() != (mgl32.Vec3{1, 2, 3}) || first.Rotation() != (mgl32.Quat{V: mgl32.Vec3{0, 1, 0}}) {
		t.Errorf("first bone at %v %v, want its rest pose", first.Position(), first.Rotation())
	}
	if first.Scale(false) != (mgl32.Vec3{1, 1, 1}) || first.IsAdditive() {
		t.Errorf("first bone has scale %v, additive %v", first.Scale(false), first.IsAdditive())
	}
	if second.Position() != (mgl32.Vec3{}) {
		t.Errorf("second bone at %v, want 0", second.Position())
	}
	var keys []uint16
	for _, e := range a.Entries {
		if _, err := e.Position(); err == nil {
			keys = append(keys, e.Header.Bone())
			if e.Header.TimeMS() == 0 {
				t.Error("key at 0 is still there")
			}
		}
	}
	if len(keys) != 1 || keys[0] != 1 {
		t.Errorf("keys of bones %v, want only the second bone's", keys)
	}
}

func TestEventLabel(t *testing.T) {
	names := make(map[stingray.ThinHash]string)
	events := func(list ...string) (res []stingray.ThinHash) {
		for _, n := range list {
			h := stingray.Sum(n).Thin()
			names[h] = n
			res = append(res, h)
		}
		return res
	}
	lookup := func(h stingray.ThinHash) string {
		if n, ok := names[h]; ok {
			return n
		}
		return h.String()
	}
	for _, c := range []struct {
		events []stingray.ThinHash
		want   string
	}{
		{nil, ""},
		{[]stingray.ThinHash{{Value: 1}}, ""},
		{events("wep_shield", "jog"), "jog wep_shield"},
		{events("no_animation", "walk", "run", "jog"), "jog run"},
		{events("no_animation"), "no_animation"},
	} {
		if got := EventLabel(c.events, lookup); got != c.want {
			t.Errorf("%v: got %q, want %q", c.events, got, c.want)
		}
	}
}

// TestDiver needs an installed game, see TestArchive.
func TestDiver(t *testing.T) {
	dir := os.Getenv("HD1_CONTENTS")
	if dir == "" {
		t.Skip("HD1_CONTENTS not set")
	}
	d, err := stingray.OpenDataDir(t.Context(), dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	load := func(name string) *unit.Info {
		b, err := d.Read(stingray.FileID{Type: typeUnit, Name: stingray.Sum(name)}, stingray.DataMain)
		if err != nil {
			t.Fatal(name, err)
		}
		info, err := unit.LoadInfo(bytes.NewReader(b))
		if err != nil {
			t.Fatal(name, err)
		}
		return info
	}
	civilian := stingray.Sum("characters/character_civilian/character_civilian")
	for name, want := range map[string]stingray.Hash{
		"characters/helldiver_private_01/helldiver_private_01":        Avatar,
		"characters/helldiver_private_01/helldiver_default_male_01":   Avatar,
		"characters/helldiver_private_01/helldiver_default_cape_01":   Avatar,
		"characters/helldiver_private_01/helldiver_default_helmet_01": Avatar,
		"characters/helldiver_private_01/helldiver_terrainboots_perk": Avatar,
		"characters/helldiver_variation/helldiver_default_female_02":  Avatar, // has bones that the avatar has not
		"characters/character_admiral/character_admiral":              civilian,
		"characters/bug_scout/bug_scout":                              stingray.Sum("characters/bug_scout/bug_scout"),
	} {
		if info := load(name); info.StateMachine != want || info.BonesHash != want {
			t.Errorf("%v: state machine %v and bones %v, want %v", name, info.StateMachine, info.BonesHash, want)
		}
	}
	if n := len(load("characters/helldiver_private_01/helldiver_private_01").Materials); n != 3 {
		t.Errorf("the avatar has %v materials, want those of the body, helmet and cape", n)
	}

	clips, capes := 0, 0
	for clip, use := range clipUses(d) {
		if !use.avatar || use.additive {
			continue
		}
		b, err := d.Read(stingray.FileID{Type: typeAnimation, Name: clip}, stingray.DataMain)
		if err != nil {
			t.Fatal(err)
		}
		a, err := animation.LoadAnimation(bytes.NewReader(b))
		if err != nil {
			t.Fatal(err)
		}
		clips++
		list := boneList(d, Avatar)
		cape := stingray.Sum("l_cape_ragdoll4").Thin().Value
		for i := range a.Header.InitialTransforms {
			r := &reader{b: list[4*i:]}
			if r.u32() == cape && a.Header.InitialTransforms[i].Position().Len() > 0.1 {
				capes++
			}
		}
	}
	if clips < 300 || capes < clips*9/10 {
		t.Errorf("%v clips, %v with the cape in place", clips, capes)
	}
	t.Logf("%v clips, %v with the cape in place", clips, capes)
}
