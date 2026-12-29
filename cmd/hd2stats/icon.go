// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package main

// The .syso file (exe icon and version info) is made from winres/ and icon/:
//go:generate go tool go-winres make --in winres/winres.json --arch amd64

import (
	"embed"
	"fmt"
	"image"
	"image/png"
)

//go:embed icon/*.png
var iconFiles embed.FS

// windowIcons are the program's own icon, largest first (nil if one can't be read).
func windowIcons() []image.Image {
	var out []image.Image
	for _, n := range []int{128, 64, 48, 32, 24, 16} {
		f, err := iconFiles.Open(fmt.Sprintf("icon/icon-%d.png", n))
		if err != nil {
			return nil
		}
		img, err := png.Decode(f)
		f.Close()
		if err != nil {
			return nil
		}
		out = append(out, img)
	}
	return out
}
