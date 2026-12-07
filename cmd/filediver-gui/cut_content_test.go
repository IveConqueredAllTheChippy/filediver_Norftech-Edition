// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package main

import "testing"

func TestBuiltinCutContent(t *testing.T) {
	rows, err := loadCutContent(builtinCutContent)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) < 17000 {
		t.Fatalf("built-in list has only %v rows", len(rows))
	}
}
