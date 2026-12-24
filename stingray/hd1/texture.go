// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package hd1

import (
	"bytes"
	"encoding/binary"
	"fmt"

	"github.com/xypwn/filediver/dds"
)

// Size of the streaming table Helldivers 2 stores before the DDS file.
const textureInfoSize = 0xC0

const ddsHeaderSize = 4 + 124

// convertTexture adds an empty streaming table and a DX10 header, which every
// Helldivers 2 texture has. The pixels stay as they are.
func convertTexture(raw []byte) ([]byte, error) {
	hdr, err := dds.DecodeHeader(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	format, err := dxgiFormat(hdr.PixelFormat)
	if err != nil {
		return nil, err
	}
	dx10 := dds.DXT10Header{
		DXGIFormat:        format,
		ResourceDimension: dds.D3D10ResourceDimensionTexture2D,
		ArraySize:         1,
	}
	if hdr.Caps2&dds.Caps2Volume != 0 {
		dx10.ResourceDimension = dds.D3D10ResourceDimensionTexture3D
	}
	if hdr.Caps2&dds.Caps2Cubemap != 0 {
		dx10.MiscFlag = dds.D3D10ResourceMiscFlagTextureCube
	}
	hdr.PixelFormat = dds.PixelFormat{
		Size:   hdr.PixelFormat.Size,
		Flags:  dds.PixelFormatFlagFourCC,
		FourCC: [4]uint8{'D', 'X', '1', '0'},
	}

	w := &writer{b: make([]byte, textureInfoSize, textureInfoSize+len(raw)+binary.Size(dx10))}
	w.b = append(w.b, "DDS "...)
	w.put(hdr)
	w.put(dx10)
	w.b = append(w.b, raw[ddsHeaderSize:]...)
	return w.b, nil
}

func dxgiFormat(pf dds.PixelFormat) (dds.DXGIFormat, error) {
	if pf.Flags&dds.PixelFormatFlagFourCC != 0 {
		switch pf.FourCC {
		case [4]uint8{'D', 'X', 'T', '1'}:
			return dds.DXGIFormatBC1UNorm, nil
		case [4]uint8{'D', 'X', 'T', '3'}:
			return dds.DXGIFormatBC2UNorm, nil
		case [4]uint8{'D', 'X', 'T', '5'}:
			return dds.DXGIFormatBC3UNorm, nil
		case [4]uint8{'A', 'T', 'I', '2'}:
			// X is in the first block, as in BC5
			return dds.DXGIFormatBC5UNorm, nil
		case [4]uint8{112}: // D3DFMT_G16R16F
			return dds.DXGIFormatR16G16Float, nil
		}
		return 0, fmt.Errorf("unsupported texture format %q", pf.FourCC[:])
	}
	if pf.Flags&dds.PixelFormatFlagRGB != 0 && pf.RGBBitCount == 32 && pf.GBitMask == 0xff00 {
		switch pf.RBitMask {
		case 0xff0000:
			return dds.DXGIFormatB8G8R8A8UNorm, nil
		case 0xff:
			return dds.DXGIFormatR8G8B8A8UNorm, nil
		}
	}
	return 0, fmt.Errorf("unsupported pixel format %+v", pf)
}
