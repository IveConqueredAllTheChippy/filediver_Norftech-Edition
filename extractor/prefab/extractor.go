package prefab

import (
	"encoding/json"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/qmuntal/gltf"
	"github.com/xypwn/filediver/extractor"
	"github.com/xypwn/filediver/extractor/scene"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/prefab"
)

type SimpleHeader struct {
	UnkHash    string `json:"unk_hash"`
	PrefabHash string `json:"name"`
}

type SimpleUnit struct {
	UUID     string `json:"uuid"`
	Path     string `json:"path"`
	Name     string `json:"name"`
	UnkHash2 string `json:"unk_hash_2"`
	stingray.Transform
	UnkVec mgl32.Vec3 `json:"unk_vec"`
	UnkInt uint32     `json:"unk_int"`
	Index  uint32     `json:"index"`
}

type SimpleNestedPrefab struct {
	UnkInt uint32 `json:"unk_int"`
	Name   string `json:"name"`
	Path   string `json:"path"`
	stingray.Transform
	UnkFloats mgl32.Vec3 `json:"unk_floats"`
}

type SimplePrefab struct {
	Name    string               `json:"name"`
	Units   []SimpleUnit         `json:"units"`
	Prefabs []SimpleNestedPrefab `json:"prefabs"`
}

func ToSimple(ctx *extractor.Context, prefabData prefab.Prefab) SimplePrefab {
	units := make([]SimpleUnit, 0)
	for _, unit := range prefabData.Units {
		units = append(units, SimpleUnit{
			UUID:      ctx.LookupHash(unit.UUID),
			Path:      ctx.LookupHash(unit.Path()),
			Name:      ctx.LookupHash(unit.Name),
			UnkHash2:  ctx.LookupHash(stingray.Hash{Value: unit.Unk02}),
			Transform: unit.Transform,
			UnkVec:    unit.UnkVec,
			UnkInt:    unit.UnkInt,
			Index:     unit.Index,
		})
	}
	prefabs := make([]SimpleNestedPrefab, 0)
	for _, prefab := range prefabData.NestedPrefabs {
		prefabs = append(prefabs, SimpleNestedPrefab{
			UnkInt:    prefab.UnkInt,
			Name:      ctx.LookupHash(prefab.Name),
			Path:      ctx.LookupHash(prefab.Path),
			Transform: prefab.Transform,
			UnkFloats: prefab.UnkFloats,
		})
	}
	result := SimplePrefab{
		Name:    ctx.LookupHash(prefabData.NameHash),
		Prefabs: prefabs,
		Units:   units,
	}
	return result
}

func ExtractPrefabJSON(ctx *extractor.Context) error {
	r, err := ctx.Open(ctx.FileID(), stingray.DataMain)
	if err != nil {
		return err
	}
	prefabData, err := prefab.Load(r)
	if err != nil {
		return err
	}

	outData := ToSimple(ctx, *prefabData)

	out, err := ctx.CreateFile(".prefab.json")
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

// ConvertOpts exports a prefab. fork (FORK.md 157): package scene makes the model.
func ConvertOpts(ctx *extractor.Context, gltfDoc *gltf.Document) error {
	if ctx.Config().Prefab.Format == "json" {
		return ExtractPrefabJSON(ctx)
	}
	return scene.Convert(ctx, gltfDoc)
}

func Convert(currDoc *gltf.Document) func(ctx *extractor.Context) error {
	return func(ctx *extractor.Context) error {
		return ConvertOpts(ctx, currDoc)
	}
}
