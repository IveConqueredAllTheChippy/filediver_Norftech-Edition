// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package main

import (
	_ "embed"
	"fmt"
	"sort"
	"unsafe"
)

// The kernel, built in the cloud from kernel.cu: a ready binary for RTX 40xx (sm_89) and
// PTX (ISA 6.4) that the NVIDIA driver compiles for any card from RTX 20xx on.
//
//go:embed kernel_sm89.cubin
var kernelCubin []byte

//go:embed kernel_sm75.ptx
var kernelPTX []byte

const (
	poolCap     = 1 << 24 // pool offsets are 24 bits
	scratchPool = 1 << 20 // per-job literals live in the last 1 MiB
	entCap      = 1 << 22
	scratchEnts = 1 << 16
	bitmapBits  = 28
	outCap      = 1 << 16
	blockSize   = 256
	perThread   = 64
	launchMax   = 1 << 30 // candidates per kernel launch
)

// cudaAPI is the small part of the NVIDIA driver API the GPU backend needs.
// On Windows it is nvcuda.dll, which every NVIDIA driver installs.
type cudaAPI interface {
	alloc(n uint64) (uint64, error)
	free(p uint64)
	htod(dst uint64, src unsafe.Pointer, n uint64) error
	dtoh(dst unsafe.Pointer, src uint64, n uint64) error
	memset32(dst uint64, v uint32, n uint64) error
	launch(grid, block uint32, params []unsafe.Pointer) error
	sync() error
	close()
	device() string
}

type gpuBackend struct {
	api                          cudaAPI
	dPool, dEnts, dParts         uint64
	dBitmap, dSorted, dOut, dCnt uint64
	nSorted                      uint32
	poolUsed, entsUsed           uint32
	hits                         []uint64
}

func newGPUBackend(targets []uint64) (*gpuBackend, error) {
	api, err := openCUDA()
	if err != nil {
		return nil, err
	}
	return newGPUBackendWith(api, targets)
}

func newGPUBackendWith(api cudaAPI, targets []uint64) (*gpuBackend, error) {
	var err error
	g := &gpuBackend{api: api}
	fail := func(err error) (*gpuBackend, error) { g.close(); return nil, err }
	allocs := []struct {
		p *uint64
		n uint64
	}{{&g.dPool, poolCap}, {&g.dEnts, entCap * 4}, {&g.dParts, 8 * 8}, {&g.dBitmap, 1 << (bitmapBits - 3)},
		{&g.dSorted, uint64(max(1, len(targets))) * 8}, {&g.dOut, outCap * 8}, {&g.dCnt, 4}}
	for _, a := range allocs {
		if *a.p, err = api.alloc(a.n); err != nil {
			return fail(err)
		}
	}
	// target filter: a 2^28-bit bitmap on the low bits, then a binary search in the sorted list
	bm := make([]uint32, 1<<(bitmapBits-5))
	ts := append([]uint64{}, targets...)
	sort.Slice(ts, func(i, j int) bool { return ts[i] < ts[j] })
	mask := uint64(1)<<bitmapBits - 1
	for _, h := range ts {
		b := h & mask
		bm[b>>5] |= 1 << (b & 31)
	}
	if err = api.htod(g.dBitmap, unsafe.Pointer(&bm[0]), uint64(len(bm))*4); err != nil {
		return fail(err)
	}
	if len(ts) > 0 {
		if err = api.htod(g.dSorted, unsafe.Pointer(&ts[0]), uint64(len(ts))*8); err != nil {
			return fail(err)
		}
	}
	g.nSorted = uint32(len(ts))
	return g, nil
}

func (g *gpuBackend) name() string { return "GPU " + g.api.device() }

func (g *gpuBackend) close() {
	for _, p := range []uint64{g.dPool, g.dEnts, g.dParts, g.dBitmap, g.dSorted, g.dOut, g.dCnt} {
		if p != 0 {
			g.api.free(p)
		}
	}
	g.api.close()
}

// upload writes a list's bytes and entries at the given pool / entry offsets.
func (g *gpuBackend) upload(l *list, poolOff, entOff uint32) (uint32, uint32, error) {
	var pool []byte
	ents := make([]uint32, len(l.items))
	for i, it := range l.items {
		if len(it) > 255 {
			return 0, 0, fmt.Errorf("list %s: item longer than 255 bytes", l.name)
		}
		ents[i] = (poolOff+uint32(len(pool)))<<8 | uint32(len(it))
		pool = append(pool, it...)
		for len(pool)%8 != 0 {
			pool = append(pool, 0) // the kernel reads 8 bytes at a time
		}
	}
	if len(pool) > 0 {
		if err := g.api.htod(g.dPool+uint64(poolOff), unsafe.Pointer(&pool[0]), uint64(len(pool))); err != nil {
			return 0, 0, err
		}
	}
	if err := g.api.htod(g.dEnts+uint64(entOff)*4, unsafe.Pointer(&ents[0]), uint64(len(ents))*4); err != nil {
		return 0, 0, err
	}
	return uint32(len(pool)), uint32(len(ents)), nil
}

func (g *gpuBackend) prepare(j *job) error {
	if len(j.parts) > 8 {
		return fmt.Errorf("job has %d parts, at most 8", len(j.parts))
	}
	var sPool, sEnts uint32 = poolCap - scratchPool, entCap - scratchEnts
	parts := make([]uint32, 2*len(j.parts))
	for i, l := range j.parts {
		if len(l.items) == 0 {
			return fmt.Errorf("empty list %s", l.name)
		}
		if l.static {
			if !l.devDone {
				size := 0
				for _, it := range l.items {
					size += (len(it) + 7) &^ 7
				}
				if g.poolUsed+uint32(size) > poolCap-scratchPool || g.entsUsed+uint32(len(l.items)) > entCap-scratchEnts {
					return fmt.Errorf("word lists too large for GPU tables (list %s)", l.name)
				}
				np, ne, err := g.upload(l, g.poolUsed, g.entsUsed)
				if err != nil {
					return err
				}
				l.devOff, l.devDone = g.entsUsed, true
				g.poolUsed += np
				g.entsUsed += ne
			}
			parts[2*i] = l.devOff
		} else {
			if sEnts+uint32(len(l.items)) > entCap || sPool+4096 > poolCap {
				return fmt.Errorf("job literals too large")
			}
			np, ne, err := g.upload(l, sPool, sEnts)
			if err != nil {
				return err
			}
			parts[2*i] = sEnts
			sPool += np
			sEnts += ne
		}
		parts[2*i+1] = uint32(len(l.items))
	}
	return g.api.htod(g.dParts, unsafe.Pointer(&parts[0]), uint64(len(parts))*4)
}

func (g *gpuBackend) run(j *job, first, count uint64) ([]uint64, error) {
	total := j.total()
	if first >= total {
		return nil, nil
	}
	count = min(count, total-first)
	if err := g.prepare(j); err != nil {
		return nil, err
	}
	var hits []uint64
	np := int32(len(j.parts))
	bmask := uint64(1)<<bitmapBits - 1
	pt := uint32(perThread)
	oc := uint32(outCap)
	end := first + count
	for start := first; start < end; {
		n := min(end-start, launchMax)
		grid := uint32((n + blockSize*perThread - 1) / (blockSize * perThread))
		lim := start + n
		if err := g.api.memset32(g.dCnt, 0, 1); err != nil {
			return nil, err
		}
		params := []unsafe.Pointer{
			unsafe.Pointer(&g.dPool), unsafe.Pointer(&g.dEnts), unsafe.Pointer(&g.dParts), unsafe.Pointer(&np),
			unsafe.Pointer(&start), unsafe.Pointer(&pt), unsafe.Pointer(&lim),
			unsafe.Pointer(&g.dBitmap), unsafe.Pointer(&bmask), unsafe.Pointer(&g.dSorted), unsafe.Pointer(&g.nSorted),
			unsafe.Pointer(&g.dOut), unsafe.Pointer(&g.dCnt), unsafe.Pointer(&oc),
		}
		if err := g.api.launch(grid, blockSize, params); err != nil {
			return nil, err
		}
		if err := g.api.sync(); err != nil {
			return nil, err
		}
		var c uint32
		if err := g.api.dtoh(unsafe.Pointer(&c), g.dCnt, 4); err != nil {
			return nil, err
		}
		if c > 0 {
			if c > outCap {
				return nil, fmt.Errorf("%d hits in one launch, more than the %d expected at most: something is wrong", c, outCap)
			}
			out := make([]uint64, c)
			if err := g.api.dtoh(unsafe.Pointer(&out[0]), g.dOut, uint64(c)*8); err != nil {
				return nil, err
			}
			hits = append(hits, out...)
		}
		start += n
	}
	return hits, nil
}
