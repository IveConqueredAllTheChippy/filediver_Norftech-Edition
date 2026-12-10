// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

// Package nameguess holds what Filediver and the name guesser add-on
// (cmd/filediver-nameguess) share: the job folder, the job file, the
// target groups file and the status file the add-on keeps up to date.
//
// A job folder (by default <filediver data>/nameguess/jobs/<id>) holds:
//
//	job.json         what to guess (Job)
//	focus.txt        optional: the only hashes to guess (one hex hash per line)
//	groups.txt       optional: hand-picked target groups (Group)
//	data/            known names, files and words, written by the add-on
//	run-<stage>/     state, log and hits of each stage
//	status.json      progress (Status), rewritten every few seconds
//	control.txt      "stop" or "duty 50", read by the running add-on
//	found-names.txt  every file/package name found, Filediver hashes.txt format
//	found-thin.tsv   thin-hash and Wwise modes: every name found, with how sure it is
//	found-thin-names.txt  the sure ones of those (tiers A and B), Filediver thinhashes.txt format
//
// Filediver reads found-names.txt of every job at start, so found names show
// up without a new Filediver release.
package nameguess

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// ExeName is the add-on's program file name (without ".exe").
const ExeName = "filediver-nameguess"

// Efforts.
const (
	EffortQuick = "quick" // the fast strategies only (a few hours on an RTX 4080)
	EffortFull  = "full"  // everything, including the long misspelling search (a day or more)
)

// Modes: what kind of names a job guesses.
const (
	ModeFiles = ""      // file and package names (64-bit MurmurHash64A)
	ModeThin  = "thin"  // 32-bit "thin" hashes: bones, animation events and variables, entity settings
	ModeWwise = "wwise" // Wwise sound event names (32-bit FNV-1)
)

// Focus modes.
const (
	FocusAll  = "all"  // every unnamed file and package of the build
	FocusList = "list" // only the hashes in focus.txt
	FocusNone = "none" // only the groups
)

// Job is job.json.
type Job struct {
	Version int
	Created time.Time
	// Game data: a game folder (or its data folder), or a game version archive with Build.
	GameDir string
	Build   string `json:",omitempty"`
	Label   string // for people: build label or folder name
	Focus   string // FocusAll, FocusList or FocusNone
	Effort  string // EffortQuick or EffortFull
	Duty    int    // GPU duty in percent (1-100)
	Mode    string `json:",omitempty"` // ModeFiles (default), ModeThin or ModeWwise
	// KeyFile is the path of a table key file (see package tablekey). Only the
	// path is stored; the key itself is read at run time and never copied.
	KeyFile string `json:",omitempty"`
}

// Group is a set of hand-picked targets with hints about what they are,
// e.g. "these are human heads".
type Group struct {
	Name    string
	Words   []string // words the names likely contain: human, head, crew
	Folders []string // folders the files likely live in (optional)
	Hashes  []uint64 // file name hashes
	Types   map[uint64]string
}

// Status is status.json.
type Status struct {
	State       string // preparing, running, stopped, done, error
	Message     string
	PID         int
	Updated     time.Time
	Backend     string
	Stage       string // "group: Crew heads", "main"
	StageIndex  int    // 0-based
	Stages      int
	Phase       string // strategy id
	PhaseIndex  int
	Phases      int
	Done, Total float64 // candidates in this stage
	Speed       float64 // candidates per second
	Targets     int
	FoundFiles  int // file/package names found by the whole job
	FoundOther  int
	Recent      []string // last few names found
}

// Running reports whether the add-on is (probably) still working on the job.
func (s *Status) Running() bool {
	return (s.State == "running" || s.State == "preparing") && time.Since(s.Updated) < 2*time.Minute
}

// JobsDir is the folder that holds the job folders, under Filediver's data folder.
func JobsDir(filediverDataDir string) string {
	return filepath.Join(filediverDataDir, "nameguess", "jobs")
}

// NewJobDir makes a new, empty job folder named after the label and the time.
func NewJobDir(jobsDir, label string) (string, error) {
	var b strings.Builder
	for _, r := range strings.ToLower(label) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '-', r == '.':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	name := strings.Trim(b.String(), "_")
	if len(name) > 40 {
		name = name[:40]
	}
	if name == "" {
		name = "job"
	}
	dir := filepath.Join(jobsDir, name+"-"+time.Now().Format("20060102-150405"))
	return dir, os.MkdirAll(dir, 0777)
}

func writeAtomic(path string, b []byte) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0666); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// SaveJob writes job.json.
func SaveJob(dir string, j *Job) error {
	b, err := json.MarshalIndent(j, "", "  ")
	if err != nil {
		return err
	}
	return writeAtomic(filepath.Join(dir, "job.json"), b)
}

// LoadJob reads job.json.
func LoadJob(dir string) (*Job, error) {
	b, err := os.ReadFile(filepath.Join(dir, "job.json"))
	if err != nil {
		return nil, err
	}
	var j Job
	if err := json.Unmarshal(b, &j); err != nil {
		return nil, fmt.Errorf("%v: %w", filepath.Join(dir, "job.json"), err)
	}
	return &j, nil
}

// SaveStatus writes status.json.
func SaveStatus(dir string, s *Status) error {
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return writeAtomic(filepath.Join(dir, "status.json"), b)
}

// LoadStatus reads status.json.
func LoadStatus(dir string) (*Status, error) {
	b, err := os.ReadFile(filepath.Join(dir, "status.json"))
	if err != nil {
		return nil, err
	}
	var s Status
	if err := json.Unmarshal(b, &s); err != nil {
		return nil, err
	}
	return &s, nil
}

// Control writes a command ("stop", "duty 50") for the running add-on.
func Control(dir, cmd string) error {
	return os.WriteFile(filepath.Join(dir, "control.txt"), []byte(cmd+"\n"), 0666)
}

// ListJobs returns the job folders, newest first.
func ListJobs(jobsDir string) []string {
	ents, err := os.ReadDir(jobsDir)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range ents {
		if e.IsDir() {
			if _, err := os.Stat(filepath.Join(jobsDir, e.Name(), "job.json")); err == nil {
				out = append(out, filepath.Join(jobsDir, e.Name()))
			}
		}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(out)))
	return out
}

// FoundNames reads found-names.txt of every job: names to add to Filediver's list.
func FoundNames(jobsDir string) []string {
	var out []string
	for _, d := range ListJobs(jobsDir) {
		out = append(out, ReadLines(filepath.Join(d, "found-names.txt"))...)
	}
	return out
}

// FoundThinNames reads found-thin-names.txt of every job: thin names to add to Filediver's list.
func FoundThinNames(jobsDir string) []string {
	var out []string
	for _, d := range ListJobs(jobsDir) {
		out = append(out, ReadLines(filepath.Join(d, "found-thin-names.txt"))...)
	}
	return out
}

// ReadLines returns the non-empty lines of a text file that are not comments (#, //).
func ReadLines(path string) []string {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	var out []string
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		l := strings.TrimSpace(strings.TrimPrefix(sc.Text(), "\ufeff"))
		if l == "" || strings.HasPrefix(l, "#") || strings.HasPrefix(l, "//") {
			continue
		}
		out = append(out, l)
	}
	return out
}

// ParseHash reads a hex hash, with or without 0x.
func ParseHash(s string) (uint64, bool) {
	s = strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(s), "0x"), "0X")
	if s == "" || len(s) > 16 {
		return 0, false
	}
	h, err := strconv.ParseUint(s, 16, 64)
	return h, err == nil
}

// WriteFocus writes focus.txt.
func WriteFocus(dir string, hashes []uint64) error {
	var b strings.Builder
	b.WriteString("# Hashes to guess, one per line (hex)\n")
	for _, h := range hashes {
		fmt.Fprintf(&b, "%016x\n", h)
	}
	return writeAtomic(filepath.Join(dir, "focus.txt"), []byte(b.String()))
}

// ReadFocus reads focus.txt (first field of each line).
func ReadFocus(path string) []uint64 {
	var out []uint64
	for _, l := range ReadLines(path) {
		if f := strings.Fields(l); len(f) > 0 {
			if h, ok := ParseHash(f[0]); ok {
				out = append(out, h)
			}
		}
	}
	return out
}

// The groups file is plain text so it can be written by hand too:
//
//	group: Crew heads
//	words: human head crew civilian
//	folders: content/fac_helldivers/cutscene
//	0123456789abcdef unit
//	fedcba9876543210 unit
//
//	group: ...
//
// A hash line may carry the type after the hash (only for people).

// FormatGroups writes groups in the groups file format.
func FormatGroups(gs []Group) []byte {
	var b strings.Builder
	b.WriteString("# Name guesser target groups: hand-picked hashes and what they likely are.\n")
	b.WriteString("# group: <name> / words: <hint words> / folders: <likely folders> / one hash per line.\n")
	for _, g := range gs {
		fmt.Fprintf(&b, "\ngroup: %s\n", g.Name)
		if len(g.Words) > 0 {
			fmt.Fprintf(&b, "words: %s\n", strings.Join(g.Words, " "))
		}
		if len(g.Folders) > 0 {
			fmt.Fprintf(&b, "folders: %s\n", strings.Join(g.Folders, " "))
		}
		for _, h := range g.Hashes {
			if t := g.Types[h]; t != "" {
				fmt.Fprintf(&b, "%016x %s\n", h, t)
			} else {
				fmt.Fprintf(&b, "%016x\n", h)
			}
		}
	}
	return []byte(b.String())
}

// ParseGroups reads the groups file format.
func ParseGroups(src []byte) ([]Group, error) {
	var gs []Group
	for n, l := range strings.Split(string(src), "\n") {
		l = strings.TrimSpace(strings.TrimPrefix(l, "\ufeff"))
		if l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		key, val, ok := strings.Cut(l, ":")
		key = strings.ToLower(strings.TrimSpace(key))
		if ok && (key == "group" || key == "words" || key == "folders") {
			val = strings.TrimSpace(val)
			if key == "group" {
				gs = append(gs, Group{Name: val, Types: map[uint64]string{}})
				continue
			}
			if len(gs) == 0 {
				return nil, fmt.Errorf("line %d: %q before the first \"group:\" line", n+1, key)
			}
			g := &gs[len(gs)-1]
			for _, f := range strings.FieldsFunc(val, func(r rune) bool { return r == ' ' || r == ',' || r == '\t' || r == ';' }) {
				f = strings.ToLower(f)
				if key == "words" {
					g.Words = append(g.Words, f)
				} else {
					g.Folders = append(g.Folders, strings.Trim(strings.ReplaceAll(f, "\\", "/"), "/"))
				}
			}
			continue
		}
		f := strings.Fields(l)
		h, ok := ParseHash(f[0])
		if !ok {
			return nil, fmt.Errorf("line %d: not a hash: %q", n+1, f[0])
		}
		if len(gs) == 0 {
			return nil, fmt.Errorf("line %d: hash before the first \"group:\" line", n+1)
		}
		g := &gs[len(gs)-1]
		g.Hashes = append(g.Hashes, h)
		if len(f) > 1 {
			g.Types[h] = f[1]
		}
	}
	return gs, nil
}

// LoadGroups reads groups.txt of a job folder (none: nil, nil).
func LoadGroups(path string) ([]Group, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return ParseGroups(b)
}

// SaveGroups writes a groups file.
func SaveGroups(path string, gs []Group) error {
	if err := os.MkdirAll(filepath.Dir(path), 0777); err != nil {
		return err
	}
	return writeAtomic(path, FormatGroups(gs))
}
