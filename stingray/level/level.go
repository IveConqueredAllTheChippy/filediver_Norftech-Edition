package level

import (
	"encoding/binary"
	"encoding/gob"
	"fmt"
	"github.com/xypwn/filediver/stingray/damaged"
	"io"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/entity"
	"github.com/xypwn/filediver/stingray/prefab"
	"github.com/xypwn/filediver/stingray/shading_environment"
)

type Unit struct {
	UUID stingray.Hash // hm yes, today I'll represent a 128 bit number as a 64 bit hash of the string representation of the 128 bit number
	Name stingray.Hash
	stingray.Hash
	Material stingray.Hash // fork (FORK.md 152): put on every mesh of the unit; rarely set
	stingray.Transform
	_ [2]uint32
	Grounding
}

// Grounding says whether the game moves a placed object onto the terrain (fork, FORK.md 152).
type Grounding struct {
	Mode uint32 // bit 0: the height is counted from the terrain; bit 1: also tilt to its slope
	Up   mgl32.Vec3
}

const (
	GroundHeight uint32 = 1 << iota
	GroundTilt
)

func (p *Unit) Path() stingray.Hash {
	return p.Hash
}

type Prefab struct {
	Name stingray.Hash
	Path stingray.Hash
	stingray.Transform
	Up         mgl32.Vec3 // fork (FORK.md 152): with GroundMode, see Grounding
	GroundMode uint32
}

// Grounding is the prefab's, in the form the units have it.
func (p *Prefab) Grounding() Grounding { return Grounding{Mode: p.GroundMode, Up: p.Up} }

// NestedLevel is a level placed in a level (fork, FORK.md 152). Its layers are its own.
type NestedLevel struct {
	Name stingray.Hash
	Path stingray.Hash
	stingray.Transform
}

// SpeedtreeTransform is where one plant stands. fork (FORK.md 154): what was read as a second
// rotation is the ground mode and the slope it was placed on, as units have them.
type SpeedtreeTransform struct {
	Position mgl32.Vec3
	Scale    float32
	Rotation mgl32.Vec4 // x, y, z, w
	Grounding
}

// Placement is the plant's position, rotation and scale.
func (t *SpeedtreeTransform) Placement() stingray.Transform {
	return stingray.Transform{PositionVec: t.Position, RotationVec: t.Rotation, ScaleVec: mgl32.Vec3{t.Scale, t.Scale, t.Scale}}
}

type Speedtree struct {
	stingray.Hash
	Layers     []HashIndexRange
	Transforms []SpeedtreeTransform
}

func (s *Speedtree) Path() stingray.Hash {
	return s.Hash
}

type MaterialSlotOverrides struct {
	Index     uint32 // Index into unit array?
	Materials []Material
}

type Material struct {
	Slot stingray.ThinHash
	Path stingray.Hash
}

type LevelMetadataType uint32

const (
	LevelMetadata_NotSeen LevelMetadataType = iota
	LevelMetadata_uint32
	LevelMetadata_float32
	LevelMetadata_string
)

func (p LevelMetadataType) MarshalText() ([]byte, error) {
	return []byte(p.String()), nil
}

func (p *LevelMetadataType) UnmarshalText(text []byte) error {
	switch string(text) {
	case LevelMetadata_NotSeen.String():
		*p = LevelMetadata_NotSeen
	case LevelMetadata_uint32.String():
		*p = LevelMetadata_uint32
	case LevelMetadata_float32.String():
		*p = LevelMetadata_float32
	case LevelMetadata_string.String():
		*p = LevelMetadata_string
	default:
		return fmt.Errorf("unexpected value for level metadata: %v", string(text))
	}
	return nil
}

//go:generate go run golang.org/x/tools/cmd/stringer -type=LevelMetadataType

type MetadataEntry struct {
	VariableNames []stingray.ThinHash
	Type          LevelMetadataType
	ValueUint     uint32
	ValueFloat    float32
	ValueString   string
}

func (m *MetadataEntry) Key(lookupThinhash func(stingray.ThinHash) string) string {
	toReturn := ""
	for idx, name := range m.VariableNames {
		if idx > 0 {
			toReturn += " > "
		}
		toReturn += lookupThinhash(name)
	}
	return toReturn
}

func (m *MetadataEntry) Value() any {
	switch m.Type {
	case LevelMetadata_float32:
		return m.ValueFloat
	case LevelMetadata_string:
		return m.ValueString
	case LevelMetadata_uint32:
		return m.ValueUint
	}
	return nil
}

func parseMetadataEntry(r io.ReadSeeker) (*MetadataEntry, error) {
	offset, err := r.Seek(0, io.SeekCurrent)
	if err != nil {
		return nil, err
	}
	if offset%4 != 0 {
		_, err = r.Seek(4-(offset%4), io.SeekCurrent)
	}
	if err != nil {
		return nil, err
	}

	var hashCount uint32
	if err = binary.Read(r, binary.LittleEndian, &hashCount); err != nil {
		return nil, err
	}

	variableNames := damaged.Make[stingray.ThinHash](r, hashCount)
	if err = binary.Read(r, binary.LittleEndian, variableNames); err != nil {
		return nil, err
	}

	var metadataType LevelMetadataType
	if err = binary.Read(r, binary.LittleEndian, &metadataType); err != nil {
		return nil, err
	}

	var uintVal uint32
	var floatVal float32
	var stringVal string
	switch metadataType {
	case LevelMetadata_uint32:
		if err = binary.Read(r, binary.LittleEndian, &uintVal); err != nil {
			return nil, err
		}
	case LevelMetadata_float32:
		if err = binary.Read(r, binary.LittleEndian, &floatVal); err != nil {
			return nil, err
		}
	case LevelMetadata_string:
		var length uint32
		if err = binary.Read(r, binary.LittleEndian, &length); err != nil {
			return nil, err
		}
		strData := damaged.Make[byte](r, length)
		if _, err = r.Read(strData); err != nil {
			return nil, err
		}
		// Strip null terminator
		stringVal = string(strData[:len(strData)-1])
	}

	return &MetadataEntry{
		VariableNames: variableNames,
		Type:          metadataType,
		ValueUint:     uintVal,
		ValueFloat:    floatVal,
		ValueString:   stringVal,
	}, nil
}

type HashIndexRange struct {
	Hash  stingray.ThinHash
	Start uint32 // Inclusive
	End   uint32 // Exclusive
}

type EmbeddedPrefabTransform struct {
	Hash stingray.Hash
	stingray.Transform
	Up         mgl32.Vec3 // fork (FORK.md 152): as for Prefab
	GroundMode uint32
	_          [2]uint32
}

// Grounding is the embedded prefab's, in the form the units have it.
func (p *EmbeddedPrefabTransform) Grounding() Grounding {
	return Grounding{Mode: p.GroundMode, Up: p.Up}
}

type EmbeddedPrefab struct {
	EmbeddedPrefabTransform
	prefab.Prefab
}

type Particle struct {
	stingray.Hash
	stingray.Transform
	UnkInts [2]uint32
}

type RawLevel struct {
	Magic                          uint32
	UnitCount                      uint32
	DataCount                      uint32
	BackgroundUnitCount            uint32 // fork (FORK.md 150): the last units of the list
	MetadataOffset                 uint32
	UnkOffsets01                   [6]uint32
	TriggerBoxCount                uint32 // fork (FORK.md 268)
	TriggerBoxOffset               uint32
	UnkOffsets07                   [5]uint32
	ParticleCount                  uint32
	ParticleOffset                 uint32
	SplineCount                    uint32 // fork (FORK.md 268)
	SplineOffset                   uint32
	UnkOffsets02                   [5]uint32
	PrefabCount                    uint32
	PrefabOffset                   uint32
	EmbeddedPrefabsCount           uint32
	EmbeddedPrefabHashesOffset     uint32
	EmbeddedPrefabTransformsOffset uint32
	EmbeddedPrefabsOffset          uint32
	UnitHashIndexRangeOffset       uint32
	ParticleHashIndexRangeOffset   uint32
	UnkHashIndexRangeOffset1       uint32
	UnkHashIndexRangeOffset2       uint32
	PrefabHashIndexRangeOffset     uint32
	UnkHashIndexRangeOffset3       uint32 // the embedded prefabs'
	UnkHashIndexRangeOffset4       uint32
	NestedLevelCount               uint32 // fork (FORK.md 152)
	NestedLevelOffset              uint32
	UnkOffsets03                   [1]uint32
	EntityOffset                   uint32
	UnkOffsets06                   [1]uint32
	MaterialOffset                 uint32
	LayerTableOffset               uint32 // fork (FORK.md 150): the layer table, see layers.go
	SpeedtreesOffset               uint32
	UnkOffsets04                   [2]uint32
	UnkIntListOffset               uint32
	UnkOffsets05                   [9]uint32
	Name                           stingray.Hash
	UnkCount01                     uint64
}

type Level struct {
	Name                         stingray.Hash
	Metadata                     map[int][]MetadataEntry
	Prefabs                      []Prefab
	MaterialOverrides            map[int]map[stingray.ThinHash]stingray.Hash
	Units                        []Unit
	Speedtrees                   []Speedtree
	Entity                       *entity.Entity
	EmbeddedPrefabs              []EmbeddedPrefab
	Particles                    []Particle
	UnitHashIndexRange           []HashIndexRange
	ParticleHashIndexRange       []HashIndexRange
	UnkHashIndexRange2           []HashIndexRange
	UnkHashIndexRange3           []HashIndexRange
	PrefabHashIndexRange         []HashIndexRange
	EmbeddedPrefabHashIndexRange []HashIndexRange
	UnkHashIndexRange5           []HashIndexRange
	Layers                       []Layer // fork (FORK.md 150)
	NestedLevels                 []NestedLevel
	BackgroundUnits              int      // fork (FORK.md 150): how many of the last units are background
	Extra                        *Extra   // fork (FORK.md 251), nil for Helldivers 2
	Splines                      []Spline // fork (FORK.md 268)
	TriggerBoxes                 []TriggerBox
}

func LoadLevel(r io.ReadSeeker, entityVarMapping shading_environment.ShadingEnvironmentEntityToShaderMapping) (_ *Level, err error) {
	defer damaged.Recover(&err)
	var raw RawLevel
	if err := binary.Read(r, binary.LittleEndian, &raw); err != nil {
		return nil, fmt.Errorf("read raw level: %v", err)
	}
	units := damaged.Make[Unit](r, raw.UnitCount)
	if err := binary.Read(r, binary.LittleEndian, units); err != nil {
		return nil, fmt.Errorf("read units: %v", err)
	}

	if _, err := r.Seek(int64(raw.MetadataOffset), io.SeekStart); err != nil {
		return nil, fmt.Errorf("seek metadata offset values: %v", err)
	}
	metadataOffsets := damaged.Make[uint32](r, raw.DataCount)
	if err := binary.Read(r, binary.LittleEndian, metadataOffsets); err != nil {
		return nil, fmt.Errorf("read metadata offsets: %v", err)
	}
	metadata := make(map[int][]MetadataEntry)
	for idx, offset := range metadataOffsets {
		if offset == 0 {
			continue
		}
		if _, err := r.Seek(int64(offset), io.SeekStart); err != nil {
			return nil, fmt.Errorf("seek metadata offset: %v", err)
		}
		var count uint32
		if err := binary.Read(r, binary.LittleEndian, &count); err != nil {
			return nil, fmt.Errorf("read metadata entry count: %v", err)
		}
		metadata[idx] = make([]MetadataEntry, 0)
		for range count {
			if entry, err := parseMetadataEntry(r); err != nil {
				return nil, fmt.Errorf("parse metadata entry: %v", err)
			} else {
				metadata[idx] = append(metadata[idx], *entry)
			}
		}
	}

	prefabs := damaged.Make[Prefab](r, raw.PrefabCount)
	if _, err := r.Seek(int64(raw.PrefabOffset), io.SeekStart); err != nil {
		return nil, fmt.Errorf("seek prefab offset: %v", err)
	}
	if err := binary.Read(r, binary.LittleEndian, prefabs); err != nil {
		return nil, fmt.Errorf("read prefabs: %v", err)
	}

	speedtrees := make([]Speedtree, 0)
	if raw.SpeedtreesOffset != 0 {
		if _, err := r.Seek(int64(raw.SpeedtreesOffset), io.SeekStart); err != nil {
			return nil, fmt.Errorf("seek speedtree offset: %v", err)
		}

		var speedtreeCount uint32
		if err := binary.Read(r, binary.LittleEndian, &speedtreeCount); err != nil {
			return nil, fmt.Errorf("read speedtree count: %v", err)
		}

		for range speedtreeCount {
			var path stingray.Hash
			if err := binary.Read(r, binary.LittleEndian, &path); err != nil {
				return nil, fmt.Errorf("read speedtree path: %v", err)
			}

			var layersCount uint32
			if err := binary.Read(r, binary.LittleEndian, &layersCount); err != nil {
				return nil, fmt.Errorf("read speedtree: %v", err)
			}
			layers := damaged.Make[HashIndexRange](r, layersCount)
			if err := binary.Read(r, binary.LittleEndian, layers); err != nil {
				return nil, fmt.Errorf("read speedtree: %v", err)
			}

			var transformCount uint32
			if err := binary.Read(r, binary.LittleEndian, &transformCount); err != nil {
				return nil, fmt.Errorf("read speedtree: %v", err)
			}
			transforms := damaged.Make[SpeedtreeTransform](r, transformCount)
			if err := binary.Read(r, binary.LittleEndian, transforms); err != nil {
				return nil, fmt.Errorf("read speedtree transforms: %v", err)
			}

			speedtrees = append(speedtrees, Speedtree{
				Hash:       path,
				Layers:     layers,
				Transforms: transforms,
			})
		}
	}

	var embeddedEntity *entity.Entity
	if raw.EntityOffset != 0 {
		if _, err := r.Seek(int64(raw.EntityOffset), io.SeekStart); err != nil {
			return nil, fmt.Errorf("seek entity offset: %v", err)
		}
		var err error
		embeddedEntity, err = entity.LoadEntity(r, entityVarMapping)
		if err != nil {
			return nil, fmt.Errorf("read embedded entity: %v", err)
		}
	}

	materialOverrides := make(map[int]map[stingray.ThinHash]stingray.Hash)
	if raw.MaterialOffset != 0 {
		if _, err := r.Seek(int64(raw.MaterialOffset), io.SeekStart); err != nil {
			return nil, fmt.Errorf("seek material offset: %v", err)
		}
		var materialOverrideCount uint32
		if err := binary.Read(r, binary.LittleEndian, &materialOverrideCount); err != nil {
			return nil, fmt.Errorf("read material override count: %v", err)
		}
		for range materialOverrideCount {
			var index, count uint32
			if err := binary.Read(r, binary.LittleEndian, &index); err != nil {
				return nil, fmt.Errorf("read material override index: %v", err)
			}
			if err := binary.Read(r, binary.LittleEndian, &count); err != nil {
				return nil, fmt.Errorf("read material override count: %v", err)
			}
			materials := damaged.Make[Material](r, count)
			if err := binary.Read(r, binary.LittleEndian, materials); err != nil {
				return nil, fmt.Errorf("read material overrides: %v", err)
			}
			materialMap := make(map[stingray.ThinHash]stingray.Hash)
			for _, material := range materials {
				materialMap[material.Slot] = material.Path
			}
			materialOverrides[int(index)] = materialMap
		}
	}

	embeddedPrefabTransforms := make([]EmbeddedPrefabTransform, 0)
	if raw.EmbeddedPrefabTransformsOffset != 0 {
		if _, err := r.Seek(int64(raw.EmbeddedPrefabTransformsOffset), io.SeekStart); err != nil {
			return nil, err
		}
		embeddedPrefabOffsets := damaged.Make[uint32](r, raw.EmbeddedPrefabsCount)
		if err := binary.Read(r, binary.LittleEndian, embeddedPrefabOffsets); err != nil {
			return nil, err
		}
		for _, offset := range embeddedPrefabOffsets {
			if offset == 0 {
				continue
			}
			if _, err := r.Seek(int64(offset), io.SeekStart); err != nil {
				return nil, err
			}
			prefabTransform := EmbeddedPrefabTransform{}
			if err := binary.Read(r, binary.LittleEndian, &prefabTransform); err != nil {
				return nil, err
			}
			embeddedPrefabTransforms = append(embeddedPrefabTransforms, prefabTransform)
		}
	}

	embeddedPrefabs := make([]prefab.Prefab, 0)
	if raw.EmbeddedPrefabsOffset != 0 {
		if _, err := r.Seek(int64(raw.EmbeddedPrefabsOffset), io.SeekStart); err != nil {
			return nil, err
		}
		damaged.Check(r, uint64(raw.EmbeddedPrefabsCount), 8)
		pairs := make([]struct {
			Offset uint32
			Size   uint32
		}, raw.EmbeddedPrefabsCount)

		if err := binary.Read(r, binary.LittleEndian, pairs); err != nil {
			return nil, err
		}

		for _, containerInfo := range pairs {
			if containerInfo.Offset == 0 || containerInfo.Size == 0 {
				continue
			}
			if _, err := r.Seek(int64(containerInfo.Offset), io.SeekStart); err != nil {
				return nil, err
			}
			embeddedPrefab, err := prefab.Load(r)
			if err != nil {
				return nil, err
			}
			if embeddedPrefab != nil {
				embeddedPrefabs = append(embeddedPrefabs, *embeddedPrefab)
			}
		}
	}

	particles := damaged.Make[Particle](r, raw.ParticleCount)
	if raw.ParticleCount != 0 {
		if _, err := r.Seek(int64(raw.ParticleOffset), io.SeekStart); err != nil {
			return nil, err
		}
		if err := binary.Read(r, binary.LittleEndian, particles); err != nil {
			return nil, err
		}
	}

	readHashIndexRangeList := func(r io.ReadSeeker, offset uint32) ([]HashIndexRange, error) {
		if offset == 0 {
			return nil, nil
		}
		if _, err := r.Seek(int64(offset), io.SeekStart); err != nil {
			return nil, err
		}
		var hashIndexRangeListCount uint32
		if err := binary.Read(r, binary.LittleEndian, &hashIndexRangeListCount); err != nil {
			return nil, err
		}
		if hashIndexRangeListCount > 512 {
			return nil, fmt.Errorf("hashIndexRangeListCount too big: %v", hashIndexRangeListCount)
		}
		hashIndexRangeList := make([]HashIndexRange, hashIndexRangeListCount)
		if err := binary.Read(r, binary.LittleEndian, hashIndexRangeList); err != nil {
			return nil, err
		}
		return hashIndexRangeList, nil
	}

	unitHashIndexRangeList, err := readHashIndexRangeList(r, raw.UnitHashIndexRangeOffset)
	if err != nil {
		return nil, err
	}

	particleHashIndexRangeList, err := readHashIndexRangeList(r, raw.ParticleHashIndexRangeOffset)
	if err != nil {
		return nil, err
	}

	unkHashIndexRangeList1, err := readHashIndexRangeList(r, raw.UnkHashIndexRangeOffset1)
	if err != nil {
		return nil, err
	}

	unkHashIndexRangeList2, err := readHashIndexRangeList(r, raw.UnkHashIndexRangeOffset2)
	if err != nil {
		return nil, err
	}

	prefabHashIndexRangeList, err := readHashIndexRangeList(r, raw.PrefabHashIndexRangeOffset)
	if err != nil {
		return nil, err
	}

	unkHashIndexRangeList3, err := readHashIndexRangeList(r, raw.UnkHashIndexRangeOffset3)
	if err != nil {
		return nil, err
	}

	unkHashIndexRangeList4, err := readHashIndexRangeList(r, raw.UnkHashIndexRangeOffset4)
	if err != nil {
		return nil, err
	}

	embeddedPrefabList := make([]EmbeddedPrefab, 0)
	for i := range raw.EmbeddedPrefabsCount {
		embeddedPrefabList = append(embeddedPrefabList, EmbeddedPrefab{
			EmbeddedPrefabTransform: embeddedPrefabTransforms[i],
			Prefab:                  embeddedPrefabs[i],
		})
	}

	const maxNestedLevels = 4096
	if raw.NestedLevelCount > maxNestedLevels {
		return nil, fmt.Errorf("nested level count too big: %v", raw.NestedLevelCount)
	}
	nestedLevels := damaged.Make[NestedLevel](r, raw.NestedLevelCount)
	if raw.NestedLevelCount != 0 {
		if _, err := r.Seek(int64(raw.NestedLevelOffset), io.SeekStart); err != nil {
			return nil, fmt.Errorf("seek nested levels: %v", err)
		}
		if err := binary.Read(r, binary.LittleEndian, nestedLevels); err != nil {
			return nil, fmt.Errorf("read nested levels: %v", err)
		}
	}

	layers, err := readLayers(r, raw.LayerTableOffset)
	if err != nil {
		return nil, err
	}

	splines, err := readSplines(r, raw.SplineCount, raw.SplineOffset)
	if err != nil {
		return nil, err
	}
	triggerBoxes, err := readTriggerBoxes(r, raw.TriggerBoxCount, raw.TriggerBoxOffset)
	if err != nil {
		return nil, err
	}

	var extra *Extra
	if raw.Magic == ExtraMagic { // fork (FORK.md 251)
		if _, err := r.Seek(int64(raw.UnkCount01), io.SeekStart); err != nil {
			return nil, err
		}
		if err := gob.NewDecoder(r).Decode(&extra); err != nil {
			return nil, fmt.Errorf("read extra: %v", err)
		}
	}

	return &Level{
		Extra:                        extra,
		Splines:                      splines,
		TriggerBoxes:                 triggerBoxes,
		Name:                         raw.Name,
		Metadata:                     metadata,
		Prefabs:                      prefabs,
		MaterialOverrides:            materialOverrides,
		Units:                        units,
		Speedtrees:                   speedtrees,
		Entity:                       embeddedEntity,
		EmbeddedPrefabs:              embeddedPrefabList,
		Particles:                    particles,
		UnitHashIndexRange:           unitHashIndexRangeList,
		ParticleHashIndexRange:       particleHashIndexRangeList,
		UnkHashIndexRange2:           unkHashIndexRangeList1,
		UnkHashIndexRange3:           unkHashIndexRangeList2,
		PrefabHashIndexRange:         prefabHashIndexRangeList,
		EmbeddedPrefabHashIndexRange: unkHashIndexRangeList3,
		UnkHashIndexRange5:           unkHashIndexRangeList4,
		Layers:                       layers,
		NestedLevels:                 nestedLevels,
		BackgroundUnits:              int(raw.BackgroundUnitCount),
	}, nil
}
