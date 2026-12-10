// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

// filediver-nameguess: the name guesser add-on of the HD2 tools fork of Filediver.
//
// It recovers Helldivers 2 asset names: it builds very large sets of candidate names from
// known names and word lists, hashes each one on the NVIDIA GPU (MurmurHash64A, seed 0) and
// keeps those whose hash is a still-unnamed file of the build. Every GPU hit is checked again
// on the CPU. Without an NVIDIA GPU it falls back to the CPU (much slower).
//
// Filediver starts it from Tools > Name Guesser with a job folder (see package nameguess);
// it keeps running when Filediver is closed. It also runs on its own:
//
//	filediver-nameguess                      continue the newest unfinished job
//	filediver-nameguess -job <folder>        run or continue a job
//	filediver-nameguess -game <folder> ...   new job for a game folder or game version archive
//
// Offline only: it reads the game's file tables and settings tables, never starts or touches
// the game and uses no network.
package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"flag"
	"fmt"
	"math/rand"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/adrg/xdg"
	"github.com/xypwn/filediver/nameguess"
)

//go:embed words/game.txt
var wordsGame string

//go:embed words/outside.txt
var wordsOutside string

var version = ""

func splitWords(s string) []string {
	var out []string
	for _, l := range strings.Split(s, "\n") {
		l = strings.TrimSpace(l)
		if l != "" && !strings.HasPrefix(l, "#") {
			out = append(out, l)
		}
	}
	return out
}

type state struct {
	Phases  string // strategy order of this run
	Phase   int
	Job     int
	Offset  uint64
	Guesses float64
	Seconds float64
}

// jobRun is one job being worked on: logging, the job-wide found list and the status file.
type jobRun struct {
	dir       string
	job       *nameguess.Job
	logF      *os.File
	namesF    *os.File
	thinF     *os.File // found-thin-names.txt (thin-hash and Wwise modes)
	status    nameguess.Status
	lastStat  time.Time
	foundAll  map[uint64]bool
	duty      int
	lastCtl   string
	stopAsked bool
}

func (jr *jobRun) logf(f string, a ...any) {
	s := time.Now().Format("2006-01-02 15:04:05 ") + fmt.Sprintf(f, a...)
	fmt.Println(s)
	if jr.logF != nil {
		fmt.Fprintln(jr.logF, s)
	}
}

func (jr *jobRun) saveStatus(force bool) {
	if !force && time.Since(jr.lastStat) < 3*time.Second {
		return
	}
	jr.lastStat = time.Now()
	jr.status.Updated = time.Now()
	jr.status.PID = os.Getpid()
	nameguess.SaveStatus(jr.dir, &jr.status)
}

// readControl reads control.txt and the STOP file of the job. Returns true to stop.
//
//	stop          save progress and exit (run again to continue)
//	duty 50       keep the GPU busy only this percent of the time (1-100)
func (jr *jobRun) readControl() bool {
	if _, err := os.Stat(filepath.Join(jr.dir, "STOP")); err == nil {
		os.Remove(filepath.Join(jr.dir, "STOP"))
		jr.logf("STOP file found, stopping (run again to continue)")
		return true
	}
	path := filepath.Join(jr.dir, "control.txt")
	b, err := os.ReadFile(path)
	if err != nil || string(b) == jr.lastCtl {
		return false
	}
	jr.lastCtl = string(b)
	stop := false
	for _, l := range strings.Split(string(b), "\n") {
		if i := strings.IndexByte(l, '#'); i >= 0 {
			l = l[:i]
		}
		f := strings.Fields(strings.ToLower(l))
		if len(f) == 0 {
			continue
		}
		switch f[0] {
		case "stop":
			stop = true
		case "duty":
			if len(f) > 1 {
				if n, err := strconv.Atoi(strings.TrimSuffix(f[1], "%")); err == nil && n >= 1 && n <= 100 && n != jr.duty {
					jr.logf("control: GPU load %d%% -> %d%%", jr.duty, n)
					jr.duty = n
					jr.job.Duty = n
					nameguess.SaveJob(jr.dir, jr.job)
				}
			}
		}
	}
	os.Remove(path)
	jr.lastCtl = ""
	if stop {
		jr.logf("asked to stop, stopping (run again to continue)")
	}
	return stop
}

// world is the prepared data of a job.
type world struct {
	knownName map[uint64]string
	archives  map[uint64][]uint64
	archOrder []uint64
	fileNames map[uint64]bool
	archTypes map[uint64][]uint64 // archive -> type hash of each entry of archives[archive]
	names     []string            // usable known paths, sorted
	hot       map[string]float64
	words     []string
	outside   []string // outside words + words from the settings tables
	tableStr  []string
	speed     float64
	hidden    map[uint64]string // -holdout: known names hidden as a test
}

func loadWorld(dataDir string, holdout float64) (*world, error) {
	w := &world{knownName: map[uint64]string{}, archives: map[uint64][]uint64{}, fileNames: map[uint64]bool{}, archTypes: map[uint64][]uint64{}, hot: map[string]float64{}}
	for _, l := range nameguess.ReadLines(filepath.Join(dataDir, "known-names.txt")) {
		w.knownName[murmur([]byte(l))] = l
	}
	var cur uint64
	for _, l := range nameguess.ReadLines(filepath.Join(dataDir, "files-by-archive.txt")) {
		p := strings.Fields(l)
		if p[0] == "A" {
			cur, _ = strconv.ParseUint(p[1], 16, 64)
			w.archOrder = append(w.archOrder, cur)
			continue
		}
		n, _ := strconv.ParseUint(p[0], 16, 64)
		w.archives[cur] = append(w.archives[cur], n)
		w.fileNames[n] = true
		var t uint64
		if len(p) > 1 {
			t, _ = strconv.ParseUint(p[1], 16, 64)
		}
		w.archTypes[cur] = append(w.archTypes[cur], t)
	}
	if len(w.fileNames) == 0 || len(w.knownName) == 0 {
		return nil, fmt.Errorf("known-names.txt or files-by-archive.txt missing or empty in %s", dataDir)
	}
	if holdout > 0 {
		// test mode: hide some known names of the build's files; they become targets
		w.hidden = map[uint64]string{}
		var hs []uint64
		for h := range w.knownName {
			if w.fileNames[h] {
				hs = append(hs, h)
			}
		}
		sort.Slice(hs, func(i, k int) bool { return hs[i] < hs[k] })
		rng := rand.New(rand.NewSource(1))
		for _, h := range hs {
			if rng.Float64() < holdout {
				w.hidden[h] = w.knownName[h]
				delete(w.knownName, h)
			}
		}
	}
	for _, s := range w.knownName {
		if strings.Contains(s, "/") && !reAudio.MatchString(s) && len(s) < 200 {
			w.names = append(w.names, s)
		}
	}
	sort.Strings(w.names)
	for _, a := range w.archOrder {
		un := 0
		ds := map[string]bool{}
		for _, f := range w.archives[a] {
			if s, ok := w.knownName[f]; ok {
				if i := strings.LastIndexByte(s, '/'); i > 0 && !reAudio.MatchString(s) {
					ds[s[:i]] = true
				}
			} else {
				un++
			}
		}
		for d := range ds {
			if un > 0 {
				w.hot[d] += float64(un) / float64(len(ds))
			}
		}
	}
	w.words = splitWords(wordsGame)
	w.outside = splitWords(wordsOutside)
	w.tableStr = nameguess.ReadLines(filepath.Join(dataDir, "table-strings.txt"))
	have := map[string]bool{}
	for _, x := range w.words {
		have[strings.ToLower(x)] = true
	}
	for _, x := range w.outside {
		have[strings.ToLower(x)] = true
	}
	added := 0
	for _, s := range w.tableStr {
		for _, t := range strings.FieldsFunc(s, func(r rune) bool { return r == '/' || r == '_' || r == '.' || r == '-' }) {
			if okToken(t) && len(t) >= 3 && !have[t] {
				have[t] = true
				w.outside = append(w.outside, t)
				added++
			}
		}
	}
	return w, nil
}

// stage is one part of a job: a target group, or the main search.
type stage struct {
	id     string // run folder name: group-1, main
	label  string
	focus  map[uint64]bool // nil: every unnamed file and package
	group  *nameguess.Group
	phases string
	top    int
	// thin-hash and Wwise modes (wide search): hash mode, the targets with their kind, the
	// known names to build on, and a check every hit must pass (it returns the tier)
	mode    int
	targets map[uint64]string
	names   []string
	accept  func(h uint64, name string) (string, bool)
}

func phasesFor(effort string, group, focused bool) string {
	switch {
	case group && effort == nameguess.EffortFull:
		return "hint,pkg,typo1,typo2,swap2,dir3,typoN,dir2,otypo2"
	case group:
		return "hint,pkg,typo1,typo2,swap2,dir3"
	case focused && effort == nameguess.EffortFull:
		return "pkg,typo1,typo2,typoN,swap2,dir3,dir2,otypo2"
	case focused:
		return "pkg,typo1,typo2,typoN,swap2,dir3"
	case effort == nameguess.EffortFull:
		return "pkg,swap2,typo1,typo2,typoN,dir3,dir2,otypo2"
	default:
		return "pkg,typo1,typo2,typoN,swap2,dir3,dir2"
	}
}

// runner works through the strategies of one stage.
type runner struct {
	jr       *jobRun
	w        *world
	dir      string
	st       state
	foundF   *os.File
	targets  *targetSet
	kind     map[uint64]string
	known    map[uint64]bool
	found    map[uint64]bool
	nFound   map[string]int
	lastSave time.Time
	segStart time.Time
	badHits  int
	nTargets int
	mode     int
	accept   func(h uint64, name string) (string, bool)
}

func (r *runner) logf(f string, a ...any) { r.jr.logf(f, a...) }

func (r *runner) saveState(force bool) {
	if !force && time.Since(r.lastSave) < 30*time.Second {
		return
	}
	r.st.Seconds += time.Since(r.segStart).Seconds()
	r.segStart = time.Now()
	b, _ := json.MarshalIndent(r.st, "", " ")
	tmp := filepath.Join(r.dir, "state.json.tmp")
	if os.WriteFile(tmp, b, 0666) == nil {
		os.Rename(tmp, filepath.Join(r.dir, "state.json"))
	}
	r.lastSave = time.Now()
}

// hit records a checked name.
func (r *runner) hit(h uint64, phase, name string) {
	if r.known[h] || r.found[h] {
		return
	}
	kind := r.kind[h]
	if r.accept != nil {
		tier, ok := r.accept(h, name)
		if !ok {
			return
		}
		kind = tier
	}
	r.found[h] = true
	r.nFound[phase]++
	fmt.Fprintf(r.foundF, "%016x\t%s\t1\t%s\t%s\n", h, kind, phase, name)
	r.foundF.Sync()
	r.logf("FOUND [%s, %s] %016x = %s", kind, phase, h, name)
	jr := r.jr
	if r.mode != modeMurmur {
		jr.foundAll[h] = true
		jr.status.FoundOther++
		if f, err := os.OpenFile(filepath.Join(jr.dir, "found-thin.tsv"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0666); err == nil {
			fmt.Fprintf(f, "%s\t%08x\t%s\t%s\t%s\t\n", kind, h, name, "wide search", phase)
			f.Close()
		}
		if kind == "A" || kind == "B" {
			fmt.Fprintln(jr.thinF, name)
			jr.thinF.Sync()
		}
		jr.saveStatus(true)
		return
	}
	if !jr.foundAll[h] {
		jr.foundAll[h] = true
		if k := r.kind[h]; k == "file" || k == "package" {
			jr.status.FoundFiles++
			fmt.Fprintln(jr.namesF, name)
			jr.namesF.Sync()
		} else {
			jr.status.FoundOther++
		}
		jr.status.Recent = append(jr.status.Recent, name)
		if len(jr.status.Recent) > 12 {
			jr.status.Recent = jr.status.Recent[len(jr.status.Recent)-12:]
		}
		jr.saveStatus(true)
	}
}

func (r *runner) check(j *job, hits []uint64) error {
	for _, i := range hits {
		name := j.name(i)
		h := hashOf(r.mode, []byte(name))
		if !r.targets.has(h) {
			r.badHits++
			r.logf("WARNING: the GPU reported %q (candidate %d of %s) but its hash %016x is no target", name, i, j.label, h)
			if r.badHits > 20 {
				return fmt.Errorf("too many wrong GPU hits, stopping: the GPU results cannot be trusted")
			}
			continue
		}
		r.hit(h, j.phase, name)
	}
	return nil
}

func human(x float64) string {
	switch {
	case x >= 1e12:
		return fmt.Sprintf("%.2f trillion", x/1e12)
	case x >= 1e9:
		return fmt.Sprintf("%.2f billion", x/1e9)
	case x >= 1e6:
		return fmt.Sprintf("%.1f million", x/1e6)
	}
	return fmt.Sprintf("%.0f", x)
}

func dur(s float64) string {
	if s < 120 {
		return fmt.Sprintf("%.0f s", s)
	}
	if s < 7200 {
		return fmt.Sprintf("%.0f min", s/60)
	}
	return fmt.Sprintf("%.1f h", s/3600)
}

// selfTest plants known candidates in a fresh target set and checks that the backend finds
// exactly them, for each hash mode (murmur, thin, FNV), then reports the murmur speed.
func selfTest(mk func([]uint64, int) (backend, error), logf func(string, ...any)) (float64, string, error) {
	rng := rand.New(rand.NewSource(7))
	word := func() []byte {
		b := make([]byte, 1+rng.Intn(14))
		for i := range b {
			b[i] = "abcdefghijklmnopqrstuvwxyz0123456789"[rng.Intn(36)]
		}
		return b
	}
	mkList := func(n int, static bool) *list {
		l := &list{name: "test", static: static}
		for i := 0; i < n; i++ {
			l.items = append(l.items, word())
		}
		return l
	}
	// check plants nPlant candidates of j (the first, last and middle ones among them) and runs
	// the first n (all on the GPU; cpuN on the slow CPU backend).
	check := func(mode int, j *job, nPlant int, cpuN uint64) (float64, string, error) {
		hash := hashFunc(mode)
		total := j.total()
		want := map[uint64]bool{}
		var hs []uint64
		for len(want) < nPlant {
			i := uint64(rng.Int63n(int64(total)))
			if len(want) < 3 {
				i = []uint64{0, total - 1, total / 2}[len(want)]
			}
			want[i] = true
			hs = append(hs, hash([]byte(j.name(i))))
		}
		b, err := mk(hs, mode)
		if err != nil {
			return 0, "", err
		}
		defer b.close()
		n := total
		if strings.HasPrefix(b.name(), "CPU") {
			n = min(total, cpuN)
		}
		t0 := time.Now()
		hits, err := b.run(j, 0, n)
		if err != nil {
			return 0, "", err
		}
		el := time.Since(t0).Seconds()
		got := map[uint64]bool{}
		for _, i := range hits {
			got[hash([]byte(j.name(i)))] = true
		}
		missing, inRange := 0, 0
		for i := range want {
			if i >= n {
				continue
			}
			inRange++
			if !got[hash([]byte(j.name(i)))] {
				missing++
			}
		}
		planted := map[uint64]bool{}
		for _, h := range hs {
			planted[h] = true
		}
		wrong := 0
		for h := range got {
			if !planted[h] {
				wrong++
			}
		}
		if missing > 0 || wrong > 0 {
			return 0, "", fmt.Errorf("self test FAILED on %s (%s hashes): %d of %d planted names missed, %d hits", b.name(), modeName(mode), missing, inRange, len(hits))
		}
		return float64(n) / max(el, 1e-9), b.name(), nil
	}
	// murmur: a big job, also the speed test (the CPU backend is slow: a slice of it only)
	j := &job{phase: "selftest", label: "self test", parts: []*list{
		lit("content/fac_helldivers/test_folder/"), mkList(3, false), mkList(2000, true), lit("_"), mkList(3000, true), mkList(41, true)}}
	speed, name, err := check(modeMurmur, j, 200, 50_000_000)
	if err != nil {
		return 0, "", err
	}
	// thin and FNV: small jobs with fresh lists (static lists are uploaded per backend)
	for _, mode := range []int{modeThin, modeFNV} {
		js := &job{phase: "selftest", label: "self test", parts: []*list{
			mkList(4, false), lit("_"), mkList(300, true), lit("_"), mkList(200, true), mkList(11, true)}}
		if _, _, err := check(mode, js, 100, js.total()); err != nil {
			return 0, "", err
		}
	}
	logf("self test passed on %s: all planted names found (murmur, thin and FNV hashes), %.2f billion names/s", name, speed/1e9)
	return speed, name, nil
}

// modeName names a hash mode for messages.
func modeName(mode int) string {
	switch mode {
	case modeThin:
		return "thin"
	case modeFNV:
		return "FNV"
	}
	return "murmur"
}

type options struct {
	cpu      bool
	threads  int
	plan     bool
	phases   string
	vocab    int
	top3     int
	typoCap  float64
	bigVocab bool
	holdout  float64
}

func (jr *jobRun) backendMaker(o *options) func([]uint64, int) (backend, error) {
	return func(ts []uint64, mode int) (backend, error) {
		if !o.cpu {
			b, err := newGPUBackend(ts, mode)
			if err == nil {
				return b, nil
			}
			jr.logf("no usable NVIDIA GPU (%v): using the CPU instead, which is far slower", err)
			o.cpu = true
		}
		return &cpuBackend{t: newTargetSet(ts), threads: o.threads, mode: mode}, nil
	}
}

// runStage works through one stage. It returns true when it was stopped before the end.
func (jr *jobRun) runStage(w *world, sg *stage, o *options, mk func([]uint64, int) (backend, error)) (bool, error) {
	runDir := filepath.Join(jr.dir, "run-"+sg.id)
	os.MkdirAll(runDir, 0777)
	r := &runner{jr: jr, w: w, dir: runDir, kind: map[uint64]string{}, known: map[uint64]bool{}, found: map[uint64]bool{}, nFound: map[string]int{},
		mode: sg.mode, accept: sg.accept}
	if sg.mode == modeMurmur {
		for h := range w.knownName {
			r.known[h] = true
		}
	}
	var targets []uint64
	cnt := map[string]int{}
	addT := func(h uint64, k string) {
		if r.known[h] || r.kind[h] != "" {
			return
		}
		if sg.focus != nil && !sg.focus[h] {
			return
		}
		r.kind[h] = k
		cnt[k]++
		targets = append(targets, h)
	}
	if sg.targets != nil {
		ts := make([]uint64, 0, len(sg.targets))
		for h := range sg.targets {
			ts = append(ts, h)
		}
		sort.Slice(ts, func(i, k int) bool { return ts[i] < ts[k] })
		for _, h := range ts {
			addT(h, sg.targets[h])
		}
	} else {
		for h := range w.fileNames {
			addT(h, "file")
		}
		for _, a := range w.archOrder {
			addT(a, "package")
		}
	}
	if len(targets) == 0 {
		jr.logf("%s: nothing to guess (every target is named already)", sg.label)
		return false, nil
	}
	names := w.names
	if sg.names != nil {
		names = sg.names
	}
	var nearDirs []string
	if sg.focus != nil {
		// Only known names from the archives that hold the targets, and those archives' folders.
		near := map[string]bool{}
		for _, a := range w.archOrder {
			has := false
			for _, f := range w.archives[a] {
				if sg.focus[f] {
					has = true
					break
				}
			}
			if !has {
				continue
			}
			for _, f := range w.archives[a] {
				if s, ok := w.knownName[f]; ok {
					near[s] = true
				}
			}
		}
		dirs := map[string]bool{}
		for s := range near {
			if i := strings.LastIndexByte(s, '/'); i > 0 {
				dirs[s[:i]] = true
			}
		}
		if sg.group != nil {
			for _, d := range sg.group.Folders {
				dirs[d] = true
			}
		}
		var fn []string
		for _, s := range names {
			if i := strings.LastIndexByte(s, '/'); near[s] || (i > 0 && dirs[s[:i]]) {
				fn = append(fn, s)
			}
		}
		for d := range dirs {
			nearDirs = append(nearDirs, d)
		}
		sort.Slice(nearDirs, func(i, k int) bool { return w.hot[nearDirs[i]] > w.hot[nearDirs[k]] })
		jr.logf("%s: %d targets; %d known names in their archives and folders (of %d)", sg.label, len(targets), len(fn), len(names))
		names = fn
	}
	r.targets = newTargetSet(targets)
	r.nTargets = len(targets)
	jr.status.Targets = len(targets)
	outside := w.outside
	if sg.mode != modeMurmur {
		outside = nil // the wide 32-bit search keeps its size (and chance matches) small
	}
	if sg.group != nil {
		outside = append(append([]string{}, sg.group.Words...), outside...)
	}
	k := buildKnowledge(names, w.hot, w.words, outside, o.vocab, sg.top, o.top3)
	for _, n := range w.names {
		if i := strings.LastIndexByte(n, '/'); i > 0 {
			k.allDirs = append(k.allDirs, n[:i])
		}
	}
	k.allDirs = uniqSorted(k.allDirs)
	k.typoCap = o.typoCap
	if sg.group != nil {
		k.setHints(sg.group.Words, sg.group.Folders, nearDirs, 3000)
		jr.logf("%s: %d hint words (with misspellings and plurals), %d likely folders", sg.label, len(k.hints.items), len(k.hintDirs))
	}
	if o.bigVocab || sg.focus != nil {
		seen := map[string]bool{}
		for _, it := range k.vocab.items {
			seen[string(it)] = true
		}
		for _, it := range k.typoAll.items {
			if !seen[string(it)] {
				k.vocab.items = append(k.vocab.items, it)
			}
		}
	}
	jr.logf("%s: targets %d unnamed files, %d unnamed packages. Vocabulary %d words, top list %d, short top list %d, %d folders",
		sg.label, cnt["file"], cnt["package"], len(k.vocab.items), len(k.top.items), len(k.top3.items), len(k.dirs))

	phases := sg.phases
	if o.phases != "" {
		phases = o.phases
	}
	if strings.Contains(","+phases+",", ",pkg,") && sg.mode == modeMurmur {
		k.pkgModel = learnPkgModel(w)
		k.pkgs = pkgContexts(w, func(h uint64) bool { return r.kind[h] != "" })
		k.pkgWords3 = jr.job.Effort == nameguess.EffortFull
		jr.logf("%s: package-based guessing: %d packages hold targets; naming patterns learned for %d file types (pkg-model.txt)", sg.label, len(k.pkgs), len(k.pkgModel.n))
		os.WriteFile(filepath.Join(runDir, "pkg-model.txt"), []byte(k.pkgModel.describe(typeName)), 0666)
	}
	var strats []strategy
	for _, id := range strings.Split(phases, ",") {
		switch strings.TrimSpace(id) {
		case "swap2":
			strats = append(strats, strategy{"swap2", "known name with two words changed (top words)", k.swap2})
		case "dir2":
			strats = append(strats, strategy{"dir2", "folder + two free words (whole vocabulary)", k.dir2})
		case "typo2":
			strats = append(strats, strategy{"typo2", "known name with one own word misspelled and one word changed", k.typo2})
		case "typo1":
			strats = append(strats, strategy{"typo1", "known name with one word changed from the misspelling list", k.typo1})
		case "otypo2":
			strats = append(strats, strategy{"otypo2", "known name with two words changed: misspelled outside word + short top list", k.otypo2})
		case "typoN":
			strats = append(strats, strategy{"typoN", "known path with any number of words misspelled at once", k.typoN})
		case "dir3":
			strats = append(strats, strategy{"dir3", "folder + three free words (short top list)", k.dir3})
		case "hint":
			strats = append(strats, strategy{"hint", "names built around the group's hint words", k.hint})
		case "pkg":
			strats = append(strats, strategy{"pkg", "names from the named files in the same package", k.pkg})
		default:
			return false, fmt.Errorf("unknown strategy %q", id)
		}
	}
	// Plan: count the work.
	var grand float64
	work := make([]float64, len(strats))
	for i, s := range strats {
		jobs := 0
		s.gen(func(j *job) bool { work[i] += float64(j.total()); jobs++; return true })
		grand += work[i]
		jr.logf("plan: %-7s %s: %d jobs, %s candidates, about %s", s.id, s.desc, jobs, human(work[i]), dur(work[i]/w.speed))
	}
	space := 18446744073709551616.0
	if sg.mode != modeMurmur {
		space = 4294967296.0
	}
	jr.logf("plan: %s: %s candidates, about %s at full speed; expected chance matches %.3f", sg.label, human(grand), dur(grand/w.speed),
		grand*float64(len(targets))/space)
	if o.plan {
		return false, nil
	}

	if b, err := os.ReadFile(filepath.Join(runDir, "state.json")); err == nil {
		json.Unmarshal(b, &r.st)
		if r.st.Phases != phases {
			jr.logf("note: this stage was started with strategies %s, now %s; positions are by order", r.st.Phases, phases)
		}
		jr.logf("%s: resuming at strategy %d, job %d (%s guesses so far)", sg.label, r.st.Phase+1, r.st.Job, human(r.st.Guesses))
	}
	r.st.Phases = phases
	for _, l := range nameguess.ReadLines(filepath.Join(runDir, "found.txt")) {
		p := strings.SplitN(l, "\t", 5)
		if len(p) == 5 {
			if h, err := strconv.ParseUint(p[0], 16, 64); err == nil && hashOf(sg.mode, []byte(p[4])) == h {
				r.found[h] = true
			}
		}
	}
	var err error
	r.foundF, err = os.OpenFile(filepath.Join(runDir, "found.txt"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0666)
	if err != nil {
		return false, err
	}
	defer r.foundF.Close()

	// Text from the settings tables, tried as names straight away (cheap, on the CPU).
	if sg.focus == nil && sg.mode == modeMurmur {
		for _, s := range w.tableStr {
			if strings.Contains(s, "/") {
				if h := murmur([]byte(s)); r.targets.has(h) {
					r.hit(h, "tables", s)
				}
			}
		}
	}

	b, err := mk(targets, sg.mode)
	if err != nil {
		return false, err
	}
	defer b.close()
	jr.status.Backend = b.name()
	jr.status.Phases = len(strats)
	jr.status.Total = grand
	r.segStart, r.lastSave = time.Now(), time.Now()
	stopped := false
	lastCtl, lastReport := time.Now(), time.Now()
	rate := w.speed
	doneBefore := 0.0
	for i := 0; i < r.st.Phase && i < len(work); i++ {
		doneBefore += work[i]
	}
	for si := r.st.Phase; si < len(strats) && !stopped; si++ {
		s := strats[si]
		if si != r.st.Phase {
			r.st.Phase, r.st.Job, r.st.Offset = si, 0, 0
		}
		jr.logf("%s, strategy %d/%d: %s (%s)", sg.label, si+1, len(strats), s.id, s.desc)
		jr.status.Phase, jr.status.PhaseIndex = s.id, si
		jn := -1
		var phaseGuesses, skipped float64
		t0 := time.Now()
		var runErr error
		s.gen(func(j *job) bool {
			jn++
			if jn < r.st.Job {
				skipped += float64(j.total())
				return true
			}
			total := j.total()
			for r.st.Offset < total {
				n := uint64(max(rate, 1e7)) // about one second of work per call
				t := time.Now()
				hits, err := b.run(j, r.st.Offset, n)
				if err != nil {
					runErr = err
					return false
				}
				el := time.Since(t).Seconds()
				done := min(n, total-r.st.Offset)
				r.st.Offset += done
				r.st.Guesses += float64(done)
				phaseGuesses += float64(done)
				if done == n && el > 0.05 {
					rate = 0.7*rate + 0.3*float64(n)/el
				}
				if err := r.check(j, hits); err != nil {
					runErr = err
					return false
				}
				if jr.duty < 100 {
					time.Sleep(time.Duration(el * float64(100-jr.duty) / float64(jr.duty) * float64(time.Second)))
				}
				if time.Since(lastCtl) > time.Second {
					lastCtl = time.Now()
					if jr.stopAsked || jr.readControl() {
						stopped = true
						return false
					}
				}
				jr.status.Done = doneBefore + skipped + phaseGuesses
				jr.status.Speed = rate * float64(jr.duty) / 100
				jr.saveStatus(false)
				if time.Since(lastReport) > 10*time.Minute {
					lastReport = time.Now()
					jr.logf("%s: job %d (%s), %s guesses in this strategy, %.1f billion/s, found so far: %v",
						s.id, jn+1, j.label, human(phaseGuesses), phaseGuesses/time.Since(t0).Seconds()/1e9, r.nFound)
				}
				r.saveState(false)
			}
			r.st.Job, r.st.Offset = jn+1, 0
			return true
		})
		if runErr != nil {
			r.saveState(true)
			return false, runErr
		}
		if !stopped {
			jr.logf("strategy %s finished: %s guesses in %s, names found: %d", s.id, human(phaseGuesses), dur(time.Since(t0).Seconds()), r.nFound[s.id])
			r.st.Phase, r.st.Job, r.st.Offset = si+1, 0, 0
			doneBefore += work[si]
		}
		r.saveState(true)
	}
	r.saveState(true)
	jr.logf("%s: %s guesses in %s. Found by strategy: %v", sg.label, human(r.st.Guesses), dur(r.st.Seconds), r.nFound)
	if w.hidden != nil {
		back := map[string]int{}
		n := 0
		for _, l := range nameguess.ReadLines(filepath.Join(runDir, "found.txt")) {
			p := strings.SplitN(l, "\t", 5)
			if len(p) == 5 {
				if h, err := strconv.ParseUint(p[0], 16, 64); err == nil && w.hidden[h] != "" {
					n++
					back[p[3]]++
				}
			}
		}
		jr.logf("holdout test: %d of %d hidden names found again (%.1f%%), by strategy: %v", n, len(w.hidden), 100*float64(n)/float64(max(1, len(w.hidden))), back)
	}
	return stopped, nil
}

func uniqSorted(ss []string) []string {
	sort.Strings(ss)
	out := ss[:0]
	for i, s := range ss {
		if i == 0 || s != ss[i-1] {
			out = append(out, s)
		}
	}
	return out
}

// jobProgress is job-progress.json: which stage the job is at.
type jobProgress struct {
	Stage    int
	Prepared bool
	Finished bool
}

func (jr *jobRun) loadProgress() jobProgress {
	var p jobProgress
	if b, err := os.ReadFile(filepath.Join(jr.dir, "job-progress.json")); err == nil {
		json.Unmarshal(b, &p)
	}
	return p
}

func (jr *jobRun) saveProgress(p jobProgress) {
	b, _ := json.MarshalIndent(p, "", " ")
	os.WriteFile(filepath.Join(jr.dir, "job-progress.json"), b, 0666)
}

// runJob prepares (once) and works through a job's stages.
func runJob(ctx context.Context, dir string, o *options) error {
	j, err := nameguess.LoadJob(dir)
	if err != nil {
		return err
	}
	jr := &jobRun{dir: dir, job: j, foundAll: map[uint64]bool{}, duty: max(1, min(100, j.Duty))}
	if j.Duty == 0 {
		jr.duty = 100
	}
	jr.logF, _ = os.OpenFile(filepath.Join(dir, "log.txt"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0666)
	defer jr.logF.Close()
	for _, l := range nameguess.ReadLines(filepath.Join(dir, "found-names.txt")) {
		jr.foundAll[murmur([]byte(l))] = true
		jr.status.FoundFiles++
	}
	jr.namesF, err = os.OpenFile(filepath.Join(dir, "found-names.txt"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0666)
	if err != nil {
		return err
	}
	defer jr.namesF.Close()
	if fi, _ := jr.namesF.Stat(); fi != nil && fi.Size() == 0 {
		fmt.Fprintln(jr.namesF, "# Names found by the Filediver name guesser (filediver-nameguess), job "+filepath.Base(dir)+".")
		fmt.Fprintln(jr.namesF, "# Found with tools by IveConqueredAllTheChippy (https://github.com/IveConqueredAllTheChippy).")
	}
	jr.thinF, err = os.OpenFile(filepath.Join(dir, "found-thin-names.txt"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0666)
	if err != nil {
		return err
	}
	defer jr.thinF.Close()
	if fi, _ := jr.thinF.Stat(); fi != nil && fi.Size() == 0 {
		fmt.Fprintln(jr.thinF, "// Thin names found by the Filediver name guesser (filediver-nameguess), job "+filepath.Base(dir)+", tiers A and B.")
		fmt.Fprintln(jr.thinF, "// Found with tools by IveConqueredAllTheChippy (https://github.com/IveConqueredAllTheChippy).")
	}
	fail := func(err error) error {
		jr.status.State, jr.status.Message = "error", err.Error()
		jr.saveStatus(true)
		jr.logf("error: %v", err)
		return err
	}
	jr.logf("filediver-nameguess %s, job %s (%s), %s", version, filepath.Base(dir), j.Label, lowPriority())
	if murmur([]byte("hello, world!")) != 0xd18abe154a2a9637 {
		return fail(fmt.Errorf("hash self test failed"))
	}
	go func() {
		<-ctx.Done()
		jr.stopAsked = true
	}()

	prog := jr.loadProgress()
	dataDir := filepath.Join(dir, "data")
	if !prog.Prepared {
		jr.status.State, jr.status.Message = "preparing", "reading the build's file tables"
		jr.saveStatus(true)
		if _, err := prepare(ctx, dir, j, jr.logf); err != nil {
			return fail(fmt.Errorf("preparing: %w", err))
		}
		nameguess.SaveJob(dir, j)
		prog.Prepared = true
		jr.saveProgress(prog)
	}
	w, err := loadWorld(dataDir, o.holdout)
	if err != nil {
		return fail(err)
	}

	// Stages: each group first (small and quick), then the main search.
	groups, err := nameguess.LoadGroups(filepath.Join(dir, "groups.txt"))
	if err != nil {
		return fail(fmt.Errorf("groups.txt: %w", err))
	}
	if j.Mode != nameguess.ModeFiles {
		return jr.runJob32(w, groups, o, prog, fail)
	}
	var stages []*stage
	for i := range groups {
		g := &groups[i]
		f := map[uint64]bool{}
		for _, h := range g.Hashes {
			f[h] = true
		}
		stages = append(stages, &stage{id: fmt.Sprintf("group-%d", i+1), label: "group \"" + g.Name + "\"", focus: f, group: g,
			phases: phasesFor(j.Effort, true, true), top: 20000})
	}
	switch j.Focus {
	case nameguess.FocusList:
		f := map[uint64]bool{}
		for _, h := range nameguess.ReadFocus(filepath.Join(dir, "focus.txt")) {
			f[h] = true
		}
		stages = append(stages, &stage{id: "main", label: fmt.Sprintf("the %d listed files", len(f)), focus: f, phases: phasesFor(j.Effort, false, true), top: 20000})
	case nameguess.FocusNone:
	default:
		stages = append(stages, &stage{id: "main", label: "every unnamed file", phases: phasesFor(j.Effort, false, false), top: 6000})
	}
	if len(stages) == 0 {
		return fail(fmt.Errorf("nothing to do: no groups and no main search"))
	}

	mk := jr.backendMaker(o)
	w.speed, jr.status.Backend, err = selfTest(mk, jr.logf)
	if err != nil {
		return fail(err)
	}
	jr.status.Stages = len(stages)
	for si := prog.Stage; si < len(stages); si++ {
		sg := stages[si]
		jr.status.State, jr.status.Message = "running", ""
		jr.status.Stage, jr.status.StageIndex = sg.label, si
		jr.status.Done, jr.status.Total = 0, 0
		jr.saveStatus(true)
		stopped, err := jr.runStage(w, sg, o, mk)
		if err != nil {
			return fail(err)
		}
		if stopped {
			jr.status.State, jr.status.Message = "stopped", "stopped; start it again to continue"
			jr.saveStatus(true)
			return nil
		}
		if !o.plan {
			prog.Stage = si + 1
			jr.saveProgress(prog)
		}
	}
	if o.plan {
		jr.status.State, jr.status.Message = "stopped", "plan only"
		jr.saveStatus(true)
		return nil
	}
	prog.Finished = true
	jr.saveProgress(prog)
	jr.status.State, jr.status.Message = "done", fmt.Sprintf("finished: %d names found", jr.status.FoundFiles)
	jr.saveStatus(true)
	jr.logf("job finished: %d file/package names found (found-names.txt)", jr.status.FoundFiles)
	return nil
}

func defaultJobsDir() string { return nameguess.JobsDir(filepath.Join(xdg.DataHome, "filediver")) }

func main() {
	jobDir := flag.String("job", "", "job folder to run or continue")
	jobsDir := flag.String("jobs", defaultJobsDir(), "folder of the job folders")
	gameDir := flag.String("game", "", "new job: game folder, its data folder, or a game version archive")
	build := flag.String("build", "", "new job: build label in the game version archive (default: newest)")
	focus := flag.String("focus", "", "new job: file of hashes to guess (first column hex); default every unnamed file")
	groups := flag.String("groups", "", "new job: target groups file (see package nameguess)")
	effort := flag.String("effort", nameguess.EffortQuick, "new job: quick or full")
	keyFile := flag.String("keyfile", os.Getenv("FILEDIVER_HD2_KEYFILE"), "new job: table key file (opens sealed settings tables; only the path is stored)")
	duty := flag.Int("duty", 100, "new job: percent of the time the GPU is kept busy (1-100)")
	mode := flag.String("mode", "", "new job: what to guess: files (default), thin (32-bit thin hashes) or wwise (sound event names; extra known event names are read from wwise-names.txt next to the -jobs folder)")
	o := &options{}
	flag.BoolVar(&o.cpu, "cpu", false, "use the CPU instead of the GPU (slow; for tests)")
	flag.IntVar(&o.threads, "threads", max(1, runtime.NumCPU()-4), "CPU threads for -cpu")
	flag.BoolVar(&o.plan, "plan", false, "only count each stage's work and the expected time")
	flag.StringVar(&o.phases, "phases", "", "override the strategies of every stage (pkg,swap2,typo1,typo2,typoN,dir2,dir3,otypo2,hint)")
	flag.Float64Var(&o.holdout, "holdout", 0, "test mode: hide this share of the known names (files mode: of the build's files; thin: of the thin names in use; wwise: of the named events) (e.g. 0.05) and report how many come back; use a separate -jobs folder")
	flag.IntVar(&o.vocab, "vocab", 0, "size of the whole vocabulary (0 = all words)")
	flag.IntVar(&o.top3, "top3", 2000, "size of the short top list (dir3)")
	flag.Float64Var(&o.typoCap, "typocap", 2e9, "typoN: most candidates per known name")
	flag.BoolVar(&o.bigVocab, "bigvocab", false, "add the misspelling list to the whole vocabulary (dir2)")
	testOnly := flag.Bool("selftest", false, "only run the self test and speed test")
	pause := flag.Bool("pause", true, "wait for Enter before closing the window at the end")
	flag.Parse()

	exit := func(code int) {
		if *pause {
			fmt.Println("\nPress Enter to close this window.")
			fmt.Scanln()
		}
		os.Exit(code)
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()

	if *testOnly {
		jr := &jobRun{}
		if _, _, err := selfTest(jr.backendMaker(o), jr.logf); err != nil {
			fmt.Println(err)
			exit(1)
		}
		exit(0)
	}

	dir := *jobDir
	if *gameDir != "" {
		j := &nameguess.Job{Version: 1, Created: time.Now(), GameDir: *gameDir, Build: *build, Focus: nameguess.FocusAll,
			Effort: *effort, Duty: *duty, KeyFile: *keyFile, Mode: strings.TrimPrefix(*mode, "files")}
		if j.Mode != nameguess.ModeFiles && j.Mode != nameguess.ModeThin && j.Mode != nameguess.ModeWwise {
			fmt.Println("unknown -mode", *mode)
			exit(2)
		}
		label := filepath.Base(filepath.Clean(*gameDir))
		if *build != "" {
			label = *build
		}
		var err error
		dir, err = nameguess.NewJobDir(*jobsDir, label)
		if err != nil {
			fmt.Println(err)
			exit(1)
		}
		if *focus != "" {
			if err := nameguess.WriteFocus(dir, nameguess.ReadFocus(*focus)); err != nil {
				fmt.Println(err)
				exit(1)
			}
			j.Focus = nameguess.FocusList
		}
		if *groups != "" {
			gs, err := nameguess.LoadGroups(*groups)
			if err == nil {
				err = nameguess.SaveGroups(filepath.Join(dir, "groups.txt"), gs)
			}
			if err != nil {
				fmt.Println(err)
				exit(1)
			}
		}
		if err := nameguess.SaveJob(dir, j); err != nil {
			fmt.Println(err)
			exit(1)
		}
		fmt.Println("new job:", dir)
	}
	if dir == "" {
		for _, d := range nameguess.ListJobs(*jobsDir) {
			if s, err := nameguess.LoadStatus(d); err != nil || s.State != "done" {
				dir = d
				break
			}
		}
		if dir == "" {
			fmt.Println("filediver-nameguess: the name guesser add-on of Filediver (HD2 tools fork).")
			fmt.Println()
			fmt.Println("No unfinished job in", *jobsDir)
			fmt.Println("Start one from Filediver (Tools > Name Guesser), or:")
			fmt.Println("  filediver-nameguess -game \"C:\\...\\Helldivers 2\" [-effort full] [-groups groups.txt] [-keyfile my.hd2key]")
			fmt.Println("  filediver-nameguess -job <job folder>")
			fmt.Println()
			flag.PrintDefaults()
			exit(0)
		}
		fmt.Println("continuing job", dir)
	}
	if err := runJob(ctx, dir, o); err != nil {
		exit(1)
	}
	exit(0)
}
