// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package ragdoll

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xypwn/filediver/stingray"
)

func TestBrokenFiles(t *testing.T) {
	for _, b := range [][]byte{nil, make([]byte, 0x100), []byte(strings.Repeat("TAG0", 100))} {
		if r, err := Load(b); err == nil {
			t.Errorf("%d bytes gave %v", len(b), r)
		}
	}
}

// TestGameFiles reads a folder of .ragdoll_profile files: FD_RAGDOLLS=<folder>.
func TestGameFiles(t *testing.T) {
	dir := os.Getenv("FD_RAGDOLLS")
	if dir == "" {
		t.Skip("FD_RAGDOLLS not set")
	}
	files, _ := filepath.Glob(filepath.Join(dir, "*"))
	bodies, joints, breaking, solids, apart := 0, 0, 0, 0, 0
	inCone, inPlane, against, balls := 0, 0, 0, 0
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		r, err := Load(b)
		if err != nil {
			t.Errorf("%s: %v", filepath.Base(f), err)
		}
		if r == nil {
			continue
		}
		if len(r.Profiles) == 0 {
			t.Errorf("%s: profiles %v", filepath.Base(f), r.Profiles)
		}
		for _, x := range r.Bodies {
			bodies++
			solids += len(x.Solids)
			if x.Bone.Value == 0 || x.Node < 0 || !(x.Mass > 0) || len(x.Solids) == 0 || !(x.Friction > 0) {
				t.Errorf("%s: body %s bone %v node %d mass %v solids %d friction %v", filepath.Base(f), x.Name, x.Bone, x.Node, x.Mass, len(x.Solids), x.Friction)
			}
			if name, ok := strings.CutPrefix(x.Name, "ragdoll_"); ok && stingray.Sum(name).Thin() != x.Bone {
				t.Logf("%s: body %s is not on that bone", filepath.Base(f), x.Name)
			}
		}
		for _, j := range r.Joints {
			joints++
			if j.Breakable {
				breaking++
			}
			if j.Kind == JointOther {
				t.Errorf("%s: joint %s of an unknown kind", filepath.Base(f), j.Name)
			}
			// both bodies must agree on where the joint is
			a := r.Bodies[j.Child].Pose.Mul4(j.ChildFrame).Col(3)
			p := r.Bodies[j.Parent].Pose.Mul4(j.ParentFrame).Col(3)
			if a.Sub(p).Len() > 0.05 {
				apart++
				t.Errorf("%s: joint %s has its ends %v apart", filepath.Base(f), j.Name, a.Sub(p).Len())
			}
			if j.Kind == JointRagdoll {
				// the pose the creature stands in should lie inside the limits
				balls++
				x := r.Bodies[j.Child].Pose.Mul4(j.ChildFrame).Col(0).Vec3()
				pf := r.Bodies[j.Parent].Pose.Mul4(j.ParentFrame)
				swing := math.Acos(float64(min(1, max(-1, x.Dot(pf.Col(0).Vec3())))))
				up := float32(math.Asin(float64(min(1, max(-1, x.Dot(pf.Col(1).Vec3()))))))
				if swing <= float64(j.Cone)+0.02 {
					inCone++
				}
				if up >= j.Plane.Min-0.02 && up <= j.Plane.Max+0.02 {
					inPlane++
				}
				if -up >= j.Plane.Min-0.02 && -up <= j.Plane.Max+0.02 {
					against++
				}
			}
			if j.Cone < 0 || j.Cone > math.Pi+0.01 || j.Twist.Min > j.Twist.Max {
				t.Errorf("%s: joint %s cone %v twist %v", filepath.Base(f), j.Name, j.Cone, j.Twist)
			}
		}
	}
	t.Logf("ball joints %d, at rest inside the cone %d, inside the plane limit %d (%d with the sign turned round)", balls, inCone, inPlane, against)
	t.Logf("%d files, %d bodies, %d solids, %d joints, %d can break, %d with ends more than 5 cm apart", len(files), bodies, solids, joints, breaking, apart)
}
