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
	"embed"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"

	datalib "github.com/xypwn/filediver/datalibrary"
	"github.com/xypwn/filediver/tablekey"
)

//go:embed entitydata
var entityDataFS embed.FS

// EntityDataIndexName is the index file in the entitydata folder: sealed entity table
// SHA-256 -> file name.
const EntityDataIndexName = "index.json"

const entityDataTable = "generated_entities.dl_bin"

var entityDataIndex = newEmbeddedIndex(entityDataFS, "entitydata", EntityDataIndexName, entityDataTable)

// EntityTableSHA256 returns the hex SHA-256 of the build's entity table as stored.
func EntityTableSHA256(dataFS fs.FS) (string, error) { return tableSHA256(dataFS, entityDataTable) }

// embeddedEntityData returns the embedded entity data of the build in dataFS, or nil.
func embeddedEntityData(dataFS fs.FS) (*datalib.BuildEntityData, error) {
	return embeddedFor(entityDataIndex, dataFS, DecodeEntityDataFile)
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
	tl, ents, err := ReadEntityTables(dataFS, keys)
	if err != nil {
		return nil, err
	}
	return ExtractEntityTables(tl, ents)
}

// ReadEntityTables reads the plaintext typelib and entity table of a build's data folder,
// opening them with keys when sealed (tablekey.ErrSealed without a key). Only reads: safe
// to call from any goroutine.
func ReadEntityTables(dataFS fs.FS, keys *tablekey.Keys) (tl, ents []byte, err error) {
	if tl, err = tablekey.ReadGameFile(dataFS, "dl_library.dl_typelib", keys); err != nil {
		return nil, nil, err
	}
	if ents, err = tablekey.ReadGameFile(dataFS, entityDataTable, keys); err != nil {
		return nil, nil, err
	}
	return tl, ents, nil
}

// ExtractEntityTables parses tables from ReadEntityTables. It swaps datalib's tables for a
// moment, so no other datalib parser may run at the same time (call it from the GUI thread).
// When datalib's structs don't fit the build's layout, the tables are read through the
// build's typelib instead (ExtractEntityDataByTypelib).
func ExtractEntityTables(tl, ents []byte) (d *datalib.BuildEntityData, err error) {
	d, err = extractEntityTablesDatalib(tl, ents)
	if err == nil {
		return d, nil
	}
	d, terr := ExtractEntityDataByTypelib(tl, ents)
	if terr != nil {
		return nil, fmt.Errorf("%w (read through the typelib: %v)", err, terr)
	}
	return d, nil
}

func extractEntityTablesDatalib(tl, ents []byte) (d *datalib.BuildEntityData, err error) {
	defer func() {
		if r := recover(); r != nil {
			d, err = nil, fmt.Errorf("panic: %v", r)
		}
	}()
	return datalib.ExtractEntityData(tl, ents)
}

// EmbeddedEntityData returns the built-in entity data of the build in dataFS, or nil.
func EmbeddedEntityData(dataFS fs.FS) (*datalib.BuildEntityData, error) {
	return embeddedEntityData(dataFS)
}

// LoadBuildEntityData returns the mounts, units and masks of the build in dataFS: its own
// tables when they are plain or keys open them, else the built-in data filediver carries
// for it. d is nil when neither is there; source says where d came from.
func LoadBuildEntityData(dataFS fs.FS, keys *tablekey.Keys) (d *datalib.BuildEntityData, source string, err error) {
	d, err = ExtractBuildEntityData(dataFS, keys)
	source = "this game build's tables"
	if errors.Is(err, tablekey.ErrSealed) {
		d, err = embeddedEntityData(dataFS)
		if d != nil {
			source = "built-in data for build " + d.Build
		}
	}
	if d == nil || err != nil {
		return nil, "", err
	}
	return d, source, nil
}

// useBuildEntityData makes the entity component parsers use the opened build's own
// mounts, units and masks, and returns where they came from ("" = filediver's embedded
// live tables).
func useBuildEntityData(dataFS fs.FS, keys *tablekey.Keys) string {
	d, source, err := LoadBuildEntityData(dataFS, keys)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		fmt.Fprintf(os.Stderr, "[WARNING] this build's entity tables: %v\n", err)
	}
	datalib.UseEntityData(d)
	return source
}

// EntityTableIsPlain tells whether the build's entity table is stored unsealed.
func EntityTableIsPlain(dataFS fs.FS) (bool, error) {
	b, err := fs.ReadFile(dataFS, "game/"+entityDataTable)
	if err != nil {
		return false, err
	}
	return tablekey.LooksPlain(b), nil
}
