// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package script

import (
	"maps"
	"slices"
	"strings"
)

// Unknown stands for a value the sandbox cannot give: anything from the engine.
// Name tells where it came from, if known.
type Unknown struct{ Name string }

// Table is a Lua table. Keys are strings, float64s, bools or pointers; values are nil,
// bool, float64, string, *Table, Unknown or functions.
type Table struct{ m map[any]any }

func NewTable() *Table { return &Table{m: map[any]any{}} }

func (t *Table) Get(key any) any {
	if t == nil || key == nil {
		return nil
	}
	return t.m[key]
}

func (t *Table) Set(key, value any) {
	switch {
	case key == nil:
	case value == nil:
		delete(t.m, key)
	default:
		t.m[key] = value
	}
}

// Table returns the table at key, or nil (which reads as empty).
func (t *Table) Table(key any) *Table {
	v, _ := t.Get(key).(*Table)
	return v
}

// String returns the text at key, or "".
func (t *Table) String(key any) string {
	v, _ := t.Get(key).(string)
	return v
}

// Len is the length of the list part (1, 2, ...).
func (t *Table) Len() int {
	if t == nil {
		return 0
	}
	n := 0
	for t.m[float64(n+1)] != nil {
		n++
	}
	return n
}

// Index returns item i of the list part, counted from 1.
func (t *Table) Index(i int) any { return t.Get(float64(i)) }

// Keys lists the keys, numbers first, each sorted.
func (t *Table) Keys() []any {
	if t == nil {
		return nil
	}
	rank := func(k any) int {
		switch k.(type) {
		case float64:
			return 0
		case string:
			return 1
		case bool:
			return 2
		}
		return 3
	}
	return slices.SortedFunc(maps.Keys(t.m), func(a, b any) int {
		if ra, rb := rank(a), rank(b); ra != rb {
			return ra - rb
		}
		switch a := a.(type) {
		case float64:
			switch b := b.(float64); {
			case a < b:
				return -1
			case a > b:
				return 1
			}
		case string:
			return strings.Compare(a, b.(string))
		}
		return 0
	})
}

// Walk calls f for t and every table in it, parents first.
func (t *Table) Walk(f func(*Table)) { t.walk(f, map[*Table]bool{}) }

func (t *Table) walk(f func(*Table), seen map[*Table]bool) {
	if t == nil || seen[t] {
		return
	}
	seen[t] = true
	f(t)
	for _, k := range t.Keys() {
		if c, ok := t.m[k].(*Table); ok {
			c.walk(f, seen)
		}
	}
}

func (t *Table) clone() *Table { return &Table{m: maps.Clone(t.m)} }
