// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package previews

// Why a unit has no picture (the blue "no preview" tile). One set of reasons
// for every grid: the NoView* strings of unit_probe.go. [ProbeUnit] finds
// them before anything is rendered (the Model Grid's No view tab);
// [UnitThumbnails.NoView] works them out for a tile that has already failed,
// so blue tiles in every grid (live, diff, cut content) say why.

import (
	"strings"

	"github.com/xypwn/filediver/stingray"
)

// NoViewRenderFailed: the data looked drawable but the renderer gave no picture.
const NoViewRenderFailed = "failed to render"

// NoViewReasons lists every reason, in the order the No view tab offers them.
var NoViewReasons = []string{
	NoViewNoMeshes, NoViewOnlyHelpers, NoViewNoVertexData, NoViewDevGeometry, NoViewGeometry,
	NoViewNoMeshName, NoViewUnreadable, NoViewNoData, NoViewDecode, NoViewRenderFailed,
}

// NoViewShort is a reason's tile label: a few words that fit under a tile.
func NoViewShort(reason string) string {
	switch reason {
	case "":
		return ""
	case NoViewNoMeshes:
		return "no geometry"
	case NoViewOnlyHelpers:
		return "helper meshes only"
	case NoViewNoVertexData:
		return "no vertex data"
	case NoViewDevGeometry:
		return "not shipped"
	case NoViewGeometry:
		return "geometry group missing"
	case NoViewNoMeshName:
		return "no mesh to pick"
	case NoViewUnreadable:
		return "unreadable"
	case NoViewNoData:
		return "no data"
	case NoViewDecode:
		return "can't decode"
	}
	return "draw failed"
}

// noViewFromError sorts a render error by its text into a reason.
func noViewFromError(e string) string {
	switch {
	case strings.Contains(e, "game does not ship"):
		return NoViewDevGeometry
	case strings.Contains(e, "geometry_group does not exist"), strings.Contains(e, "geometry_group is missing"):
		return NoViewGeometry
	case e == "no meshes", strings.Contains(e, "unable to find mesh"):
		return NoViewNoMeshes
	case strings.HasPrefix(e, "no unit data"), strings.Contains(e, "unit has no main data"),
		strings.Contains(e, "reading DSAR"), strings.Contains(e, "missing from the store"):
		return NoViewNoData
	case e == "no visible meshes":
		return NoViewOnlyHelpers
	}
	return NoViewRenderFailed
}

// NoView reports why a tile has no picture (a NoView* reason) and the render
// error's text. "" if it has a picture or was not rendered yet.
func (t *UnitThumbnails) NoView(id stingray.Hash) (reason, detail string) {
	th, ok := t.cache[id]
	if !ok || th.err == nil {
		return "", ""
	}
	if th.noView == "" {
		// The probe reads only main data (no GPU data), once per failed tile.
		// "no visible meshes" also covers units with no meshes at all and
		// meshes in a geometry group the game does not ship: it tells them apart.
		th.noView = noViewFromError(th.err.Error())
		// Only a tile rendered as one unit is a unit to probe: a kit or an
		// assembly id is not, and probing it would replace the real reason.
		if th.notUnit {
			return th.noView, th.err.Error()
		}
		if p := ProbeUnit(id, t.getResource, t.pv.lookupThinHash); p.NoView != "" {
			th.noView = p.NoView
		}
	}
	return th.noView, th.err.Error()
}
