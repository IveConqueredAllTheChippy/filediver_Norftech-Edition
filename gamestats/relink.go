// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package gamestats

import (
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
)

// Relinking: when a game patch changes a table's layout, fields move to other offsets. A
// field whose name the typelibs no longer carry then shows up as a new "field_<offset>" stat
// while the named stat it was ends. Most such fields keep their values across the patch, so
// the column of values (one value per item and list index) of the stat that ended matches the
// column of the stat that began. Relinking joins such pairs: the stat keeps its name and its
// history runs on without a break. Joined names are marked Guessed.

var fieldSeg = regexp.MustCompile(`^field_[0-9a-f]+(_bit[0-9]+)?$`)

// segBase splits a key segment "projectile_type>ProjectileType" into its member name and the
// link suffix (">ProjectileType").
func segBase(s string) (base, rest string) {
	if i := strings.IndexByte(s, '>'); i >= 0 {
		return s[:i], s[i:]
	}
	return s, ""
}

// splitKey returns the key's segments with list indexes replaced by "[]", and the indexes.
func splitKey(k string) (norm []string, idx []string) {
	segs := strings.Split(k, ".")
	norm = make([]string, len(segs))
	for i, s := range segs {
		if len(s) > 2 && s[0] == '[' && s[len(s)-1] == ']' {
			if _, err := strconv.Atoi(s[1 : len(s)-1]); err == nil {
				norm[i] = "[]"
				idx = append(idx, s)
				continue
			}
		}
		norm[i] = s
	}
	return
}

// linkable tells whether the stat with key pattern o may have become n: same depth and list
// positions, and every segment either equal or, in n, an unnamed field with the same link.
// o == n is allowed: an unnamed field that keeps its offset through a layout change may
// still be the same field.
func linkable(o, n []string) bool {
	if len(o) != len(n) {
		return false
	}
	for i := range o {
		if o[i] == n[i] {
			continue
		}
		if o[i] == "[]" || n[i] == "[]" {
			return false
		}
		ob, or := segBase(o[i])
		nb, nr := segBase(n[i])
		if or != nr || !fieldSeg.MatchString(nb) || ob == nb {
			return false
		}
	}
	return true
}

// joinKey is the key a linked stat keeps: the old segment where it is named, else the new one
// (so unnamed fields show their current offset).
func joinKey(o, n []string, idx []string) (key string, renamed bool) {
	out := make([]string, len(n))
	k := 0
	for i := range n {
		switch {
		case n[i] == "[]":
			out[i] = idx[k]
			k++
		case o[i] != n[i] && !fieldSeg.MatchString(firstOf(segBase(o[i]))):
			out[i] = o[i]
			renamed = true
		default:
			out[i] = n[i]
		}
	}
	return strings.Join(out, "."), renamed
}

func firstOf(a, _ string) string { return a }

// boolNorm makes "true"/"false" and "1"/"0" compare equal (a layout change can drop a field's
// [bool] tag).
func boolNorm(v string) string {
	switch v {
	case "true":
		return "1"
	case "false":
		return "0"
	}
	return v
}

// column is one stat pattern's values at a build boundary, by instance (item + list indexes).
type column map[string]string

type linkPair struct{ o, n string }

// matchColumns pairs ended columns (old) with begun columns (new). A pair needs the same key
// shape, at least 90% equal values over the instances both have, and no rival that fits as
// well: columns of one repeated value (all false, all 0) only link when nothing else fits.
func matchColumns(old, new map[string]column) []linkPair {
	type cand struct {
		ratio          float64
		distinct, seen int
		o, n           string
	}
	shape := func(segs []string) string {
		var b strings.Builder
		b.WriteString(strconv.Itoa(len(segs)))
		for i, s := range segs {
			if s == "[]" {
				b.WriteString("," + strconv.Itoa(i))
			}
		}
		return b.String()
	}
	byShape := map[string][]string{}
	oSegs := map[string][]string{}
	for o := range old {
		s := strings.Split(o, ".")
		oSegs[o] = s
		byShape[shape(s)] = append(byShape[shape(s)], o)
	}
	var cands []cand
	for n, nv := range new {
		ns := strings.Split(n, ".")
		hasField := false
		for _, s := range ns {
			if fieldSeg.MatchString(firstOf(segBase(s))) {
				hasField = true
				break
			}
		}
		if !hasField {
			continue
		}
		for _, o := range byShape[shape(ns)] {
			if !linkable(oSegs[o], ns) {
				continue
			}
			ov := old[o]
			seen, agree := 0, 0
			counts := map[string]int{}
			for inst, v := range nv {
				w, ok := ov[inst]
				if !ok {
					continue
				}
				seen++
				if boolNorm(w) == boolNorm(v) {
					agree++
				}
				counts[boolNorm(v)]++
			}
			if seen == 0 {
				continue
			}
			mode := 0
			for _, c := range counts {
				mode = max(mode, c)
			}
			cands = append(cands, cand{float64(agree) / float64(seen), seen - mode, seen, o, n})
		}
	}
	sort.Slice(cands, func(i, j int) bool {
		a, b := cands[i], cands[j]
		if a.ratio != b.ratio {
			return a.ratio > b.ratio
		}
		if a.distinct != b.distinct {
			return a.distinct > b.distinct
		}
		if a.seen != b.seen {
			return a.seen > b.seen
		}
		if a.o != b.o {
			return a.o < b.o
		}
		return a.n < b.n
	})
	byO, byN := map[string][]int{}, map[string][]int{}
	for i, c := range cands {
		byO[c.o] = append(byO[c.o], i)
		byN[c.n] = append(byN[c.n], i)
	}
	usedO, usedN := map[string]bool{}, map[string]bool{}
	var out []linkPair
	for i, c := range cands {
		if c.ratio < 0.9 || usedO[c.o] || usedN[c.n] {
			continue
		}
		rival := false
		for _, j := range append(append([]int(nil), byO[c.o]...), byN[c.n]...) {
			r := cands[j]
			if j == i || usedO[r.o] || usedN[r.n] || r.ratio < c.ratio-0.02 {
				continue
			}
			if c.distinct == 0 || r.distinct >= c.distinct {
				rival = true
				break
			}
		}
		if rival {
			continue
		}
		usedO[c.o], usedN[c.n] = true, true
		out = append(out, linkPair{c.o, c.n})
	}
	// Second pass: a patch that moves a struct can also rebalance it (a spread pass changes
	// most spreads). Where only an unnamed parent stands for a named one and the field's own
	// name is the same, a weaker value match will do, if it is clearly the best on both sides.
	for i, c := range cands {
		if c.ratio < 0.6 || usedO[c.o] || usedN[c.n] || !sameLeaf(oSegs[c.o], strings.Split(c.n, ".")) {
			continue
		}
		clear := true
		for _, j := range append(append([]int(nil), byO[c.o]...), byN[c.n]...) {
			r := cands[j]
			if j != i && !usedO[r.o] && !usedN[r.n] && r.ratio > c.ratio-0.1 {
				clear = false
				break
			}
		}
		if clear {
			usedO[c.o], usedN[c.n] = true, true
			out = append(out, linkPair{c.o, c.n})
		}
	}
	return out
}

// sameLeaf: o and n end in the same named field, and n differs only in unnamed parents.
func sameLeaf(o, n []string) bool {
	last := len(n) - 1
	if last < 1 || o[last] != n[last] || fieldSeg.MatchString(firstOf(segBase(n[last]))) {
		return false
	}
	for i := 0; i < last; i++ {
		if o[i] != n[i] && fieldSeg.MatchString(firstOf(segBase(o[i]))) {
			return false // only named parents may be replaced
		}
	}
	return true
}

// extendByParents carries the parent renames that matched pairs prove (field_0 under
// WeaponDataComponent is recoil_info) over to the other stats under the same parent, whose
// values alone were too uniform to tell them apart: with the parent renamed, a stat whose
// remaining key is the same as an ended stat's is that stat. A stat under a renamed parent
// that continues no ended stat is linked all the same, to the renamed key, so it gets its
// parent's name back (the shipped history depends on this).
func extendByParents(pairs []linkPair, old, new map[string]column) []linkPair {
	prefix := map[string]string{}
	bad := map[string]bool{}
	usedO, usedN := map[string]bool{}, map[string]bool{}
	for _, pr := range pairs {
		usedO[pr.o], usedN[pr.n] = true, true
		o, n := strings.Split(pr.o, "."), strings.Split(pr.n, ".")
		for i := 0; i+1 < len(n); i++ {
			if o[i] == n[i] {
				continue
			}
			src, dst := strings.Join(n[:i+1], "."), strings.Join(o[:i+1], ".")
			if t, ok := prefix[src]; ok && t != dst {
				bad[src] = true
			}
			prefix[src] = dst
		}
	}
	for k := range bad {
		delete(prefix, k)
	}
	if len(prefix) == 0 {
		return pairs
	}
	var extra []linkPair
	keys := make([]string, 0, len(new))
	for n := range new {
		keys = append(keys, n)
	}
	sort.Strings(keys)
	for _, n := range keys {
		if usedN[n] {
			continue
		}
		segs := strings.Split(n, ".")
		for i := len(segs) - 2; i >= 0; i-- {
			dst, ok := prefix[strings.Join(segs[:i+1], ".")]
			if !ok {
				continue
			}
			o := dst + "." + strings.Join(segs[i+1:], ".")
			if usedO[o] {
				break
			}
			if _, isOld := old[o]; isOld {
				usedO[o] = true
			}
			usedN[n] = true
			extra = append(extra, linkPair{o, n})
			break
		}
	}
	return append(pairs, extra...)
}

// relabel turns the label of the new stat into the joined one: "Field 168 › X" with field_168
// renamed to aim_offset becomes "Aim offset › X".
func relabel(label string, n []string, joined string) string {
	js := strings.Split(joined, ".")
	for i := range n {
		if i >= len(js) || js[i] == n[i] {
			continue
		}
		nb, _ := segBase(n[i])
		jb, _ := segBase(js[i])
		label = strings.Replace(label, humanize(nb), humanize(jb), 1)
	}
	return label
}

// keyStatsMark keeps a key stat apart from the full-list stat whose key it repeats.
const keyStatsMark = "\x1eK."

func splitNorm(norm string) []string {
	return strings.Split(strings.TrimPrefix(norm, keyStatsMark), ".")
}

func instKey(item string, idx []string) string { return item + "\x1f" + strings.Join(idx, ".") }

// RelinkStats tells what Relink did.
type RelinkStats struct {
	Linked  int // stats joined to the stat they continue
	Renamed int // of those, stats that got a name back
	// Links lists each joined pair once: "<build>\t<old key pattern>\t<new key pattern>".
	Links []string
}

// Relink joins, at every build where a layout changed, the stats that ended with the
// unnamed stats that continue them (see the comment at the top of this file). Call it once
// after the history is complete; it rewrites the history in place.
func (h *History) Relink() RelinkStats {
	var st RelinkStats
	h.splitPeriods()
	// Boundary events: props whose presence begins or ends at build b.
	begins := make([][]int, len(h.Builds))
	ends := make([][]int, len(h.Builds))
	for i, hp := range h.Props {
		if hp.Section == SectionIDs {
			continue // ids and hashes keep their own keys
		}
		var prevPresent bool
		for k, r := range hp.Runs {
			present := !r.Absent
			if k > 0 || r.From > 0 {
				if present && !prevPresent && r.From > 0 && r.From < len(h.Builds) {
					begins[r.From] = append(begins[r.From], i)
				}
				if !present && prevPresent && r.From < len(h.Builds) {
					ends[r.From] = append(ends[r.From], i)
				}
			}
			prevPresent = present
		}
	}
	dead := make([]bool, len(h.Props))
	// raw: a joined prop's key as the builds since its join have it (field_<offset>).
	type rawInfo struct {
		key, label, comment string
		guessed             bool
	}
	raw := map[*HistProp]rawInfo{}
	rawKey := func(hp *HistProp) string {
		if r, ok := raw[hp]; ok {
			return r.key
		}
		return hp.Key
	}
	// parent[i]: prop i's item and the normalised parent of its raw key, which tells
	// whether its struct changed layout. unnamed lists, in ascending order, the props whose
	// raw key may hold a "field_" segment (isUnnamed tells which still do). Both are kept in
	// step with raw, so the per-build pass need not split every key again.
	parent := make([]string, len(h.Props))
	isUnnamed := make([]bool, len(h.Props))
	inUnnamed := make([]bool, len(h.Props))
	var unnamed []int
	refresh := func(i int) {
		for len(parent) <= i {
			parent, isUnnamed, inUnnamed = append(parent, ""), append(isUnnamed, false), append(inUnnamed, false)
		}
		hp := h.Props[i]
		rk := rawKey(hp)
		ns, _ := splitKey(rk)
		parent[i] = hp.Item + "\x1f" + strings.Join(ns[:len(ns)-1], ".")
		isUnnamed[i] = strings.Contains(rk, "field_")
		if isUnnamed[i] && !inUnnamed[i] {
			inUnnamed[i] = true
			at, _ := slices.BinarySearch(unnamed, i)
			unnamed = slices.Insert(unnamed, at, i)
		}
	}
	for i := range h.Props {
		refresh(i)
	}
	for b := 1; b < len(h.Builds); b++ {
		if len(begins[b]) == 0 && len(ends[b]) == 0 {
			continue
		}
		type ref struct {
			norm string
			idx  []string
		}
		oldCols, newCols := map[string]column{}, map[string]column{}
		oldProp := map[string]map[string]int{} // norm -> inst -> prop
		newProp := map[string]map[string]int{}
		refOf := map[int]ref{}
		add := func(cols map[string]column, props map[string]map[string]int, i int, v string) {
			hp := h.Props[i]
			ns, idx := splitKey(hp.Key)
			norm := strings.Join(ns, ".")
			if hp.Section == KeyStats {
				norm = keyStatsMark + norm
			}
			if cols[norm] == nil {
				cols[norm], props[norm] = column{}, map[string]int{}
			}
			ik := instKey(hp.Item, idx)
			cols[norm][ik] = v
			props[norm][ik] = i
			refOf[i] = ref{norm, idx}
		}
		// Unnamed stats that go on through a struct whose layout changed here may have
		// become another field on the same offset: split them so both halves get matched.
		changed := map[string]bool{}
		for _, list := range [][]int{ends[b], begins[b]} {
			for _, i := range list {
				changed[parent[i]] = true
			}
		}
		var split []int // props appended below, indexed after the pass
		for _, i := range unnamed {
			if dead[i] || !isUnnamed[i] || !changed[parent[i]] {
				continue
			}
			hp := h.Props[i]
			_, okB := h.valueBefore(i, b)
			_, okA := h.valueFrom(i, b)
			if !okB || !okA {
				continue
			}
			oldPart := *hp
			oldPart.Runs = nil
			if r, ok := raw[hp]; ok {
				delete(raw, hp) // the part from b on is read under its raw key again
				hp.Key, hp.Label, hp.Comment, hp.Guessed = r.key, r.label, r.comment, r.guessed
			}
			var newRuns []ValueRun
			for _, r := range hp.Runs {
				if r.From < b {
					oldPart.Runs = append(oldPart.Runs, r)
				}
			}
			oldPart.Runs = append(oldPart.Runs, ValueRun{From: b, Absent: true})
			v, _ := h.valueFrom(i, b)
			newRuns = append(newRuns, ValueRun{From: 0, Absent: true}, ValueRun{From: b, Value: v})
			for _, r := range hp.Runs {
				if r.From > b {
					newRuns = append(newRuns, r)
				}
			}
			hp.Runs = newRuns
			h.order[hp.Item] = append(h.order[hp.Item], len(h.Props))
			h.Props = append(h.Props, &oldPart)
			dead = append(dead, false)
			ends[b] = append(ends[b], len(h.Props)-1)
			begins[b] = append(begins[b], i)
			split = append(split, len(h.Props)-1)
		}
		for _, i := range split {
			refresh(i)
		}
		for _, i := range ends[b] {
			if dead[i] {
				continue
			}
			if v, ok := h.valueBefore(i, b); ok {
				add(oldCols, oldProp, i, v)
			}
		}
		for _, i := range begins[b] {
			if dead[i] {
				continue
			}
			if v, ok := h.valueFrom(i, b); ok {
				add(newCols, newProp, i, v)
			}
		}
		for _, pr := range extendByParents(matchColumns(oldCols, newCols), oldCols, newCols) {
			os, ns := splitNorm(pr.o), splitNorm(pr.n)
			if pr.o != pr.n {
				st.Links = append(st.Links, h.Builds[b]+"\t"+pr.o+"\t"+pr.n)
			}
			for ik, ni := range newProp[pr.n] {
				np := h.Props[ni]
				key, renamed := joinKey(os, ns, refOf[ni].idx)
				if key != np.Key {
					raw[np] = rawInfo{np.Key, np.Label, np.Comment, np.Guessed}
					refresh(ni)
				}
				oi, hasOld := oldProp[pr.o][ik]
				if hasOld {
					op := h.Props[oi]
					np.Runs = joinRuns(op.Runs, np.Runs, b)
					if renamed {
						np.Label = relabel(np.Label, ns, key)
						if op.Comment != "" {
							np.Comment = op.Comment
						}
					}
					dead[oi] = true
				} else if renamed {
					np.Label = relabel(np.Label, ns, key)
				}
				if renamed {
					np.Guessed = true
					st.Renamed++
				}
				np.Key = key
				st.Linked++
			}
		}
	}
	// Drop joined props and rebuild the indexes.
	keep := make([]int, len(h.Props))
	var props []*HistProp
	for i, hp := range h.Props {
		keep[i] = -1
		if !dead[i] {
			keep[i] = len(props)
			props = append(props, hp)
		}
	}
	for item, ord := range h.order {
		var o []int
		for _, i := range ord {
			if keep[i] >= 0 {
				o = append(o, keep[i])
			}
		}
		h.order[item] = o
	}
	h.Props = props
	h.idx = nil
	h.dedupe()
	return st
}

// splitPeriods gives each presence period of a stat its own prop, so each period is linked
// on its own (dedupe joins the periods that stay unlinked again). A "field_<offset>" key that
// comes back after a gap is often another field that landed on the same offset in a later
// layout. A named stat comes back when a later typelib names it again; the unnamed stat that
// carried it through the gap is joined to its first period, and the later one must survive.
func (h *History) splitPeriods() {
	n := len(h.Props)
	for i := 0; i < n; i++ {
		hp := h.Props[i]
		var periods [][]ValueRun
		var cur []ValueRun
		for _, r := range hp.Runs {
			if r.Absent {
				if len(cur) > 0 {
					periods = append(periods, append(cur, r))
					cur = nil
				}
				continue
			}
			cur = append(cur, r)
		}
		if len(cur) > 0 {
			periods = append(periods, cur)
		}
		if len(periods) < 2 {
			continue
		}
		for k, runs := range periods {
			if runs[0].From > 0 {
				runs = append([]ValueRun{{From: 0, Absent: true}}, runs...)
			}
			if k == 0 {
				hp.Runs = runs
				continue
			}
			cp := *hp
			cp.Runs = runs
			h.order[hp.Item] = append(h.order[hp.Item], len(h.Props))
			h.Props = append(h.Props, &cp)
		}
	}
}

// valueBefore is prop i's value at build b-1.
func (h *History) valueBefore(i, b int) (string, bool) {
	r, ok := runAt(h.Props[i].Runs, func(r ValueRun) int { return r.From }, b-1)
	if !ok || r.Absent {
		return "", false
	}
	return r.Value, true
}

// valueFrom is prop i's value at build b.
func (h *History) valueFrom(i, b int) (string, bool) {
	r, ok := runAt(h.Props[i].Runs, func(r ValueRun) int { return r.From }, b)
	if !ok || r.Absent {
		return "", false
	}
	return r.Value, true
}

// joinRuns puts old's runs before build b and nw's from b on into one list. Values the
// layout change turned from true/false into 1/0 are shown as true/false again.
func joinRuns(old, nw []ValueRun, b int) []ValueRun {
	var out []ValueRun
	isBool := false
	for _, r := range old {
		if r.From >= b {
			break
		}
		out = append(out, r)
		if !r.Absent {
			isBool = r.Value == "true" || r.Value == "false"
		}
	}
	for _, r := range nw {
		if r.From < b {
			continue
		}
		if isBool && !r.Absent {
			switch r.Value {
			case "1":
				r.Value = "true"
			case "0":
				r.Value = "false"
			}
		}
		if n := len(out); n > 0 && out[n-1].Absent == r.Absent && out[n-1].Value == r.Value {
			continue
		}
		out = append(out, r)
	}
	return out
}

// dedupe merges props of one item that ended up with the same identity (a joined key that
// another prop already had in builds where the joined one is absent).
func (h *History) dedupe() {
	byID := map[string]int{}
	dead := map[int]bool{}
	for i, hp := range h.Props {
		id := hp.Item + "\x1f" + StatID(hp.Section, hp.Key)
		j, ok := byID[id]
		if !ok {
			byID[id] = i
			continue
		}
		if merged, ok := mergeDisjoint(h.Props[j].Runs, hp.Runs, len(h.Builds)); ok {
			h.Props[j].Runs = merged
			dead[i] = true
		}
	}
	if len(dead) == 0 {
		return
	}
	keep := make([]int, len(h.Props))
	var props []*HistProp
	for i, hp := range h.Props {
		keep[i] = -1
		if !dead[i] {
			keep[i] = len(props)
			props = append(props, hp)
		}
	}
	for item, ord := range h.order {
		var o []int
		for _, i := range ord {
			if keep[i] >= 0 {
				o = append(o, keep[i])
			}
		}
		h.order[item] = o
	}
	h.Props = props
	h.idx = nil
}

// expand gives a prop's value (or absence) at every build.
func expand(runs []ValueRun, n int) []ValueRun {
	out := make([]ValueRun, n)
	for i := range out {
		out[i].Absent = true
	}
	for k, r := range runs {
		end := n
		if k+1 < len(runs) {
			end = runs[k+1].From
		}
		for b := r.From; b < end && b < n; b++ {
			out[b] = r
		}
	}
	return out
}

// mergeDisjoint merges two props' runs if they are never present in the same build.
func mergeDisjoint(a, b []ValueRun, n int) ([]ValueRun, bool) {
	ea, eb := expand(a, n), expand(b, n)
	var out []ValueRun
	for i := 0; i < n; i++ {
		r := ea[i]
		if !eb[i].Absent {
			if !r.Absent {
				return nil, false
			}
			r = eb[i]
		}
		r.From = i
		if k := len(out); k > 0 && out[k-1].Absent == r.Absent && out[k-1].Value == r.Value {
			continue
		}
		out = append(out, r)
	}
	return out, true
}

// RelinkCatalogue renames next's unnamed stats to the stats of prev they continue, for a
// build read live after the last build of the history.
func RelinkCatalogue(prev, next *Catalogue) int {
	have := map[string]map[string]bool{}
	for _, it := range prev.Items {
		m := map[string]bool{}
		for _, p := range it.Props {
			m[StatID(p.Section, p.Key)] = true
		}
		have[it.Key] = m
	}
	haveNext := map[string]map[string]bool{}
	for _, it := range next.Items {
		m := map[string]bool{}
		for _, p := range it.Props {
			m[StatID(p.Section, p.Key)] = true
		}
		haveNext[it.Key] = m
	}
	oldCols, newCols := map[string]column{}, map[string]column{}
	for _, it := range prev.Items {
		for _, p := range it.Props {
			if haveNext[it.Key][StatID(p.Section, p.Key)] || p.Section == KeyStats || p.Section == SectionIDs {
				continue
			}
			ns, idx := splitKey(p.Key)
			norm := strings.Join(ns, ".")
			if oldCols[norm] == nil {
				oldCols[norm] = column{}
			}
			oldCols[norm][instKey(it.Key, idx)] = p.Value
		}
	}
	for _, it := range next.Items {
		for _, p := range it.Props {
			if have[it.Key][StatID(p.Section, p.Key)] || p.Section == KeyStats || p.Section == SectionIDs {
				continue
			}
			ns, idx := splitKey(p.Key)
			norm := strings.Join(ns, ".")
			if newCols[norm] == nil {
				newCols[norm] = column{}
			}
			newCols[norm][instKey(it.Key, idx)] = p.Value
		}
	}
	pairs := extendByParents(matchColumns(oldCols, newCols), oldCols, newCols)
	if len(pairs) == 0 {
		return 0
	}
	byNew := map[string][]string{}
	for _, pr := range pairs {
		byNew[pr.n] = strings.Split(pr.o, ".")
	}
	n := 0
	for _, it := range next.Items {
		for i := range it.Props {
			p := &it.Props[i]
			if p.Section == KeyStats || p.Section == SectionIDs {
				continue
			}
			ns, idx := splitKey(p.Key)
			os, ok := byNew[strings.Join(ns, ".")]
			if !ok {
				continue
			}
			key, renamed := joinKey(os, ns, idx)
			if renamed {
				p.Label = relabel(p.Label, ns, key)
				p.Guessed = true
			}
			p.Key = key
			n++
		}
		it.seen = nil
	}
	return n
}

// LinkStratagemsByID gives prev's stratagems the keys of next's stratagems with the same
// stratagem id, where the name (and so the key) changed between the two builds (the
// pre-release build calls the Guard Dog `"Guard Dog"`, launch `Guard Dog`). Only items
// whose key is missing from the other build are linked. It returns the number renamed.
func LinkStratagemsByID(prev, next *Catalogue) int {
	const idKey = "ids.num.stratagem.id"
	id := func(it *Item) string {
		for _, p := range it.Props {
			if p.Section == SectionIDs && p.Key == idKey {
				return p.Value
			}
		}
		return ""
	}
	inPrev, inNext := map[string]bool{}, map[string]bool{}
	for _, it := range prev.Items {
		inPrev[it.Key] = true
	}
	nextByID := map[string][]*Item{}
	for _, it := range next.Items {
		inNext[it.Key] = true
		if it.Group == GroupStratagems && !inPrev[it.Key] {
			if v := id(it); v != "" {
				nextByID[v] = append(nextByID[v], it)
			}
		}
	}
	n := 0
	for _, it := range prev.Items {
		if it.Group != GroupStratagems || inNext[it.Key] {
			continue
		}
		v := id(it)
		cands := nextByID[v]
		if v == "" || len(cands) != 1 || inPrev[cands[0].Key] {
			continue
		}
		inPrev[cands[0].Key] = true
		it.Key = cands[0].Key
		n++
	}
	return n
}

var bareHash = regexp.MustCompile(`^0x([0-9a-f]{16})$`)
var pairHash = regexp.MustCompile(`^0x([0-9a-f]{16}) \(0x([0-9a-f]{16})\)$`)

// ResolveHashes names the resource hashes a catalogue was read without, using names
// known now: a value that is only a hash takes its name (an entity "0x.. (0x..)" becomes
// "file (path)"), an id without a comment takes the name as its comment. Catalogues read
// with different name lists then agree, so a newly named hash is not shown as a change.
// It returns the number of values changed.
func ResolveHashes(c *Catalogue, name func(uint64) string) int {
	look := func(hex string) string {
		h, err := strconv.ParseUint(hex, 16, 64)
		if err != nil {
			return ""
		}
		return name(h)
	}
	base := func(n string) string {
		if i := strings.LastIndexByte(n, '/'); i >= 0 {
			return n[i+1:]
		}
		return n
	}
	n := 0
	for _, it := range c.Items {
		if m := bareHash.FindStringSubmatch(it.Name); m != nil && strings.HasPrefix(it.Key, "entity:") {
			if s := look(m[1]); s != "" {
				it.Name = base(s)
				n++
			}
		}
		for i := range it.Props {
			p := &it.Props[i]
			if p.Section == SectionIDs {
				if p.Comment == "" {
					if m := bareHash.FindStringSubmatch(p.Value); m != nil {
						if s := look(m[1]); s != "" {
							p.Comment = s
							n++
						}
					}
				}
				continue
			}
			if m := bareHash.FindStringSubmatch(p.Value); m != nil {
				if s := look(m[1]); s != "" {
					p.Value = s
					n++
				}
			} else if m := pairHash.FindStringSubmatch(p.Value); m != nil && m[1] == m[2] {
				if s := look(m[1]); s != "" {
					p.Value = base(s) + " (" + s + ")"
					n++
				}
			}
		}
	}
	return n
}
