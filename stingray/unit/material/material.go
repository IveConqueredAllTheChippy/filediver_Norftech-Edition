package material

import (
	"encoding/binary"
	"github.com/xypwn/filediver/stingray/damaged"
	"io"

	"github.com/xypwn/filediver/stingray"
)

type Header struct {
	// Version is the material format version Arrowhead's data compiler writes (fork, FORK.md
	// 117): 258 on the builds of 2024, 287 since 2025 (Stingray resources start with their
	// compiler version; docs/notes/vt2-modding-tools.md).
	Version         uint32
	Kind            uint32 // fork (FORK.md 165): KindMaterial or KindMaterialSet
	Unk00           [4]uint8
	SectionMainSize uint32   // == size of ins[DataMain] - 0x18
	SectionGPUSize  uint32   // == size of ins[DataGPU]
	Unk01           [4]uint8 // seems to always == 0x18
	BaseMaterial    stingray.Hash
	Unk02           [32]uint8
	NumTextures     uint32
	Unk03           [36]uint8
	NumSettings     uint32
	Unk04           [20]uint8
	LibraryShader   stingray.ThinHash // set when the material has no parent and no own shaders
	Unk05           [4]uint8
}

const (
	KindMaterialSet = 0 // several named materials in one file
	KindMaterial    = 1
)

type SettingsType uint32

const (
	SettingTypeScalar  SettingsType = 0
	SettingTypeVector2 SettingsType = 1
	SettingTypeVector3 SettingsType = 2
	SettingTypeVector4 SettingsType = 3
	SettingTypeOther   SettingsType = 12
)

type SettingDefinition struct {
	Type   SettingsType
	Count  uint32
	Usage  stingray.ThinHash
	Offset uint32
	Stride uint32
}

type Material struct {
	Version      uint32 // the header's format version
	BaseMaterial stingray.Hash
	// LibraryShader is the shader the material takes from a shader library, such as
	// gui:DIFFUSE_MAP. A material has a parent, a library shader or shaders of its own
	// (fork, FORK.md 165).
	LibraryShader stingray.ThinHash
	Textures      map[stingray.ThinHash]stingray.Hash
	Settings      map[stingray.ThinHash][]float32
	// Set holds the materials of a material set (a file with several named materials). The
	// other fields are then those of the first one.
	Set []NamedMaterial
}

// NamedMaterial is one material of a set.
type NamedMaterial struct {
	Name stingray.ThinHash
	Material
}

func LoadMain(r io.ReadSeeker) (_ *Material, err error) {
	defer damaged.Recover(&err)
	var hdr Header
	if err := binary.Read(r, binary.LittleEndian, &hdr); err != nil {
		return nil, err
	}
	if hdr.Kind == KindMaterialSet {
		return loadSet(r)
	}
	return hdr.loadBody(r)
}

// loadBody reads the textures and settings that follow the header.
func (hdr *Header) loadBody(r io.ReadSeeker) (*Material, error) {
	textureMap := make(map[stingray.ThinHash]stingray.Hash)
	{
		keys := damaged.Make[stingray.ThinHash](r, hdr.NumTextures)
		for i := range keys {
			if err := binary.Read(r, binary.LittleEndian, &keys[i]); err != nil {
				return nil, err
			}
		}
		vals := damaged.Make[stingray.Hash](r, hdr.NumTextures)
		for i := range vals {
			if err := binary.Read(r, binary.LittleEndian, &vals[i]); err != nil {
				return nil, err
			}
		}
		for i := range keys {
			textureMap[keys[i]] = vals[i]
		}
	}
	settingsMap := make(map[stingray.ThinHash][]float32)
	{
		definitions := damaged.Make[SettingDefinition](r, hdr.NumSettings)
		if err := binary.Read(r, binary.LittleEndian, &definitions); err != nil {
			return nil, err
		}
		base, _ := r.Seek(0, io.SeekCurrent)
		for _, definition := range definitions {
			r.Seek(base+int64(definition.Offset), io.SeekStart)
			var data []float32
			switch definition.Type {
			case SettingTypeScalar:
				data = make([]float32, 1)
			case SettingTypeVector2:
				data = make([]float32, 2)
			case SettingTypeVector3:
				data = make([]float32, 3)
			case SettingTypeVector4:
				data = make([]float32, 4)
			case SettingTypeOther:
				n := definition.Count * definition.Stride / 4
				if !damaged.Fits(r, uint64(n), 4) {
					continue
				}
				data = make([]float32, n)
			}
			// a setting that cannot be read is left out, the material still loads: who asks for one
			// expects its numbers (FORK.md 283)
			if err := binary.Read(r, binary.LittleEndian, &data); err != nil {
				continue
			}
			settingsMap[definition.Usage] = data
		}
	}
	return &Material{
		Version:       hdr.Version,
		BaseMaterial:  hdr.BaseMaterial,
		LibraryShader: hdr.LibraryShader,
		Textures:      textureMap,
		Settings:      settingsMap,
	}, nil
}
