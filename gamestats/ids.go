// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package gamestats

// Ids and hashes: what identifies an item in the game data, for people who search the
// game files (or the game's other tools) by id or hash rather than by name. They are
// kept as props in their own section, so the bundled history carries them, but they
// are not stats: Compare, patch notes and relinking leave them out, and the window
// shows them in a popup of their own.

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/xypwn/filediver/dltables"
)

// SectionIDs is the section of an item's ids and hashes.
const SectionIDs = "Ids and hashes"

// ID kinds, the second part of an id prop's key ("ids.<kind>.<path>").
const (
	IDHash   = "h64"  // 64-bit resource hash (a file name in the archives): value 0x + 16 hex
	IDThin   = "h32"  // 32-bit thin hash (a string id): value 0x + 8 hex
	IDText   = "loc"  // localization id: value decimal, comment the English text
	IDNumber = "num"  // plain id number
	IDName   = "name" // a name the table holds as text (debug name, enum value, table path)
)

// IsID reports whether p is an id or hash rather than a stat.
func IsID(p *Prop) bool { return p.Section == SectionIDs }

// IDKind returns an id prop's kind (IDHash, ...), or "" for a stat.
func IDKind(p *Prop) string {
	if !IsID(p) {
		return ""
	}
	k := strings.TrimPrefix(p.Key, "ids.")
	if i := strings.IndexByte(k, '.'); i > 0 {
		return k[:i]
	}
	return ""
}

// IDs returns an item's id props.
func (it *Item) IDs() []Prop {
	var out []Prop
	for _, p := range it.Props {
		if IsID(&p) {
			out = append(out, p)
		}
	}
	return out
}

// HashValue parses an id prop's hash or number (ok false for names).
func HashValue(p *Prop) (uint64, bool) {
	v := p.Value
	if i := strings.IndexByte(v, ' '); i > 0 {
		v = v[:i]
	}
	var x uint64
	var err error
	if strings.HasPrefix(v, "0x") {
		_, err = fmt.Sscanf(v, "0x%x", &x)
	} else {
		_, err = fmt.Sscanf(v, "%d", &x)
	}
	return x, err == nil
}

func (r *reader) addID(it *Item, kind, path, label, value, comment string) {
	it.add(Prop{Section: SectionIDs, Key: "ids." + kind + "." + path, Label: label, Value: value, Comment: comment})
}

// idHash adds a 64-bit resource hash with its name, if known.
func (r *reader) idHash(it *Item, path, label string, h uint64) {
	if h == 0 {
		return
	}
	name := ""
	if r.names != nil {
		name = r.names(h)
	}
	r.addID(it, IDHash, path, label, fmt.Sprintf("0x%016x", h), name)
}

// Fields that hold localization ids.
var locField = regexp.MustCompile(`^(name|name_upper|name_cased|short_name|description|desc|fluff|loading_loc|loc_name|loc_desc|name_loc|desc_loc|.*_loc)$`)

// Fields with plain id numbers.
var idField = regexp.MustCompile(`^(id|.*_id|matching_support_weapon|customization|add_path_id)$`)

// Hash tags that point at sound events: many per item and of little use when searching.
var skipHashTags = map[string]bool{"wwise": true}

// ids adds the ids and hashes found in a table row or component: resource hashes,
// thin hashes, localization ids, id numbers, debug names and the row's type value.
// labelPre and path name where they are found.
func (r *reader) ids(it *Item, labelPre, path string, n *dltables.Node, depth int) {
	if n == nil || depth > 4 {
		return
	}
	for i, c := range n.Children {
		if i >= 16 && n.Kind == dltables.KindArray {
			break // long lists (zones, audio events) are detail, not ids
		}
		m := c.Member
		name := c.Name
		if m == nil && n.Kind != dltables.KindArray {
			continue
		}
		if strings.HasPrefix(name, "field_") {
			continue // unnamed field: its key would follow its offset across patches
		}
		p := path + "." + name
		label := labelPre + idLabel(n, c)
		if c.Kind != dltables.KindLeaf {
			r.ids(it, label+" › ", p, c, depth+1)
			continue
		}
		mm := m
		if mm == nil { // array element: its array's member
			mm = n.Member
		}
		if mm == nil {
			continue
		}
		tag := mm.Tag()
		fname := mm.Name
		sz := mm.Storage.Size()
		switch {
		case mm.Storage == dltables.String:
			if c.Text != "" && (fname == "debug_name" || strings.HasSuffix(fname, "_name") || fname == "name") {
				r.addID(it, IDName, p, label, c.Text, "")
			}
		case mm.Storage.IsEnum():
			if fname == "type" && c.Text != "" {
				r.addID(it, IDName, p, label, fmt.Sprintf("%s (%d)", c.Text, c.Raw), "")
			}
		case sz == 8 && (mm.Storage == dltables.Uint64 || mm.Storage == dltables.Int64) && (tag != "" || c.Raw > 1<<40):
			if !skipHashTags[tag] {
				if tag != "" {
					label += " [" + tag + "]" // the tag says what kind of file it points at
				}
				r.idHash(it, p, label, c.Raw)
			}
		case sz == 4 && (tag == "string" || fname == "video_id"):
			if c.Raw != 0 {
				// a thin hash may also be a localization id (encyclopedia names)
				r.addID(it, IDThin, p, label, fmt.Sprintf("0x%08x", c.Raw), joinNonEmpty(r.thinName(uint32(c.Raw)), r.textOf(c)))
			}
		case sz == 4 && locField.MatchString(fname) && tag == "":
			if c.Raw != 0 {
				r.addID(it, IDText, p, label, fmt.Sprintf("%d", c.Raw), r.textOf(c))
			}
		case idField.MatchString(fname) && tag == "" && c.Raw != 0:
			r.addID(it, IDNumber, p, label, fmt.Sprintf("%d", c.Raw), "")
		}
	}
}

func joinNonEmpty(a, b string) string {
	switch {
	case a == "":
		return b
	case b == "" || a == b:
		return a
	}
	return a + " · " + b
}

func idLabel(parent, c *dltables.Node) string {
	if c.Member == nil {
		return labelOf(parent, c)
	}
	return humanize(c.Name)
}

// Components an entity's ids are read from (the rest hold stats or plumbing).
var idComponents = regexp.MustCompile(`^(EncyclopediaEntry|LoadoutEntry|LoadoutPackage|Unit|Inventory|Stratagem)Component$`)

// entityIDs adds an entity's own hash and the ids of its naming components.
func (r *reader) entityIDs(it *Item, res uint64) {
	r.idHash(it, "entity", "Entity [adhd]", res)
	for _, idx := range r.ents.Components[res] {
		ct := r.ents.ByIndex[idx]
		if ct == nil || !idComponents.MatchString(ct.Name) {
			continue
		}
		r.ids(it, humanizeComponent(ct.Name)+" › ", ct.Name, r.ents.Component(res, ct.Name), 0)
	}
	if s := r.calledBy[res]; s != "" {
		r.addID(it, IDName, "called_in_by", "Called in by stratagem", s, "")
	}
}

// tableIDs adds where a row comes from: its table and its index there.
func (r *reader) tableIDs(it *Item, table string, row int) {
	r.addID(it, IDName, "table", "Table", "game/"+table, "a settings table in the archives, opened with the table key")
	if row >= 0 {
		r.addID(it, IDNumber, "row", "Row in table", fmt.Sprintf("%d", row), "")
	}
}
