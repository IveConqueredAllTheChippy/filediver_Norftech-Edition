// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package main

import (
	"sort"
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
	threads := max(1, min(c.threads, int((count+step-1)/step)))
	hash := hashFunc(c.mode)
	if threads == 1 {
		var hits []uint64
		c.scan(j, hash, first, 0, count, &hits)
		return hits, nil
	}
	var next atomic.Uint64
	var mu sync.Mutex
	var hits []uint64
	var wg sync.WaitGroup
	for t := 0; t < threads; t++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var mine []uint64
			for {
				lo := next.Add(step) - step
				if lo >= count {
					break
				}
				c.scan(j, hash, first, lo, min(lo+step, count), &mine)
			}
			mu.Lock()
			hits = append(hits, mine...)
			mu.Unlock()
		}()
	}
	wg.Wait()
	sort.Slice(hits, func(a, b int) bool { return hits[a] < hits[b] })
	return hits, nil
}

// scan checks candidates first+lo .. first+hi-1 and appends the hits' indices. Only the parts
// from the leftmost one that changed are rebuilt from one candidate to the next; off[p] is
// where part p starts in buf.
func (c *cpuBackend) scan(j *job, hash func([]byte) uint64, first, lo, hi uint64, hits *[]uint64) {
	np := len(j.parts)
	if np == 0 {
		return
	}
	d := make([]int, np)
	off := make([]int, np)
	r := first + lo
	for p := np - 1; p >= 0; p-- {
		n := uint64(len(j.parts[p].items))
		d[p] = int(r % n)
		r /= n
	}
	buf := make([]byte, 0, 1024)
	from := 0 // first part to rebuild
	for i := lo; i < hi; i++ {
		buf = buf[:off[from]]
		for p := from; p < np; p++ {
			off[p] = len(buf)
			buf = append(buf, j.parts[p].items[d[p]]...)
		}
		if c.t.has(hash(buf)) {
			*hits = append(*hits, first+i)
		}
		p := np - 1
		for ; p > 0; p-- {
			d[p]++
			if d[p] < len(j.parts[p].items) {
				break
			}
			d[p] = 0
		}
		if p == 0 {
			d[0]++ // past the end only after the job's last candidate, which ends the loop
		}
		from = p
	}
}
