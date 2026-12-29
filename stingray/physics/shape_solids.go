// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package physics

import (
	"github.com/go-gl/mathgl/mgl32"

	"github.com/xypwn/filediver/stingray/havok"
)

// ShapeSolids gives the geometry of a Havok shape that is not in a physics file (a ragdoll
// body's). Pieces that do not read are left out and named in the error.
func ShapeSolids(shape havok.Ref) ([]Solid, error) {
	var a Actor
	err := a.addSolids(shape, mgl32.Ident4(), 0, nil, Solid{}, 0)
	return a.Solids, err
}
