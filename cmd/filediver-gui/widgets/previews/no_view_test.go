// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package previews

import "testing"

func TestNoViewFromError(t *testing.T) {
	for _, c := range []struct{ err, want string }{
		{"meshes are in a geometry group the game does not ship", NoViewDevGeometry},
		{"0xad47c2e56785376a.geometry_group does not exist", NoViewGeometry},
		{"no meshes", NoViewNoMeshes},
		{"unable to find mesh to load", NoViewNoMeshes},
		{"no unit data: <nil>", NoViewNoData},
		{"no visible meshes", NoViewOnlyHelpers},
		{"something else", NoViewRenderFailed},
	} {
		if got := noViewFromError(c.err); got != c.want {
			t.Errorf("%q: got %q, want %q", c.err, got, c.want)
		}
	}
}

func TestNoViewShortCoversReasons(t *testing.T) {
	seen := map[string]string{}
	for _, r := range NoViewReasons {
		s := NoViewShort(r)
		if s == "" {
			t.Errorf("%q has no short label", r)
		}
		if o, ok := seen[s]; ok && r != NoViewRenderFailed && o != NoViewRenderFailed {
			t.Errorf("%q and %q share the label %q", r, o, s)
		}
		seen[s] = r
	}
}
