// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package inspect

import (
	"fmt"

	"github.com/xypwn/filediver/internal/lebuf"
	"github.com/xypwn/filediver/stingray"
)

func init() {
	register("wwise_dep", "Wwise bank link", decodeWwiseDep)
}

// decodeWwiseDep: 4-byte magic, u32 length, then the bank path (with a final 0).
func decodeWwiseDep(main []byte, lk Lookup) ([]*Node, error) {
	b := lebuf.Buf(main)
	l, err := b.U32(4)
	if err != nil {
		return nil, err
	}
	if l == 0 || !b.Ok(8, int(l)) {
		return nil, fmt.Errorf("text length %v does not fit", l)
	}
	path := string(main[8 : 8+int(l)-1])
	n := NO(8, "Wwise bank", path)
	if s, ok := lk.hash(stingray.Sum(path)); ok {
		n.Add(N("bank file", s+".wwise_bank"))
	}
	return []*Node{n}, nil
}
