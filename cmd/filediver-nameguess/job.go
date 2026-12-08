// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package main

import (
	"fmt"
	"math"
	"strings"
)

// list is one slot of a candidate: every candidate takes exactly one entry from each list.
// Static lists (word lists, endings) are uploaded to the GPU once; the others are small
// per-job literals.
type list struct {
	name    string
	items   [][]byte
	static  bool
	devOff  uint32 // GPU backend: first entry in the device entry table, once uploaded
	devDone bool
}

func lit(s string) *list { return &list{items: [][]byte{[]byte(s)}} }

// job is a product of lists: candidates = every combination, last list fastest.
type job struct {
	phase string
	label string // what the job is, for the log
	parts []*list
}

func (j *job) total() uint64 {
	t := 1.0
	var n uint64 = 1
	for _, p := range j.parts {
		t *= float64(len(p.items))
		n *= uint64(len(p.items))
	}
	if t > math.MaxInt64/2 {
		panic("job too large: " + j.label)
	}
	return n
}

func (j *job) maxLen() int {
	n := 0
	for _, p := range j.parts {
		m := 0
		for _, it := range p.items {
			m = max(m, len(it))
		}
		n += m
	}
	return n
}

// name returns candidate number i of the job.
func (j *job) name(i uint64) string {
	d := make([]int, len(j.parts))
	for p := len(j.parts) - 1; p >= 0; p-- {
		n := uint64(len(j.parts[p].items))
		d[p] = int(i % n)
		i /= n
	}
	var sb strings.Builder
	for p, x := range d {
		sb.Write(j.parts[p].items[x])
	}
	return sb.String()
}

func (j *job) String() string {
	var s []string
	for _, p := range j.parts {
		if len(p.items) == 1 {
			s = append(s, fmt.Sprintf("%q", p.items[0]))
		} else {
			s = append(s, fmt.Sprintf("{%s:%d}", p.name, len(p.items)))
		}
	}
	return strings.Join(s, " ")
}

// backend checks candidates first .. first+count-1 of a job and returns the indices of hits
// (candidates whose hash is a target). Hits are checked again on the CPU afterwards.
type backend interface {
	name() string
	run(j *job, first, count uint64) ([]uint64, error)
	close()
}
