// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package material

import (
	"bytes"
	"encoding/binary"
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

// TestMaterialFiles reads every *.main (material) and *.group (shader_library_group) file of the
// same folder. Each material takes its shaders from exactly one place.
func TestMaterialFiles(t *testing.T) {
	dir := os.Getenv("FILEDIVER_SHADER_FILES")
	if dir == "" {
		t.Skip("FILEDIVER_SHADER_FILES not set")
	}
	files, _ := filepath.Glob(filepath.Join(dir, "*.main"))
	sets := 0
	versions := map[uint32]int{}
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		m, err := LoadMain(bytes.NewReader(data))
		if err != nil {
			t.Errorf("%s: %v", filepath.Base(f), err)
			continue
		}
		versions[m.Version]++
		if len(m.Set) > 0 {
			sets++
			continue
		}
		var hdr Header
		if err := binary.Read(bytes.NewReader(data), binary.LittleEndian, &hdr); err != nil {
			t.Fatal(err)
		}
		n := 0
		for _, has := range []bool{m.BaseMaterial.Value != 0, m.LibraryShader.Value != 0, hdr.SectionGPUSize != 0} {
			if has {
				n++
			}
		}
		if n != 1 {
			t.Errorf("%s: %d sources of shaders (parent %v, library %v, own %d bytes)", filepath.Base(f), n, m.BaseMaterial, m.LibraryShader, hdr.SectionGPUSize)
		}
	}
	groups, _ := filepath.Glob(filepath.Join(dir, "*.group"))
	for _, f := range groups {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := ParseShaderLibraryGroup(data); err != nil {
			t.Errorf("%s: %v", filepath.Base(f), err)
		}
	}
	t.Logf("%d materials (%d sets, versions %v), %d groups", len(files), sets, versions, len(groups))
}
