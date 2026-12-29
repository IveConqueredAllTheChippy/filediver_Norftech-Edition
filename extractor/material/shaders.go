// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package material

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/xypwn/filediver/extractor"
	"github.com/xypwn/filediver/stingray/unit/material"
)

// writeShaders exports every shader of a material or shader library once, as DXBC code or as
// readable text (glsl), into shaders/<variant>-<layer>.<id>.<format>.<stage>, plus shaders.txt
// with the file's whole structure (FORK.md 160). The same code is used by many passes, so the
// file name is that of its first use; shaders.txt lists the others.
func writeShaders(ctx *extractor.Context, set *material.ShaderSet, format string) error {
	write := func(name string, data []byte) error {
		out, err := ctx.CreateFile(filepath.Join(".dir", "shaders", name))
		if err != nil {
			return err
		}
		if _, err := out.Write(data); err != nil {
			out.Close()
			return err
		}
		return out.Close()
	}
	written := map[[2]uint32]bool{}
	var firstErr error
	set.AllShaders(func(v, p int, sh *material.Shader) bool {
		key := [2]uint32{sh.ID, uint32(len(sh.Code))}
		if sh.ID != 0 && written[key] {
			return true
		}
		written[key] = true
		layer := "main"
		if l := set.Variants[v].Passes[p].Layer; l.Value != 0 {
			layer = strings.NewReplacer("/", "_", ":", "_").Replace(ctx.LookupThinHash(l))
		}
		name := fmt.Sprintf("%02d-%s-%d.%08x.%s.%s", v, layer, p, sh.ID, format, sh.Stage.Suffix())
		data := sh.Code
		if format == "glsl" {
			text, err := sh.GLSL(ctx.LookupThinHash)
			if err != nil {
				ctx.Warnf("shader %s: %v (skipped)", name, err)
				return true
			}
			data = []byte(text)
		}
		if err := write(name, data); err != nil {
			firstErr = err
			return false
		}
		return true
	})
	if firstErr != nil {
		return firstErr
	}
	return write("shaders.txt", []byte(set.Describe(ctx.LookupThinHash)))
}
