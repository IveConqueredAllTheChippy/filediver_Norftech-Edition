// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

// hd2icons: export UI icons from the game files as PNG.
//
//	hd2icons <game folder> <list file> <output folder>
//
// List file: one line per icon, "<output name> <resource hash, hex>". The resource may be a texture
// or a material (then every texture the material references is written: <name>.png for the first,
// <name>__<slot>.png for the rest). Material settings are written to <name>.json.
package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/xypwn/filediver/dds"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/unit/material"
	"github.com/xypwn/filediver/stingray/unit/texture"
)

func read(d *stingray.DataDir, id stingray.FileID, typ stingray.DataType) []byte {
	b, err := d.Read(id, typ)
	if err != nil {
		return nil
	}
	return b
}

func writeTexture(d *stingray.DataDir, name stingray.Hash, path string) (string, error) {
	id := stingray.FileID{Name: name, Type: stingray.Sum("texture")}
	main := read(d, id, stingray.DataMain)
	if main == nil {
		return "", fmt.Errorf("texture %v not found", name)
	}
	r := io.MultiReader(bytes.NewReader(main), bytes.NewReader(read(d, id, stingray.DataStream)), bytes.NewReader(read(d, id, stingray.DataGPU)))
	if _, err := texture.DecodeInfo(r); err != nil {
		return "", err
	}
	img, err := dds.Decode(r, false)
	if err != nil {
		return "", err
	}
	if len(img.Images) == 0 || img.Images[0].Image == nil {
		return "", fmt.Errorf("texture %v has no image", name)
	}
	f, err := os.Create(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	b := img.Images[0].Image.Bounds()
	return fmt.Sprintf("%dx%d", b.Dx(), b.Dy()), png.Encode(f, img.Images[0].Image)
}

func main() {
	if len(os.Args) == 4 && os.Args[2] == "-list" {
		// hd2icons <game folder> -list <out.tsv>: every texture with its size (header only)
		d, err := stingray.OpenDataDir(context.Background(), filepath.Join(os.Args[1], "data"), func(int, int) {})
		if err != nil {
			fmt.Println("opening game data:", err)
			os.Exit(1)
		}
		f, _ := os.Create(os.Args[3])
		defer f.Close()
		w := bufio.NewWriter(f)
		defer w.Flush()
		tt := stingray.Sum("texture")
		n := 0
		for id, infos := range d.Files {
			if id.Type != tt || len(infos) == 0 {
				continue
			}
			b, err := d.ReadAtMost(id, stingray.DataMain, 512)
			if err != nil {
				continue
			}
			r := bytes.NewReader(b)
			if _, err := texture.DecodeInfo(r); err != nil {
				continue
			}
			info, err := dds.DecodeInfo(r)
			if err != nil {
				continue
			}
			fmt.Fprintf(w, "%016x\t%d\t%d\t%d\t%v\n", id.Name.Value, info.Header.Width, info.Header.Height, len(infos), infos[0].ArchiveID)
			n++
		}
		fmt.Println(n, "textures listed")
		return
	}
	if len(os.Args) != 4 {
		fmt.Println("usage: hd2icons <game folder> <list file> <output folder>")
		os.Exit(2)
	}
	d, err := stingray.OpenDataDir(context.Background(), filepath.Join(os.Args[1], "data"), func(int, int) {})
	if err != nil {
		fmt.Println("opening game data:", err)
		os.Exit(1)
	}
	lf, err := os.Open(os.Args[2])
	if err != nil {
		fmt.Println(err)
		os.Exit(1)
	}
	out := os.Args[3]
	os.MkdirAll(out, 0o755)
	ok, bad := 0, 0
	sc := bufio.NewScanner(lf)
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) < 2 {
			continue
		}
		v, err := strconv.ParseUint(strings.TrimPrefix(f[1], "0x"), 16, 64)
		if err != nil || v == 0 {
			continue
		}
		h := stingray.Hash{Value: v}
		if size, err := writeTexture(d, h, filepath.Join(out, f[0]+".png")); err == nil {
			fmt.Printf("%v texture %v\n", f[0], size)
			ok++
			continue
		}
		mb := read(d, stingray.FileID{Name: h, Type: stingray.Sum("material")}, stingray.DataMain)
		if mb == nil {
			fmt.Printf("%v NOT FOUND %v\n", f[0], h)
			bad++
			continue
		}
		mat, err := material.LoadMain(bytes.NewReader(mb))
		if err != nil {
			fmt.Printf("%v material error: %v\n", f[0], err)
			bad++
			continue
		}
		slots := make([]stingray.ThinHash, 0)
		for s := range mat.Textures {
			slots = append(slots, s)
		}
		sort.Slice(slots, func(a, b int) bool { return slots[a].Value < slots[b].Value })
		info := map[string]any{"base_material": mat.BaseMaterial.String(), "textures": map[string]string{}, "settings": map[string][]float32{}}
		for s, v := range mat.Settings {
			info["settings"].(map[string][]float32)[s.String()] = v
		}
		line := f[0] + " material base=" + mat.BaseMaterial.String()
		for i, s := range slots {
			p := filepath.Join(out, f[0]+".png")
			if i > 0 {
				p = filepath.Join(out, f[0]+"__"+s.String()+".png")
			}
			size, err := writeTexture(d, mat.Textures[s], p)
			info["textures"].(map[string]string)[s.String()] = mat.Textures[s].String()
			line += fmt.Sprintf(" [%v=%v %v %v]", s, mat.Textures[s], size, err)
		}
		jb, _ := json.Marshal(info)
		os.WriteFile(filepath.Join(out, f[0]+".json"), jb, 0o644)
		fmt.Println(line)
		ok++
	}
	fmt.Printf("done: %d written, %d missing\n", ok, bad)
}
