// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package dltables

import (
	"bufio"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
)

// Names holds type, member and enum value names (and comments) taken from typelibs that
// carry their string table (the game's builds up to 2024-11-12), to name the fields of
// later, stripped typelibs.
type Names struct {
	Types map[uint32]*Type // members carry Name and Comment
	Enums map[uint32]*Enum
	From  map[uint32]string // build label each type came from
}

// NewNames returns an empty set.
func NewNames() *Names {
	return &Names{Types: map[uint32]*Type{}, Enums: map[uint32]*Enum{}, From: map[uint32]string{}}
}

// Add takes the names of a named typelib. Types already known are kept, so add the newest
// build first.
func (ns *Names) Add(tl *Typelib, label string) {
	if !tl.HasNames {
		return
	}
	for h, t := range tl.Types {
		if _, ok := ns.Types[h]; !ok && t.Name != "" {
			ns.Types[h] = t
			ns.From[h] = label
		}
	}
	for h, e := range tl.Enums {
		if _, ok := ns.Enums[h]; !ok && e.Name != "" {
			ns.Enums[h] = e
		}
	}
}

// sameShape: members agree on everything but names.
// Inline arrays may change length between builds (e.g. how many entities have a component).
// Bitfield flags may move to other bits when a flag is added before them, so their bit
// position is not part of the shape (their order still is, through the LCS).
func sameShape(a, b *Member) bool {
	if a.Atom == AtomBitfield && b.Atom == AtomBitfield {
		// A flag word that ran out of bits gets a wider storage; its flags stay the same.
		return a.Bits == b.Bits
	}
	if a.Atom != b.Atom || a.Storage != b.Storage || a.TypeID != b.TypeID {
		return false
	}
	switch a.Atom {
	case AtomInlineArray:
		return true
	}
	return a.Size == b.Size && a.ArrayLen == b.ArrayLen
}

// Apply names the types, members and enum values of a stripped typelib. It returns, per type,
// the member indexes whose names were carried over across a layout change (likely, not
// certain). A member is named only where its shape (atom, storage, type, size) matches and,
// where the stripped typelib tells the name's length, the length matches too.
func (ns *Names) Apply(tl *Typelib) (guessed map[uint32]map[int]bool, exact, carried, unnamed int) {
	guessed = map[uint32]map[int]bool{}
	if tl.HasNames {
		return
	}
	for h, t := range tl.Types {
		src := ns.Types[h]
		if src == nil {
			unnamed += len(t.Members)
			continue
		}
		if t.Name == "" {
			t.Name = src.Name
		}
		if t.Comment == "" {
			t.Comment = src.Comment
		}
		same := len(src.Members) == len(t.Members)
		if same {
			for i := range t.Members {
				a, b := &t.Members[i], &src.Members[i]
				if !sameShape(a, b) || (a.Offset != b.Offset && i > 0 && t.Members[i-1].Atom != AtomInlineArray) || (a.NameLen >= 0 && a.NameLen != len(b.Name)) {
					same = false
					break
				}
			}
		}
		if same {
			for i := range t.Members {
				t.Members[i].Name, t.Members[i].Comment = src.Members[i].Name, src.Members[i].Comment
			}
			exact += len(t.Members)
			continue
		}
		// Longest common subsequence on shape (+ name length).
		match := func(i, j int) bool {
			a, b := &t.Members[i], &src.Members[j]
			return sameShape(a, b) && (a.NameLen < 0 || a.NameLen == len(b.Name))
		}
		pairs := lcs(len(t.Members), len(src.Members), match)
		g := map[int]bool{}
		for _, p := range pairs {
			t.Members[p[0]].Name = src.Members[p[1]].Name
			t.Members[p[0]].Comment = src.Members[p[1]].Comment
			// Carried with the name length confirmed counts as exact enough; otherwise guessed.
			if t.Members[p[0]].NameLen < 0 {
				g[p[0]] = true
			}
		}
		// Members the patch moved out of order (bools packed together, say) do not fit the
		// LCS. Pair what is left where shape and name length leave one choice each way.
		used := map[int]bool{}
		for _, p := range pairs {
			used[p[1]] = true
		}
		for _, p := range pairUnique(t.Members, src.Members, used) {
			t.Members[p[0]].Name = src.Members[p[1]].Name
			t.Members[p[0]].Comment = src.Members[p[1]].Comment
			g[p[0]] = true
			pairs = append(pairs, p)
		}
		carried += len(pairs)
		unnamed += len(t.Members) - len(pairs)
		if len(g) > 0 {
			guessed[h] = g
		}
	}
	for h, e := range tl.Enums {
		src := ns.Enums[h]
		if src == nil {
			continue
		}
		if e.Name == "" {
			e.Name = src.Name
		}
		match := func(i, j int) bool {
			a, b := &e.Values[i], &src.Values[j]
			if a.NameLen >= 0 {
				return a.NameLen == len(b.Name)
			}
			return a.Value == b.Value
		}
		taken := map[string]bool{}
		for _, v := range e.Values {
			taken[v.Name] = true
		}
		for _, p := range lcs(len(e.Values), len(src.Values), match) {
			if e.Values[p[0]].Name == "" && !taken[src.Values[p[1]].Name] {
				e.Values[p[0]].Name = src.Values[p[1]].Name
				e.Values[p[0]].Comment = src.Values[p[1]].Comment
			}
		}
	}
	return
}

// pairUnique pairs the unnamed members of a with the unused members of b that have the same
// shape (offsets aside) and whose name has the stripped name's length, where that group
// holds exactly one member on each side.
func pairUnique(a, b []Member, used map[int]bool) [][2]int {
	type key struct {
		atom    Atom
		storage Storage
		typeID  uint32
		size    uint32
		n       int
	}
	keyOf := func(m *Member, nameLen int) key {
		k := key{m.Atom, m.Storage, m.TypeID, m.Size, nameLen}
		switch m.Atom {
		case AtomInlineArray:
			k.size = 0
		case AtomBitfield:
			k.storage, k.size = 0, uint32(m.Bits)
		}
		return k
	}
	as, bs := map[key][]int{}, map[key][]int{}
	for i := range a {
		if a[i].Name == "" && a[i].NameLen > 0 {
			k := keyOf(&a[i], a[i].NameLen)
			as[k] = append(as[k], i)
		}
	}
	for j := range b {
		if !used[j] && b[j].Name != "" {
			k := keyOf(&b[j], len(b[j].Name))
			bs[k] = append(bs[k], j)
		}
	}
	var out [][2]int
	for k, ai := range as {
		if bj := bs[k]; len(ai) == 1 && len(bj) == 1 {
			out = append(out, [2]int{ai[0], bj[0]})
		}
	}
	return out
}

// lcs returns index pairs (i in a, j in b) of a longest common subsequence.
func lcs(n, m int, eq func(i, j int) bool) [][2]int {
	dp := make([][]int, n+1)
	for i := range dp {
		dp[i] = make([]int, m+1)
	}
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			if eq(i, j) {
				dp[i][j] = dp[i+1][j+1] + 1
			} else if dp[i+1][j] >= dp[i][j+1] {
				dp[i][j] = dp[i+1][j]
			} else {
				dp[i][j] = dp[i][j+1]
			}
		}
	}
	var out [][2]int
	for i, j := 0, 0; i < n && j < m; {
		switch {
		case eq(i, j) && dp[i][j] == dp[i+1][j+1]+1:
			out = append(out, [2]int{i, j})
			i++
			j++
		case dp[i][j+1] >= dp[i+1][j]: // on a tie skip the old entry: keeps matches early
			j++
		default:
			i++
		}
	}
	return out
}

// Write saves the names as text: "T hash name size\tcomment", "M offset size atom storage
// typeid arraylen name\tcomment", "E hash name storage", "V value name\tcomment", "F hash build".
func (ns *Names) Write(w io.Writer) error {
	bw := bufio.NewWriter(w)
	esc := func(s string) string { return strings.NewReplacer("\t", " ", "\n", " ", "\r", " ").Replace(s) }
	var th []uint32
	for h := range ns.Types {
		th = append(th, h)
	}
	sort.Slice(th, func(i, j int) bool { return ns.Types[th[i]].Name < ns.Types[th[j]].Name })
	for _, h := range th {
		t := ns.Types[h]
		fmt.Fprintf(bw, "T %08x %s %d %d %s\t%s\n", h, t.Name, t.Size, t.Flags, ns.From[h], esc(t.Comment))
		for _, m := range t.Members {
			ln := m.ArrayLen
			fmt.Fprintf(bw, "M %d %d %d %d %08x %d %s\t%s\n", m.Offset, m.Size, m.Atom, m.Storage, m.TypeID, ln, m.Name, esc(m.Comment))
		}
	}
	var eh []uint32
	for h := range ns.Enums {
		eh = append(eh, h)
	}
	sort.Slice(eh, func(i, j int) bool { return ns.Enums[eh[i]].Name < ns.Enums[eh[j]].Name })
	for _, h := range eh {
		e := ns.Enums[h]
		fmt.Fprintf(bw, "E %08x %s %d\n", h, e.Name, e.Storage)
		for _, v := range e.Values {
			fmt.Fprintf(bw, "V %d %s\t%s\n", v.Value, v.Name, esc(v.Comment))
		}
	}
	return bw.Flush()
}

// ReadNames loads names written by Write.
func ReadNames(r io.Reader) (*Names, error) {
	ns := NewNames()
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	var t *Type
	var e *Enum
	line := 0
	for sc.Scan() {
		line++
		s := sc.Text()
		comment := ""
		if i := strings.IndexByte(s, '\t'); i >= 0 {
			s, comment = s[:i], s[i+1:]
		}
		f := strings.Fields(s)
		if len(f) == 0 {
			continue
		}
		bad := func() error { return fmt.Errorf("dltables: names line %d: %q", line, sc.Text()) }
		hex := func(x string) uint32 { v, _ := strconv.ParseUint(x, 16, 32); return uint32(v) }
		num := func(x string) uint64 { v, _ := strconv.ParseUint(x, 10, 64); return v }
		switch f[0] {
		case "T":
			if len(f) < 5 {
				return nil, bad()
			}
			t = &Type{Hash: hex(f[1]), Name: f[2], Size: uint32(num(f[3])), Flags: uint32(num(f[4])), Comment: comment}
			ns.Types[t.Hash] = t
			if len(f) > 5 {
				ns.From[t.Hash] = f[5]
			}
		case "M":
			if t == nil || len(f) < 8 {
				return nil, bad()
			}
			ln := int(num(f[6]))
			t.Members = append(t.Members, Member{Offset: uint32(num(f[1])), Size: uint32(num(f[2])), Atom: Atom(num(f[3])),
				Storage: Storage(num(f[4])), TypeID: hex(f[5]), ArrayLen: ln, Bits: ln & 0xff, BitOffset: ln >> 8,
				Name: f[7], Comment: comment, NameLen: -1})
		case "E":
			if len(f) < 4 {
				return nil, bad()
			}
			e = &Enum{Hash: hex(f[1]), Name: f[2], Storage: Storage(num(f[3]))}
			ns.Enums[e.Hash] = e
		case "V":
			if e == nil || len(f) < 3 {
				return nil, bad()
			}
			e.Values = append(e.Values, EnumValue{Value: num(f[1]), Name: f[2], Comment: comment, NameLen: -1})
		}
	}
	return ns, sc.Err()
}
