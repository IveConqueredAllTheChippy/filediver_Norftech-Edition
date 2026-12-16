// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package gamestats

import "strings"

// Change of an item or stat between two catalogues.
type Change uint8

const (
	Same Change = iota
	Changed
	Added
	Removed
)

// Diff compares catalogue cur with an older one, old.
type Diff struct {
	Items map[string]Change            // by item key; removed items are listed too
	Props map[string]map[string]string // item key -> StatID -> old value, for changed/added props
	// Removed holds items only old has, and RemovedProps the props only old has, per item.
	Removed      []*Item
	RemovedProps map[string][]Prop
}

func propKey(p *Prop) string { return StatID(p.Section, p.Key) }

// Compare diffs cur against old (old may be nil: nothing changed).
func Compare(cur, old *Catalogue) *Diff {
	d := &Diff{Items: map[string]Change{}, Props: map[string]map[string]string{}, RemovedProps: map[string][]Prop{}}
	if cur == nil || old == nil {
		return d
	}
	oldItems := map[string]*Item{}
	for _, it := range old.Items {
		oldItems[it.Key] = it
	}
	for _, it := range cur.Items {
		o := oldItems[it.Key]
		if o == nil {
			d.Items[it.Key] = Added
			continue
		}
		delete(oldItems, it.Key)
		ov := map[string]string{}
		for i := range o.Props {
			if !IsID(&o.Props[i]) { // ids and hashes are not stats
				ov[propKey(&o.Props[i])] = o.Props[i].Value
			}
		}
		ch := Same
		for i := range it.Props {
			if IsID(&it.Props[i]) {
				continue
			}
			k := propKey(&it.Props[i])
			v, ok := ov[k]
			if ok {
				delete(ov, k)
			}
			if ok && (unnamedRef(v) || unnamedRef(it.Props[i].Value)) {
				continue // a numbered enum value: the numbers shift when values are added
			}
			if !ok || v != it.Props[i].Value {
				if d.Props[it.Key] == nil {
					d.Props[it.Key] = map[string]string{}
				}
				if ok {
					d.Props[it.Key][k] = v
				} else {
					d.Props[it.Key][k] = "\x00" // new stat
				}
				ch = Changed
			}
		}
		for i := range o.Props {
			if _, gone := ov[propKey(&o.Props[i])]; gone {
				// Not marked as a change: a stat usually disappears because a patch
				// moved its field and its name could not be carried over.
				d.RemovedProps[it.Key] = append(d.RemovedProps[it.Key], o.Props[i])
			}
		}
		d.Items[it.Key] = ch
	}
	for _, it := range old.Items {
		if _, ok := oldItems[it.Key]; ok {
			d.Items[it.Key] = Removed
			d.Removed = append(d.Removed, it)
		}
	}
	return d
}

// Old returns the old value of a stat and whether it changed; isNew when the stat is new.
func (d *Diff) Old(item string, p *Prop) (old string, changed, isNew bool) {
	v, ok := d.Props[item][propKey(p)]
	if !ok {
		return "", false, false
	}
	if v == "\x00" {
		return "", true, true
	}
	return v, true, false
}

// unnamedRef reports whether v is an enum value without a name ("#57",
// "StratagemType_#34"). Rows such values point to are listed in sections of
// their own, so their real changes still show.
func unnamedRef(v string) bool {
	i := strings.LastIndex(v, "#")
	if i < 0 || i == len(v)-1 || (i > 0 && v[i-1] != '_') || strings.ContainsAny(v[:i], " \t") {
		return false
	}
	for _, r := range v[i+1:] {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// Unnamed reports whether a stat's key goes through a field whose name is
// unknown in every typelib ("field_<offset>"). Such keys follow the field's
// offset, so they change whenever the game moves fields around.
func Unnamed(p *Prop) bool {
	k := p.Key
	for {
		i := strings.Index(k, "field_")
		if i < 0 {
			return false
		}
		if i == 0 || k[i-1] == '.' {
			return true
		}
		k = k[i+6:]
	}
}

// Named returns a copy of c without unnamed stats (items keep their order).
func (c *Catalogue) Named() *Catalogue {
	if c == nil {
		return nil
	}
	out := &Catalogue{Build: c.Build, Items: make([]*Item, 0, len(c.Items))}
	for _, it := range c.Items {
		n := &Item{Key: it.Key, Group: it.Group, Sub: it.Sub, Name: it.Name}
		for i := range it.Props {
			if !Unnamed(&it.Props[i]) {
				n.Props = append(n.Props, it.Props[i])
			}
		}
		out.Items = append(out.Items, n)
	}
	return out
}
