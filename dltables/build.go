// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package dltables

import (
	"bufio"
	"fmt"
	"io/fs"
	"sort"
	"strings"
	"sync"

	"github.com/xypwn/filediver/tablekey"
)

// Opener opens a sealed table (package tablekey's Keys). The key never leaves the caller.
type Opener = tablekey.Opener

// Build gives access to one game build's tables.
type Build struct {
	FS      fs.FS // the build's data directory
	Keys    Opener
	TL      *Typelib
	Decoder *Decoder
	// Naming statistics after Names.Apply.
	Exact, Carried, Unnamed int
	// PDBEnumValues counts enum values named from the pre-release debug symbols.
	PDBEnumValues int

	mu    sync.Mutex
	cache map[string][]Instance
}

// TypeNameList parses a list of type names (one per line, // comments) into a hash map.
func TypeNameList(list string) map[uint32]string {
	m := map[uint32]string{}
	sc := bufio.NewScanner(strings.NewReader(list))
	for sc.Scan() {
		s := strings.TrimSpace(sc.Text())
		if s == "" || strings.HasPrefix(s, "//") {
			continue
		}
		m[Hash(s)] = s
	}
	return m
}

// OpenBuild reads the build's typelib and names it. names and typeNames may be nil.
func OpenBuild(fsys fs.FS, keys Opener, names *Names, typeNames map[uint32]string, res Resolver) (*Build, error) {
	raw, err := tablekey.ReadGameFile(fsys, "dl_library.dl_typelib", keys)
	if err != nil {
		return nil, err
	}
	tl, err := ParseTypelib(raw, typeNames)
	if err != nil {
		return nil, err
	}
	b := &Build{FS: fsys, Keys: keys, TL: tl, cache: map[string][]Instance{}}
	b.Decoder = &Decoder{TL: tl, Res: res}
	if names != nil && !tl.HasNames {
		applyMenuEnums(tl, names)
		g, e, c, u := names.Apply(tl)
		w := names.applyRuns(tl, g)
		x := applyExtraNames(tl, g)
		y := applyTypeNames(tl, g)
		b.PDBEnumValues = EmbeddedPDBEnums().Apply(tl)
		b.Decoder.SetGuessed(g)
		b.Exact, b.Carried, b.Unnamed = e, c+w+x+y, u-w-x-y
	}
	return b, nil
}

// Tables lists the build's generated_*.dl_bin tables (without the folder, with extension).
func (b *Build) Tables() []string {
	ents, _ := fs.ReadDir(b.FS, "game")
	var out []string
	for _, e := range ents {
		if strings.HasSuffix(e.Name(), ".dl_bin") {
			out = append(out, e.Name())
		}
	}
	sort.Strings(out)
	return out
}

// Instances returns a table's instances (cached).
func (b *Build) Instances(table string) ([]Instance, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if in, ok := b.cache[table]; ok {
		return in, nil
	}
	raw, err := tablekey.ReadGameFile(b.FS, table, b.Keys)
	if err != nil {
		return nil, err
	}
	in, err := SplitTable(raw)
	if err != nil {
		return nil, fmt.Errorf("%v: %w", table, err)
	}
	b.cache[table] = in
	return in, nil
}

// Decode decodes every instance of a table.
func (b *Build) Decode(table string) ([]*Node, error) {
	ins, err := b.Instances(table)
	if err != nil {
		return nil, err
	}
	var out []*Node
	for _, in := range ins {
		n, err := b.Decoder.DecodeInstance(in)
		if err != nil {
			return out, err
		}
		out = append(out, n)
	}
	return out, nil
}
