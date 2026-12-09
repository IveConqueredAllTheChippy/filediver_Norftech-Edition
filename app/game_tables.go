// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package app

// Reads settings tables (data/game/generated_*.dl_bin) of the opened game build instead of
// the live copies embedded in filediver, so an old release build shows its own armor sets.
//
// Release builds (2024-02) ship the tables as plain DataLibrary files. Later builds seal
// them in a NaCl sealed box (X25519 + XSalsa20-Poly1305). Opening those needs the game's
// key pair, which filediver does not ship: set the environment variable
// FILEDIVER_HD2_KEYFILE to a key file (see package tablekey: an .hd2key text file, or
// a text file with PK/SK lines). The key is read at run time only and never written anywhere.

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io/fs"

	"github.com/xypwn/filediver/tablekey"
)

// typeSizeFromTypelib returns the 64-bit size of a type in a raw dl_typelib (no caching, no
// strings needed). Layout: header 36 B, type hashes, enum hashes, type descs of 36 B
// (name offset, flags, size32, size64, ...).
func typeSizeFromTypelib(tl []byte, typeHash uint32) (int, bool) {
	if len(tl) < 36 || string(tl[:4]) != "LTLD" {
		return 0, false
	}
	nTypes := int(binary.LittleEndian.Uint32(tl[8:]))
	nEnums := int(binary.LittleEndian.Uint32(tl[12:]))
	hashes := 36
	descs := hashes + 4*nTypes + 4*nEnums
	if descs+36*nTypes > len(tl) {
		return 0, false
	}
	for i := 0; i < nTypes; i++ {
		if binary.LittleEndian.Uint32(tl[hashes+4*i:]) == typeHash {
			return int(binary.LittleEndian.Uint32(tl[descs+36*i+12:])), true
		}
	}
	return 0, false
}

var errSealedNoKey = errors.New("table is sealed and no key file is set (FILEDIVER_HD2_KEYFILE)")

type gameKeys = tablekey.Keys

// loadGameKeys returns nil, nil when no key file is set.
func loadGameKeys() (*gameKeys, error) {
	k, err := tablekey.FromEnv()
	if errors.Is(err, tablekey.ErrNoKeyFile) {
		return nil, nil
	}
	return k, err
}

func looksPlainTable(b []byte) bool {
	if bytes.HasPrefix(b, []byte("LTLD")) { // typelib
		return true
	}
	i := bytes.Index(b, []byte("LDLD"))
	return i >= 0 && i < 64
}

// readGameTable returns the plaintext of data/game/<name> of the opened build;
// dataFS is the build's "data" directory.
func readGameTable(dataFS fs.FS, name string, keys *gameKeys) ([]byte, error) {
	b, err := fs.ReadFile(dataFS, "game/"+name)
	if err != nil {
		return nil, err
	}
	if looksPlainTable(b) {
		return b, nil
	}
	if keys == nil {
		return nil, errSealedNoKey
	}
	plain, ok := keys.Open(b)
	if !ok {
		return nil, fmt.Errorf("%v: sealed box did not open with the given key", name)
	}
	return plain, nil
}
