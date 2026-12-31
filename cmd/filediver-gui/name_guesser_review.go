// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package main

// Name Guesser > Found names: every name the add-on found, to look over and send to
// cmd/tools/addnames, which adds them to a Filediver source folder's hashes/.
//
// Nothing goes into hashes/ without a look: the list ticks only the sure hits (file and
// package names, thin and Wwise names of tiers A and B); the rest stay unticked until
// someone has checked them. The ticked names are saved as a file addnames can check
// (hash and name on each line) in <filediver data>/nameguess/to-addnames/, and addnames
// can be run on it from here: first as a dry run, then for real.

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/AllenDang/cimgui-go/imgui"
	"github.com/ncruces/zenity"
	fnt "github.com/xypwn/filediver/cmd/filediver-gui/fonts"
	"github.com/xypwn/filediver/cmd/filediver-gui/imutils"
	"github.com/xypwn/filediver/nameguess"
	"github.com/xypwn/filediver/stingray"
)

// foundRow is one name a job found.
type foundRow struct {
	hash  string // as addnames checks it: 16 hex digits (64-bit) or 8 (thin)
	name  string
	kind  string // file, package, other; thin: tier A, B, C; wwise: tier
	sure  bool
	from  string // job folder name
	note  string
	ticks bool
	sent  bool
	low   string // lower-case name, kind, job and hash, for the filter
}

type nameReview struct {
	open    bool
	rows    []foundRow
	read    time.Time
	filter  string
	repo    string
	lastOut string
	outMsg  string
	saved   string

	// rows of the filter (shown), for filter and rowsGen
	shown     []int
	shownFor  string
	shownGen  uint64
	rowsGen   uint64
	shownOK   bool
	firstRead bool // the first read has come in

	mu      sync.Mutex // guards the fields below
	running bool
	reading bool       // readFoundRows runs in the background
	again   bool       // a read was asked for while one ran: read again
	loaded  []foundRow // its result, not taken yet
	gotRead bool
}

// readFoundRows reads the hits of every job: run-*/found.txt (file mode and the wide Wwise
// search) and found-thin.tsv (thin-hash and Wwise modes).
func readFoundRows(jobsDir, sentDir string) []foundRow {
	sent := map[string]bool{}
	if ents, err := os.ReadDir(sentDir); err == nil {
		for _, e := range ents {
			for _, l := range nameguess.ReadLines(filepath.Join(sentDir, e.Name())) {
				if f := strings.Split(l, "\t"); len(f) >= 2 {
					sent[f[1]] = true
				}
			}
		}
	}
	var rows []foundRow
	seen := map[string]bool{}
	add := func(r foundRow) {
		if r.name == "" || seen[r.hash+r.name] {
			return
		}
		seen[r.hash+r.name] = true
		r.sent = sent[r.name]
		r.ticks = r.sure && !r.sent
		r.low = strings.ToLower(r.name + "\x00" + r.kind + "\x00" + r.from)
		rows = append(rows, r)
	}
	for _, d := range nameguess.ListJobs(jobsDir) {
		j, err := nameguess.LoadJob(d)
		if err != nil {
			continue
		}
		job := filepath.Base(d)
		runs, _ := filepath.Glob(filepath.Join(d, "run-*", "found.txt"))
		for _, p := range runs {
			for _, l := range nameguess.ReadLines(p) {
				// hash, kind, round, strategy, name
				f := strings.SplitN(l, "\t", 5)
				if len(f) != 5 {
					continue
				}
				r := foundRow{name: f[4], kind: f[1], from: job, note: f[3]}
				switch {
				case j.Mode == nameguess.ModeFiles:
					r.hash = f[0]
					r.sure = f[1] == "file" || f[1] == "package"
				default: // the wide Wwise search: tier A, sent as a thin name
					r.hash = fmt.Sprintf("%08x", stingray.Sum(f[4]).Thin().Value)
					r.kind = "Wwise " + f[1]
					r.sure = f[1] == "A"
				}
				add(r)
			}
		}
		for _, l := range nameguess.ReadLines(filepath.Join(d, "found-thin.tsv")) {
			// tier, hash, name, context, from, chance
			f := strings.Split(l, "\t")
			if len(f) < 3 {
				continue
			}
			r := foundRow{name: f[2], from: job, sure: f[0] == "A" || f[0] == "B"}
			if len(f) >= 5 {
				r.note = f[3] + ": " + f[4]
			}
			if j.Mode == nameguess.ModeWwise {
				r.kind = "Wwise " + f[0]
				r.hash = fmt.Sprintf("%08x", stingray.Sum(f[2]).Thin().Value)
			} else {
				r.kind = "thin " + f[0]
				r.hash = f[1]
			}
			add(r)
		}
	}
	return rows
}

// addnamesCommand finds a way to run addnames for a Filediver source folder: addnames(.exe)
// next to Filediver or in the folder, else "go run ./cmd/tools/addnames".
func addnamesCommand(repo string, args ...string) (*exec.Cmd, error) {
	exe := "addnames"
	if filepath.Separator == '\\' {
		exe += ".exe"
	}
	var dirs []string
	if self, err := os.Executable(); err == nil {
		dirs = append(dirs, filepath.Dir(self))
	}
	dirs = append(dirs, repo)
	for _, d := range dirs {
		if fi, err := os.Stat(filepath.Join(d, exe)); err == nil && fi.Mode().IsRegular() {
			cmd := exec.Command(filepath.Join(d, exe), append([]string{"-repo", repo}, args...)...)
			cmd.Dir = repo
			return cmd, nil
		}
	}
	if _, err := os.Stat(filepath.Join(repo, "cmd", "tools", "addnames")); err != nil {
		return nil, fmt.Errorf("%v is not a Filediver source folder (no cmd/tools/addnames)", repo)
	}
	goExe, err := exec.LookPath("go")
	if err != nil {
		return nil, fmt.Errorf("no %v next to Filediver and no Go installed to run cmd/tools/addnames", exe)
	}
	cmd := exec.Command(goExe, append([]string{"run", "./cmd/tools/addnames", "-repo", repo}, args...)...)
	cmd.Dir = repo
	return cmd, nil
}

func (r *nameReview) run(repo, file string, dry bool) {
	r.mu.Lock()
	if r.running {
		r.mu.Unlock()
		return
	}
	r.running = true
	r.lastOut = "running addnames..."
	r.mu.Unlock()
	go func() {
		args := []string{file}
		if dry {
			args = append([]string{"-n"}, args...)
		}
		var out bytes.Buffer
		cmd, err := addnamesCommand(repo, args...)
		if err == nil {
			hideConsole(cmd)
			cmd.Stdout, cmd.Stderr = &out, &out
			err = cmd.Run()
		}
		s := out.String()
		if err != nil {
			s += "\n" + err.Error()
		} else if dry {
			s += "\n(dry run: nothing written)"
		} else {
			s += "\nDone. Commit hashes/ in that folder when you are happy with it."
		}
		r.mu.Lock()
		r.lastOut, r.running = s, false
		r.mu.Unlock()
	}()
}

// drawNameReview draws the Found names part of the Name Guesser window.
func (a *guiApp) drawNameReview() {
	r := &a.nameGuesser.review
	grey := imgui.NewVec4(0.75, 0.75, 0.75, 1)
	sentDir := filepath.Join(a.nameGuessDir(), "to-addnames")
	if !imgui.CollapsingHeaderBoolPtrV("Found names: check them and send them to addnames", nil, 0) {
		r.open = false
		return
	}
	if !r.open || time.Since(r.read) > 30*time.Second {
		r.open, r.read = true, time.Now()
		r.startRead(a.nameGuessJobsDir(), sentDir)
		if r.repo == "" {
			r.repo = a.nameGuesser.settings.SourceDir
		}
	}
	r.takeRead()
	imutils.Textcf(grey, "Look over every name before it goes into hashes/. Ticked at first: file and package names and\nthin/Wwise names of tiers A and B. Tier C and \"other\" hits may be chance matches: tick them only\nwhen they make sense. Names already saved for addnames are marked \"sent\".")
	imgui.SetNextItemWidth(imutils.S(260))
	imgui.InputTextWithHint("##revfilter", "filter", &r.filter, 0, nil)
	imgui.SameLine()
	shown := r.shownRows()
	if imgui.Button("Tick shown") {
		for _, i := range shown {
			r.rows[i].ticks = true
		}
	}
	imgui.SameLine()
	if imgui.Button("Untick shown") {
		for _, i := range shown {
			r.rows[i].ticks = false
		}
	}
	imgui.SameLine()
	if imgui.Button(fnt.I.Refresh + "##rev") {
		r.read = time.Time{}
	}
	nTicked := 0
	for _, x := range r.rows {
		if x.ticks {
			nTicked++
		}
	}
	if imgui.BeginTableV("##found", 5, imgui.TableFlagsBorders|imgui.TableFlagsRowBg|imgui.TableFlagsScrollY|imgui.TableFlagsResizable|imgui.TableFlagsSizingStretchProp,
		imgui.NewVec2(0, imutils.S(260)), 0) {
		imgui.TableSetupScrollFreeze(0, 1)
		imgui.TableSetupColumnV("", imgui.TableColumnFlagsWidthFixed, imutils.S(24), 0)
		imgui.TableSetupColumnV("Kind", imgui.TableColumnFlagsWidthFixed, imutils.S(80), 0)
		imgui.TableSetupColumnV("Name", imgui.TableColumnFlagsWidthStretch, 4, 0)
		imgui.TableSetupColumnV("Found from", imgui.TableColumnFlagsWidthStretch, 2, 0)
		imgui.TableSetupColumnV("Job", imgui.TableColumnFlagsWidthStretch, 1, 0)
		imgui.TableHeadersRow()
		clipper := imgui.NewListClipper()
		defer clipper.Destroy()
		clipper.Begin(int32(len(shown)))
		for clipper.Step() {
			for k := clipper.DisplayStart(); k < clipper.DisplayEnd(); k++ {
				i := shown[k]
				x := &r.rows[i]
				imgui.TableNextRow()
				imgui.TableNextColumn()
				imgui.PushIDInt(int32(i))
				imgui.Checkbox("##t", &x.ticks)
				imgui.PopID()
				imgui.TableNextColumn()
				kind := x.kind
				if x.sent {
					kind += " (sent)"
				}
				imgui.TextUnformatted(kind)
				imgui.TableNextColumn()
				imgui.TextUnformatted(x.name)
				imutils.SetItemTooltip(x.hash)
				imgui.TableNextColumn()
				imutils.Textcf(grey, "%v", x.note)
				imgui.TableNextColumn()
				imutils.Textcf(grey, "%v", x.from)
			}
		}
		imgui.EndTable()
	}
	imutils.Textf("%d names, %d ticked", len(r.rows), nTicked)

	imgui.BeginDisabledV(nTicked == 0)
	if imgui.Button(fmt.Sprintf("%v Save the %d ticked names for addnames", fnt.I.Save, nTicked)) {
		var b strings.Builder
		b.WriteString("# Names found by the Filediver name guesser and checked by hand; hash and name on each line.\n")
		b.WriteString("# Found with tools by IveConqueredAllTheChippy (https://github.com/IveConqueredAllTheChippy).\n")
		b.WriteString("# Add them with: go run ./cmd/tools/addnames <this file>\n")
		var lines []string
		for _, x := range r.rows {
			if x.ticks {
				lines = append(lines, x.hash+"\t"+x.name)
			}
		}
		slices.Sort(lines)
		b.WriteString(strings.Join(lines, "\n") + "\n")
		os.MkdirAll(sentDir, 0777)
		p := filepath.Join(sentDir, "names-"+time.Now().Format("20060102-150405")+".tsv")
		if err := os.WriteFile(p, []byte(b.String()), 0666); err != nil {
			r.outMsg = err.Error()
		} else {
			r.saved, r.outMsg = p, fmt.Sprintf("Saved %d names to %v", len(lines), p)
			r.read = time.Time{}
		}
	}
	imgui.EndDisabled()
	imgui.SameLine()
	if imgui.Button(fnt.I.FolderOpen + " Folder##sent") {
		os.MkdirAll(sentDir, 0777)
		openPath(sentDir)
	}
	if r.outMsg != "" {
		imutils.Textcf(grey, "%v", r.outMsg)
	}

	imgui.SetNextItemWidth(imutils.S(360))
	if imgui.InputTextWithHint("Filediver source folder", "the clone that holds hashes/ and cmd/tools/addnames", &r.repo, 0, nil) {
		a.nameGuesser.settings.SourceDir = r.repo
		a.nameGuesser.save(a)
	}
	imgui.SameLine()
	if imgui.Button(fnt.I.FolderOpen + "##repo") {
		if p, err := zenity.SelectFile(zenity.Title("Filediver source folder"), zenity.Directory()); err == nil {
			r.repo = p
			a.nameGuesser.settings.SourceDir = p
			a.nameGuesser.save(a)
		}
	}
	r.mu.Lock()
	running, out := r.running, r.lastOut
	r.mu.Unlock()
	imgui.BeginDisabledV(r.saved == "" || r.repo == "" || running)
	if imgui.Button(fnt.I.Search + " addnames: dry run") {
		r.run(r.repo, r.saved, true)
	}
	imgui.SameLine()
	if imgui.Button(fnt.I.Add + " addnames: add to hashes/") {
		r.run(r.repo, r.saved, false)
	}
	imgui.EndDisabled()
	if r.saved == "" {
		imutils.Textcf(grey, "Save the ticked names first; addnames then checks every hash again and adds the new names\nto hashes/cracked.txt, hashes.txt and thinhashes.txt of that folder.")
	}
	if out != "" {
		imgui.InputTextMultiline("##addout", &out, imgui.NewVec2(-1, imutils.S(110)), imgui.InputTextFlagsReadOnly, nil)
	}
}

// startRead reads the found names in the background (they are in many files).
func (r *nameReview) startRead(jobsDir, sentDir string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.reading {
		// A read already running may have started before a save: read again
		// when it ends, so saved names come back as sent.
		r.again = true
		return
	}
	r.reading = true
	go func() {
		for {
			rows := readFoundRows(jobsDir, sentDir)
			r.mu.Lock()
			if r.again {
				r.again = false
				r.mu.Unlock()
				continue
			}
			r.loaded, r.gotRead, r.reading = rows, true, false
			r.mu.Unlock()
			return
		}
	}()
}

// takeRead puts a finished read in rows. A name keeps the user's tick; a
// name new to the list is ticked when it is a sure hit; a name already
// saved for addnames is never ticked.
func (r *nameReview) takeRead() {
	r.mu.Lock()
	rows, got := r.loaded, r.gotRead
	r.loaded, r.gotRead = nil, false
	r.mu.Unlock()
	if !got {
		return
	}
	if r.firstRead { // keep the user's ticks across re-reads
		ticked := make(map[string]bool, len(r.rows))
		listed := make(map[string]bool, len(r.rows))
		for _, x := range r.rows {
			listed[x.hash+x.name] = true
			ticked[x.hash+x.name] = x.ticks
		}
		for i := range rows {
			x := &rows[i]
			k := x.hash + x.name
			x.ticks = !x.sent && (ticked[k] || (!listed[k] && x.sure))
		}
	}
	r.rows, r.firstRead = rows, true
	r.rowsGen++
}

// shownRows lists the rows the filter lets through (made again when the
// filter or the rows changed).
func (r *nameReview) shownRows() []int {
	if r.shownOK && r.shownFor == r.filter && r.shownGen == r.rowsGen {
		return r.shown
	}
	r.shownOK, r.shownFor, r.shownGen = true, r.filter, r.rowsGen
	r.shown = r.shown[:0]
	f := strings.ToLower(r.filter)
	hash := strings.TrimPrefix(f, "0x")
	for i := range r.rows {
		x := &r.rows[i]
		if f == "" || strings.Contains(x.low, f) || strings.ToLower(x.hash) == hash {
			r.shown = append(r.shown, i)
		}
	}
	return r.shown
}
