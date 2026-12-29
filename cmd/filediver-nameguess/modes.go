// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package main

// Thin-hash mode and Wwise mode.
//
// Both guess 32-bit hashes. 32 bits are few: among a billion guesses about one in four
// million matches some target by chance. So these modes guess in small contexts, where
// few guesses meet few targets:
//
//   - thin mode: one context per file. The unnamed thin hashes a file uses (bone names of a
//     unit, events and variables of a state machine, settings of an entity) are guessed from
//     the named thin hashes of the same file, its own name and the words of both.
//   - Wwise mode: one context per sound bank. Its unnamed events are guessed from its named
//     events (an event is named when one of the known thin names, file names or table words
//     hashes to its id with FNV-1) and the words in them.
//
// In each context: every named hash with one word replaced or inserted (context words and
// the most used words of that kind), with two of the context's own words changed (full
// effort), and leaf names made of two context words with a number.
//
// Every hit gets a tier (found-thin.tsv):
//
//	A  a second, independent hash agrees: the build's sound lookup file has the thin hash of
//	   most sound names next to their Wwise id (wwise-lookup.txt), or a file of the build uses
//	   the name's thin hash. As safe as a file name. A Wwise name that the sound lookup
//	   contradicts is dropped, never listed.
//	B  found in a context where the expected number of chance matches is below 0.02.
//	C  the rest: candidates only, check by eye.
//
// Tiers A and B also go to found-thin-names.txt, which Filediver reads at start. Every name
// still needs a look before it goes into hashes/ (the Name Guesser's review list).
//
// With the full effort the Wwise mode also runs a wide search on the GPU: every named event
// with two words changed, hashed with FNV-1 on the GPU; only tier A names are kept.

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/xypwn/filediver/nameguess"
)

// ctx32 is one context: a file (thin mode), a sound bank (Wwise mode) or a target group.
type ctx32 struct {
	id      string
	label   string
	kind    string
	seeds   []string
	targets []uint64
	words   []string
}

// world32 is the prepared data of a thin-hash or Wwise job.
type world32 struct {
	mode        int
	known       map[uint64]string // thin hash or event id -> name
	refs        []thinRef
	unknownThin map[uint64]bool // thin hashes used by files that have no name (tier A check)
	events      map[uint64][]uint32
	lookup      map[uint64]uint64 // Wwise id -> thin hash of the same name (the build's sound lookup)
	kindTop     map[string][]string
	contexts    []*ctx32
}

func readThinRefs(path string) []thinRef {
	var out []thinRef
	for _, l := range nameguess.ReadLines(path) {
		f := strings.Fields(l)
		if len(f) != 3 {
			continue
		}
		file, err1 := strconv.ParseUint(f[0], 16, 64)
		h, err2 := strconv.ParseUint(f[2], 16, 32)
		if err1 == nil && err2 == nil {
			out = append(out, thinRef{file, f[1], uint32(h)})
		}
	}
	return out
}

// topWords returns the n most used words of the names.
func topWords(names []string, n int) []string {
	cnt := map[string]int{}
	for _, s := range names {
		for _, t := range tokens(s) {
			if okToken(t) {
				cnt[t]++
			}
		}
	}
	w := byCount(cnt)
	if len(w) > n {
		w = w[:n]
	}
	return w
}

// loadWorld32 reads data/ of a thin-hash or Wwise job and builds its contexts.
func loadWorld32(dataDir string, w *world, j *nameguess.Job, groups []nameguess.Group, holdout float64, logf func(string, ...any)) (*world32, error) {
	w3 := &world32{mode: modeThin, known: map[uint64]string{}, unknownThin: map[uint64]bool{}, events: map[uint64][]uint32{}, lookup: map[uint64]uint64{}, kindTop: map[string][]string{}}
	thinKnown := map[uint64]string{}
	for _, s := range nameguess.ReadLines(filepath.Join(dataDir, "thin-known.txt")) {
		thinKnown[murmur([]byte(s))>>32] = s
	}
	w3.refs = readThinRefs(filepath.Join(dataDir, "thin-refs.txt"))
	if len(thinKnown) == 0 {
		return nil, fmt.Errorf("thin-known.txt missing or empty in %s", dataDir)
	}
	for _, r := range w3.refs {
		if _, ok := thinKnown[uint64(r.hash)]; !ok {
			w3.unknownThin[uint64(r.hash)] = true
		}
	}
	hide := func(m map[uint64]string, eligible func(uint64) bool) map[uint64]string {
		if holdout <= 0 {
			return nil
		}
		var hs []uint64
		for h := range m {
			if eligible(h) {
				hs = append(hs, h)
			}
		}
		sort.Slice(hs, func(a, b int) bool { return hs[a] < hs[b] })
		hidden := map[uint64]string{}
		r := uint64(1)
		for _, h := range hs {
			r = r*6364136223846793005 + 1442695040888963407
			if float64(r>>11)/float64(1<<53) < holdout {
				hidden[h] = m[h]
				delete(m, h)
			}
		}
		return hidden
	}
	switch j.Mode {
	case nameguess.ModeThin:
		used := map[uint64]bool{}
		for _, r := range w3.refs {
			used[uint64(r.hash)] = true
		}
		w.hidden = hide(thinKnown, func(h uint64) bool { return used[h] })
		for h := range w.hidden {
			w3.unknownThin[h] = true
		}
		w3.known = thinKnown
		w3.buildThinContexts(w)
	case nameguess.ModeWwise:
		w3.mode = modeFNV
		evAll := map[uint64]bool{}
		for _, l := range nameguess.ReadLines(filepath.Join(dataDir, "wwise-events.txt")) {
			f := strings.Fields(l)
			if len(f) != 2 {
				continue
			}
			b, err1 := strconv.ParseUint(f[0], 16, 64)
			id, err2 := strconv.ParseUint(f[1], 10, 32)
			if err1 == nil && err2 == nil {
				w3.events[b] = append(w3.events[b], uint32(id))
				evAll[id] = true
			}
		}
		if len(evAll) == 0 {
			return nil, fmt.Errorf("wwise-events.txt missing or empty in %s (no sound banks in this build?)", dataDir)
		}
		for _, l := range nameguess.ReadLines(filepath.Join(dataDir, "wwise-lookup.txt")) {
			var id, thin uint64
			if n, _ := fmt.Sscanf(l, "%d %x", &id, &thin); n == 2 {
				w3.lookup[id] = thin
				evAll[id] = true
			}
		}
		// Named events: known thin names, file name leaves, table words and found names
		// whose FNV-1 is an event id.
		try := func(s string) {
			s = strings.ToLower(strings.TrimSpace(s))
			if s == "" || strings.ContainsAny(s, "/ ") || len(s) > 200 {
				return
			}
			if h := fnv1([]byte(s)); evAll[h] {
				if _, ok := w3.wwiseTier(h, s); !ok {
					return // the same id by chance
				}
				if _, ok := w3.known[h]; !ok {
					w3.known[h] = s
				}
			}
		}
		for _, s := range thinKnown {
			try(s)
		}
		for _, s := range w.knownName {
			try(s[strings.LastIndexByte(s, '/')+1:])
		}
		for _, s := range w.tableStr {
			try(s)
		}
		// wwise-names.txt (optional, one name per line) sits next to the jobs folder, i.e. in
		// <filediver data>/nameguess/ by default: event names found elsewhere (by hand, from
		// other tools) that every Wwise job tries as known names. dataDir is <jobs>/<job>/data.
		for _, l := range nameguess.ReadLines(filepath.Join(filepath.Dir(filepath.Dir(filepath.Dir(dataDir))), "wwise-names.txt")) {
			try(l)
		}
		w.hidden = hide(w3.known, func(uint64) bool { return true })
		logf("Wwise: %d names wanted (%d sound banks, %d entries of the sound lookup), %d of them known", len(evAll), len(w3.events), len(w3.lookup), len(w3.known))
		w3.buildWwiseContexts(w)
		w3.lookupContexts()
	default:
		return nil, fmt.Errorf("unknown mode %q", j.Mode)
	}
	// target groups: hand-picked hashes with hint words
	for i, g := range groups {
		var ts []uint64
		for _, h := range g.Hashes {
			if _, ok := w3.known[h]; !ok {
				ts = append(ts, h&0xffffffff)
			}
		}
		hint := map[string]bool{}
		for _, x := range g.Words {
			for _, t := range tokens(x) {
				hint[t] = true
			}
		}
		var seeds []string
		for _, s := range w3.known {
			for _, t := range tokens(s) {
				if hint[t] {
					seeds = append(seeds, s)
					break
				}
			}
		}
		sort.Strings(seeds)
		if len(seeds) > 300 {
			seeds = seeds[:300]
		}
		words := append([]string{}, g.Words...)
		for _, x := range g.Words {
			if len(x) >= 3 {
				words = append(words, typoVariants(x, true)...)
			}
		}
		if len(ts) > 0 {
			w3.contexts = append([]*ctx32{{id: fmt.Sprintf("group-%d", i+1), label: "group \"" + g.Name + "\"", kind: "group",
				seeds: seeds, targets: ts, words: words}}, w3.contexts...)
		}
	}
	return w3, nil
}

func (w3 *world32) buildThinContexts(w *world) {
	byFile := map[uint64][]thinRef{}
	var files []uint64
	for _, r := range w3.refs {
		if byFile[r.file] == nil {
			files = append(files, r.file)
		}
		byFile[r.file] = append(byFile[r.file], r)
	}
	sort.Slice(files, func(a, b int) bool { return files[a] < files[b] })
	kindNames := map[string][]string{}
	for _, r := range w3.refs {
		if s, ok := w3.known[uint64(r.hash)]; ok {
			kindNames[r.kind] = append(kindNames[r.kind], s)
		}
	}
	for k, ns := range kindNames {
		w3.kindTop[k] = topWords(ns, 150)
	}
	seen := map[string]bool{} // files with the same named and unnamed hashes are one context
	for _, f := range files {
		var seeds []string
		var ts []uint64
		kinds := map[string]int{}
		for _, r := range byFile[f] {
			if s, ok := w3.known[uint64(r.hash)]; ok {
				seeds = append(seeds, s)
			} else {
				ts = append(ts, uint64(r.hash))
				kinds[r.kind]++
			}
		}
		if len(ts) == 0 || len(seeds) == 0 || len(ts) > 2000 {
			continue
		}
		seeds = uniqSorted(seeds)
		ts = uniqU64(ts)
		key := strings.Join(seeds, ",") + "|" + fmt.Sprint(ts)
		if seen[key] {
			continue
		}
		seen[key] = true
		kind := byCount(kinds)[0]
		label := w.knownName[f]
		if label == "" {
			label = fmt.Sprintf("%016x", f)
		}
		// words: the context's own names, the file's own name, then the most used words of the kind
		words := topWords(append(append([]string{}, seeds...), label), 60)
		if len(seeds) > 200 {
			seeds = seeds[:200]
		}
		w3.contexts = append(w3.contexts, &ctx32{id: fmt.Sprintf("%016x", f), label: label + " (" + kind + ")", kind: kind, seeds: seeds, targets: ts, words: words})
	}
}

func (w3 *world32) buildWwiseContexts(w *world) {
	var banks []uint64
	for b := range w3.events {
		banks = append(banks, b)
	}
	sort.Slice(banks, func(a, b int) bool { return banks[a] < banks[b] })
	var all []string
	for _, s := range w3.known {
		all = append(all, s)
	}
	w3.kindTop["wwise"] = topWords(all, 150)
	seen := map[string]bool{}
	for _, b := range banks {
		var seeds []string
		var ts []uint64
		for _, id := range w3.events[b] {
			if s, ok := w3.known[uint64(id)]; ok {
				seeds = append(seeds, s)
			} else {
				ts = append(ts, uint64(id))
			}
		}
		if len(ts) == 0 || len(seeds) == 0 || len(ts) > 3000 {
			continue
		}
		seeds = uniqSorted(seeds)
		ts = uniqU64(ts)
		key := strings.Join(seeds, ",") + "|" + fmt.Sprint(ts)
		if seen[key] {
			continue
		}
		seen[key] = true
		label := w.knownName[b]
		if label == "" {
			label = fmt.Sprintf("sound bank %016x", b)
		}
		words := topWords(append(append([]string{}, seeds...), label[strings.LastIndexByte(label, '/')+1:]), 60)
		if len(seeds) > 300 {
			seeds = seeds[:300]
		}
		w3.contexts = append(w3.contexts, &ctx32{id: fmt.Sprintf("%016x", b), label: label, kind: "wwise", seeds: seeds, targets: ts, words: words})
	}
}

func uniqU64(xs []uint64) []uint64 {
	sort.Slice(xs, func(a, b int) bool { return xs[a] < xs[b] })
	out := xs[:0]
	for i, x := range xs {
		if i == 0 || x != xs[i-1] {
			out = append(out, x)
		}
	}
	return out
}

// jobs32 generates the jobs of one context.
func (w3 *world32) jobs32(c *ctx32, full bool, emit func(*job) bool) {
	seen := map[string]bool{}
	var w1 []string
	add := func(s string) {
		if okToken(s) && !seen[s] {
			seen[s] = true
			w1 = append(w1, s)
		}
	}
	for _, s := range c.words {
		add(s)
	}
	local := len(w1)
	for _, s := range w3.kindTop[c.kind] {
		if len(w1) >= local+120 {
			break
		}
		add(s)
	}
	for i := 0; i <= 10; i++ {
		add(itoa(i, 1))
		add(itoa(i, 2))
	}
	one := toList("ctx-words", w1)
	one.static = false
	// one word replaced or inserted
	k := &knowledge{names: c.seeds}
	for _, n := range c.seeds {
		ts := strings.Split(n, "_")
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
				key := head + "\x00" + tail
				if seen["\x01"+key] {
					continue
				}
				seen["\x01"+key] = true
				if !emit(&job{phase: "ctx1", label: n, parts: []*list{lit(head), one, lit(tail)}}) {
					return
				}
			}
		}
	}
	// two of the context's own words
	lw := c.words
	if len(lw) > 24 {
		lw = lw[:24]
	}
	if full && len(lw) > 0 {
		l2 := toList("ctx-own", lw)
		l2.static = false
		if !k.two("ctx2", l2, l2, emit) {
			return
		}
	}
	// two own words and a number
	if len(lw) > 0 {
		l2 := toList("ctx-own", lw)
		l2.static = false
		var nu []string
		nu = append(nu, "")
		for i := 0; i <= 9; i++ {
			nu = append(nu, "_"+itoa(i, 1), "_"+itoa(i, 2))
		}
		nl := toList("ctx-num", nu)
		nl.static = false
		emit(&job{phase: "ctxw", label: c.label, parts: []*list{l2, lit("_"), l2, nl}})
	}
}

// ctxState is run-contexts/state.json.
type ctxState struct {
	Context int
	Guesses float64
	Chance  float64 // expected chance matches so far
}

// runContexts works through the contexts on the CPU, o.threads at a time. It returns true when stopped.
func (jr *jobRun) runContexts(w *world, w3 *world32, o *options) (bool, error) {
	runDir := filepath.Join(jr.dir, "run-contexts")
	os.MkdirAll(runDir, 0777)
	var st ctxState
	if b, err := os.ReadFile(filepath.Join(runDir, "state.json")); err == nil {
		json.Unmarshal(b, &st)
	}
	save := func() {
		b, _ := json.MarshalIndent(st, "", " ")
		os.WriteFile(filepath.Join(runDir, "state.json.tmp"), b, 0666)
		os.Rename(filepath.Join(runDir, "state.json.tmp"), filepath.Join(runDir, "state.json"))
	}
	foundF, err := os.OpenFile(filepath.Join(jr.dir, "found-thin.tsv"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0666)
	if err != nil {
		return false, err
	}
	defer foundF.Close()
	if fi, _ := foundF.Stat(); fi != nil && fi.Size() == 0 {
		fmt.Fprintln(foundF, "# tier\thash\tname\tcontext\tfrom (strategy)\texpected chance matches of that strategy in the context")
	}
	found := map[uint64]bool{}
	for _, l := range nameguess.ReadLines(filepath.Join(jr.dir, "found-thin.tsv")) {
		if f := strings.Split(l, "\t"); len(f) > 2 {
			if h, err := strconv.ParseUint(f[1], 16, 64); err == nil {
				found[h] = true
			}
		}
	}
	nm := "thin hash"
	if w3.mode == modeFNV {
		nm = "Wwise event"
	}
	var all float64
	jobsOf := func(c *ctx32) []*job {
		var js []*job
		w3.jobs32(c, jr.job.Effort == nameguess.EffortFull, func(j *job) bool { js = append(js, j); return true })
		return js
	}
	jr.logf("contexts: %d (%s mode); resuming at %d", len(w3.contexts), jr.job.Mode, st.Context)
	jr.status.Stage, jr.status.Total, jr.status.Phases = "contexts", float64(len(w3.contexts)), 1
	jr.status.Targets = 0
	for _, c := range w3.contexts {
		jr.status.Targets += len(c.targets)
	}
	// The contexts are many small searches: a pool of o.threads workers searches them, each
	// with a single-threaded backend, and the results are taken in context order, so the
	// found lists and the resume point are the same as one context after the other.
	type ctxHit struct {
		name, label, phase string
	}
	type ctxResult struct {
		cand      float64
		phaseCand map[string]float64
		hits      []ctxHit
	}
	search := func(c *ctx32) *ctxResult {
		r := &ctxResult{phaseCand: map[string]float64{}}
		js := jobsOf(c)
		for _, j := range js {
			r.cand += float64(j.total())
			r.phaseCand[j.phase] += float64(j.total())
		}
		cpu := &cpuBackend{t: newTargetSet(c.targets), threads: 1, mode: w3.mode}
		for _, j := range js {
			hits, _ := cpu.run(j, 0, j.total())
			for _, i := range hits {
				r.hits = append(r.hits, ctxHit{j.name(i), j.label, j.phase})
			}
		}
		return r
	}
	threads := max(1, o.threads)
	results := make([]chan *ctxResult, len(w3.contexts))
	for ci := range results {
		results[ci] = make(chan *ctxResult, 1)
	}
	todo := make(chan int)
	ahead := make(chan struct{}, 2*threads) // contexts searched but not yet taken
	done := make(chan struct{})
	var wg sync.WaitGroup
	defer func() { close(done); wg.Wait() }()
	go func() {
		defer close(todo)
		for ci := st.Context; ci < len(w3.contexts); ci++ {
			select {
			case ahead <- struct{}{}:
			case <-done:
				return
			}
			select {
			case todo <- ci:
			case <-done:
				return
			}
		}
	}()
	for t := 0; t < threads; t++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for ci := range todo {
				results[ci] <- search(w3.contexts[ci])
			}
		}()
	}
	lastSave, lastCtl := time.Now(), time.Now()
	t0 := time.Now()
	for ci := st.Context; ci < len(w3.contexts); ci++ {
		c := w3.contexts[ci]
		res := <-results[ci]
		<-ahead
		cand, phaseCand := res.cand, res.phaseCand
		chance := cand * float64(len(c.targets)) / 4294967296.0
		for _, hit := range res.hits {
			name := hit.name
			h := hashOf(w3.mode, []byte(name))
			if found[h] {
				continue
			}
			sure := ""
			if w3.mode == modeFNV {
				var ok bool
				if sure, ok = w3.wwiseTier(h, name); !ok {
					continue // another name has this id
				}
			}
			found[h] = true
			// how many chance matches the search that found it expects
			pc := phaseCand[hit.phase] * float64(len(c.targets)) / 4294967296.0
			tier := "C"
			if pc < 0.02 {
				tier = "B"
			}
			if sure != "" {
				tier = sure
			}
			fmt.Fprintf(foundF, "%s\t%08x\t%s\t%s\t%s (%s)\t%.4f\n", tier, h, name, c.label, hit.label, hit.phase, pc)
			foundF.Sync()
			jr.logf("FOUND %s [tier %s, %s] %08x = %s (from %s)", nm, tier, c.label, h, name, hit.label)
			if tier != "C" {
				fmt.Fprintln(jr.thinF, name)
				jr.thinF.Sync()
			}
			jr.status.FoundOther++
			jr.status.Recent = append(jr.status.Recent, tier+" "+name)
			if len(jr.status.Recent) > 12 {
				jr.status.Recent = jr.status.Recent[len(jr.status.Recent)-12:]
			}
		}
		st.Guesses += cand
		st.Chance += chance
		all += cand
		st.Context = ci + 1
		jr.status.Done = float64(ci + 1)
		jr.status.Phase = c.label
		if el := time.Since(t0).Seconds(); el > 0 {
			jr.status.Speed = all / el
		}
		jr.saveStatus(false)
		if time.Since(lastSave) > 30*time.Second {
			save()
			lastSave = time.Now()
		}
		if time.Since(lastCtl) > time.Second {
			lastCtl = time.Now()
			if jr.stopAsked || jr.readControl() {
				save()
				return true, nil
			}
		}
	}
	save()
	jr.logf("contexts done: %s guesses, %.1f chance matches expected over all contexts (tier C hits are mostly these)", human(st.Guesses), st.Chance)
	if w.hidden != nil {
		n := 0
		for h := range w.hidden {
			if found[h] {
				n++
			}
		}
		jr.logf("holdout test: %d of %d hidden names found again (%.1f%%)", n, len(w.hidden), 100*float64(n)/math.Max(1, float64(len(w.hidden))))
	}
	return false, nil
}

// runJob32 runs a thin-hash or Wwise job: the contexts on the CPU, then (Wwise, full effort)
// the wide search on the GPU.
func (jr *jobRun) runJob32(w *world, groups []nameguess.Group, o *options, prog jobProgress, fail func(error) error) error {
	j := jr.job
	w3, err := loadWorld32(filepath.Join(jr.dir, "data"), w, j, groups, o.holdout, jr.logf)
	if err != nil {
		return fail(err)
	}
	wide := j.Mode == nameguess.ModeWwise && j.Effort == nameguess.EffortFull
	jr.status.Stages = 1
	if wide {
		jr.status.Stages = 2
	}
	if o.plan {
		var cand, chance float64
		for _, c := range w3.contexts {
			var n float64
			w3.jobs32(c, j.Effort == nameguess.EffortFull, func(jb *job) bool { n += float64(jb.total()); return true })
			cand += n
			chance += n * float64(len(c.targets)) / 4294967296.0
		}
		jr.logf("plan: %d contexts, %s candidates, about %s on %d CPU threads; %.1f chance matches expected", len(w3.contexts), human(cand),
			dur(cand/(3e7*float64(o.threads))), o.threads, chance)
		if wide {
			jr.wideStage(w3)
		}
		jr.status.State, jr.status.Message = "stopped", "plan only"
		jr.saveStatus(true)
		return nil
	}
	if prog.Stage == 0 {
		jr.status.State, jr.status.Message, jr.status.StageIndex = "running", "", 0
		jr.saveStatus(true)
		stopped, err := jr.runContexts(w, w3, o)
		if err != nil {
			return fail(err)
		}
		if stopped {
			jr.status.State, jr.status.Message = "stopped", "stopped; start it again to continue"
			jr.saveStatus(true)
			return nil
		}
		prog.Stage = 1
		jr.saveProgress(prog)
	}
	if wide && prog.Stage == 1 {
		if sg := jr.wideStage(w3); sg != nil {
			mk := jr.backendMaker(o)
			w.speed, jr.status.Backend, err = selfTest(mk, jr.logf)
			if err != nil {
				return fail(err)
			}
			jr.status.StageIndex, jr.status.Stage, jr.status.State = 1, sg.label, "running"
			stopped, err := jr.runStage(w, sg, o, mk)
			if err != nil {
				return fail(err)
			}
			if stopped {
				jr.status.State, jr.status.Message = "stopped", "stopped; start it again to continue"
				jr.saveStatus(true)
				return nil
			}
		}
		prog.Stage = 2
		jr.saveProgress(prog)
	}
	prog.Finished = true
	jr.saveProgress(prog)
	jr.status.State, jr.status.Message = "done", fmt.Sprintf("finished: %d names found (found-thin.tsv)", jr.status.FoundOther)
	jr.saveStatus(true)
	jr.logf("job finished: %d names found (found-thin.tsv; tiers A and B also in found-thin-names.txt)", jr.status.FoundOther)
	return nil
}

// wideStage makes the wide Wwise search: every named event with two words changed from the
// top words, hashed with FNV-1 on the GPU. A hit counts only when a second hash agrees (tier
// A). Ids in the build's sound lookup have their own second hash, so chance plays no part
// there and the most words are used. For the others the number of top words is chosen so
// that the expected number of chance matches stays at or below 0.5; they are left out, or
// (without a sound lookup) the search is skipped, when that allows too few.
func (jr *jobRun) wideStage(w3 *world32) *stage {
	paired, others := map[uint64]string{}, map[uint64]string{}
	for _, c := range w3.contexts {
		if c.kind == "wwise" {
			for _, t := range c.targets {
				if _, ok := w3.lookup[t]; ok {
					paired[t] = "wwise"
				} else {
					others[t] = "wwise"
				}
			}
		}
	}
	var names []string
	for _, s := range w3.known {
		names = append(names, s)
	}
	sort.Strings(names)
	perCand := float64(len(others)) / 4294967296.0 * float64(len(w3.unknownThin)) / 4294967296.0
	if len(names) == 0 || len(paired)+len(others) == 0 {
		return nil
	}
	accept := func(h uint64, name string) (string, bool) {
		tier, ok := w3.wwiseTier(h, name)
		return tier, ok && tier != ""
	}
	for _, n := range []int{3000, 2000, 1200, 800, 500, 300, 200, 120} {
		k := buildKnowledge(names, map[string]float64{}, nil, nil, 0, n, 0)
		var cand float64
		k.swap2(func(jb *job) bool { cand += float64(jb.total()); return true })
		targets := paired
		switch {
		case cand*perCand <= 0.5:
			for t, kind := range others {
				targets[t] = kind
			}
			jr.logf("wide Wwise search: top %d words, %s candidates, %.2f chance matches expected (%d unnamed ids, %d thin hashes for the second check)",
				n, human(cand), cand*perCand, len(targets), len(w3.unknownThin))
		case len(paired) > 0:
			jr.logf("wide Wwise search: top %d words, %s candidates, only the %d unnamed ids with a second hash of their own (%d without are left out: too many chance matches)",
				n, human(cand), len(paired), len(others))
		default:
			continue
		}
		return &stage{id: "wide", label: "wide Wwise search", phases: "swap2", top: n, mode: modeFNV, targets: targets, names: names, accept: accept}
	}
	jr.logf("wide Wwise search skipped: even a small search would give more than 0.5 chance matches (%d unnamed events, %d thin hashes for the second check)",
		len(others), len(w3.unknownThin))
	return nil
}

// wwiseTier checks a name whose FNV-1 hash is the wanted Wwise id h against the second hash:
// "A" when it agrees, "" when there is none to check, and not ok when the build's sound
// lookup gives another name's hash for the id.
func (w3 *world32) wwiseTier(h uint64, name string) (tier string, ok bool) {
	thin := murmur([]byte(strings.ToLower(name))) >> 32
	if want, listed := w3.lookup[h]; listed {
		return "A", want == thin
	}
	if w3.unknownThin[thin] {
		return "A", true
	}
	return "", true
}

// lookupContexts adds contexts for the ids of the sound lookup that have no name: they are
// guessed from the named entries, one context per first word of those (wep_, amb_, vo_...).
// Every hit is checked by its second hash, so many targets do no harm.
func (w3 *world32) lookupContexts() {
	var ts []uint64
	byWord := map[string][]string{}
	for id := range w3.lookup {
		s, ok := w3.known[id]
		if !ok {
			ts = append(ts, id)
		} else if t := tokens(s); len(t) > 1 {
			byWord[t[0]] = append(byWord[t[0]], s)
		}
	}
	if len(ts) == 0 {
		return
	}
	ts = uniqU64(ts)
	var words []string
	for w := range byWord {
		words = append(words, w)
	}
	sort.Strings(words)
	for _, word := range words {
		seeds := uniqSorted(byWord[word])
		for part := 0; len(seeds) > 0; part++ {
			n := min(len(seeds), 300)
			w3.contexts = append(w3.contexts, &ctx32{id: fmt.Sprintf("lookup-%s-%d", word, part), label: "sound lookup, " + word + "_...", kind: "wwise",
				seeds: seeds[:n], targets: ts, words: topWords(seeds[:n], 60)})
			seeds = seeds[n:]
		}
	}
}
