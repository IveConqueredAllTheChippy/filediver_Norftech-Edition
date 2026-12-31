// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package modkit

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"

	"github.com/xypwn/filediver/stingray"
)

const (
	magic      = 0xF0000011
	headerSize = 72
	typeSize   = 32
	entrySize  = 80
	maxEntries = 1 << 20
)

// Boot is the archive that most mods are named after.
const Boot = "9ba626afa44a3aa3"

var partExt = [3]string{"", ".stream", ".gpu_resources"}

var patchRE = regexp.MustCompile(`(?i)^([0-9a-f]{16})\.patch_(\d{1,5})(\.stream|\.gpu_resources)?$`)

func parsePatchName(name string) (archive string, number, part int, ok bool) {
	m := patchRE.FindStringSubmatch(name)
	if m == nil {
		return "", 0, 0, false
	}
	number, _ = strconv.Atoi(m[2])
	for i, e := range partExt {
		if strings.EqualFold(e, m[3]) {
			part = i
		}
	}
	return strings.ToLower(m[1]), number, part, true
}

func patchName(archive string, number, part int) string {
	return fmt.Sprintf("%s.patch_%d%s", archive, number, partExt[part])
}

// Entry is one game file inside a patch.
type Entry struct {
	ID        stingray.FileID
	Offsets   [3]uint64
	Sizes     [3]uint32
	MainAlign uint32
	GPUAlign  uint32
}

func broken(why string) error { return errors.New("this mod file is damaged: " + why) }

// readTOC reads the list of contents from the start of a patch. sizes are
// the sizes of its three files.
func readTOC(r io.Reader, sizes [3]int64) (header [headerSize]byte, es []Entry, err error) {
	if _, err := io.ReadFull(r, header[:]); err != nil {
		return header, nil, broken("it is too short")
	}
	le := binary.LittleEndian
	nt, nf := int64(le.Uint32(header[4:])), int64(le.Uint32(header[8:]))
	if le.Uint32(header[:]) != magic {
		return header, nil, broken("it does not start like a patch")
	}
	if nt > maxEntries || nf > maxEntries || headerSize+nt*typeSize+nf*entrySize > sizes[0] {
		return header, nil, broken("it is cut off")
	}
	b := make([]byte, nt*typeSize+nf*entrySize)
	if _, err := io.ReadFull(r, b); err != nil {
		return header, nil, broken("it is cut off")
	}
	b = b[nt*typeSize:]
	es = make([]Entry, nf)
	for i := range es {
		r, e := b[i*entrySize:], &es[i]
		e.ID.Name.Value, e.ID.Type.Value = le.Uint64(r), le.Uint64(r[8:])
		for t := range 3 {
			e.Offsets[t], e.Sizes[t] = le.Uint64(r[16+8*t:]), le.Uint32(r[56+4*t:])
			if n := uint64(e.Sizes[t]); n > 0 && (e.Offsets[t] > uint64(sizes[t]) || n > uint64(sizes[t])-e.Offsets[t]) {
				return header, nil, broken(fmt.Sprintf("%016x reaches past the end of its %q file", e.ID.Name.Value, "patch"+partExt[t]))
			}
		}
		e.MainAlign, e.GPUAlign = le.Uint32(r[68:]), le.Uint32(r[72:])
	}
	return header, es, nil
}

// cmpID is the order of files in a patch: by type, then by name.
func cmpID(a, b stingray.FileID) int {
	if c := a.Type.Cmp(b.Type); c != 0 {
		return c
	}
	return a.Name.Cmp(b.Name)
}
