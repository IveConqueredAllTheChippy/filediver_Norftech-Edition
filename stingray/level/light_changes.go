// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package level

import (
	"bytes"
	"encoding/binary"

	"github.com/xypwn/filediver/stingray/unit"
)

// lightChangeSize is a light's data without its bone, with the unit's number in front.
const lightChangeSize = 112

// LightChanges reads the lights a level sets differently from the units' files, by the
// number of the placed unit (fork, FORK.md 157). A light replaces the unit's light of the
// same name; its bone is not set. data is the level's main file.
func LightChanges(data []byte) map[int][]unit.Light {
	const header = 0x14
	if len(data) < header+4 {
		return nil
	}
	at := int(binary.LittleEndian.Uint32(data[header:]))
	if at == 0 || at+4 > len(data) {
		return nil
	}
	count := int(binary.LittleEndian.Uint32(data[at:]))
	if at += 4; count > (len(data)-at)/lightChangeSize {
		return nil
	}
	changes := map[int][]unit.Light{}
	for i := range count {
		e := data[at+i*lightChangeSize:][:lightChangeSize]
		raw := bytes.Join([][]byte{e[4:8], make([]byte, 4), e[8:]}, nil) // name, bone, the rest
		var l unit.Light
		if _, err := binary.Decode(raw, binary.LittleEndian, &l); err != nil {
			return nil
		}
		n := int(binary.LittleEndian.Uint32(e))
		changes[n] = append(changes[n], l)
	}
	return changes
}
