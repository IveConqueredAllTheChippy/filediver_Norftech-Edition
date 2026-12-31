package materialgeometry

import (
	"math"

	"github.com/qmuntal/gltf"
	"github.com/qmuntal/gltf/modeler"
	"github.com/xypwn/filediver/extractor"
	extr_material "github.com/xypwn/filediver/extractor/material"
	"github.com/xypwn/filediver/extractor/unit"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/unit/material"
)

func addPlane(ctx *extractor.Context, doc *gltf.Document, matIdx uint32) ([]uint32, error) {
	positions := [][3]float32{
		{-1.0, 0.0, -1.0},
		{1.0, 0.0, -1.0},
		{1.0, 0.0, 1.0},
		{-1.0, 0.0, 1.0},
	}

	uvCoords := [][2]float32{
		{0.0, 0.0},
		{1.0, 0.0},
		{1.0, 1.0},
		{0.0, 1.0},
	}

	indices := []uint32{
		2, 1, 0,
		0, 3, 2,
	}

	// fork: accessors of its own, in a combined document the first ones belong to whatever came first
	planeIndices := modeler.WriteIndices(doc, indices)
	planeVertices := modeler.WritePosition(doc, positions)
	planeUVs := modeler.WriteTextureCoord(doc, uvCoords)

	primitive := &gltf.Primitive{
		Indices: gltf.Index(planeIndices),
		Attributes: map[string]uint32{
			gltf.POSITION:   planeVertices,
			gltf.TEXCOORD_0: planeUVs,
		},
		Material: &matIdx,
	}

	doc.Meshes = append(doc.Meshes, &gltf.Mesh{
		Name: ctx.FileID().Name.String(),
		Primitives: []*gltf.Primitive{
			primitive,
		},
	})

	meshIdx := uint32(len(doc.Meshes) - 1)
	spiral := func(n int) (int, int) {
		// Ulam spiral
		K := math.Ceil(0.5 * (math.Sqrt(float64(n)) - 1))
		d := math.Pow((2*K+1), 2.0) - float64(n)
		if 0 <= d && d <= (2*K+1) {
			return int(-K), int(K + 1 - d)
		} else if d <= (4*K + 1) {
			return int(-3*K - 1 + d), int(-K)
		} else if d <= (6*K + 1) {
			return int(K), int(-5*K - 1 + d)
		} else {
			return int(7*K + 1 - d), int(K)
		}
	}
	meshNode := uint32(len(doc.Nodes))
	y, x := spiral(len(doc.Nodes))
	doc.Nodes = append(doc.Nodes, &gltf.Node{
		Name:        ctx.FileID().Name.String() + " Visualizer",
		Mesh:        gltf.Index(meshIdx),
		Translation: [3]float32{float32(2 * x), 0.0, float32(2 * y)},
	})
	doc.Scenes[0].Nodes = append(doc.Scenes[0].Nodes, meshNode)
	return []uint32{meshNode}, nil
}

// Uses ctx.Config().Material.Format as format! Add an extra parameter for
// format if this is made public!
func convertOpts(ctx *extractor.Context, imgOpts *extr_material.ImageOptions, gltfDoc *gltf.Document) error {
	cfg := ctx.Config()

	fMain, err := ctx.Open(ctx.FileID(), stingray.DataMain)
	if err != nil {
		return err
	}

	mat, err := material.LoadMain(fMain)
	if err != nil {
		return err
	}

	doc := extractor.GetDocument(ctx, gltfDoc)

	if gltfDoc != nil && len(mat.Textures) == 0 {
		return nil
	}

	_, containsIdMasks := mat.Textures[stingray.Sum("id_masks_array").Thin()]
	if gltfDoc != nil && cfg.Unit.AccurateOnly && !containsIdMasks {
		return nil
	}

	matIdx, err := extr_material.AddMaterial(ctx, mat, doc, imgOpts, stingray.Sum("default").Thin(), ctx.FileID().Name.String(), nil)
	if err != nil {
		return err
	}

	// If we're writing a combined document and none of this material's textures made it in, skip it
	if gltfDoc != nil && !extr_material.HasTexture(doc.Materials[matIdx]) {
		return nil
	}

	materialName := mat.BaseMaterial
	if materialName.Value == 0 {
		materialName = ctx.FileID().Name
	}
	// Planets and what goes with them are shown on their own models
	var showOn string
	switch materialName {
	case stingray.Sum("content/art_shared/skydome/materials/procedural_planets/moon_base"):
		showOn = "content/art_shared/skydome/planets/isosphere_moon"
	case stingray.Sum("content/art_shared/skydome/materials/procedural_planets/gas_giant_base"):
		showOn = "content/art_shared/skydome/planets/isosphere_planet"
	case stingray.Hash{Value: 0x979fb7aca4285e76}, stingray.Sum("content/art_shared/skydome/base_shaders/mission_planet_ring_base"): // Planet ring base material
		showOn = "content/art_shared/skydome/planets/planet_disc"
	case stingray.Sum("content/art_shared/skydome/materials/procedural_planets/astroid_belt"):
		showOn = "content/art_shared/skydome/planets/asteroid_belt_01"
	}
	var meshNodes []uint32
	if model := stingray.NewFileID(stingray.Sum(showOn), stingray.Sum("unit")); showOn != "" && ctx.Exists(model, stingray.DataMain) {
		if meshNodes, err = unit.AddMeshNodes(ctx.WithFileID(model), imgOpts, doc, nil); err != nil {
			return err
		}
	}
	if len(meshNodes) == 0 { // fork: also when the build does not have the model
		if meshNodes, err = addPlane(ctx, doc, matIdx); err != nil {
			return err
		}
	}

	// This will be a no-op for the plane visualizer since the extracted material has already been set
	for idx := range meshNodes {
		meshIdx := doc.Nodes[meshNodes[idx]].Mesh
		if meshIdx == nil {
			continue
		}
		for primIdx := range doc.Meshes[*meshIdx].Primitives {
			doc.Meshes[*meshIdx].Primitives[primIdx].Material = &matIdx
		}
	}

	if gltfDoc == nil {
		err := extractor.SaveDocument(ctx, doc, "material", cfg.Material.Format)
		if err != nil {
			return err
		}
	}
	return nil
}

func Convert(currDoc *gltf.Document) func(ctx *extractor.Context) error {
	return func(ctx *extractor.Context) error {
		opts, err := extr_material.GetImageOpts(ctx)
		if err != nil {
			return err
		}
		return convertOpts(ctx, opts, currDoc)
	}
}
