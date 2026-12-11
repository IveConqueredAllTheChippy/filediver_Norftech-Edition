// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package deps

import (
	"errors"
	"testing"

	"github.com/xypwn/filediver/stingray"
)

func TestClosureSameNameAndHas(t *testing.T) {
	u := stingray.FileID{Name: stingray.Sum("x"), Type: TypeUnit}
	phys := stingray.FileID{Name: u.Name, Type: stingray.Sum("physics")}
	tex := stingray.FileID{Name: stingray.Sum("t"), Type: TypeTexture}
	deps, notes := Closure([]stingray.FileID{u, tex, tex}, Options{
		Read:   func(id stingray.FileID) ([]byte, error) { return nil, errors.New("no data") },
		ByName: func(h stingray.Hash) []stingray.FileID { return []stingray.FileID{u, phys} },
	})
	if len(deps) != 1 || deps[0].ID != phys || deps[0].Depth != 1 {
		t.Fatalf("deps %+v", deps)
	}
	if len(notes) != 1 { // the unit could not be read; the texture is not read at all
		t.Fatalf("notes %v", notes)
	}
	if refs, err := Refs(nil, tex); refs != nil || err != nil {
		t.Fatal("textures reference nothing")
	}
}
