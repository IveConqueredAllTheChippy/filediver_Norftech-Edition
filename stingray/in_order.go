// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package stingray

import (
	"context"
	"runtime"
)

// tableReaders is how many archives' file tables are read at a time. Reading them is a
// mix of waiting for the disk and unpacking.
func tableReaders() int {
	return min(8, max(2, runtime.NumCPU()/2))
}

// inOrder calls load for 0 to n-1 from up to workers goroutines, and use with the
// results in order from the calling goroutine. It stops at the first error of load (the
// one with the lowest index), of use or of ctx, and returns once no load is running.
func inOrder[T any](ctx context.Context, n, workers int, load func(i int) (T, error), use func(i int, v T) error) error {
	type result struct {
		v   T
		err error
	}
	workers = max(1, min(workers, n))
	// Results wait here in order; its size limits how far the loading runs ahead.
	pending := make(chan chan result, 2*workers)
	stop := make(chan struct{})
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		defer close(pending)
		type job struct {
			i   int
			out chan result
		}
		jobs := make(chan job)
		running := make(chan struct{})
		for range workers {
			go func() {
				defer func() { running <- struct{}{} }()
				for j := range jobs {
					v, err := load(j.i)
					j.out <- result{v, err}
				}
			}()
		}
		defer func() {
			close(jobs)
			for range workers {
				<-running
			}
		}()
		for i := range n {
			out := make(chan result, 1)
			select {
			case <-stop:
				return
			case pending <- out:
			}
			jobs <- job{i, out}
		}
	}()
	defer func() {
		close(stop)
		<-finished
	}()
	for i := range n {
		if err := ctx.Err(); err != nil {
			return err
		}
		r := <-<-pending
		if r.err != nil {
			return r.err
		}
		if err := use(i, r.v); err != nil {
			return err
		}
	}
	return nil
}
