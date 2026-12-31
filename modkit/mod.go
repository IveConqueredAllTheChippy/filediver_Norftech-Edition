// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

// Package modkit opens other people's Helldivers 2 mods, shows what is in
// them with the options that are ticked, and saves changed versions as new
// mods, with credit to the author. It has no window; every Norftech program
// that opens mods uses it, so they all treat a mod the same way.
//
//	m, err := modkit.Open("Some mod.zip", modkit.OpenOptions{})
//	defer m.Close()
//	v := m.View(m.Default())        // what the game would get
//	parts, err := v.Read(id)        // one file of the mod
//	res, err := m.Save(ctx, modkit.SaveRequest{...}) // a new zip
package modkit

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/xypwn/filediver/stingray"
)

// Progress is told what is going on; total is 0 when nobody knows.
type Progress func(what string, done, total int)

func (p Progress) say(what string, done, total int) {
	if p != nil {
		p(what, done, total)
	}
}

// Set is one patch of a mod: up to three files that belong together.
type Set struct {
	Archive string
	Number  int
	Dir     string
	Entries []Entry
	parts   [3]*file
	header  [headerSize]byte

	mu   sync.Mutex
	disk [3]*os.File
}

// Where names the patch for people.
func (s *Set) Where() string { return path.Join(s.Dir, patchName(s.Archive, s.Number, 0)) }

// Choice is one version of an option.
type Choice struct {
	Name  string `json:"name"`
	About string `json:"about,omitempty"`
	Image string `json:"image,omitempty"`
	Sets  []int  `json:"-"`
}

// Option is a part of a mod that can be switched, with choices if any.
type Option struct {
	Name    string   `json:"name"`
	About   string   `json:"about,omitempty"`
	Image   string   `json:"image,omitempty"`
	Sets    []int    `json:"-"`
	Choices []Choice `json:"choices,omitempty"`
}

// Mod is an opened mod. The original is only ever read.
type Mod struct {
	Path     string   `json:"path"`
	Name     string   `json:"name"`
	Author   string   `json:"author,omitempty"`
	Version  string   `json:"version,omitempty"`
	About    string   `json:"about,omitempty"`
	GUID     string   `json:"guid,omitempty"`
	Nexus    int      `json:"nexus,omitempty"` // number of its page on Nexus
	Options  []Option `json:"options"`
	Guessed  bool     `json:"guessed,omitempty"` // options worked out from the folders
	Scripts  int      `json:"scripts,omitempty"` // Lua files in it
	LeftOut  []string `json:"leftOut,omitempty"` // programs beside the mod files, never taken along
	Problems []string `json:"problems,omitempty"`
	// Before is how the mod came to be, if it was made by changing others.
	Before []Credit `json:"before,omitempty"`

	Sets   []*Set `json:"-"`
	always []int
	files  []*file
	man    *manifest // nil when it has none of use
	shelf  *shelf
}

// OpenOptions may be left empty.
type OpenOptions struct {
	Temp     string // folder for unpacked files, "" = the system's
	Progress Progress
}

// Open opens a mod: a .zip, .7z or .rar, a folder, or one patch file.
func Open(src string, o OpenOptions) (*Mod, error) {
	src = strings.Trim(strings.TrimSpace(src), `"`)
	if src == "" {
		return nil, errors.New("choose a mod first")
	}
	src, err := filepath.Abs(src)
	if err != nil {
		return nil, err
	}
	sh, err := gather(src, o.Temp, o.Progress)
	if err != nil {
		return nil, err
	}
	m := &Mod{Path: src, shelf: sh, files: sh.files, LeftOut: sh.left}
	if err := m.read(o.Progress); err != nil {
		m.Close()
		return nil, err
	}
	return m, nil
}

// Close forgets the mod and deletes what was unpacked. Views of it can't be
// used any more.
func (m *Mod) Close() error {
	for _, s := range m.Sets {
		s.mu.Lock()
		for i, f := range s.disk {
			if f != nil {
				f.Close()
				s.disk[i] = nil
			}
		}
		s.mu.Unlock()
	}
	return m.shelf.close()
}

var typeLua, typeUnit = stingray.Sum("lua"), stingray.Sum("unit")

func (m *Mod) read(say Progress) error {
	type key struct {
		dir, archive string
		number       int
	}
	sets := map[key]*[3]*file{}
	var keys []key
	var man, chain *file
	for _, f := range m.files {
		dir, base := splitPath(f.name)
		if a, n, part, ok := parsePatchName(base); ok {
			k := key{dir, a, n}
			if sets[k] == nil {
				sets[k] = &[3]*file{}
				keys = append(keys, k)
			}
			if sets[k][part] != nil { // patch_0 and patch_00
				return fmt.Errorf("%s is in this mod twice", f.name)
			}
			sets[k][part] = f
		}
		if strings.EqualFold(base, "manifest.json") && (man == nil || strings.Count(f.name, "/") < strings.Count(man.name, "/")) {
			man = f
		}
		if strings.EqualFold(base, creditFile) && (chain == nil || len(f.name) < len(chain.name)) {
			chain = f
		}
	}
	info := ParseDownloadName(strings.TrimSuffix(filepath.Base(m.Path), packedExt(m.Path)))
	m.Name, m.Nexus, m.Version = info.Name, info.Nexus, info.Version
	if len(sets) == 0 {
		if man != nil && hellforge(man) {
			return errors.New("this mod is made for HellForge's own copy of the game, so there is nothing in it that this program could open")
		}
		if len(m.shelf.packed) > 0 {
			return fmt.Errorf("this file holds other packed mods (%s). Unpack it and open the one you want", strings.Join(m.shelf.packed[:min(4, len(m.shelf.packed))], ", "))
		}
		return errors.New("there is no Helldivers 2 mod in it (no file with .patch_ in its name)")
	}
	slices.SortFunc(keys, func(a, b key) int {
		if c := strings.Compare(strings.ToLower(a.dir), strings.ToLower(b.dir)); c != 0 {
			return c
		}
		if a.number != b.number {
			return a.number - b.number
		}
		return strings.Compare(a.archive, b.archive)
	})
	lua := map[stingray.FileID]bool{}
	for i, k := range keys {
		say.say("Reading the mod", i, len(keys))
		s := &Set{Archive: k.archive, Number: k.number, Dir: k.dir, parts: *sets[k]}
		if s.parts[0] == nil {
			m.Problems = append(m.Problems, s.Where()+" is missing, only its extra files are there. It was left out.")
			continue
		}
		var sizes [3]int64
		for t, p := range s.parts {
			if p != nil {
				sizes[t] = p.size
			}
		}
		r, err := s.parts[0].open()
		if err != nil {
			return fmt.Errorf("%s can't be read: %w", s.Where(), err)
		}
		s.header, s.Entries, err = readTOC(r, sizes)
		r.Close()
		if err != nil {
			m.Problems = append(m.Problems, s.Where()+": "+err.Error()+". It was left out.")
			continue
		}
		for _, e := range s.Entries {
			if e.ID.Type == typeLua {
				lua[e.ID] = true
			}
		}
		m.Sets = append(m.Sets, s)
	}
	m.Scripts = len(lua)
	if len(m.Sets) == 0 {
		return fmt.Errorf("none of its files can be used. %s", strings.Join(m.Problems, " "))
	}
	if chain != nil {
		m.Before = readChain(chain)
	}
	if man == nil || !m.readManifest(man) {
		m.guessOptions()
	}
	if m.Options == nil {
		m.Options = []Option{} // [] and not null, for pages
	}
	return nil
}

func packedExt(p string) string {
	if e := filepath.Ext(p); isPacked.MatchString(e) {
		return e
	}
	return ""
}

func splitPath(p string) (dir, base string) {
	if i := strings.LastIndexByte(p, '/'); i >= 0 {
		return p[:i], p[i+1:]
	}
	return "", p
}

// section opens one part of a patch on disk.
func (s *Set) section(part int) (io.ReaderAt, error) {
	if s.parts[part] == nil {
		return nil, errors.New("internal: no such part")
	}
	p, err := s.parts[part].path()
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.disk[part] == nil {
		if s.disk[part], err = os.Open(p); err != nil {
			return nil, err
		}
	}
	return s.disk[part], nil
}

func (s *Set) read(e Entry, part int) ([]byte, error) {
	if e.Sizes[part] == 0 {
		return nil, nil
	}
	r, err := s.section(part)
	if err != nil {
		return nil, err
	}
	b := make([]byte, e.Sizes[part])
	_, err = r.ReadAt(b, int64(e.Offsets[part]))
	return b, err
}

// Pick is what is chosen in one option.
type Pick struct {
	On     bool `json:"on"`
	Choice int  `json:"choice"`
}

// Default is what mod managers start with: everything on, the first choice
// of each.
func (m *Mod) Default() []Pick {
	out := make([]Pick, len(m.Options))
	for i := range out {
		out[i].On = true
	}
	return out
}

// Active lists the patches that the picks switch on; later ones win.
// Missing or impossible picks count as the default.
func (m *Mod) Active(picks []Pick) []int {
	var out []int
	add := func(sets []int) {
		for _, s := range sets {
			if !slices.Contains(out, s) {
				out = append(out, s)
			}
		}
	}
	add(m.always)
	for i, o := range m.Options {
		p := Pick{On: true}
		if i < len(picks) {
			p = picks[i]
		}
		if !p.On {
			continue
		}
		add(o.Sets)
		if len(o.Choices) > 0 {
			if p.Choice < 0 || p.Choice >= len(o.Choices) {
				p.Choice = 0
			}
			add(o.Choices[p.Choice].Sets)
		}
	}
	return out
}

// Chosen says the picks in words, for a line in the window or in a file.
func (m *Mod) Chosen(picks []Pick) string {
	var out []string
	for i, o := range m.Options {
		p := Pick{On: true}
		if i < len(picks) {
			p = picks[i]
		}
		switch {
		case !p.On:
		case len(o.Choices) > 0:
			out = append(out, o.Name+": "+o.Choices[min(max(p.Choice, 0), len(o.Choices)-1)].Name)
		default:
			out = append(out, o.Name)
		}
	}
	return strings.Join(out, ", ")
}

// View is a mod with its options chosen: the files the game would get.
type View struct {
	Mod   *Mod
	Picks []Pick
	Sets  []int
	files map[stingray.FileID]ref
}

type ref struct{ set, entry int }

// View puts the switched-on patches of the mod over each other.
func (m *Mod) View(picks []Pick) *View {
	v := &View{Mod: m, Picks: slices.Clone(picks), Sets: m.Active(picks), files: map[stingray.FileID]ref{}}
	for _, i := range v.Sets {
		for k, e := range m.Sets[i].Entries {
			v.files[e.ID] = ref{i, k}
		}
	}
	return v
}

// IDs lists the files, by type and name.
func (v *View) IDs() []stingray.FileID {
	out := make([]stingray.FileID, 0, len(v.files))
	for id := range v.files {
		out = append(out, id)
	}
	slices.SortFunc(out, cmpID)
	return out
}

// Entry tells the sizes of a file; ok is false when the mod doesn't have it.
func (v *View) Entry(id stingray.FileID) (e Entry, ok bool) {
	r, ok := v.files[id]
	if !ok {
		return e, false
	}
	return v.Mod.Sets[r.set].Entries[r.entry], true
}

// ReadPart reads one part of a file; nil when the mod doesn't have it.
func (v *View) ReadPart(id stingray.FileID, part stingray.DataType) ([]byte, error) {
	r, ok := v.files[id]
	if !ok {
		return nil, nil
	}
	s := v.Mod.Sets[r.set]
	return s.read(s.Entries[r.entry], int(part))
}

// Read reads all three parts of a file.
func (v *View) Read(id stingray.FileID) (parts [3][]byte, err error) {
	for t := range parts {
		if parts[t], err = v.ReadPart(id, stingray.DataType(t)); err != nil {
			return parts, err
		}
	}
	return parts, nil
}

var (
	// Bingus Shared Loader 16292 20 2026-10-18T20-19Z 4vESLD0Ad
	newNexus = regexp.MustCompile(`^(.+?) (\d{1,7}) (\S+) \d{4}-\d\d-\d\dT\d\d-\d\dZ [0-9A-Za-z]+(?:_AR\d+)?$`)
	// Doubt Killer Bikini No Cloth-9093-1-1-1-1777487232
	oldNexus = regexp.MustCompile(`^(.+?)-(\d{1,7})-(.+)-(\d{10})(?:_AR\d+)?$`)
	shopNo   = regexp.MustCompile(`_AR\d+$`)
	copyNo   = regexp.MustCompile(` ?\(\d+\)$`)
)

// NameInfo is what the name of a downloaded file tells.
type NameInfo struct {
	Name    string
	Nexus   int
	Version string
}

// ParseDownloadName reads the names Nexus gives its downloads.
func ParseDownloadName(n string) NameInfo {
	n = copyNo.ReplaceAllString(strings.TrimSpace(n), "")
	if m := newNexus.FindStringSubmatch(n); m != nil {
		id, _ := strconv.Atoi(m[2])
		return NameInfo{strings.TrimSpace(m[1]), id, m[3]}
	}
	if m := oldNexus.FindStringSubmatch(n); m != nil {
		id, _ := strconv.Atoi(m[2])
		return NameInfo{strings.TrimSpace(m[1]), id, strings.ReplaceAll(m[3], "-", ".")}
	}
	return NameInfo{Name: shopNo.ReplaceAllString(n, "")}
}

func readSmall(f *file) ([]byte, error) {
	r, err := f.open()
	if err != nil {
		return nil, err
	}
	defer r.Close()
	b, err := io.ReadAll(io.LimitReader(r, maxSmall))
	return bytes.TrimPrefix(b, []byte("\xef\xbb\xbf")), err
}
