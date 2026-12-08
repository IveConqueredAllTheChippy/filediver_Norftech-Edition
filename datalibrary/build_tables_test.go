// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package datalib

import (
	"bytes"
	"os"
	"reflect"
	"testing"

	"github.com/xypwn/filediver/stingray"
)

// Manual check: HD2_BUILD_TYPELIB / HD2_BUILD_ENTITIES = plaintext tables of a build.
func TestUseBuildTables(t *testing.T) {
	tlPath, entPath := os.Getenv("HD2_BUILD_TYPELIB"), os.Getenv("HD2_BUILD_ENTITIES")
	if tlPath == "" || entPath == "" {
		t.Skip("HD2_BUILD_TYPELIB / HD2_BUILD_ENTITIES not set")
	}
	tl, _ := os.ReadFile(tlPath)
	ents, _ := os.ReadFile(entPath)
	d, err := ExtractEntityData(tl, ents)
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := EncodeEntityData(&buf, d); err != nil {
		t.Fatal(err)
	}
	t.Logf("encoded: %d bytes", buf.Len())
	d2, err := DecodeEntityData(&buf)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(d.Mounts, d2.Mounts) || !reflect.DeepEqual(d.Units, d2.Units) || !reflect.DeepEqual(d.Masks, d2.Masks) {
		t.Fatal("decoded entity data differs")
	}
	UseEntityData(d2)
	defer UseEntityData(nil)
	mounts, err := ParseMountComponents()
	t.Logf("mounts: %d, err %v", len(mounts), err)
	units, err := ParseUnitComponents()
	t.Logf("units: %d, err %v", len(units), err)
	masks, err := ParseVisibilityMasks()
	t.Logf("visibility masks: %d, err %v", len(masks), err)
	for _, e := range []string{"content/fac_helldivers/vehicles/lav/lav", "content/fac_helldivers/vehicles/frv/frv", "content/fac_helldivers/vehicles/rover/rover"} {
		h := stingray.Sum(e)
		m := mounts[h]
		_, hasMask := masks[h]
		_, hasMaskU := masks[units[h].UnitPath]
		t.Logf("%v: unit %v, mask %v/%v, mounts %+v", e, units[h].UnitPath, hasMask, hasMaskU, m.Infos)
	}
}
