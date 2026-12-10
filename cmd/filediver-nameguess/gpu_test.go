// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package main

import (
	"encoding/binary"
	"math/rand"
	"sort"
	"testing"
	"unsafe"
)

// fakeCUDA stands in for the driver: device memory is Go byte slices, and a launch runs a
// plain Go copy of the kernel over the device tables. It tests the GPU backend's table layout
// and kernel arguments without a GPU.
type fakeCUDA struct {
	mem  map[uint64][]byte
	next uint64
}

func (f *fakeCUDA) at(p uint64) []byte {
	for base, b := range f.mem {
		if p >= base && p < base+uint64(len(b)) {
			return b[p-base:]
		}
	}
	panic("bad device pointer")
}
func (f *fakeCUDA) alloc(n uint64) (uint64, error) {
	f.next += 1 << 32
	f.mem[f.next] = make([]byte, n)
	return f.next, nil
}
func (f *fakeCUDA) free(p uint64) { delete(f.mem, p) }
func (f *fakeCUDA) htod(dst uint64, src unsafe.Pointer, n uint64) error {
	copy(f.at(dst)[:n], unsafe.Slice((*byte)(src), n))
	return nil
}
func (f *fakeCUDA) dtoh(dst unsafe.Pointer, src uint64, n uint64) error {
	copy(unsafe.Slice((*byte)(dst), n), f.at(src)[:n])
	return nil
}
func (f *fakeCUDA) memset32(dst uint64, v uint32, n uint64) error {
	b := f.at(dst)
	for i := uint64(0); i < n; i++ {
		binary.LittleEndian.PutUint32(b[4*i:], v)
	}
	return nil
}
func (f *fakeCUDA) sync() error    { return nil }
func (f *fakeCUDA) close()         {}
func (f *fakeCUDA) device() string { return "fake" }
func (f *fakeCUDA) launch(grid, block uint32, p []unsafe.Pointer) error {
	u64 := func(i int) uint64 { return *(*uint64)(p[i]) }
	u32 := func(i int) uint32 { return *(*uint32)(p[i]) }
	pool, ents, parts := f.at(u64(0)), f.at(u64(1)), f.at(u64(2))
	np := int(*(*int32)(p[3]))
	start, per, total := u64(4), u32(5), u64(6)
	bitmap, bmask, sorted, nsorted := f.at(u64(7)), u64(8), f.at(u64(9)), u32(10)
	out, cnt, cap := f.at(u64(11)), f.at(u64(12)), u32(13)
	mode := int(*(*int32)(p[14]))
	le := binary.LittleEndian
	nthreads := uint64(grid) * uint64(block)
	if start+nthreads*uint64(per) < total {
		panic("launch does not cover its range")
	}
	for i := start; i < total; i++ {
		r := i
		d := make([]uint32, np)
		for q := np - 1; q >= 0; q-- {
			n := uint64(le.Uint32(parts[8*q+4:]))
			d[q] = uint32(r % n)
			r /= n
		}
		var name []byte
		for q := 0; q < np; q++ {
			e := le.Uint32(ents[4*(le.Uint32(parts[8*q:])+d[q]):])
			name = append(name, pool[e>>8:e>>8+e&255]...)
		}
		h := hashOf(mode, name)
		b := h & bmask
		if le.Uint32(bitmap[4*(b>>5):])&(1<<(b&31)) == 0 {
			continue
		}
		k := sort.Search(int(nsorted), func(x int) bool { return le.Uint64(sorted[8*x:]) >= h })
		if k < int(nsorted) && le.Uint64(sorted[8*k:]) == h {
			c := le.Uint32(cnt)
			if c < cap {
				le.PutUint64(out[8*c:], i)
			}
			le.PutUint32(cnt, c+1)
		}
	}
	return nil
}

func TestGPUBackendLayout(t *testing.T) {
	for _, mode := range []int{modeMurmur, modeThin, modeFNV} {
		testGPUBackendLayout(t, mode)
	}
}

func testGPUBackendLayout(t *testing.T, mode int) {
	rng := rand.New(rand.NewSource(5))
	word := func() []byte {
		b := make([]byte, 1+rng.Intn(12))
		for i := range b {
			b[i] = byte('a' + rng.Intn(26))
		}
		return b
	}
	mk := func(n int, static bool) *list {
		l := &list{name: "t", static: static}
		for i := 0; i < n; i++ {
			l.items = append(l.items, word())
		}
		return l
	}
	shared := mk(200, true)
	end := mk(7, true)
	var jobs []*job
	for i := 0; i < 5; i++ {
		jobs = append(jobs, &job{label: "j", parts: []*list{lit("content/x" + string(word()) + "/"), mk(3, false), shared, lit("_"), shared, end}})
	}
	var ts []uint64
	for _, j := range jobs {
		for i := 0; i < 30; i++ {
			ts = append(ts, hashOf(mode, []byte(j.name(uint64(rng.Int63n(int64(j.total())))))))
		}
	}
	openFake := func() (cudaAPI, error) { return &fakeCUDA{mem: map[uint64][]byte{}}, nil }
	api, _ := openFake()
	g := &gpuBackend{api: api}
	gb, err := newGPUBackendWith(api, ts, mode)
	if err != nil {
		t.Fatal(err)
	}
	g = gb
	cpu := &cpuBackend{t: newTargetSet(ts), threads: 4, mode: mode}
	for _, j := range jobs {
		total := j.total()
		// uneven pieces, like the main loop's resume offsets
		for first := uint64(0); first < total; first += 50001 {
			a, err := g.run(j, first, 50001)
			if err != nil {
				t.Fatal(err)
			}
			b, _ := cpu.run(j, first, 50001)
			sort.Slice(a, func(x, y int) bool { return a[x] < a[y] })
			sort.Slice(b, func(x, y int) bool { return b[x] < b[y] })
			if len(b) == 0 && first == 0 {
				t.Logf("mode %d job %s: no hits in the first piece", mode, j)
			}
			if len(a) != len(b) {
				t.Fatalf("job %s at %d: gpu %d hits, cpu %d", j, first, len(a), len(b))
			}
			for i := range a {
				if a[i] != b[i] {
					t.Fatalf("hit %d differs", i)
				}
			}
		}
	}
	if !shared.devDone || g.entsUsed != 207 {
		t.Fatalf("static lists uploaded wrongly: %v %d", shared.devDone, g.entsUsed)
	}
}
