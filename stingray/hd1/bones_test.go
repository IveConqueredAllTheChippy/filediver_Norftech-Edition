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
	"github.com/xypwn/filediver/stingray/unit"
)

// TestBoneTransforms needs an installed game, see TestArchive: a bone's position, rotation
// and scale put together must give its matrix again. Some bones are turned and stretched.
func TestBoneTransforms(t *testing.T) {
	dir := os.Getenv("HD1_CONTENTS")
	if dir == "" {
		t.Skip("HD1_CONTENTS not set")
	}
	d, err := stingray.OpenDataDir(t.Context(), dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for id := range d.Files {
		if id.Type != typeUnit {
			continue
		}
		b, err := d.Read(id, stingray.DataMain)
		if err != nil {
			t.Fatal(err)
		}
		info, err := unit.LoadInfo(bytes.NewReader(b))
		if err != nil {
			t.Fatal(err)
		}
		for _, bone := range info.Bones {
			m := bone.Matrix
			if bone.Index != bone.ParentIndex {
				m = info.Bones[bone.ParentIndex].Matrix.Inv().Mul4(m)
			}
			want, s := m.Mat3(), bone.Transform.Scale
			if want.Det() < 0 {
				continue // mirrored
			}
			got := mgl32.Mat4ToQuat(bone.Transform.Rotation.Mat4()).Mat4().Mat3().Mul3(mgl32.Diag3(s))
			for i := range got {
				if mgl32.Abs(got[i]-want[i]) > 1e-3*max(1, s[0], s[1], s[2]) {
					t.Errorf("unit %v: bone %v has matrix %v, from its parts %v", id.Name, bone.Index, want, got)
					break
				}
			}
			n++
		}
	}
	t.Logf("%v bones", n)
}
