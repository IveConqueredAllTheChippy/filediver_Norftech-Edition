// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

// Package tables reads the game files that are lists at heart (lookup tables, level tags,
// sound event settings, surface materials, ...) into plain tables, for the .tsv export and
// the table view (FORK.md 214).
package tables

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"

	"github.com/xypwn/filediver/stingray"
)

// Table is one list. Rows are made on demand, as some files hold 200,000 of them.
type Table struct {
	Name    string // short, usable in a file name
	Title   string // one sentence about what the rows are
	Columns []string
	N       int
	Row     func(i int) []string
}

// Names gives the names of hashes. Both functions must give the hash as text for unknown ones.
type Names struct {
	Hash  func(stingray.Hash) string
	Thin  func(stingray.ThinHash) string
	Known func(stingray.Hash) bool // optional
}

func (n Names) hash(v uint64) string {
	if v == 0 {
		return ""
	}
	return n.Hash(stingray.Hash{Value: v})
}

func (n Names) thin(v uint32) string {
	if v == 0 {
		return ""
	}
	return n.Thin(stingray.ThinHash{Value: v})
}

// ErrLayout means that the file does not have a layout this package knows.
var ErrLayout = errors.New("unknown layout")

var readers = map[string]func(data, Names) ([]Table, error){
	"hash_lookup":              hashLookup,
	"geleta":                   levelTags,
	"wwise_properties":         wwiseProperties,
	"network_config":           networkConfig,
	"havok_physics_properties": physicsProperties,
	"vector_field":             vectorField,
	"renderable":               renderable,
}

// Has tells whether a type can be read as tables.
func Has(typ string) bool { return readers[typ] != nil }

// Types lists the readable types.
func Types() []string {
	var out []string
	for t := range readers {
		out = append(out, t)
	}
	return out
}

// Read reads a file's main data. It never panics on a broken file.
func Read(typ string, main []byte, names Names) (out []Table, err error) {
	fn := readers[typ]
	if fn == nil {
		return nil, fmt.Errorf("%v files are not tables", typ)
	}
	defer func() {
		if r := recover(); r != nil {
			out, err = nil, fmt.Errorf("broken file: %v", r)
		}
	}()
	return fn(main, names)
}

// WriteTSV writes a table with a header line. Tabs and line breaks inside values become spaces.
func (t Table) WriteTSV(w io.Writer) error {
	bw := bufio.NewWriter(w)
	clean := strings.NewReplacer("\t", " ", "\n", " ", "\r", " ")
	line := func(cells []string) {
		for i, c := range cells {
			if i > 0 {
				bw.WriteByte('\t')
			}
			clean.WriteString(bw, c)
		}
		bw.WriteByte('\n')
	}
	line(t.Columns)
	for i := range t.N {
		line(t.Row(i))
	}
	return bw.Flush()
}

// data is a little-endian file. Reads past the end panic; Read turns that into an error.
type data []byte

func (d data) u16(o int) uint16  { return binary.LittleEndian.Uint16(d[o:]) }
func (d data) u32(o int) uint32  { return binary.LittleEndian.Uint32(d[o:]) }
func (d data) u64(o int) uint64  { return binary.LittleEndian.Uint64(d[o:]) }
func (d data) f32(o int) float32 { return math.Float32frombits(d.u32(o)) }

// list gives n rows of size bytes at o, or panics when they do not fit.
func (d data) list(o, n, size int) data {
	if o < 0 || n < 0 || o > len(d) || n > (len(d)-o)/size {
		panic(fmt.Sprintf("%v rows of %v bytes at %#x do not fit", n, size, o))
	}
	return d[o : o+n*size]
}

func ftoa(f float32) string { return strconv.FormatFloat(float64(f), 'g', 6, 32) }
func itoa[T ~int | ~uint8 | ~uint16 | ~uint32](v T) string {
	return strconv.FormatInt(int64(v), 10)
}
func hex32(v uint32) string { return fmt.Sprintf("%08x", v) }

// nonzero gives a value's text, empty for 0.
func nonzero(v uint32) string {
	if v == 0 {
		return ""
	}
	return itoa(v)
}

// keep makes a table of the rows of d (size bytes each) that used accepts.
func keep(name, title string, columns []string, d data, size int, used func(data) bool, row func(data) []string) Table {
	var idx []int32
	for o := 0; o+size <= len(d); o += size {
		if used(d[o : o+size]) {
			idx = append(idx, int32(o))
		}
	}
	return Table{name, title, columns, len(idx), func(i int) []string { o := int(idx[i]); return row(d[o : o+size]) }}
}

func anySet(d data) bool {
	for _, b := range d {
		if b != 0 {
			return true
		}
	}
	return false
}
