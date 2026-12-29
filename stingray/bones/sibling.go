// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package bones

import (
	"bytes"
	"strings"

	"github.com/xypwn/filediver/stingray"
)

// Sibling finds the skeleton that a clip with the given number of tracks was made for when
// that is not the .bones file called name (FORK.md 119). Clips name no bones: track i
// drives entry i of the skeleton the clip was made for. The bridge crew share clips between
// generic_human (70 bones) and generic_human_female (69, in another order), so tracks have
// to be matched by bone name. read returns a .bones file's main data. The result is nil
// when no sibling (the name with "_female" added or taken off, or "_male" taken off) has
// that many bones.
func Sibling(name string, tracks int, read func(stingray.FileID) ([]byte, error)) *Info {
	if !strings.Contains(name, "/") {
		return nil
	}
	var cands []string
	if base, ok := strings.CutSuffix(name, "_female"); ok {
		cands = append(cands, base, base+"_male")
	} else if base, ok := strings.CutSuffix(name, "_male"); ok {
		cands = append(cands, base, base+"_female")
	} else {
		cands = append(cands, name+"_female", name+"_male")
	}
	for _, c := range cands {
		id := stingray.NewFileID(stingray.Sum(c), stingray.Sum("bones"))
		data, err := read(id)
		if err != nil || len(data) == 0 {
			continue
		}
		if src, err := LoadBones(bytes.NewReader(data)); err == nil && len(src.Hashes) == tracks {
			src.Path = id.Name
			return src
		}
	}
	return nil
}
