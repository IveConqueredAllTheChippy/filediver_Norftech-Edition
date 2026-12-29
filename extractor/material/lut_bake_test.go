package material

import (
	"image"
	"image/color"
	"testing"

	"github.com/qmuntal/gltf"
)

func testLUT(rows int) *lutTable {
	t := &lutTable{width: lutNumColsNeeded, height: rows, px: make([][4]float32, lutNumColsNeeded*rows)}
	for row := range rows {
		t.px[row*t.width+lutColCamoControls][3] = -1 // camo off
	}
	return t
}

func TestBakeLUTBaseColorPicksRows(t *testing.T) {
	lut := testLUT(8)
	lut.px[1*lut.width+lutColBaseColor] = [4]float32{1, 0, 0, 1} // row 1 red
	lut.px[5*lut.width+lutColBaseColor] = [4]float32{0, 0, 1, 1} // row 5 blue
	// row 6: camo on, camo colours average to mid grey-green
	lut.px[6*lut.width+lutColCamoControls][3] = 0
	for i := range 4 {
		lut.px[6*lut.width+lutColCamoColor1+i] = [4]float32{0, 1, 0, 0}
	}

	l0 := image.NewNRGBA(image.Rect(0, 0, 3, 1))
	l1 := image.NewNRGBA(image.Rect(0, 0, 3, 1))
	l0.SetNRGBA(0, 0, color.NRGBA{0, 255, 0, 0}) // layer 0 green channel -> row 1
	l1.SetNRGBA(1, 0, color.NRGBA{0, 255, 0, 0}) // layer 1 green -> row 5
	l1.SetNRGBA(2, 0, color.NRGBA{0, 0, 255, 0}) // layer 1 blue -> row 6
	img, _ := lutPictures(&lutSource{masks: []image.Image{l0, l1}, table: lut})

	want := []color.NRGBA{{255, 0, 0, 255}, {0, 0, 255, 255}, {0, 255, 0, 255}}
	for x, w := range want {
		if got := img.NRGBAAt(x, 0); got != w {
			t.Errorf("pixel %v: got %v, want %v", x, got, w)
		}
	}
}

func TestLUTLookWear(t *testing.T) {
	lut := testLUT(1)
	set := func(col int, v [4]float32) { lut.px[col] = v }
	set(0, [4]float32{0.2, 0.2, 0.2, 0})
	set(2, [4]float32{1, 0, 0, 0})
	set(3, [4]float32{0, 0, 2, 0}) // wear on edges only
	set(6, [4]float32{0, 0, 0, 0.75})
	set(10, [4]float32{0.5, 0, 0, 0})
	px := lutLook(lut, 0, 0.5, 1, 0, nil, lutSample{})
	if c, metal, rough := px.color, px.metal, px.rough; c != [3]float32{0.2, 0.2, 0.2} || metal != 0.75 || rough != 0.5 {
		t.Errorf("flat: %v", px)
	}
	if c := lutLook(lut, 0, 1, 1, 0, nil, lutSample{}).color; c != [3]float32{1, 0, 0} {
		t.Errorf("edge: %v", c)
	}
	pat := &lutPattern{color: [3]float32{0, 1, 0}, wear: [4]float32{0, 0, 0, 1}}
	if px := lutLook(lut, 0, 0.5, 1, 1, pat, lutSample{}); px.color != [3]float32{0, 1, 0} || px.metal != 0 {
		t.Errorf("pattern: %v", px)
	}
}

func TestBakeLUTCapsSize(t *testing.T) {
	big := image.NewNRGBA(image.Rect(0, 0, 4096, 2048))
	img, _ := lutPictures(&lutSource{masks: []image.Image{big}, table: testLUT(1)})
	if b := img.Bounds(); b.Dx() > lutBakeMaxSize || b.Dy() > lutBakeMaxSize {
		t.Errorf("baked size %v exceeds %v", b.Size(), lutBakeMaxSize)
	}
}

func TestPostProcessKey(t *testing.T) {
	if k, ok := postProcessKey(nil); !ok || k != "none" {
		t.Errorf("nil: %q %v", k, ok)
	}
	k1, ok1 := postProcessKey(postProcessToOpaque)
	k2, ok2 := postProcessKey(postProcessMRA)
	if !ok1 || !ok2 || k1 == k2 {
		t.Errorf("named functions: %q %v, %q %v", k1, ok1, k2, ok2)
	}
	closure, _ := createPostProcessToColor([]float32{1, 0, 0, 1})
	if _, ok := postProcessKey(closure); ok {
		t.Error("closures carry their own settings and must not be shared")
	}
}

func TestMaterialHasTexture(t *testing.T) {
	m := &gltf.Material{PBRMetallicRoughness: &gltf.PBRMetallicRoughness{}, Extras: map[string]any{"roughness": []float32{1}}}
	if materialHasTexture(m) {
		t.Error("settings only, no texture")
	}
	m.Extras.(map[string]any)["id_masks_array"] = uint32(3)
	if !materialHasTexture(m) {
		t.Error("texture in extras not seen")
	}
}
