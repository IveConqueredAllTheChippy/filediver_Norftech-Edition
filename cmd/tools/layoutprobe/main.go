// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

// layoutprobe prints the vertex layouts of units and checks the decoded meshes:
// positions far outside the mesh's bounding box or bone indices past the skin
// usually mean a vertex format is read with the wrong size or meaning.
//
//	layoutprobe -data <data dir> [-archive hash,...] [-match text] [unit hash...]
package main

import (
	"bytes"
	"context"
	"flag"
	"fmt"
	"io/fs"
	"math"
	"os"
	"slices"
	"strings"

	"github.com/xypwn/filediver/hashes"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/unit"
	geometrygroup "github.com/xypwn/filediver/stingray/unit/geometry_group"
)

// onlyFS hides every archive of a data folder except the listed ones (and the
// boot archive, which tells the reader the folder's edition).
type onlyFS struct {
	fs.FS
	keep map[string]bool
}

func (o onlyFS) Open(name string) (fs.File, error) {
	base := strings.SplitN(name, ".", 2)[0]
	if name != "." && len(base) == 16 && !o.keep[base] && base != "9ba626afa44a3aa3" {
		return nil, fs.ErrNotExist
	}
	return o.FS.Open(name)
}

func (o onlyFS) ReadDir(name string) ([]fs.DirEntry, error) {
	ents, err := fs.ReadDir(o.FS, name)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(ents, func(e fs.DirEntry) bool {
		base := strings.SplitN(e.Name(), ".", 2)[0]
		return len(base) == 16 && !o.keep[base]
	}), nil
}

func main() {
	data := flag.String("data", "", "game data folder")
	archives := flag.String("archive", "", "comma-separated archive hashes: open only these (faster)")
	match := flag.String("match", "", "only units whose name contains this text")
	all := flag.Bool("all", false, "print every mesh, not only suspicious ones")
	flag.Parse()
	var fsys fs.FS = os.DirFS(*data)
	if *archives != "" {
		keep := map[string]bool{}
		for _, a := range strings.Split(*archives, ",") {
			keep[strings.TrimSpace(a)] = true
		}
		fsys = onlyFS{fsys, keep}
	}
	dd, err := stingray.OpenDataDirFS(context.Background(), fsys, *data, nil)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	names := map[stingray.Hash]string{}
	for _, n := range strings.Split(hashes.Hashes, "\n") {
		if n = strings.TrimSpace(n); n != "" {
			names[stingray.Sum(n)] = n
		}
	}
	want := map[uint64]bool{}
	for _, a := range flag.Args() {
		h, err := stingray.ParseHashLax(a)
		if err == nil {
			want[h.Value] = true
		}
	}
	unitType := stingray.Sum("unit")
	var ids []stingray.FileID
	for id := range dd.Files {
		if id.Type != unitType {
			continue
		}
		if len(want) > 0 && !want[id.Name.Value] {
			continue
		}
		if *match != "" && !strings.Contains(names[id.Name], *match) {
			continue
		}
		ids = append(ids, id)
	}
	slices.SortFunc(ids, func(a, b stingray.FileID) int { return strings.Compare(names[a.Name], names[b.Name]) })
	for _, id := range ids {
		probe(dd, id, names[id.Name], *all)
	}
}

func probe(dd *stingray.DataDir, id stingray.FileID, name string, all bool) {
	label := name
	if label == "" {
		label = id.Name.String()
	}
	mainB, err := dd.Read(id, stingray.DataMain)
	if err != nil {
		fmt.Printf("%s: %v\n", label, err)
		return
	}
	info, err := unit.LoadInfo(bytes.NewReader(mainB))
	if err != nil {
		fmt.Printf("%s: info: %v\n", label, err)
		return
	}
	gpuB, _ := dd.Read(id, stingray.DataGPU)
	meshInfos, layouts := info.MeshInfos, info.MeshLayouts
	if info.GeometryGroup.Value != 0 {
		geoID := stingray.NewFileID(info.GeometryGroup, stingray.Sum("geometry_group"))
		geoMain, err := dd.Read(geoID, stingray.DataMain)
		if err != nil {
			fmt.Printf("%s: geometry group %v: %v\n", label, info.GeometryGroup, err)
			return
		}
		gg, err := geometrygroup.LoadGeometryGroup(bytes.NewReader(geoMain))
		if err != nil {
			fmt.Printf("%s: geometry group %v: %v\n", label, info.GeometryGroup, err)
			return
		}
		gi, ok := gg.MeshInfos[id.Name]
		if !ok {
			fmt.Printf("%s: not in geometry group %v\n", label, info.GeometryGroup)
			return
		}
		boxes := map[stingray.ThinHash]unit.AABB{}
		for _, m := range info.MeshInfos {
			boxes[m.Header.MeshName] = m.Header.AABB
		}
		meshInfos = nil
		for i, h := range gi.MeshHeaders {
			meshInfos = append(meshInfos, unit.MeshInfo{Groups: h.Groups, Materials: h.Materials,
				Header: unit.MeshHeader{MeshName: gi.MeshNames[i], AABB: boxes[gi.MeshNames[i]], LayoutIdx: int32(h.MeshLayoutIndex), SkeletonMapIdx: -1}})
		}
		layouts = gg.MeshLayouts
		gpuB, _ = dd.Read(geoID, stingray.DataGPU)
	}
	var gpuR *bytes.Reader
	if gpuB != nil {
		gpuR = bytes.NewReader(gpuB)
	}
	fmt.Printf("== %s  meshes=%d layouts=%d bones=%d\n", label, len(meshInfos), len(layouts), len(info.Bones))
	for li, l := range layouts {
		var parts []string
		sum := 0
		for _, it := range l.Items[:min(l.NumItems, 16)] {
			parts = append(parts, fmt.Sprintf("%v:%d/%d", it.Type, it.Format, it.Layer))
			sum += it.Format.Size()
		}
		fmt.Printf("   layout %d stride=%d items=%d verts=%d [%s]\n", li, l.VertexStride, sum, l.NumVertices, strings.Join(parts, " "))
	}
	for mi, m := range meshInfos {
		if m.Header.LayoutIdx < 0 || gpuR == nil {
			continue
		}
		meshes, err := unit.LoadMeshes(gpuR, info, meshInfos, layouts, nil, []uint32{uint32(mi)})
		if err != nil {
			fmt.Printf("   mesh %d (%v) layout %d: load error %v\n", mi, m.Header.MeshName, m.Header.LayoutIdx, err)
			continue
		}
		mesh := meshes[uint32(mi)]
		lo := [3]float32{math.MaxFloat32, math.MaxFloat32, math.MaxFloat32}
		hi := [3]float32{-math.MaxFloat32, -math.MaxFloat32, -math.MaxFloat32}
		bad := 0
		for _, p := range mesh.Positions {
			for k := 0; k < 3; k++ {
				if math.IsNaN(float64(p[k])) || math.IsInf(float64(p[k]), 0) {
					bad++
					continue
				}
				lo[k] = min(lo[k], p[k])
				hi[k] = max(hi[k], p[k])
			}
		}
		ext := float32(0)
		for k := 0; k < 3; k++ {
			ext = max(ext, m.Header.Max[k]-m.Header.Min[k])
		}
		out := float32(0)
		for k := 0; k < 3; k++ {
			out = max(out, m.Header.Min[k]-lo[k], hi[k]-m.Header.Max[k])
		}
		maxBone := -1
		for _, layer := range mesh.BoneIndices {
			for _, b := range layer {
				for _, v := range b {
					maxBone = max(maxBone, int(v))
				}
			}
		}
		wsum := 0.0
		for _, w := range mesh.BoneWeights {
			s := float64(w[0] + w[1] + w[2] + w[3])
			wsum = max(wsum, math.Abs(s-1))
		}
		sus := bad > 0 || (ext > 0 && out > ext) || (len(mesh.BoneWeights) > 0 && wsum > 0.05)
		if all || sus {
			flag := ""
			if sus {
				flag = " SUSPICIOUS"
			}
			fmt.Printf("   mesh %d (%v) layout %d verts=%d aabb=%v..%v pos=%v..%v nan=%d maxBoneIdx=%d weightErr=%.3f%s\n",
				mi, m.Header.MeshName, m.Header.LayoutIdx, len(mesh.Positions), m.Header.Min, m.Header.Max, lo, hi, bad, maxBone, wsum, flag)
		}
	}
}
