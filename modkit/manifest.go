// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package modkit

import (
	"bytes"
	"encoding/json"
	"errors"
	"path"
	"slices"
	"strings"

	"github.com/xypwn/filediver/stingray"
)

// manifest is a mod's manifest.json with all its lines, known or not, in
// their order.
type manifest struct {
	file *file
	at   string // folder it is in; its paths start there
	keys []string
	vals map[string]json.RawMessage
	old  bool // options are a list of folder names, one of which is used
}

func (m *manifest) key(name string) string {
	for _, k := range m.keys {
		if strings.EqualFold(k, name) {
			return k
		}
	}
	return ""
}

func (m *manifest) set(name string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	k := m.key(name)
	if k == "" {
		k = name
		m.keys = append(m.keys, k)
	}
	m.vals[k] = b
	return nil
}

func (m *manifest) clone() *manifest {
	n := *m
	n.keys, n.vals = slices.Clone(m.keys), map[string]json.RawMessage{}
	for k, v := range m.vals {
		n.vals[k] = v
	}
	return &n
}

func (m *manifest) bytes() ([]byte, error) {
	var b, out bytes.Buffer
	b.WriteByte('{')
	for i, k := range m.keys {
		if i > 0 {
			b.WriteByte(',')
		}
		q, _ := json.Marshal(k)
		b.Write(q)
		b.WriteByte(':')
		b.Write(m.vals[k])
	}
	b.WriteByte('}')
	err := json.Indent(&out, b.Bytes(), "", "  ")
	return out.Bytes(), err
}

func parseManifest(f *file) (*manifest, error) {
	b, err := readSmall(f)
	if err != nil {
		return nil, err
	}
	if !json.Valid(b) {
		b = mendJSON(b)
	}
	m := &manifest{file: f, vals: map[string]json.RawMessage{}}
	m.at, _ = splitPath(f.name)
	d := json.NewDecoder(bytes.NewReader(b))
	if _, err := d.Token(); err != nil {
		return nil, err
	}
	for d.More() {
		t, err := d.Token()
		if err != nil {
			return nil, err
		}
		k, ok := t.(string)
		if !ok {
			return nil, errNotManifest
		}
		var v json.RawMessage
		if err := d.Decode(&v); err != nil {
			return nil, err
		}
		if _, twice := m.vals[k]; !twice {
			m.keys = append(m.keys, k)
		}
		m.vals[k] = v
	}
	return m, nil
}

var errNotManifest = errors.New("not a manifest")

// mendJSON repairs the usual slips of hand-written files: a comma too many,
// comments, single backslashes in paths and line breaks inside texts.
func mendJSON(b []byte) []byte {
	var out []byte
	inText := false
	for i := 0; i < len(b); i++ {
		c := b[i]
		if inText {
			switch {
			case c == '\\' && i+1 < len(b) && strings.IndexByte(`"\/bfnrtu`, b[i+1]) >= 0:
				out = append(out, c, b[i+1])
				i++
			case c == '\\':
				out = append(out, `\\`...)
			case c == '\n':
				out = append(out, `\n`...)
			case c < 32:
			default:
				inText = c != '"'
				out = append(out, c)
			}
			continue
		}
		switch {
		case c == '/' && i+1 < len(b) && b[i+1] == '/':
			for i+1 < len(b) && b[i+1] != '\n' {
				i++
			}
		case c == '/' && i+1 < len(b) && b[i+1] == '*':
			n := bytes.Index(b[i+2:], []byte("*/"))
			if n < 0 {
				return out
			}
			i += n + 3
		default:
			if c == '}' || c == ']' {
				if t := bytes.TrimRight(out, " \t\r\n"); bytes.HasSuffix(t, []byte(",")) {
					out = t[:len(t)-1]
				}
			}
			inText = c == '"'
			out = append(out, c)
		}
	}
	return out
}

type manifestOption struct {
	Name, Description, Image string
	Include                  []string
	SubOptions               []struct {
		Name, Description, Image string
		Include                  []string
	}
}

// readManifest fills in names and options. It returns false if the manifest
// is of no use for the options.
func (m *Mod) readManifest(f *file) bool {
	x, err := parseManifest(f)
	if err != nil {
		m.Problems = append(m.Problems, "Its manifest.json can't be read, so the options were worked out from the folders.")
		return false
	}
	text := func(k string) (s string) {
		json.Unmarshal(x.vals[x.key(k)], &s)
		return strings.TrimSpace(s)
	}
	full := func(rel string) string {
		rel = strings.TrimPrefix(path.Clean("/"+strings.ReplaceAll(rel, `\`, "/")), "/")
		if p, ok := cleanPath(rel); ok { // named the way the unpacked files are
			rel = p
		}
		return strings.TrimPrefix(path.Join(x.at, rel), "/")
	}
	if s := text("Name"); s != "" {
		m.Name = s
	}
	m.About, m.Author, m.GUID = text("Description"), text("Author"), strings.ToLower(text("Guid"))
	var nx struct {
		ModId   int
		Version string
	}
	if json.Unmarshal(x.vals[x.key("NexusData")], &nx) == nil && nx.ModId > 0 {
		m.Nexus = nx.ModId
		if nx.Version != "" {
			m.Version = nx.Version
		}
	}
	// Each named folder stands for the patches directly in it.
	in := func(dirs []string, what string) (out []int) {
		for _, d := range dirs {
			n := 0
			for i, s := range m.Sets {
				if strings.EqualFold(s.Dir, full(d)) {
					out = append(out, i)
					n++
				}
			}
			if n == 0 && what != "" {
				m.Problems = append(m.Problems, "The option \""+what+"\" names the folder \""+d+"\", which has no mod files in it.")
			}
		}
		return out
	}
	raw := x.vals[x.key("Options")]
	if t := string(bytes.TrimSpace(raw)); t == "" || t == "null" || t == "[]" {
		if root := in([]string{""}, ""); len(root) == len(m.Sets) {
			m.always, m.man = root, x
			return true
		}
		return false // files in folders the manifest doesn't mention
	}
	var old []string
	if json.Unmarshal(raw, &old) == nil {
		o := Option{Name: "Version"}
		for _, d := range old {
			o.Choices = append(o.Choices, Choice{Name: d, Sets: in([]string{d}, d)})
		}
		x.old = true
		m.Options, m.man = []Option{o}, x
		return true
	}
	var opts []manifestOption
	if err := json.Unmarshal(raw, &opts); err != nil {
		m.Problems = append(m.Problems, "The options in its manifest.json can't be read, so they were worked out from the folders.")
		return false
	}
	for _, o := range opts {
		n := Option{Name: o.Name, About: o.Description, Image: o.Image, Sets: in(o.Include, o.Name)}
		for _, s := range o.SubOptions {
			n.Choices = append(n.Choices, Choice{Name: s.Name, About: s.Description, Image: s.Image, Sets: in(s.Include, s.Name)})
		}
		m.Options = append(m.Options, n)
	}
	m.man = x
	return true
}

// guessOptions is for mods without a manifest. Folders next to each other
// that change the same game files are versions to pick from; folders that
// change different files are extras to switch on and off.
func (m *Mod) guessOptions() {
	m.always, m.Options, m.Guessed, m.man = nil, nil, false, nil
	byDir := map[string][]int{}
	var dirs []string
	for i, s := range m.Sets {
		if byDir[s.Dir] == nil {
			dirs = append(dirs, s.Dir)
		}
		byDir[s.Dir] = append(byDir[s.Dir], i)
	}
	if len(dirs) == 1 {
		m.always = byDir[dirs[0]]
		return
	}
	m.Guessed = true
	slices.Sort(dirs)
	groups := map[string][]string{} // parent -> folders
	var parents []string
	ids := map[string]map[stingray.FileID]bool{}
	for _, d := range dirs {
		if d == "" {
			m.always = byDir[d]
			continue
		}
		up, _ := splitPath(d)
		if groups[up] == nil {
			parents = append(parents, up)
		}
		groups[up] = append(groups[up], d)
		ids[d] = map[stingray.FileID]bool{}
		for _, i := range byDir[d] {
			for _, e := range m.Sets[i].Entries {
				ids[d][e.ID] = true
			}
		}
	}
	share := func(a, b string) bool {
		for k := range ids[a] {
			if ids[b][k] {
				return true
			}
		}
		return false
	}
	for _, up := range parents {
		// Join folders that share files, directly or through a third one.
		var clusters [][]string
		for _, d := range groups[up] {
			mine := []string{d}
			var rest [][]string
			for _, c := range clusters {
				if slices.ContainsFunc(c, func(o string) bool { return share(d, o) }) {
					mine = append(c, mine...)
				} else {
					rest = append(rest, c)
				}
			}
			clusters = append(rest, mine)
		}
		slices.SortFunc(clusters, func(a, b []string) int { return strings.Compare(a[0], b[0]) })
		title := func(d string) string { return strings.ReplaceAll(d, "/", " / ") }
		for _, c := range clusters {
			slices.Sort(c)
			if len(c) == 1 {
				m.Options = append(m.Options, Option{Name: title(c[0]), Sets: byDir[c[0]]})
				continue
			}
			o := Option{Name: title(up)}
			if up == "" {
				o.Name = "Version"
			}
			if len(clusters) > 1 {
				o.Name += " (" + path.Base(c[0]) + ", ...)"
			}
			for _, d := range c {
				o.Choices = append(o.Choices, Choice{Name: path.Base(d), Sets: byDir[d]})
			}
			m.Options = append(m.Options, o)
		}
	}
}

// hellforge recognises mods for HellForge by their manifest.
func hellforge(f *file) bool {
	x, err := parseManifest(f)
	return err == nil && x.key("custom_functionality") != "" && x.key("dependencies") != ""
}

// icon is the picture that the manifest names, if it is there.
func (m *Mod) icon() *file {
	if m.man == nil {
		return nil
	}
	var p string
	json.Unmarshal(m.man.vals[m.man.key("IconPath")], &p)
	if p == "" {
		return nil
	}
	p = strings.TrimPrefix(path.Join(m.man.at, path.Clean("/"+strings.ReplaceAll(p, `\`, "/"))), "/")
	for _, f := range m.files {
		if strings.EqualFold(f.name, p) && keepImage.MatchString(f.name) {
			return f
		}
	}
	return nil
}
