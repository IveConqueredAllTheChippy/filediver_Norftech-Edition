// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package main

// Package-based guessing (strategy "pkg"): an unnamed file is very likely named after the
// named files of the same package. A package that holds the unit
//
//	content/env_cyborg/cyborg_base/cyborg_tank_trap
//
// also holds its material content/env_cyborg/cyborg_base/materials/m_cyborg_tank_trap and its
// textures content/env_cyborg/cyborg_base/textures/cyborg_tank_trap_albedo and _nar. How a
// file of each type is named after its neighbours (which folder relative to theirs, which
// prefix, which ending) is learned from the names already known, then applied to every
// package that still has unnamed files:
//
//   - pattern: folder rule x prefix x stem x ending, per type of the unnamed files, where the
//     stems are the leaf names of the package's named files (whole, or with the last one or two
//     words cut off) and the rules, prefixes and endings are the ones learned for that type;
//   - words: in the package's folders, leaf names made of the package's own words (two, or
//     three with the full effort) with a number or nothing at the end;
//   - swap: each named file of the package with two words replaced or inserted from the
//     package's own words.
//
// Each package is small, so this is quick even on the CPU.

import (
	"fmt"
	"sort"
	"strings"
)

// pkgRule is a learned way a file of one type is named after a neighbour in its package.
type pkgModel struct {
	rels map[uint64][]string // type -> folder rules: "" same folder, "materials", "../textures", "textures/{s}"
	pre  map[uint64]*list    // type -> leaf prefixes ("" first)
	suf  map[uint64]*list    // type -> leaf endings ("" first)
	n    map[uint64]int      // type -> files it was learned from
}

// pkgCtx is one package with unnamed files.
type pkgCtx struct {
	label string
	seeds []string        // known names in the package (and its own name)
	types map[uint64]bool // types of its unnamed targets
	words []string        // the package's own words, most used first
}

// stemsOf returns the leaf name and the shorter stems it is likely to give its neighbours:
// without the last one or two words, and without a short first word (m_, t_).
func stemsOf(leaf string) []string {
	ts := strings.Split(leaf, "_")
	out := []string{leaf}
	if len(ts) >= 2 {
		out = append(out, strings.Join(ts[:len(ts)-1], "_"))
		if len(ts[0]) <= 2 {
			out = append(out, strings.Join(ts[1:], "_"))
		}
	}
	if len(ts) >= 3 {
		out = append(out, strings.Join(ts[:len(ts)-2], "_"))
	}
	var keep []string
	for _, s := range out {
		if len(s) >= 3 {
			keep = append(keep, s)
		}
	}
	return keep
}

func splitPath(n string) (dir, leaf string) {
	i := strings.LastIndexByte(n, '/')
	if i < 0 {
		return "", n
	}
	return n[:i], n[i+1:]
}

// findStem finds stem in leaf at word boundaries and returns what is before and after it.
func findStem(leaf, stem string) (pre, suf string, ok bool) {
	for from := 0; from <= len(leaf)-len(stem); {
		i := strings.Index(leaf[from:], stem)
		if i < 0 {
			return "", "", false
		}
		i += from
		e := i + len(stem)
		if (i == 0 || leaf[i-1] == '_') && (e == len(leaf) || leaf[e] == '_') {
			return leaf[:i], leaf[e:], true
		}
		from = i + 1
	}
	return "", "", false
}

// relDir describes folder df as seen from folder ds ("../textures", "materials/{s}"); ok is
// false when they are too far apart.
func relDir(ds, df, stem string) (string, bool) {
	a, b := strings.Split(ds, "/"), strings.Split(df, "/")
	k := 0
	for k < len(a) && k < len(b) && a[k] == b[k] {
		k++
	}
	up, down := len(a)-k, b[k:]
	if up > 2 || len(down) > 3 || k < 2 {
		return "", false
	}
	var parts []string
	for i := 0; i < up; i++ {
		parts = append(parts, "..")
	}
	for _, d := range down {
		if d == stem {
			d = "{s}"
		}
		parts = append(parts, d)
	}
	return strings.Join(parts, "/"), true
}

// applyRel turns a folder rule back into a folder.
func applyRel(ds, rel, stem string) (string, bool) {
	if rel == "" {
		return ds, true
	}
	segs := strings.Split(ds, "/")
	for _, p := range strings.Split(rel, "/") {
		switch p {
		case "..":
			if len(segs) <= 2 {
				return "", false
			}
			segs = segs[:len(segs)-1]
		case "{s}":
			segs = append(segs, stem)
		default:
			segs = append(segs, p)
		}
	}
	return strings.Join(segs, "/"), true
}

// pkgSeeds returns the usable known names of an archive (and the archive's own name), and the
// types of its entries that are targets.
func pkgSeeds(w *world, a uint64, isTarget func(uint64) bool) (seeds []string, types map[uint64]bool) {
	types = map[uint64]bool{}
	seen := map[string]bool{}
	add := func(s string) {
		if s != "" && !seen[s] && strings.Contains(s, "/") && !reAudio.MatchString(s) && len(s) < 200 {
			seen[s] = true
			seeds = append(seeds, s)
		}
	}
	add(w.knownName[a])
	ts := w.archTypes[a]
	for i, f := range w.archives[a] {
		if s, ok := w.knownName[f]; ok {
			add(s)
		} else if isTarget(f) && i < len(ts) {
			types[ts[i]] = true
		}
	}
	sort.Strings(seeds)
	return seeds, types
}

const pkgLearnCap = 300 // most named files per package used for learning

// learnPkgModel learns, per file type, how files are named after their package neighbours.
func learnPkgModel(w *world) *pkgModel {
	relC := map[uint64]map[string]int{}
	preC := map[uint64]map[string]int{}
	sufC := map[uint64]map[string]int{}
	nC := map[uint64]int{}
	inc := func(m map[uint64]map[string]int, t uint64, s string) {
		if m[t] == nil {
			m[t] = map[string]int{}
		}
		m[t][s]++
	}
	for _, a := range w.archOrder {
		ts := w.archTypes[a]
		type nf struct {
			name string
			t    uint64
		}
		var files []nf
		for i, f := range w.archives[a] {
			if s, ok := w.knownName[f]; ok && i < len(ts) && strings.Contains(s, "/") && !reAudio.MatchString(s) {
				files = append(files, nf{s, ts[i]})
			}
		}
		if len(files) < 2 || len(files) > 4*pkgLearnCap {
			continue
		}
		if len(files) > pkgLearnCap {
			files = files[:pkgLearnCap]
		}
		// neighbour names, sorted so the learned counts (and so the job lists and their
		// positions, which a resume relies on) are the same on every run; on a tie the
		// first name in this order wins
		nameSet := map[string]bool{}
		for _, f := range files {
			nameSet[f.name] = true
		}
		if s, ok := w.knownName[a]; ok {
			nameSet[s] = true
		}
		names := make([]string, 0, len(nameSet))
		for s := range nameSet {
			names = append(names, s)
		}
		sort.Strings(names)
		done := map[string]bool{} // name+type counted once
		for _, f := range files {
			key := fmt.Sprintf("%s\x00%x", f.name, f.t)
			if done[key] {
				continue
			}
			done[key] = true
			df, lf := splitPath(f.name)
			best, bestRel, bestPre, bestSuf := -1, "", "", ""
			for _, s := range names {
				if s == f.name {
					continue
				}
				ds, ls := splitPath(s)
				for _, st := range stemsOf(ls) {
					if len(st) <= best {
						continue
					}
					pre, suf, ok := findStem(lf, st)
					if !ok || len(pre) > 12 || len(suf) > 40 || (pre == "" && suf == "" && df == ds) {
						continue
					}
					rel, ok := relDir(ds, df, st)
					if !ok {
						continue
					}
					best, bestRel, bestPre, bestSuf = len(st), rel, pre, suf
				}
			}
			if best < 0 {
				continue
			}
			nC[f.t]++
			inc(relC, f.t, bestRel)
			inc(preC, f.t, bestPre)
			inc(sufC, f.t, bestSuf)
		}
	}
	m := &pkgModel{rels: map[uint64][]string{}, pre: map[uint64]*list{}, suf: map[uint64]*list{}, n: nC}
	top := func(c map[string]int, n, minCount int, first string) []string {
		out := []string{first}
		for _, s := range byCount(c) {
			if len(out) >= n || c[s] < minCount {
				break
			}
			if s != first {
				out = append(out, s)
			}
		}
		return out
	}
	for t := range nC { // each type on its own: order does not matter
		m.rels[t] = top(relC[t], 16, 3, "")
		m.pre[t] = toList("pkg-prefix", top(preC[t], 8, 3, ""))
		m.suf[t] = toList("pkg-ending", top(sufC[t], 80, 2, ""))
	}
	return m
}

// describe writes the learned patterns as text (pkg-model.txt in the stage's run folder).
func (m *pkgModel) describe(typeName func(uint64) string) string {
	var b strings.Builder
	b.WriteString("# Package-based guessing: how files of each type are named after the named files of their package,\n")
	b.WriteString("# learned from the known names. Folder rules are relative to the neighbour's folder ({s} = its stem).\n")
	ts := make([]uint64, 0, len(m.n))
	for t := range m.n {
		ts = append(ts, t)
	}
	sort.Slice(ts, func(i, k int) bool {
		if m.n[ts[i]] != m.n[ts[k]] {
			return m.n[ts[i]] > m.n[ts[k]]
		}
		return ts[i] < ts[k]
	})
	str := func(l *list) string {
		var s []string
		for _, it := range l.items {
			s = append(s, fmt.Sprintf("%q", it))
		}
		return strings.Join(s, " ")
	}
	for _, t := range ts {
		fmt.Fprintf(&b, "\n%s (learned from %d files)\n  folders: %q\n  prefixes: %s\n  endings: %s\n", typeName(t), m.n[t], m.rels[t], str(m.pre[t]), str(m.suf[t]))
	}
	return b.String()
}

// pkgContexts lists the packages that hold targets of the stage, with their seeds and words.
func pkgContexts(w *world, isTarget func(uint64) bool) []*pkgCtx {
	var out []*pkgCtx
	for _, a := range w.archOrder {
		seeds, types := pkgSeeds(w, a, isTarget)
		if len(types) == 0 || len(seeds) == 0 {
			continue
		}
		if len(seeds) > 200 {
			// big shared packages: keep the names nearest the unnamed files' usual kinds
			// (units and the like before textures and materials)
			sort.SliceStable(seeds, func(i, k int) bool { return len(seeds[i]) < len(seeds[k]) })
			seeds = seeds[:200]
		}
		cnt := map[string]int{}
		for _, s := range seeds {
			for _, seg := range strings.Split(s, "/")[1:] {
				for _, t := range strings.Split(seg, "_") {
					if okToken(t) {
						cnt[t]++
					}
				}
			}
		}
		words := byCount(cnt)
		if len(words) > 60 {
			words = words[:60]
		}
		label := w.knownName[a]
		if label == "" {
			label = fmt.Sprintf("package %016x", a)
		}
		out = append(out, &pkgCtx{label: label, seeds: seeds, types: types, words: words})
	}
	return out
}

// pkg generates the package-based jobs (see the top of this file).
func (k *knowledge) pkg(emit func(*job) bool) {
	if k.pkgModel == nil {
		return
	}
	nums := []string{""}
	for i := 0; i <= 20; i++ {
		nums = append(nums, "_"+itoa(i, 2))
	}
	for i := 1; i <= 9; i++ {
		nums = append(nums, "_"+itoa(i, 1))
	}
	numEnd := toList("pkg-num", nums)
	for _, c := range k.pkgs {
		// stems and folders of the package's named files
		stemSeen := map[string]bool{}
		var stems []string
		dirSeen := map[string]bool{}
		var dirs []string
		for _, s := range c.seeds {
			d, l := splitPath(s)
			if !dirSeen[d] && strings.Count(d, "/") >= 1 {
				dirSeen[d] = true
				dirs = append(dirs, d)
			}
			for _, st := range stemsOf(l) {
				if !stemSeen[st] {
					stemSeen[st] = true
					stems = append(stems, st)
				}
			}
		}
		if len(stems) > 400 {
			stems = stems[:400]
		}
		if len(dirs) > 12 {
			dirs = dirs[:12]
		}
		stemList := toList("pkg-stems", stems)
		stemList.static = false
		// pattern: per type of the unnamed files
		types := make([]uint64, 0, len(c.types))
		for t := range c.types {
			if k.pkgModel.rels[t] != nil {
				types = append(types, t)
			}
		}
		sort.Slice(types, func(i, j int) bool { return types[i] < types[j] })
		for _, t := range types {
			var plain []string
			pseen := map[string]bool{}
			var perStem []string
			for _, rel := range k.pkgModel.rels[t] {
				if strings.Contains(rel, "{s}") {
					if len(perStem) < 4 {
						perStem = append(perStem, rel)
					}
					continue
				}
				for _, d := range dirs {
					if nd, ok := applyRel(d, rel, ""); ok && !pseen[nd] {
						pseen[nd] = true
						plain = append(plain, nd+"/")
					}
				}
			}
			if len(plain) > 0 {
				dl := toList("pkg-dirs", plain)
				dl.static = false
				if !emit(&job{phase: "pkg", label: c.label + " (pattern)", parts: []*list{dl, k.pkgModel.pre[t], stemList, k.pkgModel.suf[t]}}) {
					return
				}
			}
			if len(perStem) > 0 {
				for i, st := range stems {
					if i >= 100 {
						break
					}
					var sd []string
					sseen := map[string]bool{}
					for _, rel := range perStem {
						for _, d := range dirs {
							if nd, ok := applyRel(d, rel, st); ok && !sseen[nd] {
								sseen[nd] = true
								sd = append(sd, nd+"/")
							}
						}
					}
					if len(sd) == 0 {
						continue
					}
					dl := toList("pkg-dirs", sd)
					dl.static = false
					if !emit(&job{phase: "pkg", label: c.label + " (pattern, stem folder)", parts: []*list{dl, k.pkgModel.pre[t], lit(st), k.pkgModel.suf[t]}}) {
						return
					}
				}
			}
		}
		// words: leaf names made of the package's own words
		if len(c.words) > 0 {
			wl := toList("pkg-words", c.words)
			wl.static = false
			wu := []string{""}
			for _, x := range c.words {
				wu = append(wu, "_"+x)
			}
			wul := toList("pkg-words_", wu)
			wul.static = false
			for _, d := range dirs {
				parts := []*list{lit(d + "/"), wl, wul, numEnd}
				if k.pkgWords3 {
					parts = []*list{lit(d + "/"), wl, wul, wul, numEnd}
				}
				if !emit(&job{phase: "pkg", label: c.label + " (own words)", parts: parts}) {
					return
				}
			}
			// swap: each named file with two of the package's words changed or inserted
			wn := append([]string{}, c.words...)
			wn = append(wn, "01", "02", "03", "1", "2", "3")
			wnl := toList("pkg-words-num", wn)
			wnl.static = false
			if !twoOf(c.seeds, "pkg", wnl, wnl, emit) {
				return
			}
		}
	}
}

// twoOf is knowledge.two for a given list of names.
func twoOf(names []string, phase string, a, b *list, emit func(*job) bool) bool {
	k := &knowledge{names: names}
	return k.two(phase, a, b, emit)
}
