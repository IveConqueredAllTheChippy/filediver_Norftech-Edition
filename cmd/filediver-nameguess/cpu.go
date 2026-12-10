// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package main

import (
	"sync"
	"sync/atomic"
)

// cpuBackend does the same work as the GPU kernel on the CPU. Used for -cpu, the self test,
// and as the reference the GPU results are compared against.
type cpuBackend struct {
	t       *targetSet
	threads int
	mode    int // modeMurmur, modeThin or modeFNV
}

func (c *cpuBackend) name() string { return "CPU" }
func (c *cpuBackend) close()       {}

func (c *cpuBackend) run(j *job, first, count uint64) ([]uint64, error) {
	total := j.total()
	if first >= total {
		return nil, nil
	}
	count = min(count, total-first)
	const step = 1 << 16
	var next atomic.Uint64
	var mu sync.Mutex
	var hits []uint64
	var wg sync.WaitGroup
	for t := 0; t < c.threads; t++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			np := len(j.parts)
			d := make([]int, np)
			buf := make([]byte, 0, 1024)
			for {
				lo := next.Add(step) - step
				if lo >= count {
					return
				}
				hi := min(lo+step, count)
				r := first + lo
				for p := np - 1; p >= 0; p-- {
					n := uint64(len(j.parts[p].items))
					d[p] = int(r % n)
					r /= n
				}
				for i := lo; i < hi; i++ {
					buf = buf[:0]
					for p := 0; p < np; p++ {
						buf = append(buf, j.parts[p].items[d[p]]...)
					}
					if c.t.has(hashOf(c.mode, buf)) {
						mu.Lock()
						hits = append(hits, first+i)
						mu.Unlock()
					}
					for p := np - 1; p >= 0; p-- {
						d[p]++
						if d[p] < len(j.parts[p].items) {
							break
						}
						d[p] = 0
					}
				}
			}
		}()
	}
	wg.Wait()
	return hits, nil
}
