// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package datalib

// KitData is a plain form of one game build's armour kit and passive tables: only the
// ids and values the armour set window needs, not the tables themselves. It lets filediver
// show the armour kits of builds whose tables are sealed without the user needing a key.
// Strings (names, descriptions) stay ids and are looked up in the opened build's own
// string files, like with the tables.

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"io"

	"github.com/xypwn/filediver/datalibrary/enum"
	"github.com/xypwn/filediver/stingray"
)

// KitDataFormat is the value of KitData.Format this code reads and writes.
const KitDataFormat = "hd2-kit-data/1"

type KitData struct {
	Format string `json:"format"`
	// Build names the game build, e.g. "2026-12-08".
	Build string `json:"build"`
	// SealedSHA256 lists hex SHA-256 sums of the build's sealed
	// generated_customization_armor_sets.dl_bin, to recognise the build.
	SealedSHA256 []string        `json:"sealed_sha256,omitempty"`
	Kits         []KitRecord     `json:"kits"`
	Passives     []PassiveRecord `json:"passives"`
}

// KitHash is a 64-bit hash written as 16 hex digits (stingray byte order: Hash.Value).
type KitHash uint64

func (h KitHash) MarshalText() ([]byte, error) { return []byte(fmt.Sprintf("%016x", uint64(h))), nil }
func (h *KitHash) UnmarshalText(b []byte) error {
	_, err := fmt.Sscanf(string(b), "%x", (*uint64)(h))
	return err
}
func (h KitHash) Hash() stingray.Hash { return stingray.Hash{Value: uint64(h)} }

// KitThinHash is a 32-bit hash or string id written as 8 hex digits.
type KitThinHash uint32

func (h KitThinHash) MarshalText() ([]byte, error) {
	return []byte(fmt.Sprintf("%08x", uint32(h))), nil
}
func (h *KitThinHash) UnmarshalText(b []byte) error {
	_, err := fmt.Sscanf(string(b), "%x", (*uint32)(h))
	return err
}

type KitRecord struct {
	Id          KitThinHash   `json:"id"`
	DlcId       uint32        `json:"dlc_id"`
	SetId       uint32        `json:"set_id"`
	NameUpper   KitThinHash   `json:"name_upper"`
	NameCased   KitThinHash   `json:"name_cased"`
	Description KitThinHash   `json:"description"`
	Rarity      uint32        `json:"rarity"`
	Passive     uint32        `json:"passive"`
	Archive     KitHash       `json:"archive"`
	Type        uint32        `json:"type"`
	Pieces      []PieceRecord `json:"pieces"`
}

type PieceRecord struct {
	Path              KitHash      `json:"path"`
	Body              uint32       `json:"body"`
	Slot              uint32       `json:"slot"`
	Type              uint32       `json:"type"`
	Weight            uint32       `json:"weight"`
	MaterialLut       KitHash      `json:"material_lut"`
	PatternLut        KitHash      `json:"pattern_lut"`
	CapeLut           KitHash      `json:"cape_lut"`
	CapeGradient      KitHash      `json:"cape_gradient"`
	CapeNac           KitHash      `json:"cape_nac"`
	DecalScalarFields KitHash      `json:"decal_scalar_fields"`
	BaseData          KitHash      `json:"base_data"`
	DecalSheet        KitHash      `json:"decal_sheet"`
	ToneVariations    uint8        `json:"tone_variations"`
	Camo              []CamoRecord `json:"camo,omitempty"`
}

type CamoRecord struct {
	Type        uint32  `json:"type"`
	MaterialLut KitHash `json:"material_lut"`
}

type PassiveRecord struct {
	Id        uint32                  `json:"id"`
	Name      KitThinHash             `json:"name"`
	Icon      KitHash                 `json:"icon"`
	Modifiers []PassiveModifierRecord `json:"modifiers"`
	Stats     []StatModifierRecord    `json:"stats,omitempty"`
	SomeHash  KitThinHash             `json:"some_hash"`
}

type PassiveModifierRecord struct {
	Id          KitThinHash `json:"id"`
	Type        uint32      `json:"type"`
	Value       float32     `json:"value"`
	Description KitThinHash `json:"description"`
}

type StatModifierRecord struct {
	Stat      uint32  `json:"stat"`
	UnkFloat1 float32 `json:"unk_float1"`
	UnkFloat2 float32 `json:"unk_float2"`
}

// ExtractKitData reads plaintext armour set and passive tables into a KitData.
// pieceSize and passiveSize are the build's struct sizes (see PieceInfoSize and PassiveBonusSettingsSize).
func ExtractKitData(armorSets, passives []byte, pieceSize, passiveSize int) (*KitData, error) {
	d := &KitData{Format: KitDataFormat}
	var err error
	if d.Passives, err = extractPassives(passives, passiveSize); err != nil {
		return nil, fmt.Errorf("passives: %w", err)
	}
	if d.Kits, err = extractKits(armorSets, pieceSize); err != nil {
		return nil, fmt.Errorf("armor sets: %w", err)
	}
	return d, nil
}

func extractKits(data []byte, pieceSize int) ([]KitRecord, error) {
	r := bytes.NewReader(data)
	var count uint32
	if err := binary.Read(r, binary.LittleEndian, &count); err != nil {
		return nil, fmt.Errorf("reading count: %v", err)
	}
	kits := make([]KitRecord, 0, count)
	for i := uint32(0); i < count; i++ {
		var header DLSubdataHeader
		if err := binary.Read(r, binary.LittleEndian, &header); err != nil {
			return nil, fmt.Errorf("reading item %v: %v", i, err)
		}
		if header.Type != Sum("HelldiverCustomizationKit") {
			return nil, fmt.Errorf("invalid armor customization file")
		}
		base, _ := r.Seek(0, io.SeekCurrent)
		var kit HelldiverCustomizationKit
		if err := binary.Read(r, binary.LittleEndian, &kit); err != nil {
			return nil, fmt.Errorf("reading item %v: %v", i, err)
		}
		if !arrayFits(kit.BodyArray, 16, len(data)) {
			return nil, fmt.Errorf("item %v: body array out of range", i)
		}
		bodies, err := ResolveDLArray[Body](kit.BodyArray, r, base)
		if err != nil {
			return nil, fmt.Errorf("item %v bodies: %v", i, err)
		}
		rec := KitRecord{Id: KitThinHash(kit.Id.Value), DlcId: kit.DlcId, SetId: kit.SetId, NameUpper: KitThinHash(kit.NameUpper),
			NameCased: KitThinHash(kit.NameCased), Description: KitThinHash(kit.Description), Rarity: uint32(kit.Rarity),
			Passive: kit.Passive, Archive: KitHash(kit.Archive.Value), Type: uint32(kit.Type)}
		for b, body := range bodies {
			if !arrayFits(body.Pieces, pieceSize, len(data)) {
				return nil, fmt.Errorf("item %v body %v: piece array out of range", i, b)
			}
			pieces, err := readPieces(body.Pieces, r, base, pieceSize)
			if err != nil {
				return nil, fmt.Errorf("item %v body %v pieces: %v", i, b, err)
			}
			for p, piece := range pieces {
				if !arrayFits(piece.CamouflagePieces, 16, len(data)) {
					return nil, fmt.Errorf("item %v body %v piece %v: camo array out of range", i, b, p)
				}
				camo, err := ResolveDLArray[CamoflagePiece](piece.CamouflagePieces, r, base)
				if err != nil {
					return nil, fmt.Errorf("item %v body %v piece %v camo: %v", i, b, p, err)
				}
				h := func(x stingray.Hash) KitHash { return KitHash(x.Value) }
				pr := PieceRecord{Path: h(piece.Path), Body: uint32(body.Type), Slot: uint32(piece.Slot), Type: uint32(piece.Type),
					Weight: uint32(piece.Weight), MaterialLut: h(piece.MaterialLut), PatternLut: h(piece.PatternLut),
					CapeLut: h(piece.CapeLut), CapeGradient: h(piece.CapeGradient), CapeNac: h(piece.CapeNac),
					DecalScalarFields: h(piece.DecalScalarFields), BaseData: h(piece.BaseData),
					DecalSheet: h(piece.DecalSheet), ToneVariations: piece.ToneVariations}
				for _, c := range camo {
					pr.Camo = append(pr.Camo, CamoRecord{Type: uint32(c.CamoflageType), MaterialLut: h(c.MaterialLut)})
				}
				rec.Pieces = append(rec.Pieces, pr)
			}
		}
		kits = append(kits, rec)
		r.Seek(base+int64(header.Size), io.SeekStart)
	}
	return kits, nil
}

// arrayFits reports whether an array of elemSize-byte elements can lie within n bytes.
func arrayFits(a DLArray, elemSize, n int) bool {
	return a.Offset < 0 || (a.Count <= uint64(n/elemSize) && a.Offset <= int64(n))
}

func extractPassives(data []byte, settingsSize int) ([]PassiveRecord, error) {
	r := bytes.NewReader(data)
	var count uint32
	if err := binary.Read(r, binary.LittleEndian, &count); err != nil {
		return nil, fmt.Errorf("reading count: %v", err)
	}
	out := make([]PassiveRecord, 0, count)
	for i := uint32(0); i < count; i++ {
		var header DLSubdataHeader
		if err := binary.Read(r, binary.LittleEndian, &header); err != nil {
			return nil, fmt.Errorf("reading item %v: %v", i, err)
		}
		if header.Type != Sum("HelldiverCustomizationPassiveBonusSettings") {
			return nil, fmt.Errorf("invalid passive bonus file")
		}
		base, _ := r.Seek(0, io.SeekCurrent)
		var p rawHelldiverCustomizationPassiveBonusSettings
		if settingsSize >= 48 {
			if err := binary.Read(r, binary.LittleEndian, &p); err != nil {
				return nil, fmt.Errorf("reading item %v: %v", i, err)
			}
		} else {
			var old struct {
				PassiveBonus, Name                          uint32
				Icon                                        stingray.Hash
				PassiveModifierOffset, PassiveModifierCount int64
			}
			if err := binary.Read(r, binary.LittleEndian, &old); err != nil {
				return nil, fmt.Errorf("reading item %v: %v", i, err)
			}
			p = rawHelldiverCustomizationPassiveBonusSettings{PassiveBonus: old.PassiveBonus, Name: old.Name, Icon: old.Icon,
				PassiveModifierOffset: old.PassiveModifierOffset, PassiveModifierCount: old.PassiveModifierCount}
		}
		if p.StatModifierCount < 0 || p.StatModifierOffset < 0 {
			p.StatModifierCount = 0
		}
		if p.PassiveModifierCount < 0 || p.PassiveModifierCount > int64(len(data))/16 || p.StatModifierCount > int64(len(data))/12 {
			return nil, fmt.Errorf("item %v: bad modifier counts (wrong passive struct size %v?)", i, settingsSize)
		}
		rec := PassiveRecord{Id: p.PassiveBonus, Name: KitThinHash(p.Name), Icon: KitHash(p.Icon.Value), SomeHash: KitThinHash(p.SomeHash.Value)}
		mods := make([]rawHelldiverCustomizationPassiveBonusModifier, p.PassiveModifierCount)
		r.Seek(base+p.PassiveModifierOffset, io.SeekStart)
		if err := binary.Read(r, binary.LittleEndian, mods); err != nil {
			return nil, fmt.Errorf("item %v modifiers: %v", i, err)
		}
		for _, m := range mods {
			rec.Modifiers = append(rec.Modifiers, PassiveModifierRecord{Id: KitThinHash(m.ModifierId.Value), Type: uint32(m.ModifierType), Value: m.Value, Description: KitThinHash(m.Description)})
		}
		if p.StatModifierCount > 0 {
			stats := make([]HelldiverCustomizationStatModifier, p.StatModifierCount)
			r.Seek(base+p.StatModifierOffset, io.SeekStart)
			if err := binary.Read(r, binary.LittleEndian, stats); err != nil {
				return nil, fmt.Errorf("item %v stat modifiers: %v", i, err)
			}
			for _, st := range stats {
				rec.Stats = append(rec.Stats, StatModifierRecord(st))
			}
		}
		out = append(out, rec)
		r.Seek(base+int64(header.Size), io.SeekStart)
	}
	return out, nil
}

// Resolve turns the records into what LoadArmorSetDefinitions and
// LoadPassiveBonusDefinitions return, looking names up the same way they do.
func (d *KitData) Resolve(strs map[uint32]string, lookupHash HashLookup, lookupThinHash ThinHashLookup, lookupStrings StringsLookup) (map[uint32]HelldiverCustomizationPassiveBonusSettings, map[stingray.Hash]ArmorSet) {
	th := func(x KitThinHash) stingray.ThinHash { return stingray.ThinHash{Value: uint32(x)} }
	passives := make(map[uint32]HelldiverCustomizationPassiveBonusSettings, len(d.Passives))
	for _, p := range d.Passives {
		mods := make([]HelldiverCustomizationPassiveBonusModifier, 0, len(p.Modifiers))
		for _, m := range p.Modifiers {
			mods = append(mods, HelldiverCustomizationPassiveBonusModifier{ModifierId: lookupThinHash(th(m.Id)),
				ModifierType: HelldiverCustomizationPassiveBonusModifierType(m.Type), Value: m.Value,
				Description: lookupStrings(uint32(m.Description))})
		}
		stats := make([]HelldiverCustomizationStatModifier, 0, len(p.Stats))
		for _, st := range p.Stats {
			stats = append(stats, HelldiverCustomizationStatModifier(st))
		}
		passives[p.Id] = HelldiverCustomizationPassiveBonusSettings{PassiveBonus: p.Id, Name: lookupStrings(uint32(p.Name)),
			IconHash: p.Icon.Hash(), Icon: lookupHash(p.Icon.Hash()), PassiveModifiers: mods, StatModifiers: stats,
			SomeString: lookupThinHash(th(p.SomeHash))}
	}
	name := func(cased, upper KitThinHash) string {
		if s, ok := strs[uint32(cased)]; ok {
			return s
		} else if s, ok := strs[uint32(upper)]; ok {
			return s
		}
		return fmt.Sprintf("%x", uint32(cased))
	}
	sets := make(map[stingray.Hash]ArmorSet, len(d.Kits))
	for _, k := range d.Kits {
		set := ArmorSet{Id: th(k.Id), DlcId: k.DlcId, SetId: k.SetId, Name: name(k.NameCased, k.NameUpper),
			Description: name(k.Description, 0), Rarity: CustomizationKitRarity(k.Rarity),
			Type: CustomizationKitType(k.Type), Archive: k.Archive.Hash(),
			UnitMetadata: make(map[stingray.Hash]UnitData, len(k.Pieces))}
		if p, ok := passives[k.Passive]; ok {
			set.Passive = &p
		}
		for _, pc := range k.Pieces {
			ud := UnitData{Slot: CustomizationKitSlot(pc.Slot), Type: CustomizationKitPieceType(pc.Type),
				Weight: CustomizationKitWeight(pc.Weight), BodyType: CustomizationKitBodyType(pc.Body),
				MaterialLut: pc.MaterialLut.Hash(), PatternLut: pc.PatternLut.Hash(), CapeLut: pc.CapeLut.Hash(),
				CapeGradient: pc.CapeGradient.Hash(), CapeNac: pc.CapeNac.Hash(), DecalScalarFields: pc.DecalScalarFields.Hash(),
				BaseData: pc.BaseData.Hash(), DecalSheet: pc.DecalSheet.Hash(), ToneVariations: pc.ToneVariations,
				CamoflagePieces: []CamoflagePiece{}}
			for _, c := range pc.Camo {
				ud.CamoflagePieces = append(ud.CamoflagePieces, CamoflagePiece{CamoflageType: enum.CamouflageType(c.Type), MaterialLut: c.MaterialLut.Hash()})
			}
			set.UnitMetadata[pc.Path.Hash()] = ud
		}
		sets[k.Archive.Hash()] = set
	}
	return passives, sets
}

// PassiveBonusSettingsSize is the live size of HelldiverCustomizationPassiveBonusSettings.
// Older builds: 32 B (2024-02/03: no stat_modifiers), 48 B (2024-11: no trailing u32).
const PassiveBonusSettingsSize = 56

// PieceInfoSize is the size of HelldiverCustomizationPieceInfo in the live typelib (the Piece struct).
const PieceInfoSize = 112

// readPieces reads a body's piece array with the given struct stride. Known layouts:
// 72 B (2024-02/03 builds: no cape_nac/base_data/tone/camo), 96 B (2024-11 .. 2026-03),
// 112 B (live: + camouflage array). Unknown strides fall back to the 72-byte prefix.
func readPieces(arr DLArray, r *bytes.Reader, base int64, stride int) ([]Piece, error) {
	if stride == PieceInfoSize {
		return ResolveDLArray[Piece](arr, r, base)
	}
	if arr.Offset < 0 || arr.Count == 0 {
		return []Piece{}, nil
	}
	buf := make([]byte, int(arr.Count)*stride)
	if _, err := r.Seek(base+arr.Offset, io.SeekStart); err != nil {
		return nil, err
	}
	if _, err := io.ReadFull(r, buf); err != nil {
		return nil, err
	}
	u64 := func(b []byte, o int) stingray.Hash { return stingray.Hash{Value: binary.LittleEndian.Uint64(b[o:])} }
	u32 := func(b []byte, o int) uint32 { return binary.LittleEndian.Uint32(b[o:]) }
	out := make([]Piece, arr.Count)
	for i := range out {
		b := buf[i*stride : (i+1)*stride]
		p := Piece{Path: u64(b, 0), Slot: CustomizationKitSlot(u32(b, 8)), Type: CustomizationKitPieceType(u32(b, 12)),
			Weight: CustomizationKitWeight(u32(b, 16)), MaterialLut: u64(b, 24), PatternLut: u64(b, 32), CapeLut: u64(b, 40), CapeGradient: u64(b, 48)}
		p.CamouflagePieces = DLArray{Offset: -1}
		if stride >= 96 {
			p.CapeNac, p.DecalScalarFields, p.BaseData, p.DecalSheet, p.ToneVariations = u64(b, 56), u64(b, 64), u64(b, 72), u64(b, 80), b[88]
		} else {
			p.DecalScalarFields, p.DecalSheet = u64(b, 56), u64(b, 64)
		}
		out[i] = p
	}
	return out, nil
}
