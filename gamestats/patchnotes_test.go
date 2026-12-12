// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package gamestats

import (
	"bytes"
	"strings"
	"testing"
)

func num(section, key, label, v string) Prop {
	p := Prop{Section: section, Key: key, Label: label, Value: v}
	p.Num, p.IsNum = parseNum(v)
	return p
}

func TestPatchNotes(t *testing.T) {
	old := cat("2024-02-28",
		item("a", "Railgun", num(KeyStats, "dmg", "Durable damage", "120"), num("Projectile", "dmg2", "Durable damage", "120"),
			num(KeyStats, "uses", "Uses", "4294967295")),
		item("b", "Same", num(KeyStats, "x", "X", "1")),
		item("gone", "Old gun", num(KeyStats, "x", "X", "1")),
		item("c", "Flag", num(KeyStats, "f", "Is huge", "false")))
	cur := cat("2024-03-06",
		item("a", "Railgun", num(KeyStats, "dmg", "Durable damage", "60"), num("Projectile", "dmg2", "Durable damage", "60"),
			num(KeyStats, "uses", "Uses", "1"), num("Weapon data", "noise", "Noise", "Medium")),
		item("b", "Same", num(KeyStats, "x", "X", "1")),
		item("new", "New gun", num(KeyStats, "x", "X", "2"), num("Detail", "y", "Y", "3")),
		item("c", "Flag", num(KeyStats, "f", "Is huge", "true")))

	p := PatchNotes(cur, old)
	if p.Changed != 2 || p.Added != 1 || p.Removed != 1 {
		t.Fatalf("counts %+v", p)
	}
	var md bytes.Buffer
	if err := WriteMarkdown(&md, "T", []*Patch{p}); err != nil {
		t.Fatal(err)
	}
	s := md.String()
	for _, want := range []string{
		"Durable damage decreased from 120 to 60 (-50%)",
		"Uses changed from unlimited to 1",
		"Is huge: now yes (was no)",
		"### New gun *(new)*", "- X: 2",
		"### Old gun *(removed)*",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("markdown lacks %q:\n%s", want, s)
		}
	}
	for _, bad := range []string{"Noise", "Same", "- Y: 3", "Projectile › Durable damage"} {
		if strings.Contains(s, bad) {
			t.Errorf("markdown has %q:\n%s", bad, s)
		}
	}
	var labels []string
	for _, it := range PatchNotesOpts(cur, old, true).Items {
		for _, l := range it.Lines {
			labels = append(labels, it.Name+":"+l.Label)
		}
	}
	if !strings.Contains(strings.Join(labels, ","), "Railgun:Noise") {
		t.Errorf("newStats did not list the new stat: %v", labels)
	}
	var h bytes.Buffer
	if err := WriteHTML(&h, "T <&>", []*Patch{p}); err != nil {
		t.Fatal(err)
	}
	hs := h.String()
	if !strings.HasPrefix(hs, "<!DOCTYPE html>") || !strings.Contains(hs, "T &lt;&amp;&gt;") || !strings.Contains(hs, "</html>") {
		t.Errorf("html head/escape wrong:\n%s", hs[:200])
	}

	r := PatchRange(0, 2, false, func(i int) *Catalogue { return []*Catalogue{old, old, cur}[i] })
	if len(r) != 1 || r[0].To != "2024-03-06" {
		t.Errorf("range: %d patches", len(r))
	}
}
