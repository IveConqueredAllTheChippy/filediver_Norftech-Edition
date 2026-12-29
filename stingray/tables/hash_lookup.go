// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package tables

import (
	"fmt"
	"math/bits"
	"sort"
	"strings"

	"github.com/xypwn/filediver/stingray"
)

func powerOfTwo(n int) bool { return n > 0 && bits.OnesCount(uint(n)) == 1 }

// maps32 reads hash maps stored one after the other from o to the end of the file: slot
// count u32, then {key u32, value u32} per slot, empty slots zero. ok only if they end
// exactly where the file does.
func maps32(d data, o int) (out []data, ok bool) {
	for o < len(d) {
		if o+4 > len(d) {
			return nil, false
		}
		n := int(d.u32(o))
		if !powerOfTwo(n) || n > (len(d)-o-4)/8 {
			return nil, false
		}
		out = append(out, d[o+4:o+4+8*n])
		o += 4 + 8*n
	}
	return out, len(out) > 0
}

// hashLookup reads the generated lookup tables. The type covers five different layouts.
func hashLookup(d data, names Names) ([]Table, error) {
	size := int(d.u32(0))
	// error texts: text size, zero-ended texts, one map from code to text position
	if size > 0 && size < len(d)-8 && d[3+size] == 0 {
		if maps, ok := maps32(d, 4+size); ok && len(maps) == 1 {
			text := d[4 : 4+size]
			t := keep("errors", "Error codes and what they mean", []string{"code", "signed", "text"}, maps[0], 8, anySet, func(r data) []string {
				s := ""
				if at := int(r.u32(4)); at < len(text) {
					s, _, _ = strings.Cut(string(text[at:]), "\x00")
				}
				return []string{"0x" + hex32(r.u32(0)), itoa(int(int32(r.u32(0)))), s}
			})
			return []Table{sortedBy(t, func(i, j []string) bool { return i[0] < j[0] })}, nil
		}
	}
	// sound events: a map from the event's name to its Wwise id, the same map the other way
	// round, and in older builds one from the id to a small number
	if maps, ok := maps32(d, 0); ok {
		extra := map[uint32]uint32{}
		if len(maps) > 2 {
			for o := 0; o < len(maps[2]); o += 8 {
				extra[maps[2].u32(o)] = maps[2].u32(o + 4)
			}
		}
		columns := []string{"name", "wwise id", "wwise id (hex)"}
		if len(maps) > 2 {
			columns = append(columns, "number")
		}
		return []Table{keep("sounds", "Sound event names and the id Wwise knows them by", columns, maps[0], 8, anySet, func(r data) []string {
			row := []string{names.thin(r.u32(0)), itoa(r.u32(4)), hex32(r.u32(4))}
			if len(maps) > 2 {
				row = append(row, itoa(extra[r.u32(4)]))
			}
			return row
		})}, nil
	}
	// animation events: one map from name to number, then the names in order
	if n := size; powerOfTwo(n) && n < (len(d)-8)/8 {
		o := 4 + 8*n
		if c := int(d.u32(o)); o+4+4*c == len(d) {
			list := d[o+4:]
			return []Table{{"animation-names", "Animation event and state names, in the order the game numbers them", []string{"number", "name"}, c,
				func(i int) []string { return []string{itoa(i), names.thin(list.u32(4 * i))} }}}, nil
		}
	}
	// localization packages: languages x 32 columns of {texts, voices}
	if cols := int(d.u32(4)); size > 0 && size < 64 && cols > 0 && cols < 256 && 8+size*(4+16*cols)+4 == len(d) {
		stride := 4 + 16*cols
		type cell struct{ lang, col, half int }
		var cells []cell
		for l := range size {
			for c := range cols {
				for h := range 2 {
					if d.u64(8+l*stride+4+16*c+8*h) != 0 {
						cells = append(cells, cell{l, c, h})
					}
				}
			}
		}
		return []Table{{"packages", "The packages with each language's texts and voices", []string{"language", "column", "half", "package"}, len(cells),
			func(i int) []string {
				c := cells[i]
				o := 8 + c.lang*stride
				return []string{names.thin(d.u32(o)), itoa(c.col), itoa(c.half), names.hash(d.u64(o + 4 + 16*c.col + 8*c.half))}
			}}}, nil
	}
	if t, ok := packageLookup(d, names); ok {
		return t, nil
	}
	return nil, ErrLayout
}

// packageLookup reads generated_asset_packages_lookup. Its maps from assets to packages have
// several entry sizes and no names, so this only lists the known names in file order: an
// asset is followed by its packages.
func packageLookup(d data, names Names) ([]Table, bool) {
	const endMark = 0xdeadbee7
	if len(d) < 12 || d.u32(len(d)-4) != endMark || names.Known == nil {
		return nil, false
	}
	var at []int
	for o := 4; o+12 <= len(d); o += 4 {
		if v := d.u64(o); v != 0 && names.Known(stingray.Hash{Value: v}) {
			at = append(at, o)
			o += 4
		}
	}
	return []Table{{"names", "Known assets and packages in file order (an asset, then its packages)", []string{"offset", "name"}, len(at),
		func(i int) []string { return []string{fmt.Sprintf("0x%x", at[i]), names.hash(d.u64(at[i]))} }}}, true
}

func sortedBy(t Table, less func(a, b []string) bool) Table {
	rows := make([][]string, t.N)
	for i := range rows {
		rows[i] = t.Row(i)
	}
	sort.SliceStable(rows, func(i, j int) bool { return less(rows[i], rows[j]) })
	t.Row = func(i int) []string { return rows[i] }
	return t
}
