package level

import (
	"encoding/json"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/qmuntal/gltf"
	"github.com/xypwn/filediver/extractor"
	"github.com/xypwn/filediver/extractor/entity"
	extr_prefab "github.com/xypwn/filediver/extractor/prefab"
	"github.com/xypwn/filediver/extractor/scene"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/level"
)

type SimpleMetadata struct {
	Names []string                `json:"names"`
	Type  level.LevelMetadataType `json:"type"`
	Value any                     `json:"value"`
}

type SimpleMaterialOverride struct {
	Index     uint32            `json:"index"`
	Materials map[string]string `json:"materials"`
}

type SimpleMaterial struct {
	Slot string `json:"slot"`
	Path string `json:"path"`
}

type SimplePrefab struct {
	Name string `json:"name"`
	Path string `json:"path"`
	stingray.Transform
	Up         mgl32.Vec3 `json:"up"`
	GroundMode uint32     `json:"ground_mode"`
}

type SimpleUnit struct {
	UUID     string `json:"uuid"`
	Name     string `json:"name"`
	Path     string `json:"path"`
	Material string `json:"material,omitempty"`
	stingray.Transform
	Up         mgl32.Vec3 `json:"up"`
	GroundMode uint32     `json:"ground_mode"`
}

type SimpleParticle struct {
	Path string `json:"path"`
	stingray.Transform
	UnkInts [2]uint32 `json:"unk_ints"`
}

type SimpleSpeedtreeTransform struct {
	Position   [3]float32 `json:"position"`
	Scale      float32    `json:"scale"`
	Rotation   [4]float32 `json:"rotation"`
	GroundMode uint32     `json:"ground_mode"` // fork (FORK.md 154): these two were a second rotation
	Up         [3]float32 `json:"up"`
}

type SimpleSpeedtreeLayer struct {
	Name     string `json:"name"`
	UnkInt00 uint32 `json:"unk_int00"`
	UnkInt01 uint32 `json:"unk_int01"`
}

type SimpleSpeedtree struct {
	Path                string                     `json:"path"`
	Layers              []SimpleHashIndexRange     `json:"layers"`
	SpeedtreeTransforms []SimpleSpeedtreeTransform `json:"transforms"`
}

type SimpleEmbeddedPrefabTransform struct {
	Hash string `json:"hash"`
	stingray.Transform
	Up         mgl32.Vec3 `json:"up"`
	GroundMode uint32     `json:"ground_mode"`
}

type SimpleHashIndexRange struct {
	Hash  string `json:"hash"`
	Start uint32 `json:"start"`
	End   uint32 `json:"end"`
}

type SimpleEmbeddedPrefab struct {
	Transform SimpleEmbeddedPrefabTransform `json:"header"`
	Prefab    extr_prefab.SimplePrefab      `json:"prefab"`
}

type SimpleLevel struct {
	Name                         string                   `json:"name"`
	Metadata                     map[int][]SimpleMetadata `json:"metadata"`
	MaterialOverrides            []SimpleMaterialOverride `json:"material_overrides"`
	Units                        []SimpleUnit             `json:"units"`
	Prefabs                      []SimplePrefab           `json:"prefabs"`
	EmbeddedPrefabs              []SimpleEmbeddedPrefab   `json:"embedded_prefabs"`
	Speedtrees                   []SimpleSpeedtree        `json:"speedtrees"`
	Particles                    []SimpleParticle         `json:"particles"`
	Entity                       *entity.SimpleEntity     `json:"entity"`
	UnitHashIndexRange           []SimpleHashIndexRange   `json:"unit_hash_index_range"`
	ParticleHashIndexRange       []SimpleHashIndexRange   `json:"particle_hash_index_range"`
	UnkHashIndexRange2           []SimpleHashIndexRange   `json:"unk_hash_index_range_2"`
	UnkHashIndexRange3           []SimpleHashIndexRange   `json:"unk_hash_index_range_3"`
	PrefabHashIndexRange         []SimpleHashIndexRange   `json:"prefab_hash_index_range"`
	EmbeddedPrefabHashIndexRange []SimpleHashIndexRange   `json:"embedded_prefab_hash_index_range"`
	UnkHashIndexRange5           []SimpleHashIndexRange   `json:"unk_hash_index_range_5"`
	Extra                        *SimpleExtra             `json:"extra,omitempty"`   // fork (FORK.md 252)
	Splines                      []SimpleRoute            `json:"splines,omitempty"` // fork (FORK.md 268): Bezier points
	TriggerBoxes                 []SimpleTriggerBox       `json:"trigger_boxes,omitempty"`
}

// SimpleTriggerBox is a trigger box of a Helldivers 2 level. fork (FORK.md 268)
type SimpleTriggerBox struct {
	Matrix      mgl32.Mat4 `json:"matrix"`
	HalfExtents mgl32.Vec3 `json:"half_extents"`
	FlowNode    uint32     `json:"flow_node"`
}

func ExtractLevelJSON(ctx *extractor.Context) error {
	r, err := ctx.Open(ctx.FileID(), stingray.DataMain)
	if err != nil {
		return err
	}
	levelData, err := level.LoadLevel(r, ctx.EntityVarMapping())
	if err != nil {
		return err
	}
	metadata := make(map[int][]SimpleMetadata)
	for key, entries := range levelData.Metadata {
		metadata[key] = make([]SimpleMetadata, 0)
		for _, entry := range entries {
			varNames := make([]string, 0)
			for _, name := range entry.VariableNames {
				varNames = append(varNames, ctx.LookupThinHash(name))
			}
			simpleEntry := SimpleMetadata{
				Names: varNames,
				Type:  entry.Type,
			}
			switch entry.Type {
			case level.LevelMetadata_uint32:
				simpleEntry.Value = entry.ValueUint
			case level.LevelMetadata_float32:
				simpleEntry.Value = entry.ValueFloat
			case level.LevelMetadata_string:
				simpleEntry.Value = entry.ValueString
			}
			metadata[key] = append(metadata[key], simpleEntry)
		}
	}

	prefabs := make([]SimplePrefab, 0)
	for _, prefab := range levelData.Prefabs {
		prefabs = append(prefabs, SimplePrefab{
			Name:       ctx.LookupHash(prefab.Name),
			Path:       ctx.LookupHash(prefab.Path),
			Transform:  prefab.Transform,
			Up:         prefab.Up,
			GroundMode: prefab.GroundMode,
		})
	}

	speedtrees := make([]SimpleSpeedtree, 0)
	for _, speedtree := range levelData.Speedtrees {
		layers := make([]SimpleHashIndexRange, 0)
		for _, layer := range speedtree.Layers {
			layers = append(layers, SimpleHashIndexRange{
				Hash:  ctx.LookupThinHash(layer.Hash),
				Start: layer.Start,
				End:   layer.End,
			})
		}
		transforms := make([]SimpleSpeedtreeTransform, 0)
		for _, transform := range speedtree.Transforms {
			transforms = append(transforms, SimpleSpeedtreeTransform{
				Position:   transform.Position,
				Scale:      transform.Scale,
				Rotation:   transform.Rotation,
				GroundMode: transform.Mode,
				Up:         transform.Up,
			})
		}
		speedtrees = append(speedtrees, SimpleSpeedtree{
			Path:                ctx.LookupHash(speedtree.Path()),
			Layers:              layers,
			SpeedtreeTransforms: transforms,
		})
	}

	materialOverrides := make([]SimpleMaterialOverride, 0)
	for idx, materialOverride := range levelData.MaterialOverrides {
		materials := make(map[string]string)
		for slot, material := range materialOverride {
			materials[ctx.LookupThinHash(slot)] = ctx.LookupHash(material)
		}
		materialOverrides = append(materialOverrides, SimpleMaterialOverride{
			Index:     uint32(idx),
			Materials: materials,
		})
	}

	units := make([]SimpleUnit, 0)
	for _, unit := range levelData.Units {
		material := ""
		if unit.Material.Value != 0 {
			material = ctx.LookupHash(unit.Material)
		}
		units = append(units, SimpleUnit{
			UUID:       ctx.LookupHash(unit.UUID),
			Name:       ctx.LookupHash(unit.Name),
			Path:       ctx.LookupHash(unit.Path()),
			Transform:  unit.Transform,
			Material:   material,
			Up:         unit.Up,
			GroundMode: unit.Mode,
		})
	}

	particles := make([]SimpleParticle, 0)
	for _, particle := range levelData.Particles {
		particles = append(particles, SimpleParticle{
			Path:      ctx.LookupHash(particle.Hash),
			Transform: particle.Transform,
			UnkInts:   particle.UnkInts,
		})
	}

	var simpleEntity *entity.SimpleEntity
	if levelData.Entity != nil {
		simpleEntity = &entity.SimpleEntity{}
		simpleEntity.FromEntity(ctx, levelData.Entity)
	}

	embeddedPrefabs := make([]SimpleEmbeddedPrefab, 0)
	for _, item := range levelData.EmbeddedPrefabs {
		embeddedPrefabs = append(embeddedPrefabs, SimpleEmbeddedPrefab{
			Transform: SimpleEmbeddedPrefabTransform{
				Hash:       ctx.LookupHash(item.Hash),
				Transform:  item.Transform,
				Up:         item.Up,
				GroundMode: item.GroundMode,
			},
			Prefab: extr_prefab.ToSimple(ctx, item.Prefab),
		})
	}

	outData := SimpleLevel{
		Name:              ctx.LookupHash(levelData.Name),
		Metadata:          metadata,
		Prefabs:           prefabs,
		MaterialOverrides: materialOverrides,
		Units:             units,
		Particles:         particles,
		Speedtrees:        speedtrees,
		Entity:            simpleEntity,
		EmbeddedPrefabs:   embeddedPrefabs,
		Extra:             toSimpleExtra(ctx, levelData.Extra),
	}
	for _, s := range levelData.Splines {
		outData.Splines = append(outData.Splines, SimpleRoute{Name: ctx.LookupThinHash(s.Name), Points: s.Points})
	}
	for _, b := range levelData.TriggerBoxes {
		outData.TriggerBoxes = append(outData.TriggerBoxes, SimpleTriggerBox{Matrix: b.Matrix, HalfExtents: b.HalfExtents, FlowNode: b.FlowNode})
	}

	if levelData.UnitHashIndexRange != nil {
		outData.UnitHashIndexRange = make([]SimpleHashIndexRange, 0)
		for _, hashIndexRange := range levelData.UnitHashIndexRange {
			outData.UnitHashIndexRange = append(outData.UnitHashIndexRange, SimpleHashIndexRange{
				Hash:  ctx.LookupThinHash(hashIndexRange.Hash),
				Start: hashIndexRange.Start,
				End:   hashIndexRange.End,
			})
		}
	}

	if levelData.ParticleHashIndexRange != nil {
		outData.ParticleHashIndexRange = make([]SimpleHashIndexRange, 0)
		for _, hashIndexRange := range levelData.ParticleHashIndexRange {
			outData.ParticleHashIndexRange = append(outData.ParticleHashIndexRange, SimpleHashIndexRange{
				Hash:  ctx.LookupThinHash(hashIndexRange.Hash),
				Start: hashIndexRange.Start,
				End:   hashIndexRange.End,
			})
		}
	}

	if levelData.UnkHashIndexRange2 != nil {
		outData.UnkHashIndexRange2 = make([]SimpleHashIndexRange, 0)
		for _, hashIndexRange := range levelData.UnkHashIndexRange2 {
			outData.UnkHashIndexRange2 = append(outData.UnkHashIndexRange2, SimpleHashIndexRange{
				Hash:  ctx.LookupThinHash(hashIndexRange.Hash),
				Start: hashIndexRange.Start,
				End:   hashIndexRange.End,
			})
		}
	}

	if levelData.UnkHashIndexRange3 != nil {
		outData.UnkHashIndexRange3 = make([]SimpleHashIndexRange, 0)
		for _, hashIndexRange := range levelData.UnkHashIndexRange3 {
			outData.UnkHashIndexRange3 = append(outData.UnkHashIndexRange3, SimpleHashIndexRange{
				Hash:  ctx.LookupThinHash(hashIndexRange.Hash),
				Start: hashIndexRange.Start,
				End:   hashIndexRange.End,
			})
		}
	}

	if levelData.PrefabHashIndexRange != nil {
		outData.PrefabHashIndexRange = make([]SimpleHashIndexRange, 0)
		for _, hashIndexRange := range levelData.PrefabHashIndexRange {
			outData.PrefabHashIndexRange = append(outData.PrefabHashIndexRange, SimpleHashIndexRange{
				Hash:  ctx.LookupThinHash(hashIndexRange.Hash),
				Start: hashIndexRange.Start,
				End:   hashIndexRange.End,
			})
		}
	}

	if levelData.EmbeddedPrefabHashIndexRange != nil {
		outData.EmbeddedPrefabHashIndexRange = make([]SimpleHashIndexRange, 0)
		for _, hashIndexRange := range levelData.EmbeddedPrefabHashIndexRange {
			outData.EmbeddedPrefabHashIndexRange = append(outData.EmbeddedPrefabHashIndexRange, SimpleHashIndexRange{
				Hash:  ctx.LookupThinHash(hashIndexRange.Hash),
				Start: hashIndexRange.Start,
				End:   hashIndexRange.End,
			})
		}
	}

	if levelData.UnkHashIndexRange5 != nil {
		outData.UnkHashIndexRange5 = make([]SimpleHashIndexRange, 0)
		for _, hashIndexRange := range levelData.UnkHashIndexRange5 {
			outData.UnkHashIndexRange5 = append(outData.UnkHashIndexRange5, SimpleHashIndexRange{
				Hash:  ctx.LookupThinHash(hashIndexRange.Hash),
				Start: hashIndexRange.Start,
				End:   hashIndexRange.End,
			})
		}
	}

	out, err := ctx.CreateFile(".level.json")
	if err != nil {
		return err
	}
	enc := json.NewEncoder(out)
	enc.SetIndent("", "    ")
	if err := enc.Encode(outData); err != nil {
		return err
	}
	return nil
}

// ConvertOpts exports a level. fork (FORK.md 157): package scene makes the model.
func ConvertOpts(ctx *extractor.Context, gltfDoc *gltf.Document) error {
	if ctx.Config().Level.Format == "json" {
		return ExtractLevelJSON(ctx)
	}
	if ctx.IsHD1() {
		return convertHD1(ctx, gltfDoc)
	}
	return scene.Convert(ctx, gltfDoc)
}

func Convert(currDoc *gltf.Document) func(ctx *extractor.Context) error {
	return func(ctx *extractor.Context) error {
		return ConvertOpts(ctx, currDoc)
	}
}
