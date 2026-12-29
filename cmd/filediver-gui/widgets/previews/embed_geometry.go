// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package previews

import (
	"bytes"
	"errors"
	"fmt"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/xypwn/filediver/cmd/filediver-gui/widgets/previews/common"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/unit"
)

// Shape is a unit's meshes as one list of triangles in the unit's own axes (z up, metres).
type Shape struct {
	Positions, Normals []mgl32.Vec3
	Indices            []uint32
}

// ReadShapes reads units that keep their meshes in geometry groups, for scenes that draw
// them with a look of their own (the galaxy map's holograms). A unit that can't be read is
// nil in the result and named in the error.
func ReadShapes(getResource common.GetResourceFunc, names []stingray.Hash) ([]*Shape, error) {
	out := make([]*Shape, len(names))
	var errs []error
	gpus := map[stingray.Hash][]byte{}
	for i, name := range names {
		s, err := readShape(getResource, name, gpus)
		if err != nil {
			errs = append(errs, fmt.Errorf("%v: %w", name, err))
			continue
		}
		out[i] = s
	}
	return out, errors.Join(errs...)
}

func readShape(getResource common.GetResourceFunc, name stingray.Hash, gpus map[stingray.Hash][]byte) (*Shape, error) {
	id := stingray.NewFileID(name, UNIT)
	main, ok, err := getResource(id, stingray.DataMain)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, errors.New("not in the game files")
	}
	info, err := unit.LoadInfo(bytes.NewReader(main))
	if err != nil {
		return nil, err
	}
	if info.GeometryGroup.Value == 0 {
		return nil, errors.New("no geometry group")
	}
	infos, layouts, _, err := geometryGroupMeshInfos(getResource, info, id, false)
	if err != nil {
		return nil, err
	}
	gpu := gpus[info.GeometryGroup] // some are hundreds of megabytes: read once
	if gpu == nil {
		gpu, ok, err = getResource(stingray.NewFileID(info.GeometryGroup, stingray.Sum("geometry_group")), stingray.DataGPU)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, errors.New("no geometry")
		}
		gpus[info.GeometryGroup] = gpu
	}
	ids := make([]uint32, len(infos))
	for i := range ids {
		ids[i] = uint32(i)
	}
	meshes, err := unit.LoadMeshes(bytes.NewReader(gpu), info, infos, layouts, nil, ids)
	if err != nil {
		return nil, err
	}
	s := &Shape{}
	for _, i := range ids {
		m, ok := meshes[i]
		if !ok {
			continue
		}
		place := mgl32.Ident4()
		if at := int(infos[i].Header.TransformIdx); at < len(info.Bones) {
			place = info.Bones[at].Matrix
		}
		first := uint32(len(s.Positions))
		for k, p := range m.Positions {
			s.Positions = append(s.Positions, place.Mul4x1(mgl32.Vec3(p).Vec4(1)).Vec3())
			n := mgl32.Vec3{0, 0, 1}
			if k < len(m.Normals) {
				if v := place.Mul4x1(mgl32.Vec3(m.Normals[k]).Vec4(0)).Vec3(); v.Len() > 0 {
					n = v.Normalize()
				}
			}
			s.Normals = append(s.Normals, n)
		}
		for _, part := range m.Indices {
			for _, k := range part {
				if int(k) >= len(m.Positions) {
					return nil, errors.New("damaged geometry")
				}
				s.Indices = append(s.Indices, first+k)
			}
		}
	}
	if len(s.Indices) == 0 {
		return nil, errors.New("no triangles")
	}
	return s, nil
}
