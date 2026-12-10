// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package dltables

import (
	"strings"
	"unicode"
)

// Naming unnamed members after their type. Stripped typelibs keep each name's length, and
// the game mostly names a member after its type: a ProjectileType member is "projectile_type",
// a WeaponFunctionInfo member "function_info". So where a name made from the member's enum
// or struct type (or a tail of it) has exactly the stripped name's length, it is very likely
// the name. Such names are marked guessed. Members without a fitting name get the type in
// their comment instead, so the reader still sees what the field holds.

// snake turns "WeaponFunctionInfo" into its words "weapon", "function", "info".
func snakeWords(s string) []string {
	var words []string
	var cur []rune
	rs := []rune(s)
	for i, r := range rs {
		if r == '_' {
			if len(cur) > 0 {
				words = append(words, string(cur))
				cur = nil
			}
			continue
		}
		if i > 0 && unicode.IsUpper(r) && len(cur) > 0 &&
			(unicode.IsLower(rs[i-1]) || (i+1 < len(rs) && unicode.IsLower(rs[i+1]))) {
			words = append(words, string(cur))
			cur = nil
		}
		cur = append(cur, unicode.ToLower(r))
	}
	if len(cur) > 0 {
		words = append(words, string(cur))
	}
	return words
}

// typeNameCandidates lists names a member of type typeName may have, longest first: the
// whole snake-cased type name and its word tails, plain and (for lists) plural.
func typeNameCandidates(typeName string, list bool) []string {
	w := snakeWords(typeName)
	var out []string
	for i := 0; i < len(w); i++ {
		n := strings.Join(w[i:], "_")
		if list {
			out = append(out, n+"s")
		}
		out = append(out, n)
	}
	return out
}

// memberTypeName returns the name of the enum or struct type a member holds, or "".
func memberTypeName(tl *Typelib, m *Member) string {
	if m.Atom == AtomBitfield {
		return ""
	}
	switch {
	case m.Storage.IsEnum():
		if e := tl.Enums[m.TypeID]; e != nil {
			return e.Name
		}
	case m.Storage == Struct || m.Storage == Pointer:
		if t := tl.Types[m.TypeID]; t != nil {
			return t.Name
		}
	}
	return ""
}

// Generic types whose name says nothing about the member.
var vagueTypes = map[string]bool{"Vector2": true, "Vector3": true, "Vector4": true, "Quaternion": true,
	"Matrix4x4": true, "Color": true, "ColorRGB": true, "ColorRGBA": true}

// applyTypeNames names unnamed members after their type where the stripped name's length
// fits (see above), marking them guessed, and notes the type in the comment of the others.
// It returns how many it named.
func applyTypeNames(tl *Typelib, guessed map[uint32]map[int]bool) int {
	n := 0
	for h, t := range tl.Types {
		taken := map[string]bool{}
		for i := range t.Members {
			if t.Members[i].Name != "" {
				taken[t.Members[i].Name] = true
			}
		}
		for i := range t.Members {
			m := &t.Members[i]
			if m.Name != "" {
				continue
			}
			tn := memberTypeName(tl, m)
			if tn == "" {
				continue
			}
			if m.Comment == "" {
				m.Comment = "Unnamed field of type " + tn + "."
			}
			if vagueTypes[tn] || m.NameLen <= 0 {
				continue
			}
			list := m.Atom == AtomArray || m.Atom == AtomInlineArray
			for _, c := range typeNameCandidates(tn, list) {
				if len(c) != m.NameLen || taken[c] {
					continue
				}
				m.Name = c
				m.Comment = "Name guessed from the field's type " + tn + " and its name length."
				taken[c] = true
				if guessed[h] == nil {
					guessed[h] = map[int]bool{}
				}
				guessed[h][i] = true
				n++
				break
			}
		}
	}
	return n
}
