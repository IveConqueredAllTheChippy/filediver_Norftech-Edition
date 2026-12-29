// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package hd1

import (
	"bytes"
	"testing"

	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/animation"
	"github.com/xypwn/filediver/stingray/bones"
)

func TestConvertBones(t *testing.T) {
	names := []string{"root", "j_hips"}
	var w writer
	w.u32(2, 1)
	for _, name := range names {
		w.u32(stingray.Sum(name).Thin().Value)
	}
	w.u32(2) // bones of the one detail level
	w.b = append(w.b, "root\x00j_hips\x00"...)

	b, err := convertBones(w.b)
	if err != nil {
		t.Fatal(err)
	}
	info, err := bones.LoadBones(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	for i, name := range names {
		if h := info.Hashes[i]; h != stingray.Sum(name).Thin() || info.NameMap[h] != name {
			t.Errorf("bone %v: got %v %q, want %q", i, h, info.NameMap[h], name)
		}
	}
	if _, err := convertBones(w.b[:12]); err == nil {
		t.Error("a cut file gave no error")
	}
}

func TestConvertAnimationAdditive(t *testing.T) {
	for _, mode := range []uint16{animInitialPacked, animInitialUnpacked} {
		var w writer
		w.u32(0, 1)
		w.f32(1)
		w.u32(0, 0)
		w.u16(mode)
		if mode == animInitialPacked {
			w.b = append(w.b, make([]byte, 10)...)
		} else {
			w.b = append(w.b, make([]byte, 28)...)
		}
		w.u16(animKeyEnd)
		for _, additive := range []bool{false, true} {
			b, err := convertAnimation(w.b, additive, nil)
			if err != nil {
				t.Fatal(err)
			}
			anim, err := animation.LoadAnimation(bytes.NewReader(b))
			if err != nil {
				t.Fatal(err)
			}
			if got := anim.IsAdditive(); got != additive {
				t.Errorf("format %v: additive %v, want %v", mode, got, additive)
			}
			if s := anim.Header.InitialTransforms[0].Scale(); !additive && s != [3]float32{1, 1, 1} {
				t.Errorf("format %v: scale %v, want 1", mode, s)
			}
		}
	}
}
