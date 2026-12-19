// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package dltables

import (
	"bytes"
	"compress/gzip"
	_ "embed"
	"io"
	"strings"
	"sync"
)

// names.txt.gz: type, field and enum value names and comments from the game's own typelibs of
// the builds that still carried them (2024-02-08 to 2024-11-12), made with
// "gamestats names". No key material: typelibs list names only.
//
//go:embed data/names.txt.gz
var embeddedNames []byte

var (
	namesOnce sync.Once
	namesVal  *Names
	namesErr  error
)

// EmbeddedNames returns the names shipped with filediver.
func EmbeddedNames() (*Names, error) {
	namesOnce.Do(func() {
		zr, err := gzip.NewReader(bytes.NewReader(embeddedNames))
		if err != nil {
			namesErr = err
			return
		}
		namesVal, namesErr = ReadNames(zr)
	})
	return namesVal, namesErr
}

// pdb-enums.tsv.gz: enum value names from the August 2023 pre-release build's debug symbols,
// limited to the enums of the game's data typelibs (FORK.md 109). See pdbenums.go.
//
//go:embed data/pdb-enums.tsv.gz
var embeddedPDBEnums []byte

var (
	pdbEnumsOnce sync.Once
	pdbEnumsVal  PDBEnums
)

// EmbeddedPDBEnums returns the enum value names from the debug symbols (empty on error).
func EmbeddedPDBEnums() PDBEnums {
	pdbEnumsOnce.Do(func() {
		pdbEnumsVal = PDBEnums{}
		zr, err := gzip.NewReader(bytes.NewReader(embeddedPDBEnums))
		if err != nil {
			return
		}
		var sb strings.Builder
		if _, err := io.Copy(&sb, zr); err != nil {
			return
		}
		pdbEnumsVal = ParsePDBEnums(sb.String())
	})
	return pdbEnumsVal
}
