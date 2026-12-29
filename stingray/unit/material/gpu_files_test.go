// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package material

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestShaderFiles reads every *.gpu (material) and *.lib (shader_library) file of the folder in
// FILEDIVER_SHADER_FILES. Game files are not part of the repo, so it is skipped without one.
func TestShaderFiles(t *testing.T) {
	dir := os.Getenv("FILEDIVER_SHADER_FILES")
	if dir == "" {
		t.Skip("FILEDIVER_SHADER_FILES not set")
	}
	files, _ := filepath.Glob(filepath.Join(dir, "*.gpu"))
	libs, _ := filepath.Glob(filepath.Join(dir, "*.lib"))
	var nShader, nShared, nGLSL int
	fails := map[string]int{}
	for _, f := range append(files, libs...) {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		var set *ShaderSet
		if strings.HasSuffix(f, ".lib") {
			lib, err := ParseShaderLibrary(data)
			if err != nil {
				t.Errorf("%s: %v", filepath.Base(f), err)
				continue
			}
			set = &lib.ShaderSet
		} else {
			m, err := ParseGPU(data)
			if err != nil {
				t.Errorf("%s: %v", filepath.Base(f), err)
				continue
			}
			set = &m.ShaderSet
		}
		done := map[uint32]bool{}
		set.AllShaders(func(vi, _ int, sh *Shader) bool {
			nShader++
			for _, slot := range sh.ConstantBuffers {
				if cb := set.Variants[vi].BoundBuffer(slot); cb == nil || cb.Size != slot.Size {
					t.Errorf("%s: shader %x: constant buffer slot %+v fits no buffer", filepath.Base(f), sh.ID, slot)
				}
			}
			if sh.Shared {
				nShared++
			}
			if !bytes.HasPrefix(sh.Code, []byte("DXBC")) {
				t.Errorf("%s: shader %x is not DXBC", filepath.Base(f), sh.ID)
			}
			if done[sh.ID] {
				return true
			}
			done[sh.ID] = true
			if _, err := sh.GLSL(nil); err != nil {
				fails[sh.Stage.String()+": "+err.Error()]++
			} else {
				nGLSL++
			}
			return true
		})
	}
	t.Logf("%d files, %d shaders (%d shared), %d converted to text", len(files)+len(libs), nShader, nShared, nGLSL)
	for e, n := range fails {
		t.Logf("not converted, %d x %s", n, e)
	}
}
