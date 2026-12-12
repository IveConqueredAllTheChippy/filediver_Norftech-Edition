// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package gamestats

// Patch notes: the stats that changed between two builds, written out the way the
// community wiki's balance notes read ("Damage increased from 60 to 70"), as Markdown
// or as a self-contained HTML page that any browser opens.

import (
	"bufio"
	"fmt"
	"html"
	"io"
	"math"
	"strconv"
	"strings"
)

// Note kinds.
const (
	NoteChanged = iota // a stat's value changed
	NoteNewStat        // a stat the item did not have
)

// NoteLine is one changed stat of an item.
type NoteLine struct {
	Kind     int
	Section  string // "" for the item's key stats
	Label    string
	Old, New string
	Guessed  bool
	Trend    bool // numeric change: Up and Verdict are set
	Up       bool
	Verdict  int    // +1 better for the player, -1 worse, 0 unknown
	Percent  string // "+16.7%", "" when not numeric or old is 0
	Why      string // the reason for the verdict, if known
}

// NoteItem is one item in the notes.
type NoteItem struct {
	Key, Group, Sub, Name string
	Change                Change // Changed, Added or Removed
	Lines                 []NoteLine
}

// Patch is the notes between two builds.
type Patch struct {
	From, To                       string
	Items                          []NoteItem // in display order (group, sub, name)
	Changed, Added, Removed, Stats int
}

// Empty reports whether nothing changed.
func (p *Patch) Empty() bool { return len(p.Items) == 0 }

// PatchNotes lists what changed from old to cur, without the stats that are only new to an
// item (see PatchNotesOpts). New items list their key stats; removed
// items only their name. Stats that only disappeared are left out, as in the Game Stats
// window: they nearly always moved to a field whose name could not be carried over.
func PatchNotes(cur, old *Catalogue) *Patch { return PatchNotesOpts(cur, old, false) }

// PatchNotesOpts is PatchNotes; newStats also lists stats an existing item did not have
// before. Those are mostly fields a patch added to a table, not balance changes.
func PatchNotesOpts(cur, old *Catalogue, newStats bool) *Patch {
	p := &Patch{}
	if cur == nil || old == nil {
		return p
	}
	p.From, p.To = old.Build, cur.Build
	d := Compare(cur, old)
	items := append(append([]*Item{}, cur.Items...), d.Removed...)
	SortItems(items)
	for _, it := range items {
		ch := d.Items[it.Key]
		if ch == Same {
			continue
		}
		ni := NoteItem{Key: it.Key, Group: it.Group, Sub: it.Sub, Name: it.Name, Change: ch}
		if ni.Name == "" {
			ni.Name = it.Key
		}
		seen := map[string]bool{}
		for i := range it.Props {
			pr := &it.Props[i]
			var l NoteLine
			switch ch {
			case Added:
				if pr.Section != KeyStats {
					continue
				}
				l = NoteLine{Kind: NoteNewStat, Label: pr.Label, New: pr.Value, Guessed: pr.Guessed}
			case Changed:
				o, changed, isNew := d.Old(it.Key, pr)
				if !changed {
					continue
				}
				l = NoteLine{Kind: NoteChanged, Label: pr.Label, Old: o, New: pr.Value, Guessed: pr.Guessed}
				if isNew {
					if !newStats {
						continue
					}
					l.Kind, l.Old = NoteNewStat, ""
				} else if noLimit(o) || noLimit(pr.Value) {
					// 4294967295 and the like mean "no limit": not a number to compare
					l.Old, l.New = limitText(o), limitText(pr.Value)
				} else if up, verdict, ok := Trend(it.Group, pr, o); ok {
					l.Trend, l.Up, l.Verdict = true, up, verdict
					l.Percent = percent(o, pr.Value)
					if verdict != 0 {
						_, l.Why = PolarityOf(pr.Key, pr.Label)
					}
				}
				if pr.Section != KeyStats {
					l.Section = pr.Section
				}
			default:
				continue
			}
			// Key stats repeat values from the detailed sections: say each change once.
			dup := l.Label + "\x00" + l.Old + "\x00" + l.New
			if seen[dup] {
				continue
			}
			seen[dup] = true
			ni.Lines = append(ni.Lines, l)
		}
		switch ch {
		case Changed:
			if len(ni.Lines) == 0 {
				continue
			}
			p.Changed++
		case Added:
			p.Added++
		case Removed:
			p.Removed++
		}
		p.Stats += len(ni.Lines)
		p.Items = append(p.Items, ni)
	}
	return p
}

// noLimit reports whether v is the largest 32-bit value (or -1), which the tables use for
// "unlimited" (uses, magazines).
func noLimit(v string) bool {
	return v == "4294967295" || v == "2147483647" || v == "-1"
}

func limitText(v string) string {
	if noLimit(v) {
		return "unlimited"
	}
	return v
}

func percent(old, cur string) string {
	o, err1 := strconv.ParseFloat(strings.TrimLeft(old, "×+"), 64)
	n, err2 := strconv.ParseFloat(strings.TrimLeft(cur, "×+"), 64)
	if err1 != nil || err2 != nil || o == 0 || math.IsInf(o, 0) || math.IsNaN(o) {
		return ""
	}
	v := (n - o) / math.Abs(o) * 100
	s := strconv.FormatFloat(math.Round(v*10)/10, 'f', -1, 64)
	if v > 0 {
		s = "+" + s
	}
	return s + "%"
}

// PatchRange lists the notes of every build from build index from+1 to to (each against
// the one before it), newest first, leaving out builds where nothing changed. cat returns
// a build's catalogue (with or without unnamed stats, as the caller wants).
func PatchRange(from, to int, newStats bool, cat func(i int) *Catalogue) []*Patch {
	var out []*Patch
	if from > to {
		from, to = to, from
	}
	next := cat(to)
	for i := to - 1; i >= from; i-- {
		prev := cat(i)
		if p := PatchNotesOpts(next, prev, newStats); !p.Empty() {
			out = append(out, p)
		}
		next = prev
	}
	return out
}

// Sentence is a line's change in words, without the section: "Damage increased from 60
// to 70 (+16.7%)".
func (l *NoteLine) Sentence() string {
	lbl := l.Label
	if l.Guessed {
		lbl += " (?)"
	}
	switch {
	case l.Kind == NoteNewStat:
		return fmt.Sprintf("%s: %s", lbl, l.New)
	case l.Trend:
		dir := "decreased"
		if l.Up {
			dir = "increased"
		}
		s := fmt.Sprintf("%s %s from %s to %s", lbl, dir, l.Old, l.New)
		if l.Percent != "" {
			s += " (" + l.Percent + ")"
		}
		return s
	case l.New == "true" && l.Old == "false":
		return lbl + ": now yes (was no)"
	case l.New == "false" && l.Old == "true":
		return lbl + ": now no (was yes)"
	}
	return fmt.Sprintf("%s changed from %s to %s", lbl, l.Old, l.New)
}

func verdictWord(v int) string {
	switch v {
	case 1:
		return "better"
	case -1:
		return "worse"
	}
	return ""
}

// itemNote is the heading note of an item: its sub-group and whether it is new or gone.
func itemNote(it *NoteItem) string {
	var parts []string
	if it.Sub != "" {
		parts = append(parts, it.Sub)
	}
	switch it.Change {
	case Added:
		parts = append(parts, "new")
	case Removed:
		parts = append(parts, "removed")
	}
	return strings.Join(parts, ", ")
}

// patchTitle names a patch: "Patch notes: 2026-12-01 → 2026-12-08".
func patchTitle(p *Patch) string { return p.From + " → " + p.To }

func summary(p *Patch) string {
	return fmt.Sprintf("%d items changed, %d new, %d removed; %d stat changes.", p.Changed, p.Added, p.Removed, p.Stats)
}

// groupsOf splits a patch's items by group, in display order.
func groupsOf(p *Patch) (names []string, by map[string][]*NoteItem) {
	by = map[string][]*NoteItem{}
	for i := range p.Items {
		it := &p.Items[i]
		if _, ok := by[it.Group]; !ok {
			names = append(names, it.Group)
		}
		by[it.Group] = append(by[it.Group], it)
	}
	return names, by
}

const notesFooter = "Read from the game's settings tables by Filediver (HD2 tools fork). " +
	"Stat names marked (?) were carried over from an older table layout and may be off. " +
	"Better/worse is for the player (an enemy getting stronger counts as worse)."

// WriteMarkdown writes patches as Markdown. title heads the file ("" for a default).
func WriteMarkdown(w io.Writer, title string, patches []*Patch) error {
	bw := bufio.NewWriter(w)
	if title == "" {
		title = "Patch notes"
	}
	fmt.Fprintf(bw, "# %s\n\n", mdEscape(title))
	if len(patches) == 0 {
		fmt.Fprintln(bw, "No stat changes.")
	}
	for _, p := range patches {
		if len(patches) > 1 {
			fmt.Fprintf(bw, "## %s\n\n", patchTitle(p))
		} else {
			fmt.Fprintf(bw, "Changes from build **%s** to **%s**.\n\n", p.From, p.To)
		}
		fmt.Fprintf(bw, "%s\n\n", summary(p))
		h := "##"
		if len(patches) > 1 {
			h = "###"
		}
		names, by := groupsOf(p)
		for _, g := range names {
			fmt.Fprintf(bw, "%s %s\n\n", h, mdEscape(g))
			for _, it := range by[g] {
				fmt.Fprintf(bw, "%s# %s", h, mdEscape(it.Name))
				if n := itemNote(it); n != "" {
					fmt.Fprintf(bw, " *(%s)*", mdEscape(n))
				}
				fmt.Fprint(bw, "\n\n")
				if it.Change == Removed {
					fmt.Fprint(bw, "- No longer in the game's tables.\n\n")
					continue
				}
				for i := range it.Lines {
					l := &it.Lines[i]
					fmt.Fprint(bw, "- ")
					if l.Section != "" {
						fmt.Fprintf(bw, "%s › ", mdEscape(l.Section))
					}
					fmt.Fprint(bw, mdEscape(l.Sentence()))
					if v := verdictWord(l.Verdict); v != "" {
						arrow := "▼"
						if l.Verdict > 0 {
							arrow = "▲"
						}
						fmt.Fprintf(bw, " %s *%s*", arrow, v)
					}
					if l.Kind == NoteNewStat && it.Change != Added {
						fmt.Fprint(bw, " *(new stat)*")
					}
					fmt.Fprintln(bw)
				}
				fmt.Fprintln(bw)
			}
		}
	}
	fmt.Fprintf(bw, "---\n\n*%s*\n", notesFooter)
	return bw.Flush()
}

var mdSpecial = strings.NewReplacer(`\`, `\\`, "*", `\*`, "`", "\\`", "[", `\[`, "]", `\]`, "<", `\<`, "|", `\|`)

func mdEscape(s string) string { return mdSpecial.Replace(s) }

const htmlStyle = `:root{--bg:#f6f7f9;--fg:#1d2330;--card:#fff;--muted:#667085;--line:#e3e6ec;--good:#1f8a4c;--bad:#c4372f;--accent:#b8860b}
@media (prefers-color-scheme:dark){:root{--bg:#14171c;--fg:#e6e8ec;--card:#1c2027;--muted:#9aa3b2;--line:#2b313b;--good:#4cc47a;--bad:#ef6b62;--accent:#e2b33c}}
*{box-sizing:border-box}body{margin:0;background:var(--bg);color:var(--fg);font:15px/1.5 system-ui,-apple-system,"Segoe UI",Roboto,sans-serif}
main{max-width:980px;margin:0 auto;padding:24px 20px 60px}h1{font-size:28px;margin:8px 0 4px}h2{font-size:22px;margin:36px 0 6px;border-bottom:2px solid var(--accent);padding-bottom:4px}
h3{font-size:18px;margin:22px 0 8px;color:var(--accent)}.sum{color:var(--muted);margin:0 0 12px}
nav{background:var(--card);border:1px solid var(--line);border-radius:8px;padding:10px 14px;margin:16px 0}nav a{margin-right:14px;white-space:nowrap}
a{color:inherit}.tools{margin:12px 0}.tools input{width:100%;padding:8px 10px;border:1px solid var(--line);border-radius:6px;background:var(--card);color:var(--fg);font:inherit}
.item{background:var(--card);border:1px solid var(--line);border-radius:8px;padding:10px 14px;margin:8px 0}.item h4{margin:0 0 6px;font-size:16px}
.tag{font-weight:normal;font-size:12px;color:var(--muted);margin-left:6px}.tag.new{color:var(--good)}.tag.gone{color:var(--bad)}
ul{margin:0;padding-left:20px}li{margin:2px 0}.sec{color:var(--muted)}.old{text-decoration:line-through;color:var(--muted)}
.better{color:var(--good);font-weight:600}.worse{color:var(--bad);font-weight:600}.pct{color:var(--muted)}.newstat{color:var(--muted);font-size:12px}
footer{color:var(--muted);font-size:13px;margin-top:40px;border-top:1px solid var(--line);padding-top:10px}`

const htmlScript = `function f(q){q=q.toLowerCase();document.querySelectorAll('.item').forEach(function(e){e.style.display=e.textContent.toLowerCase().indexOf(q)<0?'none':''})}`

// WriteHTML writes patches as one self-contained HTML page (styles inline, light and dark).
func WriteHTML(w io.Writer, title string, patches []*Patch) error {
	bw := bufio.NewWriter(w)
	e := html.EscapeString
	if title == "" {
		title = "Patch notes"
	}
	fmt.Fprintf(bw, "<!DOCTYPE html>\n<html lang=\"en\"><head><meta charset=\"utf-8\">\n<meta name=\"viewport\" content=\"width=device-width,initial-scale=1\">\n<title>%s</title>\n<style>%s</style>\n<script>%s</script></head>\n<body><main>\n<h1>%s</h1>\n", e(title), htmlStyle, htmlScript, e(title))
	if len(patches) == 0 {
		fmt.Fprintln(bw, "<p>No stat changes.</p>")
	} else {
		fmt.Fprintln(bw, `<div class="tools"><input type="search" placeholder="Filter items or stats" oninput="f(this.value)"></div>`)
	}
	if len(patches) > 1 {
		fmt.Fprint(bw, "<nav>")
		for i, p := range patches {
			fmt.Fprintf(bw, `<a href="#p%d">%s</a>`, i, e(patchTitle(p)))
		}
		fmt.Fprintln(bw, "</nav>")
	}
	for pi, p := range patches {
		gh := "h2"
		if len(patches) > 1 {
			fmt.Fprintf(bw, "<h2 id=\"p%d\">%s</h2>\n", pi, e(patchTitle(p)))
			gh = "h3"
		} else {
			fmt.Fprintf(bw, "<p>Changes from build <b>%s</b> to <b>%s</b>.</p>\n", e(p.From), e(p.To))
		}
		fmt.Fprintf(bw, "<p class=\"sum\">%s</p>\n", e(summary(p)))
		names, by := groupsOf(p)
		if len(patches) == 1 && len(names) > 1 {
			fmt.Fprint(bw, "<nav>")
			for gi, g := range names {
				fmt.Fprintf(bw, `<a href="#g%d-%d">%s (%d)</a>`, pi, gi, e(g), len(by[g]))
			}
			fmt.Fprintln(bw, "</nav>")
		}
		for gi, g := range names {
			fmt.Fprintf(bw, "<%s id=\"g%d-%d\">%s</%s>\n", gh, pi, gi, e(g), gh)
			for _, it := range by[g] {
				fmt.Fprintf(bw, "<div class=\"item\"><h4>%s", e(it.Name))
				if it.Sub != "" {
					fmt.Fprintf(bw, "<span class=\"tag\">%s</span>", e(it.Sub))
				}
				switch it.Change {
				case Added:
					fmt.Fprint(bw, `<span class="tag new">new</span>`)
				case Removed:
					fmt.Fprint(bw, `<span class="tag gone">removed</span>`)
				}
				fmt.Fprint(bw, "</h4>\n")
				if it.Change == Removed {
					fmt.Fprintln(bw, "<ul><li>No longer in the game's tables.</li></ul></div>")
					continue
				}
				fmt.Fprint(bw, "<ul>\n")
				for i := range it.Lines {
					l := &it.Lines[i]
					fmt.Fprint(bw, "<li>")
					if l.Section != "" {
						fmt.Fprintf(bw, "<span class=\"sec\">%s ›</span> ", e(l.Section))
					}
					lbl := e(l.Label)
					if l.Guessed {
						lbl += ` <span class="sec" title="Name carried over from an older table layout; it may be off.">(?)</span>`
					}
					switch {
					case l.Kind == NoteNewStat:
						fmt.Fprintf(bw, "%s: <b>%s</b>", lbl, e(l.New))
						if it.Change != Added {
							fmt.Fprint(bw, ` <span class="newstat">(new stat)</span>`)
						}
					case l.Trend:
						dir := "decreased"
						if l.Up {
							dir = "increased"
						}
						fmt.Fprintf(bw, "%s %s from <span class=\"old\">%s</span> to <b>%s</b>", lbl, dir, e(l.Old), e(l.New))
						if l.Percent != "" {
							fmt.Fprintf(bw, " <span class=\"pct\">(%s)</span>", e(l.Percent))
						}
					case l.New == "true" && l.Old == "false":
						fmt.Fprintf(bw, "%s: now <b>yes</b> <span class=\"pct\">(was no)</span>", lbl)
					case l.New == "false" && l.Old == "true":
						fmt.Fprintf(bw, "%s: now <b>no</b> <span class=\"pct\">(was yes)</span>", lbl)
					default:
						fmt.Fprintf(bw, "%s changed from <span class=\"old\">%s</span> to <b>%s</b>", lbl, e(l.Old), e(l.New))
					}
					if v := verdictWord(l.Verdict); v != "" {
						arrow := "▼"
						if l.Verdict > 0 {
							arrow = "▲"
						}
						title := ""
						if l.Why != "" {
							title = ` title="Why: ` + e(l.Why) + `"`
						}
						fmt.Fprintf(bw, " <span class=\"%s\"%s>%s %s</span>", v, title, arrow, v)
					}
					fmt.Fprint(bw, "</li>\n")
				}
				fmt.Fprint(bw, "</ul></div>\n")
			}
		}
	}
	fmt.Fprintf(bw, "<footer>%s</footer>\n</main></body></html>\n", e(notesFooter))
	return bw.Flush()
}

// PatchNotesTitle is the default title of notes from build from to build to.
func PatchNotesTitle(from, to string) string {
	return "Helldivers 2 stat changes: " + from + " → " + to
}
