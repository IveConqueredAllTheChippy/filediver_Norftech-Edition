// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package gamestats

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestUserBuilds(t *testing.T) {
	h := NewHistory()
	h.Add(cat("2026-12-01", item("e:1", "Liberator", Prop{Section: KeyStats, Key: "dmg", Label: "Damage", Value: "55"})))
	h.Add(cat("2026-12-08", item("e:1", "Liberator", Prop{Section: KeyStats, Key: "dmg", Label: "Damage", Value: "60"})))
	var buf bytes.Buffer
	if err := h.Write(&buf); err != nil {
		t.Fatal(err)
	}
	h, _ = ReadHistory(&buf) // as loaded from the bundle

	dir := t.TempDir()
	for _, c := range []*Catalogue{
		cat("2026-12-10", item("e:1", "Liberator", Prop{Section: KeyStats, Key: "dmg", Label: "Damage", Value: "65"})),
		cat("2026-12-08", item("e:1", "Liberator", Prop{Section: KeyStats, Key: "dmg", Label: "Damage", Value: "99"})), // bundled already
		cat("2026-11-01", item("e:1", "Liberator")), // older than the bundle
	} {
		if _, err := SaveCatalogue(dir, c); err != nil {
			t.Fatal(err)
		}
	}
	os.WriteFile(filepath.Join(dir, "broken.cat.gz"), []byte("not gzip"), 0o644)

	added, err := h.AddCatalogues(dir)
	if err == nil {
		t.Error("broken file not reported")
	}
	if len(added) != 1 || added[0] != "2026-12-10" || len(h.Builds) != 3 {
		t.Fatalf("added %v, builds %v", added, h.Builds)
	}
	hp := h.Find("e:1", KeyStats, "dmg")
	if hp == nil || hp.Runs[len(hp.Runs)-1].Value != "65" || hp.Runs[len(hp.Runs)-1].From != 2 {
		t.Fatalf("runs %+v", hp)
	}
	if again, _ := h.AddCatalogues(dir); len(again) != 0 {
		t.Fatalf("added twice: %v", again)
	}
	if CatalogueFileName("../x y") != "__x_y.cat.gz" {
		t.Error(CatalogueFileName("../x y"))
	}
}
