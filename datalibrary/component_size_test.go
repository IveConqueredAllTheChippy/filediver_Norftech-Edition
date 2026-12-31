// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package datalib

import (
	"encoding/binary"
	"testing"
)

// The components are read as arrays, so the size of each struct must match
// the type library, otherwise every entry after the first is read shifted.
// MountComponent is not in the list: ParseMountComponents steps by the library's size.
func TestComponentSizes(t *testing.T) {
	typelib, err := ParseTypeLib(nil)
	if err != nil {
		t.Fatal(err)
	}
	for name, component := range map[string]any{
		"AttachableComponent":          AttachableComponent{},
		"DepositComponent":             DepositComponent{},
		"EffectReferenceComponent":     EffectReferenceComponent{},
		"LocalUnitComponent":           LocalUnitComponent{},
		"TwoPointChainComponent":       TwoPointChainComponent{},
		"WeaponCustomizationComponent": WeaponCustomizationComponent{},
		"WeaponLinkedAmmoComponent":    WeaponLinkedAmmoComponent{},
		"WeaponRoundsComponent":        WeaponRoundsComponent{},
		"WieldableComponent":           WieldableComponent{},
		"WoundableComponent":           WoundableComponent{},
	} {
		desc, ok := typelib.Types[Sum(name)]
		if !ok {
			t.Errorf("%v is not in the type library", name)
			continue
		}
		if got := binary.Size(component); got != int(desc.Size) {
			t.Errorf("%v has %v bytes, the type library says %v", name, got, desc.Size)
		}
	}
}
