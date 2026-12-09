// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package dltables

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"sort"
	"strings"
	"sync"
)

// Opener opens a sealed table (package tablekey's Keys). The key never leaves the caller.
type Opener interface {
	Open(sealed []byte) ([]byte, bool)
}

// ErrSealed is returned for a sealed table when no key is given.
var ErrSealed = errors.New("table is sealed: a table key file is needed (FILEDIVER_HD2_KEYFILE)")

// LooksPlain tells whether b is a plaintext table or typelib.
func LooksPlain(b []byte) bool {
	if bytes.HasPrefix(b, []byte("LTLD")) {
		return true
	}
	i := bytes.Index(b, []byte("LDLD"))
	return i >= 0 && i < 64
}

// Build gives access to one game build's tables.
type Build struct {
	FS      fs.FS // the build's data directory
	Keys    Opener
	TL      *Typelib
	Decoder *Decoder
	// Naming statistics after Names.Apply.
	Exact, Carried, Unnamed int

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

// ReadFile returns the plaintext of data/game/<name>.
func ReadFile(fsys fs.FS, keys Opener, name string) ([]byte, error) {
	b, err := fs.ReadFile(fsys, path.Join("game", name))
	if err != nil {
		return nil, err
	}
	if LooksPlain(b) {
		return b, nil
	}
	if keys == nil {
		return nil, ErrSealed
	}
	p, ok := keys.Open(b)
	if !ok {
		return nil, fmt.Errorf("%v: the table did not open with the given key", name)
	}
	return p, nil
}

// OpenBuild reads the build's typelib and names it. names and typeNames may be nil.
func OpenBuild(fsys fs.FS, keys Opener, names *Names, typeNames map[uint32]string, res Resolver) (*Build, error) {
	raw, err := ReadFile(fsys, keys, "dl_library.dl_typelib")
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
		g, e, c, u := names.Apply(tl)
		x := applyExtraNames(tl, g)
		b.Decoder.SetGuessed(g)
		b.Exact, b.Carried, b.Unnamed = e, c+x, u-x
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
	raw, err := ReadFile(b.FS, b.Keys, table)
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
