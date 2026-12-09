// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package app

// Shared lookup of the plain build data filediver embeds for sealed builds (kit data,
// entity data): an index file maps the SHA-256 of one of the build's sealed tables to a
// data file in the same embedded folder.

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"io"
	"io/fs"
	"sync"
)

// embeddedIndex is one embedded data folder and its index.
type embeddedIndex struct {
	fsys  embed.FS
	dir   string // folder in fsys
	table string // the table (in data/game) whose SHA-256 the index is keyed by
	idx   func() (map[string]string, error)
}

func newEmbeddedIndex(fsys embed.FS, dir, indexName, table string) *embeddedIndex {
	return &embeddedIndex{fsys: fsys, dir: dir, table: table, idx: sync.OnceValues(func() (map[string]string, error) {
		b, err := fsys.ReadFile(dir + "/" + indexName)
		if err != nil {
			return nil, err
		}
		var idx map[string]string
		return idx, json.Unmarshal(b, &idx)
	})}
}

// open opens the data file listed for table SHA-256 sum; ok is false if there is none.
func (x *embeddedIndex) open(sum string) (f fs.File, ok bool, err error) {
	idx, err := x.idx()
	if err != nil {
		return nil, false, err
	}
	name, ok := idx[sum]
	if !ok {
		return nil, false, nil
	}
	f, err = x.fsys.Open(x.dir + "/" + name)
	return f, err == nil, err
}

// embeddedFor returns the embedded data of the build in dataFS, or nil if there is none.
func embeddedFor[T any](x *embeddedIndex, dataFS fs.FS, decode func(io.Reader) (*T, error)) (*T, error) {
	sum, err := tableSHA256(dataFS, x.table)
	if err != nil {
		return nil, err
	}
	f, ok, err := x.open(sum)
	if !ok {
		return nil, err
	}
	defer f.Close()
	return decode(f)
}

// tableSHA256 returns the hex SHA-256 of data/game/<name> as stored.
func tableSHA256(dataFS fs.FS, name string) (string, error) {
	b, err := fs.ReadFile(dataFS, "game/"+name)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:]), nil
}
