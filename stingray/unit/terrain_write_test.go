package unit

import (
	"bytes"
	"encoding/binary"
	"slices"
	"testing"

	"github.com/xypwn/filediver/stingray"
)

func TestWithTerrain(t *testing.T) {
	var mould bytes.Buffer
	if err := binary.Write(&mould, binary.LittleEndian, Header{}); err != nil {
		t.Fatal(err)
	}
	want := TerrainInfo{HeightmapData: []uint8{1, 2, 3, 4, 5, 6, 7, 8}, Textures: []TerrainTexture{{Path: stingray.Sum("a"), Resolution: 2, UnkInt: 1}, {Path: stingray.Sum("b"), Resolution: 2, UnkInt: 3}}}
	want.Max[2] = 1000
	out := WithTerrain(mould.Bytes(), want)

	var hdr Header
	if _, err := binary.Decode(out, binary.LittleEndian, &hdr); err != nil {
		t.Fatal(err)
	}
	at := int(hdr.TerrainInfoListOffset)
	if at == 0 || binary.LittleEndian.Uint32(out[at:]) != 1 {
		t.Fatalf("terrain list at %#x", at)
	}
	base := at + int(binary.LittleEndian.Uint32(out[at+4:]))
	var raw rawTerrainInfo
	if _, err := binary.Decode(out[base:], binary.LittleEndian, &raw); err != nil {
		t.Fatal(err)
	}
	if raw.Max[2] != 1000 || !slices.Equal(out[base+int(raw.HeightmapOffset):][:raw.HeightmapBytes], want.HeightmapData) {
		t.Errorf("heights lost: %+v", raw)
	}
	var textures [2]TerrainTexture
	if _, err := binary.Decode(out[base+int(raw.TexturesOffset):], binary.LittleEndian, &textures); err != nil {
		t.Fatal(err)
	}
	if textures[1].Path != stingray.Sum("b") || textures[1].Resolution != 2 {
		t.Errorf("textures lost: %+v", textures[1].Path)
	}
}

func TestWriteTerrainPaint(t *testing.T) {
	want := []TerrainPaint{{1, 31, 0}, {30, 2, 255}, {17, 9, 128}}
	if got := ReadTerrainPaint(WriteTerrainPaint(want)); !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestShaderName(t *testing.T) {
	const marker = "content/art_shared/base_shaders/deformable_terrain_prevention"
	if !IsHelperShader(ShaderName(marker, "0x0")) || !IsHelperShader(ShaderName("rock", marker)) || IsHelperShader(ShaderName("rock", "0x0")) {
		t.Error("a never drawn base material must be known by its own name and by its base's")
	}
}
