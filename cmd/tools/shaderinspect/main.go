// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

// Command shaderinspect reads loose shader files (the gpu part of base shader materials, *.gpu,
// and of shader libraries, *.lib) and prints what is in them (FORK.md 160-162).
//
//	shaderinspect FILE...              contexts, variants, inputs, values and passes
//	shaderinspect -glsl gbuffer FILE   the pixel shader of the first pass on that layer, as text
//	shaderinspect -glsl gbuffer -vertex FILE   its vertex shader
//	shaderinspect -looks FILE...       one line per file: blend, sides, depth, layer
//	shaderinspect -unnamed FILE...     names the files use that no list knows, most used first
//	shaderinspect -unnamed -try LIST FILE...   which names of a plain list are among those
package main

import (
	"cmp"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/xypwn/filediver/hashes"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/unit/material"
)

func load(path string) (*material.ShaderSet, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if strings.HasSuffix(path, ".lib") {
		lib, err := material.ParseShaderLibrary(data)
		if err != nil {
			return nil, err
		}
		return &lib.ShaderSet, nil
	}
	m, err := material.ParseGPU(data)
	if err != nil {
		return nil, err
	}
	return &m.ShaderSet, nil
}

func main() {
	glsl := flag.String("glsl", "", "print the pixel shader of the first pass on this layer")
	vertex := flag.Bool("vertex", false, "with -glsl: the vertex shader instead")
	skip := flag.Int("skip", 0, "with -glsl: leave out this many shaders of that layer first")
	looks := flag.Bool("looks", false, "one line per file: how it is drawn")
	unnamed := flag.Bool("unnamed", false, "list the hashed names no list knows")
	try := flag.String("try", "", "with -unnamed: a list of names to try")
	flag.Parse()

	names, files64 := hashes.ThinNameMap(), hashes.NameMap()
	lookup := func(h stingray.ThinHash) string {
		if n, ok := names[h]; ok {
			return n
		}
		return h.String()
	}
	type use struct {
		what  string
		files int
	}
	unknown := map[stingray.ThinHash]*use{}
	failed := false
	for _, path := range flag.Args() {
		set, err := load(path)
		if err != nil {
			fmt.Fprintf(os.Stderr, "%s: %v\n", path, err)
			failed = true
			continue
		}
		switch {
		case *looks:
			id := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
			name := id
			if h, err := stingray.ParseHash(id); err == nil && files64[h] != "" {
				name = files64[h]
			}
			l, ok := set.Look()
			if !ok {
				fmt.Printf("%s\tno drawing pass\t%s\n", id, name)
				continue
			}
			fmt.Printf("%s\t%v\ttwosided=%v\tdepth=%v\temissive=%v\tclip=%v\t%s\t%s\n", id, l.Blend, l.TwoSided, l.DepthWrite, l.Emissive, l.Cutout, lookup(l.Layer), name)
		case *glsl != "":
			stage := material.StagePixel
			if *vertex {
				stage = material.StageVertex
			}
			set.AllShaders(func(v, p int, sh *material.Shader) bool {
				if sh.Stage != stage || lookup(set.Variants[v].Passes[p].Layer) != *glsl {
					return true
				}
				if *skip > 0 {
					*skip--
					return true
				}
				text, err := sh.GLSL(lookup)
				if err != nil {
					fmt.Fprintln(os.Stderr, err)
				}
				fmt.Println(text)
				return false
			})
		case *unnamed:
			seen := map[stingray.ThinHash]bool{}
			set.Names(func(what string, h stingray.ThinHash) {
				if h.Value == 0 || seen[h] || names[h] != "" {
					return
				}
				seen[h] = true
				if unknown[h] == nil {
					unknown[h] = &use{what: what}
				}
				unknown[h].files++
			})
		default:
			fmt.Print(set.Describe(lookup))
		}
	}
	if *unnamed && *try != "" {
		data, err := os.ReadFile(*try)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		done := map[string]bool{}
		for line := range strings.FieldsSeq(string(data)) {
			if u := unknown[stingray.Sum(line).Thin()]; u != nil && !done[line] {
				done[line] = true
				fmt.Printf("%s\t%s\t%s\t%d\n", stingray.Sum(line).Thin(), line, u.what, u.files)
			}
		}
	} else if *unnamed {
		var l []stingray.ThinHash
		for h := range unknown {
			l = append(l, h)
		}
		slices.SortFunc(l, func(a, b stingray.ThinHash) int {
			return cmp.Or(cmp.Compare(unknown[b].files, unknown[a].files), a.Cmp(b))
		})
		for _, h := range l {
			fmt.Printf("%s\t%s\t%d\n", h, unknown[h].what, unknown[h].files)
		}
	}
	if failed {
		os.Exit(1)
	}
}
