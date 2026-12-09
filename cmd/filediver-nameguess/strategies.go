// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package main

import (
	"bufio"
	"fmt"
	"os"
	"regexp"
	"sort"
	"strings"
)

var reAudio = regexp.MustCompile(`^content/audio(/[a-z]{2})?/[0-9]+$`)

// knowledge is what the strategies build on: the known names and the words in them.
type knowledge struct {
	names    []string            // known path names, hottest folders first
	dirs     []string            // folders that directly hold known files, hottest first
	hot      map[string]float64  // folder -> how many unnamed files share archives with it
	leaves   map[string][]string // folder -> leaf names
	vocab    *list               // every word: words in known names (most used first), then outside words
	top      *list               // the most used words in known names (plus outside words with -outside)
	top3     *list               // shorter top list for three-word leaves
	typoOut  *list               // outside words and their misspellings (with keyboard slips)
	typoAll  *list               // typoOut plus misspellings of the top known-name words
	typoOutS *list               // outside words and their misspellings without keyboard slips (otypo2)
	typoCap  float64             // typoN: most candidates per known name
	endings  *list               // "" and the most common leaf endings
	endShort *list               // "" and the 8 most common endings
	allDirs  []string            // every folder holding known files (also those not in names)
	hints    *list               // hint strategy: hint words of a target group
	hintDirs []string            // hint strategy: likely folders
}

func okToken(t string) bool {
	if t == "" || len(t) > 28 {
		return false
	}
	digits := 0
	for i := 0; i < len(t); i++ {
		c := t[i]
		if c >= '0' && c <= '9' {
			digits++
		} else if !(c >= 'a' && c <= 'z') {
			return false
		}
	}
	return !(digits == len(t) && len(t) > 3) && digits <= 6
}

func itoa(i, width int) string {
	s := fmt.Sprint(i)
	for len(s) < width {
		s = "0" + s
	}
	return s
}

type sc struct {
	s string
	c int
}

func byCount(m map[string]int) []string {
	var v []sc
	for s, c := range m {
		v = append(v, sc{s, c})
	}
	sort.Slice(v, func(i, j int) bool {
		if v[i].c != v[j].c {
			return v[i].c > v[j].c
		}
		return v[i].s < v[j].s
	})
	out := make([]string, len(v))
	for i, x := range v {
		out[i] = x.s
	}
	return out
}

func toList(name string, ss []string) *list {
	l := &list{name: name, static: true}
	for _, s := range ss {
		l.items = append(l.items, []byte(s))
	}
	return l
}

func buildKnowledge(names []string, hot map[string]float64, words, outside []string, nVocab, nTop, nTop3 int) *knowledge {
	k := &knowledge{hot: hot, leaves: map[string][]string{}}
	tok := map[string]int{}
	end := map[string]int{}
	for _, n := range names {
		i := strings.LastIndexByte(n, '/')
		d, l := n[:i], n[i+1:]
		k.leaves[d] = append(k.leaves[d], l)
		for _, s := range strings.Split(n, "/") {
			for _, t := range strings.Split(s, "_") {
				if okToken(t) {
					tok[t]++
				}
			}
		}
		ts := strings.Split(l, "_")
		if len(ts) >= 2 {
			end["_"+ts[len(ts)-1]]++
		}
		if len(ts) >= 3 {
			end["_"+ts[len(ts)-2]+"_"+ts[len(ts)-1]]++
		}
	}
	dirOf := func(n string) string { return n[:strings.LastIndexByte(n, '/')] }
	k.names = append([]string{}, names...)
	sort.SliceStable(k.names, func(i, j int) bool { return hot[dirOf(k.names[i])] > hot[dirOf(k.names[j])] })
	for d := range k.leaves {
		k.dirs = append(k.dirs, d)
	}
	sort.Strings(k.dirs)
	sort.SliceStable(k.dirs, func(i, j int) bool { return hot[k.dirs[i]] > hot[k.dirs[j]] })

	ranked := byCount(tok)
	if nTop <= 0 {
		nTop = len(ranked)
	}
	topWords := append([]string{}, ranked[:min(nTop, len(ranked))]...)
	inTop := map[string]bool{}
	for _, w := range topWords {
		inTop[w] = true
	}
	for _, w := range outside {
		w = strings.ToLower(strings.TrimSpace(w))
		if okToken(w) && len(w) >= 3 && !inTop[w] {
			inTop[w] = true
			topWords = append(topWords, w)
		}
	}
	k.top = toList("top", topWords)
	// misspellings: typo.go (general slips, Swedish-English slips; keyboard slips for outside words)
	typoSeen := map[string]bool{}
	for _, w := range ranked {
		typoSeen[w] = true
	}
	var tOut []string
	for _, w := range outside {
		w = strings.ToLower(strings.TrimSpace(w))
		if !okToken(w) || len(w) < 3 {
			continue
		}
		if !typoSeen[w] {
			typoSeen[w] = true
			tOut = append(tOut, w)
		}
		for _, v := range typoVariants(w, true) {
			if okToken(v) && !typoSeen[v] {
				typoSeen[v] = true
				tOut = append(tOut, v)
			}
		}
	}
	k.typoOut = toList("typo-outside", tOut)
	var tOutS []string
	sSeen := map[string]bool{}
	for _, w := range ranked {
		sSeen[w] = true
	}
	for _, w := range outside {
		w = strings.ToLower(strings.TrimSpace(w))
		if !okToken(w) || len(w) < 3 {
			continue
		}
		for _, v := range append([]string{w}, typoVariants(w, false)...) {
			if okToken(v) && !sSeen[v] {
				sSeen[v] = true
				tOutS = append(tOutS, v)
			}
		}
	}
	k.typoOutS = toList("typo-outside-short", tOutS)
	tAll := append([]string{}, tOut...)
	for i, w := range ranked {
		if i >= nTop {
			break
		}
		if len(w) < 4 {
			continue
		}
		for _, v := range typoVariants(w, false) {
			if okToken(v) && !typoSeen[v] {
				typoSeen[v] = true
				tAll = append(tAll, v)
			}
		}
	}
	k.typoAll = toList("typo-all", tAll)
	k.top3 = toList("top3", ranked[:min(nTop3, len(ranked))])
	seen := map[string]bool{}
	var all []string
	add := func(s string) {
		if !seen[s] {
			seen[s] = true
			all = append(all, s)
		}
	}
	for _, s := range ranked {
		add(s)
	}
	for i := 0; i < 100; i++ {
		add(itoa(i, 1))
		add(itoa(i, 2))
		if i <= 30 {
			add(itoa(i, 3))
		}
	}
	for c := 'a'; c <= 'z'; c++ {
		add(string(c))
	}
	for _, w := range words {
		w = strings.ToLower(strings.TrimSpace(w))
		if okToken(w) && len(w) >= 3 {
			add(w)
		}
	}
	if nVocab > 0 && len(all) > nVocab {
		all = all[:nVocab]
	}
	k.vocab = toList("vocab", all)
	es := byCount(end)
	k.endings = toList("endings", append([]string{""}, es[:min(40, len(es))]...))
	k.endShort = toList("end8", append([]string{""}, es[:min(8, len(es))]...))
	return k
}

// strategy generates jobs in a fixed order; emit returns false to stop early.
type strategy struct {
	id, desc string
	gen      func(emit func(*job) bool)
}

// dir2: in each folder, leaf names made of two free words from the whole vocabulary,
// optionally after the folder's usual leaf prefix, and before a common ending.
func (k *knowledge) dir2(emit func(*job) bool) {
	for _, d := range k.dirs {
		pre := &list{name: "prefix", items: [][]byte{{}}}
		cnt := map[string]int{}
		for _, l := range k.leaves[d] {
			if ts := strings.Split(l, "_"); len(ts) >= 2 {
				cnt[ts[0]+"_"]++
			}
		}
		for i, p := range byCount(cnt) {
			if i >= 2 || cnt[p] < 2 {
				break
			}
			pre.items = append(pre.items, []byte(p))
		}
		j := &job{phase: "dir2", label: d, parts: []*list{lit(d + "/"), pre, k.vocab, lit("_"), k.vocab, k.endShort}}
		if !emit(j) {
			return
		}
	}
}

// dir3: in each folder, leaf names made of three words from the top words.
func (k *knowledge) dir3(emit func(*job) bool) {
	for _, d := range k.dirs {
		j := &job{phase: "dir3", label: d, parts: []*list{lit(d + "/"), k.top3, lit("_"), k.top3, lit("_"), k.top3}}
		if !emit(j) {
			return
		}
	}
}

func joinFrom(ts []string, i int) string {
	if i >= len(ts) {
		return ""
	}
	return "_" + strings.Join(ts[i:], "_")
}

// swap2: a known leaf name with two separate words replaced or inserted, both from the top words.
func (k *knowledge) swap2(emit func(*job) bool) { k.two("swap2", k.top, k.top, emit) }

// otypo2: like swap2, one word from the misspelled outside words, the other from the short top list,
// in both orders.
func (k *knowledge) otypo2(emit func(*job) bool) {
	if !k.two("otypo2", k.typoOutS, k.top3, emit) {
		return
	}
	k.two("otypo2", k.top3, k.typoOutS, emit)
}

// two: a known leaf name with two separate words replaced or inserted: the first from a, the second from b.
func (k *knowledge) two(phase string, a, b *list, emit func(*job) bool) bool {
	seen := map[string]bool{}
	for _, n := range k.names {
		sl := strings.LastIndexByte(n, '/')
		base := n[:sl+1]
		ts := strings.Split(n[sl+1:], "_")
		m := len(ts)
		if m > 8 {
			continue
		}
		for p1 := 0; p1 < m; p1++ {
			for _, k1 := range []int{p1, p1 + 1} { // insert before p1, or replace p1
				for p2 := k1; p2 <= m; p2++ {
					if p2 == p1 {
						continue
					}
					suf := &list{name: "suffix", items: [][]byte{[]byte(joinFrom(ts, p2))}}
					if p2 < m {
						suf.items = append(suf.items, []byte(joinFrom(ts, p2+1)))
					}
					head := strings.Join(ts[:p1], "_")
					if p1 > 0 {
						head += "_"
					}
					mid := strings.Join(ts[k1:p2], "_")
					if mid != "" {
						mid += "_"
					}
					key := base + head + "\x00" + mid + "\x00" + string(suf.items[0])
					if seen[key] {
						continue
					}
					seen[key] = true
					j := &job{phase: phase, label: n, parts: []*list{lit(base + head), a, lit("_" + mid), b, suf}}
					if !emit(j) {
						return false
					}
				}
			}
		}
	}
	return true
}

// typo1: a known leaf name with one word replaced or inserted from the big misspelling list
// (misspelled top words and misspelled outside words, plus the outside words themselves).
func (k *knowledge) typo1(emit func(*job) bool) {
	seen := map[string]bool{}
	for _, n := range k.names {
		sl := strings.LastIndexByte(n, '/')
		base := n[:sl+1]
		ts := strings.Split(n[sl+1:], "_")
		m := len(ts)
		for p := 0; p <= m; p++ {
			for _, rep := range []bool{false, true} {
				if rep && p == m {
					continue
				}
				head := strings.Join(ts[:p], "_")
				if p > 0 {
					head += "_"
				}
				r := p
				if rep {
					r = p + 1
				}
				tail := joinFrom(ts, r)
				if seen[base+head+"\x00"+tail] {
					continue
				}
				seen[base+head+"\x00"+tail] = true
				if !emit(&job{phase: "typo1", label: n, parts: []*list{lit(base + head), k.typoAll, lit(tail)}}) {
					return
				}
			}
		}
	}
}

// typo2: a known leaf name with one of its own words misspelled (typo.go: general slips,
// Swedish-English slips, neighbouring keys) and one other word replaced or inserted from the top list.
func (k *knowledge) typo2(emit func(*job) bool) {
	cache := map[string]*list{}
	seen := map[string]bool{}
	for _, n := range k.names {
		sl := strings.LastIndexByte(n, '/')
		base := n[:sl+1]
		ts := strings.Split(n[sl+1:], "_")
		m := len(ts)
		if m > 8 {
			continue
		}
		for i := 0; i < m; i++ {
			w := ts[i]
			if len(w) < 3 {
				continue
			}
			tl := cache[w]
			if tl == nil {
				tl = &list{name: "typos"}
				for _, v := range typoVariants(w, true) {
					tl.items = append(tl.items, []byte(v))
				}
				cache[w] = tl
			}
			if len(tl.items) == 0 {
				continue
			}
			// the other word: inserted before position p (rep=false) or replacing word p (rep=true)
			for p := 0; p <= m; p++ {
				for _, rep := range []bool{false, true} {
					if rep && (p == m || p == i) {
						continue
					}
					// build the leaf as pieces: words before, typo slot, words between, top slot, rest
					var pieces []string // "" marks a slot; slots are T (typo) and W (top word)
					for q := 0; q <= m; q++ {
						if q == p {
							pieces = append(pieces, "\x01W")
						}
						if q == m {
							break
						}
						if q == p && rep {
							continue
						}
						if q == i {
							pieces = append(pieces, "\x01T")
						} else {
							pieces = append(pieces, ts[q])
						}
					}
					leaf := strings.Join(pieces, "_")
					if seen[base+leaf] {
						continue
					}
					seen[base+leaf] = true
					j := &job{phase: "typo2", label: n}
					rest := base + leaf
					for {
						x := strings.Index(rest, "\x01")
						if x < 0 {
							break
						}
						j.parts = append(j.parts, lit(rest[:x]))
						if rest[x+1] == 'T' {
							j.parts = append(j.parts, tl)
						} else {
							j.parts = append(j.parts, k.top)
						}
						rest = rest[x+2:]
					}
					j.parts = append(j.parts, lit(rest))
					if !emit(j) {
						return
					}
				}
			}
		}
	}
}

// typoN: a known path with any number of its words misspelled at once (every word is itself or
// one of its typo.go variants, keyboard slips included). Folder words count too, except the first
// two folders. When a name would give more than typoCap candidates, the shortest words stay as
// they are. Up to 7 words vary per name.
func (k *knowledge) typoN(emit func(*job) bool) {
	cache := map[string][]string{}
	seen := map[string]bool{}
	for _, n := range k.names {
		// split into words with the text before each word (separators)
		type wd struct {
			sep, w string
			pos    int
		}
		var ws []wd
		segs := strings.Split(n, "/")
		if len(segs) < 3 {
			continue
		}
		fixed := segs[0] + "/" + segs[1] + "/"
		rest := strings.Join(segs[2:], "/")
		st := 0
		for i := 0; i <= len(rest); i++ {
			if i == len(rest) || rest[i] == '_' || rest[i] == '/' {
				sep := ""
				if st > 0 {
					sep = rest[st-1 : st]
				}
				ws = append(ws, wd{sep, rest[st:i], len(ws)})
				st = i + 1
			}
		}
		// choose the words to vary: longest first, within the cap
		order := make([]int, len(ws))
		for i := range order {
			order[i] = i
		}
		sort.SliceStable(order, func(a, b int) bool { return len(ws[order[a]].w) > len(ws[order[b]].w) })
		vary := map[int][]string{}
		prod := 1.0
		for _, i := range order {
			w := ws[i].w
			if len(w) < 3 || len(vary) >= 7 {
				continue
			}
			vs, ok := cache[w]
			if !ok {
				vs = append([]string{w}, typoVariants(w, true)...)
				cache[w] = vs
			}
			if prod*float64(len(vs)) > k.typoCap {
				continue
			}
			prod *= float64(len(vs))
			vary[i] = vs
		}
		if len(vary) < 2 {
			continue // one misspelled word is covered by typo1/typo2
		}
		key := fixed
		j := &job{phase: "typoN", label: n}
		pending := fixed
		for i, x := range ws {
			vs, ok := vary[i]
			if !ok {
				pending += x.sep + x.w
				key += x.sep + x.w
				continue
			}
			l := &list{name: "typos"}
			for _, v := range vs {
				l.items = append(l.items, []byte(pending+x.sep+v))
			}
			key += x.sep + "\x01"
			j.parts = append(j.parts, l)
			pending = ""
		}
		if pending != "" {
			j.parts = append(j.parts, lit(pending))
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		if !emit(j) {
			return
		}
	}
}

// patterns: one job per line of a pattern file. Text with {placeholders}:
//
//	{vocab} {top} {top3} {end} {end8}   the word lists
//	{num}                               0-99, 00-99, 000-030
//	{a|b|c}                             any of these
//	{file:words.txt}                    every line of a file
//	{dir}                               every folder holding known files
func (k *knowledge) patterns(path string) (func(emit func(*job) bool), error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var jobs []*job
	files := map[string]*list{}
	var dirList *list
	num := &list{name: "num", static: true}
	for i := 0; i < 100; i++ {
		num.items = append(num.items, []byte(itoa(i, 1)), []byte(itoa(i, 2)))
		if i <= 30 {
			num.items = append(num.items, []byte(itoa(i, 3)))
		}
	}
	s := bufio.NewScanner(f)
	ln := 0
	for s.Scan() {
		ln++
		l := strings.TrimSpace(s.Text())
		if l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		j := &job{phase: "pattern", label: fmt.Sprintf("line %d", ln)}
		for l != "" {
			i := strings.IndexByte(l, '{')
			if i < 0 {
				j.parts = append(j.parts, lit(l))
				break
			}
			if i > 0 {
				j.parts = append(j.parts, lit(l[:i]))
			}
			e := strings.IndexByte(l[i:], '}')
			if e < 0 {
				return nil, fmt.Errorf("%s line %d: { without }", path, ln)
			}
			ph := l[i+1 : i+e]
			l = l[i+e+1:]
			switch {
			case ph == "vocab":
				j.parts = append(j.parts, k.vocab)
			case ph == "top":
				j.parts = append(j.parts, k.top)
			case ph == "top3":
				j.parts = append(j.parts, k.top3)
			case ph == "end":
				j.parts = append(j.parts, k.endings)
			case ph == "end8":
				j.parts = append(j.parts, k.endShort)
			case ph == "num":
				j.parts = append(j.parts, num)
			case ph == "dir":
				if dirList == nil {
					dirList = toList("dir", k.dirs)
				}
				j.parts = append(j.parts, dirList)
			case strings.HasPrefix(ph, "file:"):
				fn := ph[5:]
				if files[fn] == nil {
					var ss []string
					for _, w := range readLines(fn) {
						ss = append(ss, strings.ToLower(w))
					}
					if len(ss) == 0 {
						return nil, fmt.Errorf("%s line %d: %s is empty or missing", path, ln, fn)
					}
					files[fn] = toList(fn, ss)
				}
				j.parts = append(j.parts, files[fn])
			default:
				alt := &list{name: "choice"}
				for _, a := range strings.Split(ph, "|") {
					alt.items = append(alt.items, []byte(a))
				}
				j.parts = append(j.parts, alt)
			}
		}
		if len(j.parts) > 8 {
			return nil, fmt.Errorf("%s line %d: more than 8 parts", path, ln)
		}
		jobs = append(jobs, j)
	}
	return func(emit func(*job) bool) {
		for _, j := range jobs {
			if !emit(j) {
				return
			}
		}
	}, nil
}

// hint: for hand-picked target groups ("these are human heads"). The group's hint words
// (and their misspellings and plurals) are put into names in two ways:
//   - a known name near the targets with one word replaced or inserted from the hint words
//     and one from the top list (like swap2, in both orders);
//   - in each likely folder (the group's own folders, folders near the targets, and every
//     known folder that has a hint word in its path), leaf names built around a hint word:
//     hint_vocab, vocab_hint, hint_top3_top3, top3_hint_top3, top3_top3_hint, hint_num,
//     each with a common ending.
func (k *knowledge) hint(emit func(*job) bool) {
	if k.hints == nil || len(k.hints.items) == 0 {
		return
	}
	if !k.two("hint", k.hints, k.top, emit) || !k.two("hint", k.top, k.hints, emit) {
		return
	}
	num := &list{name: "num", static: true}
	for i := 0; i < 100; i++ {
		num.items = append(num.items, []byte(itoa(i, 1)), []byte(itoa(i, 2)))
		if i <= 30 {
			num.items = append(num.items, []byte(itoa(i, 3)))
		}
	}
	u := lit("_")
	for _, d := range k.hintDirs {
		p := lit(d + "/")
		for _, parts := range [][]*list{
			{p, k.hints, k.endings},
			{p, k.hints, u, num, k.endShort},
			{p, k.hints, u, k.vocab, k.endShort},
			{p, k.vocab, u, k.hints, k.endShort},
			{p, k.hints, u, k.top3, u, k.top3},
			{p, k.top3, u, k.hints, u, k.top3},
			{p, k.top3, u, k.top3, u, k.hints},
			{p, k.hints, u, k.top3, u, num},
		} {
			if !emit(&job{phase: "hint", label: d, parts: parts}) {
				return
			}
		}
	}
}

// setHints makes the hint word list (words, misspellings, plural/singular) and the folder list
// for the hint strategy. near are folders of known names near the targets.
func (k *knowledge) setHints(words, folders, near []string, maxDirs int) {
	seen := map[string]bool{}
	var hs []string
	add := func(w string) {
		if okToken(w) && !seen[w] {
			seen[w] = true
			hs = append(hs, w)
		}
	}
	for _, w := range words {
		w = strings.ToLower(strings.TrimSpace(w))
		// "human_head" counts as one hint as well as two words
		for _, part := range append([]string{w}, strings.Split(w, "_")...) {
			add(part)
		}
	}
	base := append([]string{}, hs...)
	for _, w := range base {
		if strings.HasSuffix(w, "s") {
			add(strings.TrimSuffix(w, "s"))
		} else {
			add(w + "s")
		}
		if len(w) >= 3 {
			for _, v := range typoVariants(w, true) {
				add(v)
			}
		}
	}
	// Multi-word hints ("human_head") are lists of one item each: okToken rejects '_',
	// so add them raw.
	for _, w := range words {
		w = strings.ToLower(strings.TrimSpace(w))
		if strings.Contains(w, "_") && !seen[w] {
			seen[w] = true
			hs = append(hs, w)
		}
	}
	k.hints = toList("hints", hs)

	dseen := map[string]bool{}
	var ds []string
	addD := func(d string) {
		d = strings.Trim(strings.ToLower(d), "/")
		if d != "" && !dseen[d] && len(ds) < maxDirs {
			dseen[d] = true
			ds = append(ds, d)
		}
	}
	for _, d := range folders {
		addD(d)
	}
	for _, d := range near {
		addD(d)
	}
	// Folders that hold only unnamed files are not known folders: try the parents of the near
	// folders (two levels up, keeping at least content/<x>/<y>) and a hint-word subfolder of each.
	for _, d := range near {
		for up, p := 0, d; up < 2; up++ {
			i := strings.LastIndexByte(p, '/')
			if i < 0 || strings.Count(p[:i], "/") < 2 {
				break
			}
			p = p[:i]
			addD(p)
		}
	}
	for _, d := range append([]string{}, ds...) {
		for _, w := range base {
			if len(ds) >= maxDirs {
				break
			}
			addD(d + "/" + w)
		}
	}
	if len(base) > 0 {
		for _, d := range k.allDirs {
			for _, t := range strings.FieldsFunc(d, func(r rune) bool { return r == '/' || r == '_' }) {
				if seen[t] {
					addD(d)
					break
				}
			}
		}
	}
	k.hintDirs = ds
}
