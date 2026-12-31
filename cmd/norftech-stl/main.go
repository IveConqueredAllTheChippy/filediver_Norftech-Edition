// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

// Command norftech-stl makes a file for 3D printers out of a .glb or .gltf model (fork, FORK.md 287).
// Dropping models on it is enough. The Blender add-on uses it too.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/qmuntal/gltf"
	"github.com/xypwn/filediver/printstl"
)

func main() {
	var o printstl.Options
	flag.Float64Var(&o.Size, "size", 0, "longest side in millimetres (normally 150)")
	flag.BoolVar(&o.Real, "real", false, "life size: 1 metre in the model becomes 1000 mm")
	flag.Float64Var(&o.Relief, "relief", 1, "strength of the fine relief: 1 as drawn, 2 twice as deep, 0 none")
	flag.Float64Var(&o.Wall, "wall", 0, "thinnest wall in millimetres; thinner ones are made thicker (normally 0.8)")
	flag.IntVar(&o.Points, "points", 0, "about how many points the surface gets; the file has 100 bytes for each (normally 1250000, up to twice that for busy models)")
	flag.BoolVar(&o.Fill, "fill", false, "give open shapes, such as a scanned face, a back and make them solid")
	out := flag.String("o", "", "name of the .stl file (normally the model's own name, never replacing a file)")
	plain := flag.Bool("json", false, "for other programs: answer with one line of JSON and don't wait for a key")
	flag.Usage = func() {
		fmt.Fprintln(flag.CommandLine.Output(), "Drop .glb or .gltf models on this program, or: norftech-stl [options] model.glb ...")
		flag.PrintDefaults()
	}
	flag.Parse()
	if o.Relief == 0 {
		o.Relief = -1 // the package reads 0 as "not set"
	}
	if !*plain {
		o.Status = func(s string) { fmt.Println("  " + s + "...") }
	}
	bad := false
	if flag.NArg() == 0 {
		flag.Usage()
		bad = true
	} else if *out != "" && flag.NArg() > 1 {
		fmt.Fprintln(os.Stderr, "-o works with one model only")
		os.Exit(2)
	}
	for _, name := range flag.Args() {
		if !*plain {
			fmt.Println(filepath.Base(name))
		}
		to, r, err := convert(name, *out, o)
		if *plain {
			a := struct {
				OK    bool   `json:"ok"`
				File  string `json:"file,omitempty"`
				Error string `json:"error,omitempty"`
				printstl.Report
			}{OK: err == nil, File: to, Report: r}
			if err != nil {
				a.Error = err.Error()
			}
			b, _ := json.Marshal(a)
			fmt.Println(string(b))
		} else if err != nil {
			fmt.Println("  It didn't work:", err)
		} else {
			fmt.Printf("  %s\n  %.0f x %.0f x %.0f mm (1:%.3g), %d triangles\n", to, r.Size[0], r.Size[1], r.Size[2], r.Scale, r.Triangles)
			if r.Parts > 1 {
				fmt.Printf("  %d parts that do not touch each other\n", r.Parts)
			}
			for _, n := range r.Notes {
				fmt.Println(" ", n)
			}
		}
		bad = bad || err != nil
	}
	if !*plain && len(os.Args) == 1+flag.NArg() { // started by dropping, not from a command line
		fmt.Print("Press Enter to close.")
		fmt.Scanln()
	}
	if bad {
		os.Exit(1)
	}
}

func convert(name, to string, o printstl.Options) (_ string, r printstl.Report, err error) {
	defer func() { // models come from anywhere
		if x := recover(); x != nil {
			err = fmt.Errorf("the model is damaged (%v)", x)
		}
	}()
	switch strings.ToLower(filepath.Ext(name)) {
	case ".glb", ".gltf":
	default:
		return "", r, errors.New("only .glb and .gltf models can be used")
	}
	doc, err := gltf.Open(name)
	if err != nil {
		return "", r, err
	}
	if to == "" {
		base := strings.TrimSuffix(name, filepath.Ext(name))
		to = base + ".stl"
		for i := 2; ; i++ {
			if _, err := os.Lstat(to); errors.Is(err, os.ErrNotExist) {
				break
			}
			to = fmt.Sprintf("%s %d.stl", base, i)
		}
	}
	if a, err := os.Stat(name); err == nil {
		if b, err := os.Stat(to); err == nil && os.SameFile(a, b) {
			return "", r, errors.New("the .stl can't have the name of the model itself")
		}
	}
	r, err = printstl.SaveFile(to, doc, o)
	return to, r, err
}
