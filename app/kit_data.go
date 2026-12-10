// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package app

// Builds from 2024-03 on seal their armour and passive tables. filediver embeds a plain
// form of what the armour set window needs from them (datalib.KitData, made with the
// kitdata-export tool by someone who has the key), so those builds show their own kits
// without a key. The tables themselves and the key are never embedded. A build is
// recognised by the SHA-256 of its sealed armour table.

import (
	"bytes"
	"compress/gzip"
	"embed"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"

	datalib "github.com/xypwn/filediver/datalibrary"
	"github.com/xypwn/filediver/tablekey"
)

//go:embed kitdata
var kitDataFS embed.FS

// KitDataIndexName is the index file in the kitdata folder: sealed table SHA-256 -> file name.
const KitDataIndexName = "index.json"

const kitDataTable = "generated_customization_armor_sets.dl_bin"

var kitDataIndex = newEmbeddedIndex(kitDataFS, "kitdata", KitDataIndexName, kitDataTable)

// SealedTableSHA256 returns the hex SHA-256 of the build's armour table as stored.
func SealedTableSHA256(dataFS fs.FS) (string, error) { return tableSHA256(dataFS, kitDataTable) }

// embeddedKitData returns the embedded kit data of the build in dataFS, or nil if there is none.
func embeddedKitData(dataFS fs.FS) (*datalib.KitData, error) {
	return embeddedFor(kitDataIndex, dataFS, DecodeKitData)
}

// useBuildKitData returns the opened build's own kit data and where it came from: the
// build's tables (plain, or opened with keys), else for a sealed build without a key the
// kit data filediver carries. d is nil when neither is there (use the embedded live tables).
func useBuildKitData(dataFS fs.FS, keys *tablekey.Keys) (d *datalib.KitData, source string) {
	d, err := ExtractBuildKitData(dataFS, keys)
	source = "this game build's tables"
	if errors.Is(err, tablekey.ErrSealed) {
		d, err = embeddedKitData(dataFS)
		if d != nil {
			source = "built-in data for build " + d.Build
		}
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		fmt.Fprintf(os.Stderr, "[WARNING] this build's customization tables: %v\n", err)
	}
	if d == nil || err != nil {
		return nil, ""
	}
	return d, source
}

// DecodeKitData reads a .json.gz kit data file.
func DecodeKitData(r io.Reader) (*datalib.KitData, error) {
	zr, err := gzip.NewReader(r)
	if err != nil {
		return nil, err
	}
	var d datalib.KitData
	if err := json.NewDecoder(zr).Decode(&d); err != nil {
		return nil, err
	}
	if d.Format != datalib.KitDataFormat {
		return nil, fmt.Errorf("kit data format %q, want %q", d.Format, datalib.KitDataFormat)
	}
	return &d, nil
}

// EncodeKitData writes d as gzip-compressed JSON.
func EncodeKitData(d *datalib.KitData) ([]byte, error) {
	var buf bytes.Buffer
	zw, _ := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	enc := json.NewEncoder(zw)
	if err := enc.Encode(d); err != nil {
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// ExtractBuildKitData reads the armour and passive tables of a build's data folder
// (opening them with keys when sealed) into kit data. The result holds no table bytes.
func ExtractBuildKitData(dataFS fs.FS, keys *tablekey.Keys) (*datalib.KitData, error) {
	p, err := tablekey.ReadGameFile(dataFS, "generated_customization_passive_bonuses.dl_bin", keys)
	if err != nil {
		return nil, err
	}
	a, err := tablekey.ReadGameFile(dataFS, kitDataTable, keys)
	if err != nil {
		return nil, err
	}
	pieceSize, passiveSize := buildTableSizes(dataFS, keys)
	d, err := extractKitDataTryingSizes(a, p, pieceSize, passiveSize)
	if err == nil {
		return d, nil
	}
	// a layout none of the known sizes fits (2024-05-14): read through the build's typelib
	tl, terr := tablekey.ReadGameFile(dataFS, "dl_library.dl_typelib", keys)
	if terr == nil {
		var td *datalib.KitData
		if td, terr = ExtractKitDataByTypelib(tl, a, p); terr == nil && plausibleKitData(td) {
			return td, nil
		} else if terr == nil {
			terr = fmt.Errorf("implausible pieces")
		}
	}
	return nil, fmt.Errorf("%w (read through the typelib: %v)", err, terr)
}

// extractKitDataTryingSizes extracts with the sizes the build's typelib gives and, if
// that fails (a few builds' typelibs give sizes their tables don't use), with the other
// known sizes. A wrong stride shows as an error or as pieces without a unit path.
func extractKitDataTryingSizes(armorSets, passives []byte, pieceSize, passiveSize int) (*datalib.KitData, error) {
	pieceSizes := []int{pieceSize, 72, 96, datalib.PieceInfoSize}
	passiveSizes := []int{passiveSize, 32, 48, datalib.PassiveBonusSettingsSize}
	var firstErr error
	for _, ps := range pieceSizes {
		for _, vs := range passiveSizes {
			d, err := func() (d *datalib.KitData, err error) {
				defer func() {
					if r := recover(); r != nil {
						err = fmt.Errorf("panic: %v", r)
					}
				}()
				return datalib.ExtractKitData(armorSets, passives, ps, vs)
			}()
			typelibSizes := ps == pieceSize && vs == passiveSize
			if err == nil && !typelibSizes && !plausibleKitData(d) {
				err = fmt.Errorf("piece size %v, passive size %v: implausible pieces", ps, vs)
			}
			if err == nil {
				return d, nil
			}
			if firstErr == nil {
				firstErr = err
			}
		}
	}
	return nil, firstErr
}

func plausibleKitData(d *datalib.KitData) bool {
	pieces, bad := 0, 0
	for _, k := range d.Kits {
		for _, p := range k.Pieces {
			pieces++
			if p.Path == 0 || p.Body > 3 || len(p.Camo) > 16 {
				bad++
			}
		}
	}
	return pieces > 0 && bad*20 < pieces
}

// buildTableSizes returns the build's sizes of the piece and passive structs (live sizes
// if its typelib can't be read).
func buildTableSizes(dataFS fs.FS, keys *tablekey.Keys) (pieceSize, passiveSize int) {
	pieceSize, passiveSize = datalib.PieceInfoSize, datalib.PassiveBonusSettingsSize
	if tl, err := tablekey.ReadGameFile(dataFS, "dl_library.dl_typelib", keys); err == nil {
		if n, ok := typeSizeFromTypelib(tl, uint32(datalib.Sum("HelldiverCustomizationPieceInfo"))); ok {
			pieceSize = n
		}
		if n, ok := typeSizeFromTypelib(tl, uint32(datalib.Sum("HelldiverCustomizationPassiveBonusSettings"))); ok {
			passiveSize = n
		}
	}
	return
}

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
