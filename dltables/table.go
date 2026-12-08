// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package dltables

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
)

// Instance is one LDLD block of a table: a root value of type Type.
type Instance struct {
	Key uint32 // the u32 in front of the block (the root type hash in the entity table)
	// Index is the u32 before Key when there is one (the entity table's component index,
	// which entity deltas refer to), else -1.
	Index int64
	Type uint32
	Data []byte // the instance's data; offsets inside it are relative to its start
}

// SplitTable splits a plaintext table (u32, then LDLD blocks, 8-byte aligned) into instances.
func SplitTable(b []byte) ([]Instance, error) {
	var out []Instance
	p := 4 // after the file's leading u32
	for {
		i := bytes.Index(b[p:], []byte("LDLD"))
		if len(out) == 0 && i < 0 {
			break
		}
		if i < 0 {
			break
		}
		i += p
		if i < 4 || i+24 > len(b) {
			return out, errors.New("dltables: truncated block header")
		}
		size := int(binary.LittleEndian.Uint32(b[i+12:]))
		if i+24+size > len(b) {
			return out, fmt.Errorf("dltables: block at %d runs past the end", i)
		}
		idx := int64(-1)
		if len(out) > 0 && i-8 >= p {
			idx = int64(binary.LittleEndian.Uint32(b[i-8:]))
		}
		out = append(out, Instance{
			Index: idx,
			Key:   binary.LittleEndian.Uint32(b[i-4:]),
			Type: binary.LittleEndian.Uint32(b[i+8:]),
			Data: b[i+24 : i+24+size],
		})
		p = i + 24 + size
	}
	if len(out) == 0 {
		return nil, errors.New("dltables: no LDLD blocks")
	}
	return out, nil
}
