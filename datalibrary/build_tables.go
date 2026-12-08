// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package datalib

// The entity component parsers read the entity table and typelib embedded in filediver
// (live game). For an opened older build, ExtractEntityData reads that build's own tables
// (mounts, units, visibility masks) and UseEntityData makes ParseMountComponents,
// ParseUnitComponents and ParseVisibilityMasks return them, so an old build shows its own
// vehicles (the LAV, the colony rover, the release FRV) with their own visibility masks.
// Every other parser keeps reading the live tables.

import (
	"bufio"
	"encoding/binary"
	"fmt"
	"io"
	"slices"
	"sync"

	"github.com/xypwn/filediver/stingray"
)

var buildTablesMu sync.Mutex
var liveTables struct {
	saved             bool
	typelib, entities []byte
}

// UseBuildTables makes the entity component parsers read the given plaintext typelib and
// generated_entities table. UseBuildTables(nil, nil) goes back to the embedded live ones.
// Call it while nothing else parses (e.g. when a game build is opened).
func UseBuildTables(tl, ents []byte) error {
	buildTablesMu.Lock()
	defer buildTablesMu.Unlock()
	if !liveTables.saved {
		liveTables.typelib, liveTables.entities, liveTables.saved = typelib, entities, true
	}
	if tl == nil || ents == nil {
		typelib, entities = liveTables.typelib, liveTables.entities
		parsedTypelib = nil
		return nil
	}
	if len(tl) < 4 || string(tl[:4]) != "LTLD" {
		return fmt.Errorf("not a plaintext typelib")
	}
	typelib, entities = tl, ents
	parsedTypelib = nil
	if _, err := ParseTypeLib(nil); err != nil {
		typelib, entities = liveTables.typelib, liveTables.entities
		parsedTypelib = nil
		return fmt.Errorf("typelib: %w", err)
	}
	return nil
}

// UsingBuildTables reports whether the parsers read a build's own tables.
func UsingBuildTables() bool {
	buildTablesMu.Lock()
	defer buildTablesMu.Unlock()
	return liveTables.saved && (len(entities) != len(liveTables.entities) || len(typelib) != len(liveTables.typelib))
}

// rawDLMemberDescV4Old is the member descriptor of the typelibs of the 2024-02 builds.
type rawDLMemberDescV4Old struct {
	NameOffset         uint32
	CommentOffset      uint32
	Type               DLType
	TypeID             DLHash
	Size               DLWidthDependentUInt32
	Alignment          DLWidthDependentUInt32
	Offset             DLWidthDependentUInt32
	DefaultValueOffset uint32
	DefaultValueSize   uint32
	Flags              DLTypeFlags
}

// oldTypelibMemberLayout reports whether the typelib's size fits 52-byte member descriptors
// and not the current 72-byte ones.
func oldTypelibMemberLayout(data []byte, h DLTypeLibHeader) bool {
	rest := binary.Size(h) + 4*int(h.TypeCount) + 4*int(h.EnumCount) +
		binary.Size(rawDLTypeDesc{})*int(h.TypeCount) + binary.Size(rawDLEnumDesc{})*int(h.EnumCount) +
		binary.Size(rawDLEnumValueDesc{})*int(h.EnumValueCount) + binary.Size(rawDLEnumAliasDesc{})*int(h.EnumAliasCount) +
		int(h.DefaultValueSize) + int(h.TypeInfoStringsSize)
	cur := rest + binary.Size(rawDLMemberDesc{})*int(h.MemberCount)
	old := rest + binary.Size(rawDLMemberDescV4Old{})*int(h.MemberCount)
	return len(data) < cur && len(data) >= old
}

// EntityDataFormat is the value of BuildEntityData.Format.
const EntityDataFormat = "hd2-entity-data/1"

// BuildEntityData holds a game build's mount, unit and visibility mask components (the
// parts of its entity table the previews use), not the table itself.
type BuildEntityData struct {
	Format       string
	Build        string
	SealedSHA256 []string // of the build's sealed generated_entities.dl_bin
	Mounts       map[stingray.Hash]MountComponent
	Units        map[stingray.Hash]UnitComponent
	Masks        map[stingray.Hash]VisibilityMaskComponent
}

var activeEntity struct {
	sync.Mutex
	data *BuildEntityData
}

// UseEntityData makes the mount, unit and visibility mask parsers return d (nil: the
// live tables again).
func UseEntityData(d *BuildEntityData) {
	activeEntity.Lock()
	activeEntity.data = d
	activeEntity.Unlock()
}

func activeEntityData() *BuildEntityData {
	activeEntity.Lock()
	defer activeEntity.Unlock()
	return activeEntity.data
}

// ExtractEntityData parses the mount, unit and visibility mask components of a build's
// plaintext typelib and generated_entities table.
func ExtractEntityData(tl, ents []byte) (*BuildEntityData, error) {
	prev := activeEntityData()
	UseEntityData(nil)
	defer UseEntityData(prev)
	if err := UseBuildTables(tl, ents); err != nil {
		return nil, err
	}
	defer UseBuildTables(nil, nil)
	d := &BuildEntityData{Format: EntityDataFormat}
	var err error
	if d.Mounts, err = ParseMountComponents(); err != nil {
		return nil, fmt.Errorf("mounts: %w", err)
	}
	if d.Units, err = ParseUnitComponents(); err != nil {
		return nil, fmt.Errorf("units: %w", err)
	}
	if d.Masks, err = ParseVisibilityMasks(); err != nil {
		return nil, fmt.Errorf("visibility masks: %w", err)
	}
	return d, nil
}

// EncodeEntityData writes d in a compact binary form: the format line, the build name,
// the sealed table hashes, then each map as a count and (key, component) records in key
// order. Components are written field by field as fixed-size little-endian values.
func EncodeEntityData(w io.Writer, d *BuildEntityData) error {
	bw := bufio.NewWriter(w)
	le := binary.LittleEndian
	writeStr := func(s string) {
		binary.Write(bw, le, uint32(len(s)))
		bw.WriteString(s)
	}
	writeStr(EntityDataFormat)
	writeStr(d.Build)
	binary.Write(bw, le, uint32(len(d.SealedSHA256)))
	for _, s := range d.SealedSHA256 {
		writeStr(s)
	}
	if err := writeComponentMap(bw, d.Mounts); err != nil {
		return err
	}
	if err := writeComponentMap(bw, d.Units); err != nil {
		return err
	}
	if err := writeComponentMap(bw, d.Masks); err != nil {
		return err
	}
	return bw.Flush()
}

// DecodeEntityData reads what EncodeEntityData wrote.
func DecodeEntityData(r io.Reader) (*BuildEntityData, error) {
	br := bufio.NewReader(r)
	le := binary.LittleEndian
	readStr := func() (string, error) {
		var n uint32
		if err := binary.Read(br, le, &n); err != nil {
			return "", err
		}
		if n > 1<<16 {
			return "", fmt.Errorf("entity data: string of %v bytes", n)
		}
		b := make([]byte, n)
		_, err := io.ReadFull(br, b)
		return string(b), err
	}
	format, err := readStr()
	if err != nil {
		return nil, err
	}
	if format != EntityDataFormat {
		return nil, fmt.Errorf("entity data format %q, want %q", format, EntityDataFormat)
	}
	d := &BuildEntityData{Format: format}
	if d.Build, err = readStr(); err != nil {
		return nil, err
	}
	var n uint32
	if err := binary.Read(br, le, &n); err != nil {
		return nil, err
	}
	for range min(n, 1024) {
		s, err := readStr()
		if err != nil {
			return nil, err
		}
		d.SealedSHA256 = append(d.SealedSHA256, s)
	}
	if d.Mounts, err = readComponentMap[MountComponent](br); err != nil {
		return nil, fmt.Errorf("entity data mounts: %w", err)
	}
	if d.Units, err = readComponentMap[UnitComponent](br); err != nil {
		return nil, fmt.Errorf("entity data units: %w", err)
	}
	if d.Masks, err = readComponentMap[VisibilityMaskComponent](br); err != nil {
		return nil, fmt.Errorf("entity data masks: %w", err)
	}
	return d, nil
}

func writeComponentMap[T any](w io.Writer, m map[stingray.Hash]T) error {
	le := binary.LittleEndian
	keys := make([]stingray.Hash, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.SortFunc(keys, stingray.Hash.Cmp)
	if err := binary.Write(w, le, uint32(len(keys))); err != nil {
		return err
	}
	for _, k := range keys {
		if err := binary.Write(w, le, k.Value); err != nil {
			return err
		}
		if err := binary.Write(w, le, m[k]); err != nil {
			return err
		}
	}
	return nil
}

func readComponentMap[T any](r io.Reader) (map[stingray.Hash]T, error) {
	le := binary.LittleEndian
	var n uint32
	if err := binary.Read(r, le, &n); err != nil {
		return nil, err
	}
	if n > 1<<20 {
		return nil, fmt.Errorf("%v records", n)
	}
	m := make(map[stingray.Hash]T, n)
	for range n {
		var k uint64
		var v T
		if err := binary.Read(r, le, &k); err != nil {
			return nil, err
		}
		if err := binary.Read(r, le, &v); err != nil {
			return nil, err
		}
		m[stingray.Hash{Value: k}] = v
	}
	return m, nil
}
