package prefab

import (
	"encoding/binary"
	"github.com/xypwn/filediver/stingray/damaged"
	"io"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/xypwn/filediver/stingray"
)

type Header struct {
	Unk00            uint64
	PrefabHash       stingray.Hash
	UnitListOffset   uint32
	UnkListOffset0   uint32
	PrefabListOffset uint32
	TreeListOffset   uint32 // fork (FORK.md 154): from here on see choices.go
	DataOffset       uint32
	ChoiceListOffset uint32
	GroupListOffset  uint32
	SwapListOffset   uint32
}

type Unit struct {
	UUID stingray.Hash
	stingray.Hash
	Name  stingray.Hash
	Unk02 uint64
	stingray.Transform
	UnkVec  mgl32.Vec3
	UnkInt  uint32
	Index   uint32
	UnkData [20]uint8
}

func (u *Unit) Path() stingray.Hash {
	return u.Hash
}

type NestedPrefab struct {
	UnkInt uint32
	Name   stingray.Hash
	Path   stingray.Hash
	stingray.Transform
	UnkFloats mgl32.Vec3
}

type Prefab struct {
	NameHash      stingray.Hash
	Units         []Unit
	NestedPrefabs []NestedPrefab
	Trees         []Tree // fork (FORK.md 154): this and the rest, see choices.go
	Random        bool   // the root group spawns one of its choices
	Choices       []Choice
	Groups        []Group
	Swaps         map[int]map[stingray.ThinHash]stingray.Hash // by unit: material slot, material
}

func Load(r io.ReadSeeker) (_ *Prefab, err error) {
	defer damaged.Recover(&err)
	base, err := r.Seek(0, io.SeekCurrent)
	if err != nil {
		return nil, err
	}
	var hdr Header
	if err := binary.Read(r, binary.LittleEndian, &hdr); err != nil {
		return nil, err
	}
	var length uint32
	if hdr.UnitListOffset != 0 {
		if _, err := r.Seek(base+int64(hdr.UnitListOffset), io.SeekStart); err != nil {
			return nil, err
		}
		if err := binary.Read(r, binary.LittleEndian, &length); err != nil {
			return nil, err
		}
	}
	offsets := damaged.Make[uint32](r, length)
	if err := binary.Read(r, binary.LittleEndian, &offsets); err != nil {
		return nil, err
	}
	units := make([]Unit, 0, min(length, 1<<16))
	for _, offset := range offsets {
		if _, err := r.Seek(base+int64(hdr.UnitListOffset+offset), io.SeekStart); err != nil {
			return nil, err
		}
		var object Unit
		if err := binary.Read(r, binary.LittleEndian, &object); err != nil {
			return nil, err
		}
		units = append(units, object)
	}

	var prefabsLength uint32
	if hdr.PrefabListOffset != 0 {
		if _, err := r.Seek(base+int64(hdr.PrefabListOffset), io.SeekStart); err != nil {
			return nil, err
		}
		if err := binary.Read(r, binary.LittleEndian, &prefabsLength); err != nil {
			return nil, err
		}
	}
	prefabs := damaged.Make[NestedPrefab](r, prefabsLength)
	if err := binary.Read(r, binary.LittleEndian, prefabs); err != nil {
		return nil, err
	}
	p := &Prefab{
		NameHash:      hdr.PrefabHash,
		Units:         units,
		NestedPrefabs: prefabs,
	}
	if err := p.loadChoices(r, base, hdr); err != nil { // fork (FORK.md 154)
		return nil, err
	}
	return p, nil
}
