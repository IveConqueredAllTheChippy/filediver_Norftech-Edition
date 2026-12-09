// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package app

// Mounts, units and visibility masks of the opened build (datalib.BuildEntityData), so
// an older build shows its own vehicles and damage masks. Read from the build's own
// typelib and entity table when they are plain (release builds) or a key opens them;
// for sealed builds without a key, from the plain entity data filediver carries (made
// with entitydata-export by someone who has the key), matched by the SHA-256 of the
// sealed entity table. The tables themselves and the key are never embedded.

import (
	"compress/gzip"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"sync"

	datalib "github.com/xypwn/filediver/datalibrary"
	"github.com/xypwn/filediver/tablekey"
)

//go:embed entitydata
var entityDataFS embed.FS

// EntityDataIndexName is the index file in the entitydata folder: sealed entity table
// SHA-256 -> file name.
const EntityDataIndexName = "index.json"

var entityDataIndex = sync.OnceValues(func() (map[string]string, error) {
	b, err := entityDataFS.ReadFile("entitydata/" + EntityDataIndexName)
	if err != nil {
		return nil, err
	}
	var idx map[string]string
	return idx, json.Unmarshal(b, &idx)
})

// EntityTableSHA256 returns the hex SHA-256 of the build's entity table as stored.
func EntityTableSHA256(dataFS fs.FS) (string, error) {
	b, err := fs.ReadFile(dataFS, "game/generated_entities.dl_bin")
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:]), nil
}

// embeddedEntityData returns the embedded entity data of the build in dataFS, or nil.
func embeddedEntityData(dataFS fs.FS) (*datalib.BuildEntityData, error) {
	sum, err := EntityTableSHA256(dataFS)
	if err != nil {
		return nil, err
	}
	idx, err := entityDataIndex()
	if err != nil {
		return nil, err
	}
	name, ok := idx[sum]
	if !ok {
		return nil, nil
	}
	f, err := entityDataFS.Open("entitydata/" + name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return DecodeEntityDataFile(f)
}

// DecodeEntityDataFile reads a .bin.gz entity data file.
func DecodeEntityDataFile(r io.Reader) (*datalib.BuildEntityData, error) {
	zr, err := gzip.NewReader(r)
	if err != nil {
		return nil, err
	}
	return datalib.DecodeEntityData(zr)
}

// EncodeEntityDataFile writes d gzip-compressed.
func EncodeEntityDataFile(w io.Writer, d *datalib.BuildEntityData) error {
	zw, _ := gzip.NewWriterLevel(w, gzip.BestCompression)
	if err := datalib.EncodeEntityData(zw, d); err != nil {
		return err
	}
	return zw.Close()
}

// ExtractBuildEntityData reads the typelib and entity table of a build's data folder
// (opening them with keys when sealed). The result holds no table bytes.
func ExtractBuildEntityData(dataFS fs.FS, keys *tablekey.Keys) (d *datalib.BuildEntityData, err error) {
	tl, err := tablekey.ReadGameFile(dataFS, "dl_library.dl_typelib", keys)
	if err != nil {
		return nil, err
	}
	ents, err := tablekey.ReadGameFile(dataFS, "generated_entities.dl_bin", keys)
	if err != nil {
		return nil, err
	}
	defer func() {
		if r := recover(); r != nil {
			d, err = nil, fmt.Errorf("panic: %v", r)
		}
	}()
	return datalib.ExtractEntityData(tl, ents)
}

// useBuildEntityData makes the entity component parsers use the opened build's own
// mounts, units and masks, and returns where they came from ("" = filediver's embedded
// live tables).
func useBuildEntityData(dataFS fs.FS, keys *tablekey.Keys) string {
	d, err := ExtractBuildEntityData(dataFS, keys)
	source := "this game build's tables"
	if errors.Is(err, tablekey.ErrSealed) {
		d, err = embeddedEntityData(dataFS)
		if d != nil {
			source = "built-in data for build " + d.Build
		}
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		fmt.Fprintf(os.Stderr, "[WARNING] this build's entity tables: %v\n", err)
	}
	if d == nil || err != nil {
		datalib.UseEntityData(nil)
		return ""
	}
	datalib.UseEntityData(d)
	return source
}

// EntityTableIsPlain tells whether the build's entity table is stored unsealed.
func EntityTableIsPlain(dataFS fs.FS) (bool, error) {
	b, err := fs.ReadFile(dataFS, "game/generated_entities.dl_bin")
	if err != nil {
		return false, err
	}
	return tablekey.LooksPlain(b), nil
}
