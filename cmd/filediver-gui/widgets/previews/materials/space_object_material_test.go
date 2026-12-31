// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package materials

import (
	"os"
	"strings"
	"testing"

	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/unit/material"
)

// Every input of the recipes has to be in the shader, or it would be left out unnoticed.
func TestSpaceRecipesMatchShader(t *testing.T) {
	src, err := os.ReadFile("shaders/space_object.frag")
	if err != nil {
		t.Fatal(err)
	}
	for kind, r := range spaceRecipes {
		for _, list := range [][]string{r.textures, r.floats, r.vec2s, r.vec3s, r.vec4s} {
			for _, name := range list {
				if !strings.Contains(string(src), name) {
					t.Errorf("kind %d: %s is not in the shader", kind, name)
				}
			}
		}
	}
}

func TestSpaceKinds(t *testing.T) {
	for base, kind := range spaceBases {
		mat := &material.Material{BaseMaterial: base}
		if spaceKindOf(mat) != kind || !IsSpaceObject(mat) {
			t.Errorf("%v: got kind %v, want %v", base, spaceKindOf(mat), kind)
		}
		if _, ok := spaceRecipes[kind]; !ok {
			t.Errorf("kind %v has no recipe", kind)
		}
	}
	if IsSpaceObject(nil) || IsSpaceObject(&material.Material{BaseMaterial: stingray.Sum("x")}) {
		t.Error("anything counts as a space object")
	}
}
