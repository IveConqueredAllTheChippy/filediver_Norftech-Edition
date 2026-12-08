// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package gamestats

import (
	"bufio"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// WriteCatalogue saves a catalogue as tab-separated text:
//
//	C <build>
//	I <item> <group> <sub> <name>
//	P <item> <section> <key> <label> <value> <guessed 0/1> <comment>
func WriteCatalogue(w io.Writer, c *Catalogue) error {
	bw := bufio.NewWriter(w)
	fmt.Fprintf(bw, "C\t%s\n", clean(c.Build))
	for _, it := range c.Items {
		fmt.Fprintf(bw, "I\t%s\t%s\t%s\t%s\n", clean(it.Key), clean(it.Group), clean(it.Sub), clean(it.Name))
		for _, p := range it.Props {
			g := "0"
			if p.Guessed {
				g = "1"
			}
			fmt.Fprintf(bw, "P\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n", clean(it.Key), clean(p.Section), clean(p.Key), clean(p.Label), clean(p.Value), g, clean(p.Comment))
		}
	}
	return bw.Flush()
}

func clean(s string) string {
	return strings.NewReplacer("\t", " ", "\n", " ", "\r", "").Replace(s)
}

// ReadCatalogue loads a catalogue written by WriteCatalogue.
func ReadCatalogue(r io.Reader) (*Catalogue, error) {
	c := &Catalogue{}
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	byKey := map[string]*Item{}
	for sc.Scan() {
		f := strings.Split(sc.Text(), "\t")
		switch f[0] {
		case "C":
			if len(f) > 1 {
				c.Build = f[1]
			}
		case "I":
			if len(f) < 5 {
				continue
			}
			it := &Item{Key: f[1], Group: f[2], Sub: f[3], Name: f[4]}
			c.Items = append(c.Items, it)
			byKey[it.Key] = it
		case "P":
			if len(f) < 8 {
				continue
			}
			it := byKey[f[1]]
			if it == nil {
				continue
			}
			p := Prop{Section: f[2], Key: f[3], Label: f[4], Value: f[5], Guessed: f[6] == "1", Comment: f[7]}
			p.Num, p.IsNum = parseNum(p.Value)
			it.Props = append(it.Props, p)
		}
	}
	rekeyStratagems(c.Items)
	return c, sc.Err()
}

func parseNum(s string) (float64, bool) {
	switch s {
	case "true":
		return 1, true
	case "false":
		return 0, true
	}
	f, err := strconv.ParseFloat(s, 64)
	return f, err == nil
}

// PropID is a prop's identity across builds.
func PropID(item string, p *Prop) string { return item + "\x1f" + StatID(p.Section, p.Key) }

// StatID identifies a stat inside an item across builds. It leaves out the
// section title, which can change when unnamed enum values are renumbered
// ("Explosion: #193" -> "#205"); key stats repeat a key from the full lists,
// so they get their own prefix.
func StatID(section, key string) string {
	if section == KeyStats {
		return "K\x1f" + key
	}
	return key
}

// History holds the catalogues of many builds compactly: each prop's value runs.
//
// Text form (tab-separated):
//
//	B <index> <label>                          builds, oldest first
//	I <item> <from> <group> <sub> <name>       item as of build <from> ("-" group: absent)
//	P <id> <item> <section> <key> <label> <guessed> <comment>
//	V <id> <from> <value>                      value from build <from> on ("\x7f" absent)
type History struct {
	Builds []string
	Items  map[string][]ItemRun
	Props  []*HistProp
	order  map[string][]int // item -> prop indexes in display order
	idx    map[string]int   // prop id -> index (built by Add)
}

// ItemRun is an item's naming from build From on.
type ItemRun struct {
	From             int
	Group, Sub, Name string // Group "" = absent
}

// HistProp is one prop across builds.
type HistProp struct {
	Item, Section, Key, Label, Comment string
	Guessed                            bool
	Runs                               []ValueRun
}

// ValueRun is a value from build From on; Absent marks builds without the prop.
type ValueRun struct {
	From   int
	Value  string
	Absent bool
}

const absentMark = "\x7f"

// NewHistory returns an empty history.
func NewHistory() *History {
	return &History{Items: map[string][]ItemRun{}, order: map[string][]int{}}
}

// Add appends the next build's catalogue (call oldest first).
func (h *History) Add(c *Catalogue) {
	bi := len(h.Builds)
	h.Builds = append(h.Builds, c.Build)
	if h.idx == nil {
		h.idx = map[string]int{}
		for i, p := range h.Props {
			h.idx[p.Item+"\x1f"+StatID(p.Section, p.Key)] = i
		}
	}
	idx := h.idx
	seenItem := map[string]bool{}
	seenProp := map[int]bool{}
	for _, it := range c.Items {
		seenItem[it.Key] = true
		runs := h.Items[it.Key]
		if n := len(runs); n == 0 || runs[n-1].Group != it.Group || runs[n-1].Sub != it.Sub || runs[n-1].Name != it.Name {
			h.Items[it.Key] = append(runs, ItemRun{bi, it.Group, it.Sub, it.Name})
		}
		for pi := range it.Props {
			p := &it.Props[pi]
			id := PropID(it.Key, p)
			i, ok := idx[id]
			if !ok {
				i = len(h.Props)
				hp := &HistProp{Item: it.Key, Section: p.Section, Key: p.Key}
				if bi > 0 {
					hp.Runs = append(hp.Runs, ValueRun{From: 0, Absent: true})
				}
				h.Props = append(h.Props, hp)
				idx[id] = i
				h.order[it.Key] = append(h.order[it.Key], i)
			}
			hp := h.Props[i]
			hp.Section, hp.Label, hp.Comment, hp.Guessed = p.Section, p.Label, p.Comment, p.Guessed
			seenProp[i] = true
			if n := len(hp.Runs); n == 0 || hp.Runs[n-1].Absent || hp.Runs[n-1].Value != p.Value {
				hp.Runs = append(hp.Runs, ValueRun{From: bi, Value: p.Value})
			}
		}
	}
	for key, runs := range h.Items {
		if !seenItem[key] && runs[len(runs)-1].Group != "" {
			h.Items[key] = append(runs, ItemRun{From: bi})
		}
	}
	for i, hp := range h.Props {
		if !seenProp[i] && len(hp.Runs) > 0 && !hp.Runs[len(hp.Runs)-1].Absent {
			hp.Runs = append(hp.Runs, ValueRun{From: bi, Absent: true})
		}
	}
}

// valueAt returns the run in force at build b.
func runAt[T any](runs []T, from func(T) int, b int) (T, bool) {
	var zero T
	lo := -1
	for i, r := range runs {
		if from(r) <= b {
			lo = i
		} else {
			break
		}
	}
	if lo < 0 {
		return zero, false
	}
	return runs[lo], true
}

// Catalogue rebuilds build b's catalogue.
func (h *History) Catalogue(b int) *Catalogue {
	if b < 0 || b >= len(h.Builds) {
		return nil
	}
	c := &Catalogue{Build: h.Builds[b]}
	keys := make([]string, 0, len(h.Items))
	for k := range h.Items {
		keys = append(keys, k)
	}
	for _, k := range keys {
		ir, ok := runAt(h.Items[k], func(r ItemRun) int { return r.From }, b)
		if !ok || ir.Group == "" {
			continue
		}
		it := &Item{Key: k, Group: ir.Group, Sub: ir.Sub, Name: ir.Name}
		for _, pi := range h.order[k] {
			hp := h.Props[pi]
			vr, ok := runAt(hp.Runs, func(r ValueRun) int { return r.From }, b)
			if !ok || vr.Absent {
				continue
			}
			p := Prop{Section: hp.Section, Key: hp.Key, Label: hp.Label, Value: vr.Value, Comment: hp.Comment, Guessed: hp.Guessed}
			p.Num, p.IsNum = parseNum(p.Value)
			it.Props = append(it.Props, p)
		}
		c.Items = append(c.Items, it)
	}
	SortItems(c.Items)
	return c
}

// Write saves the history as text.
func (h *History) Write(w io.Writer) error {
	bw := bufio.NewWriter(w)
	fmt.Fprintln(bw, "# gamestats history v1")
	for i, b := range h.Builds {
		fmt.Fprintf(bw, "B\t%d\t%s\n", i, clean(b))
	}
	for k, runs := range h.Items {
		for _, r := range runs {
			g := r.Group
			if g == "" {
				g = "-"
			}
			fmt.Fprintf(bw, "I\t%s\t%d\t%s\t%s\t%s\n", clean(k), r.From, clean(g), clean(r.Sub), clean(r.Name))
		}
	}
	// Props in item order so reading keeps the display order.
	items := make([]string, 0, len(h.order))
	for k := range h.order {
		items = append(items, k)
	}
	id := 0
	for _, k := range items {
		for _, pi := range h.order[k] {
			hp := h.Props[pi]
			g := "0"
			if hp.Guessed {
				g = "1"
			}
			fmt.Fprintf(bw, "P\t%d\t%s\t%s\t%s\t%s\t%s\t%s\n", id, clean(hp.Item), clean(hp.Section), clean(hp.Key), clean(hp.Label), g, clean(hp.Comment))
			for _, r := range hp.Runs {
				v := clean(r.Value)
				if r.Absent {
					v = absentMark
				}
				fmt.Fprintf(bw, "V\t%d\t%d\t%s\n", id, r.From, v)
			}
			id++
		}
	}
	return bw.Flush()
}

// ReadHistory loads a history written by Write.
func ReadHistory(r io.Reader) (*History, error) {
	h := NewHistory()
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	var cur *HistProp
	for sc.Scan() {
		line := sc.Text()
		if line == "" || line[0] == '#' {
			continue
		}
		f := strings.Split(line, "\t")
		switch f[0] {
		case "B":
			if len(f) >= 3 {
				h.Builds = append(h.Builds, f[2])
			}
		case "I":
			if len(f) < 6 {
				continue
			}
			from, _ := strconv.Atoi(f[2])
			g := f[3]
			if g == "-" {
				g = ""
			}
			h.Items[f[1]] = append(h.Items[f[1]], ItemRun{From: from, Group: g, Sub: f[4], Name: f[5]})
		case "P":
			if len(f) < 8 {
				continue
			}
			cur = &HistProp{Item: f[2], Section: f[3], Key: f[4], Label: f[5], Guessed: f[6] == "1", Comment: f[7]}
			h.order[cur.Item] = append(h.order[cur.Item], len(h.Props))
			h.Props = append(h.Props, cur)
		case "V":
			if cur == nil || len(f) < 4 {
				continue
			}
			from, _ := strconv.Atoi(f[2])
			v := ValueRun{From: from, Value: f[3]}
			if f[3] == absentMark {
				v = ValueRun{From: from, Absent: true}
			}
			cur.Runs = append(cur.Runs, v)
		}
	}
	return h, sc.Err()
}

// Find returns a prop's history (nil if unknown).
func (h *History) Find(item, section, key string) *HistProp {
	if h.idx == nil {
		h.idx = map[string]int{}
		for i, p := range h.Props {
			h.idx[p.Item+"\x1f"+StatID(p.Section, p.Key)] = i
		}
	}
	if i, ok := h.idx[item+"\x1f"+StatID(section, key)]; ok {
		return h.Props[i]
	}
	return nil
}

// Index returns the position of a build label, or -1.
func (h *History) Index(label string) int {
	for i, b := range h.Builds {
		if b == label {
			return i
		}
	}
	return -1
}
