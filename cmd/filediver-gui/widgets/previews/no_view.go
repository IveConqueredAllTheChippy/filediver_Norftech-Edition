// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package previews

// Why a unit has no picture (the blue "no preview" tile), sorted into a few
// kinds so the Model Grid can put such units on their own tab, or say why.
// [UnitNoView] decides from [MeasureUnit] alone (main data only, no GPU
// work), so a tab can be filled before anything is rendered. [UnitThumbnails.NoView]
// adds what only rendering finds out.

import (
	"strings"

	"github.com/xypwn/filediver/stingray"
)

// NoViewKind says why a unit has no picture.
type NoViewKind int

const (
	// NoViewNone: the unit has something to draw.
	NoViewNone NoViewKind = iota
	// NoViewNotShipped: the meshes are in a geometry group the game does not
	// ship (editor-only proxies, most level markers) or that is missing.
	NoViewNotShipped
	// NoViewNoGeometry: the unit has no meshes at all (controllers, cameras,
	// spawners, empty attachment slots, wreck roots whose parts are other units).
	NoViewNoGeometry
	// NoViewHelperOnly: every mesh is a helper (collision, shadow, culling,
	// navigation); nothing is meant to be seen.
	NoViewHelperOnly
	// NoViewNoData: the unit's data could not be read in this build.
	NoViewNoData
	// NoViewDrawFailed: the meshes load but drawing them gave no picture.
	NoViewDrawFailed
)

func (k NoViewKind) String() string {
	switch k {
	case NoViewNone:
		return ""
	case NoViewNotShipped:
		return "not shipped"
	case NoViewNoGeometry:
		return "no geometry"
	case NoViewHelperOnly:
		return "helper meshes only"
	case NoViewNoData:
		return "no data"
	case NoViewDrawFailed:
		return "draw failed"
	}
	return "unknown"
}

// UnitNoView sorts a unit by its [MeasureUnit] figures. NoViewNone means the
// unit has shown meshes; rendering can still fail ([UnitThumbnails.NoView]).
func UnitNoView(st UnitStats) NoViewKind {
	if st.Err != nil {
		if strings.HasPrefix(st.Err.Error(), "terrain unit") {
			return NoViewNone
		}
		return noViewFromError(st.Err.Error())
	}
	if st.Triangles == 0 {
		if st.AllTriangles == 0 {
			return NoViewNoGeometry
		}
		return NoViewHelperOnly
	}
	return NoViewNone
}

// noViewFromError sorts a measure or render error by its text.
func noViewFromError(e string) NoViewKind {
	switch {
	case strings.Contains(e, "game does not ship"), strings.Contains(e, "geometry_group does not exist"):
		return NoViewNotShipped
	case e == "no meshes", strings.Contains(e, "unable to find mesh"):
		return NoViewNoGeometry
	case strings.HasPrefix(e, "no unit data"), strings.Contains(e, "unit has no main data"),
		strings.Contains(e, "reading DSAR"), strings.Contains(e, "missing from the store"):
		return NoViewNoData
	case e == "no visible meshes":
		return NoViewHelperOnly
	}
	return NoViewDrawFailed
}

// NoView reports why a rendered tile has no picture, with the render
// error's text. NoViewNone if it has a picture or was not rendered yet.
func (t *UnitThumbnails) NoView(id stingray.Hash) (NoViewKind, string) {
	th, ok := t.cache[id]
	if !ok || th.err == nil {
		return NoViewNone, ""
	}
	if th.noView != NoViewNone {
		return th.noView, th.err.Error()
	}
	kind := noViewFromError(th.err.Error())
	if kind == NoViewHelperOnly {
		// "no visible meshes" also covers units with no meshes at all and
		// meshes in a geometry group the game does not ship: the main data
		// tells them apart (cheap, no GPU data read). Worked out once per tile.
		if k := UnitNoView(MeasureUnit(id, t.getResource, t.pv.lookupThinHash, false)); k != NoViewNone {
			kind = k
		}
	}
	th.noView = kind
	return kind, th.err.Error()
}
