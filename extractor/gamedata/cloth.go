// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package gamedata

import (
	"bufio"
	"encoding/binary"
	"fmt"
	"io"

	"github.com/xypwn/filediver/extractor"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/havok"
)

// ClothMesh is one simulated cloth: the mesh the game's physics moves.
type ClothMesh struct {
	Name      string
	Positions [][3]float32 // metres, Z up
	Triangles [][3]uint32
	Fixed     map[uint32]bool // points that hang on the body and do not move by themselves
}

// Cloths reads the simulated cloths of a cloth file.
func Cloths(main []byte) ([]ClothMesh, error) {
	var out []ClothMesh
	for _, off := range havok.Find(main) {
		f, err := havok.Open(main, off)
		if err != nil {
			return nil, err
		}
		for _, it := range f.Items {
			if it.Type == 0 || f.TypeName(it.Type) != "hclClothData" {
				continue
			}
			for i := range it.Count {
				list, err := clothData(havok.Ref{F: f, Type: it.Type, Offset: it.Offset + i*f.SizeOf(it.Type)})
				if err != nil {
					return nil, err
				}
				out = append(out, list...)
			}
		}
	}
	return out, nil
}

func text(r havok.Ref, field string) string {
	if n, err := r.Field(field); err == nil {
		return n.Text()
	}
	return ""
}

func clothData(r havok.Ref) ([]ClothMesh, error) {
	sims, err := r.ArrayField("simClothDatas")
	if err != nil {
		return nil, err
	}
	var out []ClothMesh
	for i := range sims.Count {
		sim, _, ok, err := sims.At(i).Deref()
		if err != nil {
			return nil, err
		} else if !ok {
			continue
		}
		m := ClothMesh{Name: text(r, "name"), Fixed: map[uint32]bool{}}
		if n := text(sim, "name"); n != "" && n != m.Name {
			m.Name += "/" + n
		}
		poses, err := sim.ArrayField("simClothPoses")
		if err != nil {
			return nil, err
		}
		if poses.Count == 0 {
			continue
		}
		pose, _, ok, err := poses.At(0).Deref()
		if err != nil {
			return nil, err
		} else if !ok {
			continue
		}
		positions, err := pose.ArrayField("positions")
		if err != nil {
			return nil, err
		}
		for k := range positions.Count {
			p, err := positions.At(k).Floats(3)
			if err != nil {
				return nil, err
			}
			m.Positions = append(m.Positions, [3]float32(p))
		}
		index := func(field string) ([]uint32, error) {
			a, err := sim.ArrayField(field)
			if err != nil {
				return nil, err
			}
			res := make([]uint32, a.Count)
			for k := range res {
				switch b := a.Bytes()[k*a.Stride:]; a.Stride {
				case 2:
					res[k] = uint32(binary.LittleEndian.Uint16(b))
				case 4:
					res[k] = binary.LittleEndian.Uint32(b)
				default:
					return nil, fmt.Errorf("%v: numbers of %d bytes", field, a.Stride)
				}
				if int(res[k]) >= len(m.Positions) {
					return nil, fmt.Errorf("%v: point %d of %d", field, res[k], len(m.Positions))
				}
			}
			return res, nil
		}
		corners, err := index("triangleIndices")
		if err != nil {
			return nil, err
		}
		for k := 0; k+3 <= len(corners); k += 3 {
			m.Triangles = append(m.Triangles, [3]uint32(corners[k:]))
		}
		fixed, err := index("fixedParticles")
		if err != nil {
			return nil, err
		}
		for _, p := range fixed {
			m.Fixed[p] = true
		}
		out = append(out, m)
	}
	return out, nil
}

// WriteClothOBJ writes the cloths as one .obj, an object each. OBJ readers take Y as up, so
// the axes are turned. Points that hang on the body are red, the rest white (vertex colours
// are an extension most programs read, Blender among them).
func WriteClothOBJ(w io.Writer, cloths []ClothMesh) error {
	b := bufio.NewWriter(w)
	fmt.Fprintln(b, "# simulated cloth of a Helldivers 2 cloth file, written by Filediver")
	fmt.Fprintln(b, "# red points are held by the body, white ones swing")
	first := 1
	for _, m := range cloths {
		fmt.Fprintf(b, "o %s\n", m.Name)
		for i, p := range m.Positions {
			colour := "1 1 1"
			if m.Fixed[uint32(i)] {
				colour = "1 0 0"
			}
			fmt.Fprintf(b, "v %.6f %.6f %.6f %s\n", p[0], p[2], -p[1], colour)
		}
		for _, t := range m.Triangles {
			fmt.Fprintf(b, "f %d %d %d\n", int(t[0])+first, int(t[1])+first, int(t[2])+first)
		}
		first += len(m.Positions)
	}
	return b.Flush()
}

// ClothOBJ exports the simulated cloths of a cloth file as .cloth.obj.
func ClothOBJ(ctx *extractor.Context) error {
	main, err := ctx.Read(ctx.FileID(), stingray.DataMain)
	if err != nil {
		return err
	}
	cloths, err := Cloths(main)
	if err != nil || len(cloths) == 0 {
		ctx.Warnf("no cloth model written (%d cloths, %v)", len(cloths), err)
		return nil
	}
	out, err := ctx.CreateFile(".cloth.obj")
	if err != nil {
		return err
	}
	if err := WriteClothOBJ(out, cloths); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}
