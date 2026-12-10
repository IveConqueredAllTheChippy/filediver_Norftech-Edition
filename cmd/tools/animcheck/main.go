// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

// Command animcheck decodes every .animation of one or more builds and checks
// what the decoder makes of each clip, so decoder changes and game updates
// that break clips show up as a diff.
//
//	animcheck -store <archive> -builds 2024-02-08,2026-12-08 -out <dir> [-baseline <dir>]
//	animcheck -data <game data dir> -label live -out <dir>
//
// -store defaults to the FD_ARCHIVE environment variable.
//
// For each build it writes <out>/<build>.tsv with one line per clip:
//
//	name  content-hash  size  status  details
//
// status is "ok" or a comma-separated list of check names (see checks below).
// A clip stored twice (the second copy with a zero size field, which is how
// every build since launch stores them) counts as ok.
//
// <out>/summary.md then lists, per build, the counts per check; across builds,
// the clips whose content changed and whose status got worse; and, with
// -baseline (an earlier -out directory, e.g. from before a decoder change),
// the clips whose status differs for the same content: decoder regressions
// and fixes.
package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"flag"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/xypwn/filediver/app"
	"github.com/xypwn/filediver/hashes"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/animation"
)

var typeAnim = stingray.Sum("animation")

// Result is the check result for one clip in one build.
type Result struct {
	Name    string // known name or 0x hash
	Content string // SHA-1 prefix of the clip bytes
	Size    int
	Checks  []string // failed checks; empty: ok
	Details []string
}

func (r Result) Status() string {
	if len(r.Checks) == 0 {
		return "ok"
	}
	return strings.Join(r.Checks, ",")
}

// Check decodes one clip and runs every check on it.
func Check(b []byte) (checks, details []string) {
	fail := func(c, d string) {
		if !slices.Contains(checks, c) {
			checks = append(checks, c)
		}
		details = append(details, d)
	}
	r := bytes.NewReader(b)
	a, err := animation.LoadAnimation(r)
	if err != nil {
		fail("decode-error", err.Error())
		return
	}
	n := len(b) - r.Len()
	switch {
	case n == len(b):
	case 2*n == len(b) && isCopy(b, n):
		// stored twice: fine
	default:
		fail("trailing-bytes", fmt.Sprintf("decoder read %d of %d bytes", n, len(b)))
	}
	h := a.Header
	if h.Size != 0 && int(h.Size) != len(b) {
		fail("size-field", fmt.Sprintf("header size %d, file %d", h.Size, len(b)))
	}
	if !(h.AnimationLength >= 0) || h.AnimationLength > 3600 {
		fail("bad-length", fmt.Sprintf("length %v", h.AnimationLength))
	}
	nan := 0
	for _, t := range h.InitialTransforms {
		if t.IsAdditive() {
			nan++
		}
	}
	if nan > 0 && nan < int(h.BoneCount) {
		fail("mixed-additive", fmt.Sprintf("%d of %d bones additive", nan, h.BoneCount))
	}
	type key struct {
		bone uint16
		typ  animation.EntryType
		sub  uint16
	}
	last := map[key]uint32{}
	var badBone, late, unsorted, badQuat, notFinite int
	var maxT float32
	for _, en := range a.Entries {
		bone := en.Header.Bone()
		if uint32(bone) >= h.BoneCount {
			badBone++
		}
		t := en.Header.TimeMS()
		if en.Header.Type() == animation.EntryTypeExtended && en.Header.Subtype() == animation.EntrySubtypeTimestamp {
			// timestamp markers carry no transform and may lie past the end of the clip
			continue
		}
		if f := float32(t) / 1000; f > h.AnimationLength+0.05 {
			late++
			maxT = max(maxT, f)
		}
		k := key{bone, en.Header.Type(), 0}
		if k.typ == animation.EntryTypeExtended {
			k.sub = uint16(en.Header.Subtype())
			if en.Header.Subtype() == animation.EntrySubtypeHashFloat {
				k.bone = uint16(en.Header.UncompressedBone) // track index
			}
		}
		if p, ok := last[k]; ok && t < p {
			unsorted++
		}
		last[k] = t
		typ, sub := en.Header.Type(), en.Header.Subtype()
		switch {
		case typ == animation.EntryTypeRotation || sub == animation.EntrySubtypeRotation:
			if q, err := en.Rotation(); err == nil {
				l := math.Sqrt(float64(q.W*q.W + q.V.Dot(q.V)))
				if math.IsNaN(l) || math.IsInf(l, 0) {
					notFinite++
				} else if math.Abs(l-1) > 0.02 {
					badQuat++
				}
			}
		case typ == animation.EntryTypePosition || sub == animation.EntrySubtypePosition:
			if v, err := en.Position(); err == nil && !finite(v[:]) {
				notFinite++
			}
		case typ == animation.EntryTypeScale || sub == animation.EntrySubtypeScale:
			// an additive bone's scale may be NaN (see the initial transforms above); a clip
			// without initial transforms has no additive bones
			additive := len(h.InitialTransforms) > 0 && h.InitialTransforms[min(int(bone), len(h.InitialTransforms)-1)].IsAdditive()
			if v, err := en.Scale(); err == nil && !finite(v[:]) && !additive {
				notFinite++
			}
		}
	}
	if badBone > 0 {
		fail("bone-range", fmt.Sprintf("%d keys with bone >= %d", badBone, h.BoneCount))
	}
	if late > 0 {
		fail("keys-past-end", fmt.Sprintf("%d keys up to %.3fs, length %.3fs", late, maxT, h.AnimationLength))
	}
	if unsorted > 0 {
		fail("unsorted-keys", fmt.Sprintf("%d keys earlier than the previous one", unsorted))
	}
	if badQuat > 0 {
		fail("bad-rotation", fmt.Sprintf("%d rotations not unit length", badQuat))
	}
	if notFinite > 0 {
		fail("not-finite", fmt.Sprintf("%d NaN/Inf values", notFinite))
	}
	return
}

func finite(v []float32) bool {
	for _, f := range v {
		if math.IsNaN(float64(f)) || math.IsInf(float64(f), 0) {
			return false
		}
	}
	return true
}

// isCopy reports whether b[n:] repeats b[:n], ignoring the header size field (bytes 12..16).
func isCopy(b []byte, n int) bool {
	t := b[n:]
	for i := range t {
		if i >= 12 && i < 16 {
			continue
		}
		if t[i] != b[i] {
			return false
		}
	}
	return true
}

func checkDir(dd *stingray.DataDir, nm map[stingray.Hash]string) []Result {
	var out []Result
	for id := range dd.Files {
		if id.Type != typeAnim {
			continue
		}
		name, ok := nm[id.Name]
		if !ok {
			name = id.Name.String()
		}
		b, err := dd.Read(id, stingray.DataMain)
		if err != nil {
			out = append(out, Result{Name: name, Content: "-", Checks: []string{"read-error"}, Details: []string{err.Error()}})
			continue
		}
		sum := sha1.Sum(b)
		c, d := Check(b)
		out = append(out, Result{Name: name, Content: hex.EncodeToString(sum[:6]), Size: len(b), Checks: c, Details: d})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func writeTSV(path string, rs []Result) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	w := bufio.NewWriter(f)
	fmt.Fprintln(w, "# name\tcontent\tsize\tstatus\tdetails")
	for _, r := range rs {
		fmt.Fprintf(w, "%s\t%s\t%d\t%s\t%s\n", r.Name, r.Content, r.Size, r.Status(), strings.Join(r.Details, "; "))
	}
	if err := w.Flush(); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

func readTSV(path string) (map[string]Result, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	m := map[string]Result{}
	for _, l := range strings.Split(string(b), "\n") {
		l = strings.TrimRight(l, "\r")
		if l == "" || l[0] == '#' {
			continue
		}
		f := strings.SplitN(l, "\t", 5)
		if len(f) < 4 {
			continue
		}
		r := Result{Name: f[0], Content: f[1]}
		fmt.Sscan(f[2], &r.Size)
		if f[3] != "ok" {
			r.Checks = strings.Split(f[3], ",")
		}
		if len(f) == 5 && f[4] != "" {
			r.Details = strings.Split(f[4], "; ")
		}
		m[r.Name] = r
	}
	return m, nil
}

type build struct {
	label   string
	results []Result
	err     error
}

func main() {
	store := flag.String("store", os.Getenv("FD_ARCHIVE"), "game version archive (default $FD_ARCHIVE)")
	builds := flag.String("builds", "", "comma-separated archived builds, oldest first")
	data := flag.String("data", "", "a game folder, its data folder or a version archive's newest build instead of -store/-builds (with -label)")
	label := flag.String("label", "data", "with -data: name for the results")
	out := flag.String("out", "", "output folder for <build>.tsv and summary.md")
	baseline := flag.String("baseline", "", "earlier output folder to compare with (same builds)")
	jobs := flag.Int("j", 2, "builds to check at once")
	flag.Parse()
	if *out == "" || (*data == "" && (*builds == "" || *store == "")) {
		flag.Usage()
		os.Exit(2)
	}
	if err := os.MkdirAll(*out, 0o755); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	nm := hashes.NameMap()
	ctx := context.Background()
	var bs []*build
	if *data != "" {
		b := &build{label: *label}
		dd, _, err := app.OpenDataSource(ctx, *data, "")
		if err == nil {
			b.results = checkDir(dd, nm)
		}
		b.err = err
		bs = append(bs, b)
	} else {
		for _, s := range strings.Split(*builds, ",") {
			bs = append(bs, &build{label: strings.TrimSpace(s)})
		}
		sem := make(chan struct{}, max(1, *jobs))
		var wg sync.WaitGroup
		for _, b := range bs {
			wg.Add(1)
			go func() {
				defer wg.Done()
				sem <- struct{}{}
				defer func() { <-sem }()
				dd, _, err := app.OpenArchivedDataDir(ctx, *store, b.label, nil)
				if err != nil {
					b.err = err
					return
				}
				b.results = checkDir(dd, nm)
				fmt.Fprintf(os.Stderr, "%s: %d clips\n", b.label, len(b.results))
			}()
		}
		wg.Wait()
	}
	for _, b := range bs {
		if b.err != nil {
			fmt.Fprintf(os.Stderr, "%s: %v\n", b.label, b.err)
			continue
		}
		if err := writeTSV(filepath.Join(*out, b.label+".tsv"), b.results); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}
	s := summary(bs, *baseline)
	if err := os.WriteFile(filepath.Join(*out, "summary.md"), []byte(s), 0o644); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Print(s)
}

func summary(bs []*build, baseline string) string {
	var w strings.Builder
	fmt.Fprintf(&w, "# animcheck\n\n## Per build\n\n| build | clips | ok | failing | checks |\n|---|---|---|---|---|\n")
	for _, b := range bs {
		if b.err != nil {
			fmt.Fprintf(&w, "| %s | error: %v | | | |\n", b.label, b.err)
			continue
		}
		count := map[string]int{}
		bad := 0
		for _, r := range b.results {
			if len(r.Checks) > 0 {
				bad++
			}
			for _, c := range r.Checks {
				count[c]++
			}
		}
		var cs []string
		for c, n := range count {
			cs = append(cs, fmt.Sprintf("%s %d", c, n))
		}
		sort.Strings(cs)
		fmt.Fprintf(&w, "| %s | %d | %d | %d | %s |\n", b.label, len(b.results), len(b.results)-bad, bad, strings.Join(cs, ", "))
	}
	// across builds: clips whose content changed and that now fail where they passed
	fmt.Fprintf(&w, "\n## Across builds\n\n")
	var prev *build
	for _, b := range bs {
		if b.err != nil {
			continue
		}
		if prev != nil {
			pm := map[string]Result{}
			for _, r := range prev.results {
				pm[r.Name] = r
			}
			added, removed, changed := 0, 0, 0
			var worse, better []string
			seen := map[string]bool{}
			for _, r := range b.results {
				seen[r.Name] = true
				p, ok := pm[r.Name]
				if !ok {
					added++
					continue
				}
				if p.Content != r.Content {
					changed++
				}
				switch {
				case len(p.Checks) == 0 && len(r.Checks) > 0:
					worse = append(worse, fmt.Sprintf("%s: %s (%s)", r.Name, r.Status(), strings.Join(r.Details, "; ")))
				case len(p.Checks) > 0 && len(r.Checks) == 0:
					better = append(better, r.Name+": was "+p.Status())
				}
			}
			for n := range pm {
				if !seen[n] {
					removed++
				}
			}
			fmt.Fprintf(&w, "### %s → %s\n\n%d added, %d removed, %d changed content; %d newly failing, %d newly passing\n\n", prev.label, b.label, added, removed, changed, len(worse), len(better))
			for _, l := range worse {
				fmt.Fprintf(&w, "- worse: %s\n", l)
			}
			for _, l := range better {
				fmt.Fprintf(&w, "- better: %s\n", l)
			}
			w.WriteString("\n")
		}
		prev = b
	}
	if baseline != "" {
		fmt.Fprintf(&w, "## Against baseline %s\n\n", baseline)
		for _, b := range bs {
			if b.err != nil {
				continue
			}
			base, err := readTSV(filepath.Join(baseline, b.label+".tsv"))
			if err != nil {
				fmt.Fprintf(&w, "- %s: no baseline (%v)\n", b.label, err)
				continue
			}
			var reg, fix []string
			for _, r := range b.results {
				p, ok := base[r.Name]
				if !ok || p.Content != r.Content || p.Status() == r.Status() {
					continue
				}
				l := fmt.Sprintf("%s: %s → %s", r.Name, p.Status(), r.Status())
				if len(r.Checks) > len(p.Checks) {
					reg = append(reg, l)
				} else {
					fix = append(fix, l)
				}
			}
			fmt.Fprintf(&w, "### %s\n\n%d regressions, %d fixes or changes\n\n", b.label, len(reg), len(fix))
			for _, l := range reg {
				fmt.Fprintf(&w, "- REGRESSION %s\n", l)
			}
			for _, l := range fix {
				fmt.Fprintf(&w, "- changed %s\n", l)
			}
			w.WriteString("\n")
		}
	}
	return w.String()
}
