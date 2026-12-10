// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package previews

import (
	"errors"
	"testing"
)

func TestUnitNoView(t *testing.T) {
	for _, c := range []struct {
		st   UnitStats
		want NoViewKind
	}{
		{UnitStats{Triangles: 10, AllTriangles: 20}, NoViewNone},
		{UnitStats{AllTriangles: 20}, NoViewHelperOnly},
		{UnitStats{}, NoViewNoGeometry},
		{UnitStats{Err: errors.New("meshes are in a geometry group the game does not ship")}, NoViewNotShipped},
		{UnitStats{Err: errors.New("0xad47c2e56785376a.geometry_group does not exist")}, NoViewNotShipped},
		{UnitStats{Err: errors.New("no meshes")}, NoViewNoGeometry},
		{UnitStats{Err: errors.New("unable to find mesh to load")}, NoViewNoGeometry},
		{UnitStats{Err: errors.New("no unit data: <nil>")}, NoViewNoData},
		{UnitStats{Err: errors.New("terrain unit, no mesh figures")}, NoViewNone},
		{UnitStats{Err: errors.New("something else")}, NoViewDrawFailed},
	} {
		if got := UnitNoView(c.st); got != c.want {
			t.Errorf("%+v: got %v, want %v", c.st, got, c.want)
		}
	}
}
