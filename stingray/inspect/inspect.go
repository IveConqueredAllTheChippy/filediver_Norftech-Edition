// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

// Package inspect shows what can be read from any game file, whatever its type:
// a readable tree from a type's own decoder where one exists (physics, Lua bytecode,
// Havok tagfiles, Wwise links, DXBC shader containers), plus generic views that work
// on every file: the first bytes as numbers, embedded text, names resolved from
// hashes and the known signatures found inside. It never fails: a decoder that
// stops early leaves a note and whatever it read so far.
package inspect

import (
	"encoding/binary"
	"fmt"
	"io"
	"strings"

	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/particles"
)

// Node is one line of the readable tree.
type Node struct {
	Label    string  `json:"label"`
	Value    string  `json:"value,omitempty"`
	Offset   int64   `json:"offset"` // byte offset in the main data, -1 = none
	Note     string  `json:"note,omitempty"`
	Children []*Node `json:"children,omitempty"`
}

// N makes a node without an offset.
func N(label, value string, children ...*Node) *Node {
	return &Node{Label: label, Value: value, Offset: -1, Children: children}
}

// NO makes a node with an offset.
func NO(off int, label, value string, children ...*Node) *Node {
	return &Node{Label: label, Value: value, Offset: int64(off), Children: children}
}

// Add appends children and returns n.
func (n *Node) Add(children ...*Node) *Node {
	n.Children = append(n.Children, children...)
	return n
}

// Found is one embedded string or resolved name.
type Found struct {
	Part   stingray.DataType `json:"part"`
	Offset int64             `json:"offset"`
	Text   string            `json:"text"`
	Kind   string            `json:"kind,omitempty"` // names: "file name" (64-bit) or "thin name" (32-bit)
}

// Report is everything read from one file.
type Report struct {
	Type     string   `json:"type"`
	Name     string   `json:"name"`
	Sizes    [3]int   `json:"sizes"` // main, stream, gpu
	Readable []*Node  `json:"readable"`
	Strings  []Found  `json:"strings,omitempty"`
	Names    []Found  `json:"names,omitempty"`
	Notes    []string `json:"notes,omitempty"`
	Decoder  string   `json:"decoder,omitempty"`
}

// Lookup resolves hashes to names. Either function may be nil.
type Lookup struct {
	Hash func(stingray.Hash) (string, bool)
	Thin func(stingray.ThinHash) (string, bool)
}

func (lk Lookup) hash(h stingray.Hash) (string, bool) {
	if lk.Hash == nil || h.Value == 0 {
		return "", false
	}
	return lk.Hash(h)
}

func (lk Lookup) thin(h stingray.ThinHash) (string, bool) {
	if h.Value == 0 {
		return "", false
	}
	if lk.Thin != nil {
		if s, ok := lk.Thin(h); ok {
			return s, ok
		}
	}
	if s, ok := extraThin[h]; ok {
		return s, ok
	}
	return "", false
}

// HashName gives the name or the hex hash.
func (lk Lookup) HashName(h stingray.Hash) string {
	if s, ok := lk.hash(h); ok {
		return s
	}
	return h.String()
}

// ThinName gives the name or the hex hash.
func (lk Lookup) ThinName(h stingray.ThinHash) string {
	if s, ok := lk.thin(h); ok {
		return s
	}
	return h.String()
}

// Decoder reads the main data of one type into readable nodes. It may return
// nodes together with an error: what was read before the error is kept.
type Decoder func(main []byte, lk Lookup) ([]*Node, error)

var decoders = map[stingray.Hash]struct {
	name string
	fn   Decoder
}{}

func register(typ string, name string, fn Decoder) {
	decoders[stingray.Sum(typ)] = struct {
		name string
		fn   Decoder
	}{name, fn}
}

// HasDecoder tells whether a type has its own readable decoder here.
func HasDecoder(typ stingray.Hash) bool {
	_, ok := decoders[typ]
	return ok
}

// Limits keep the generic scans fast on big files.
const (
	ScanLimit  = 8 << 20 // bytes scanned per part for strings and names
	MaxFound   = 5000    // strings or names kept
	minStrLen  = 5
	headerRows = 16 // 4-byte rows shown from the start of the file
)

// Inspect reads what it can from a file. data is indexed by stingray.DataMain,
// DataStream and DataGPU; missing parts are nil.
func Inspect(id stingray.FileID, typeName string, data [3][]byte, lk Lookup) *Report {
	r := &Report{Type: typeName, Name: lk.HashName(id.Name)}
	for i := range data {
		r.Sizes[i] = len(data[i])
	}
	main := data[stingray.DataMain]

	d, ok := decoders[id.Type]
	if hd1, isHD1Type := hd1Decoders[id.Type]; !ok && isHD1Type && len(main) >= 4 && (binary.LittleEndian.Uint32(main) == hd1.version || id.Type == stingray.Sum("particles") && particles.IsHD2(main)) {
		d.name, d.fn, ok = hd1.name, hd1.fn, true
	}
	if ok {
		r.Decoder = d.name
		nodes, err := safeDecode(d.fn, main, lk)
		r.Readable = append(r.Readable, nodes...)
		if err != nil {
			r.Notes = append(r.Notes, fmt.Sprintf("%v: stopped early: %v", d.name, err))
		}
	}

	// Signatures of known embedded formats, in every part.
	if sig := signatureNodes(data); sig != nil {
		r.Readable = append(r.Readable, sig)
	}
	if len(main) > 0 && (r.Decoder == "" || len(r.Notes) > 0) {
		r.Readable = append(r.Readable, headerNode(main, lk))
	}
	r.Readable = append(r.Readable, partsNode(r.Sizes))

	for _, part := range []stingray.DataType{stingray.DataMain, stingray.DataStream} {
		b := data[part]
		if len(b) > ScanLimit {
			r.Notes = append(r.Notes, fmt.Sprintf("%v data is %v; text and names were searched in the first %v only", partName(part), sizeText(len(b)), sizeText(ScanLimit)))
			b = b[:ScanLimit]
		}
		r.Strings = append(r.Strings, scanStrings(b, part, MaxFound-len(r.Strings))...)
	}
	{
		b := main
		if len(b) > ScanLimit {
			b = b[:ScanLimit]
		}
		r.Names = scanNames(b, lk, MaxFound)
	}
	if r.Decoder == "" && (len(r.Names) > 0 || len(r.Strings) > 0) {
		// Without a reader of its own, what was found inside is the most readable part: put it first.
		f := N("Found inside", fmt.Sprintf("%v names, %v pieces of text (all in the Names and Text lists)", len(r.Names), len(r.Strings)))
		for i, x := range r.Names {
			if i == 25 {
				f.Add(N("...", fmt.Sprintf("%v more names", len(r.Names)-i)))
				break
			}
			f.Add(NO(int(x.Offset), x.Kind, x.Text))
		}
		for i, x := range r.Strings {
			if i == 25 {
				f.Add(N("...", fmt.Sprintf("%v more pieces of text", len(r.Strings)-i)))
				break
			}
			n := N("text ("+partName(x.Part)+")", x.Text)
			if x.Part == stingray.DataMain {
				n.Offset = x.Offset
			}
			f.Add(n)
		}
		r.Readable = append([]*Node{f}, r.Readable...)
	}
	if len(r.Strings) >= MaxFound {
		r.Notes = append(r.Notes, fmt.Sprintf("only the first %v strings are listed", MaxFound))
	}
	if len(r.Names) >= MaxFound {
		r.Notes = append(r.Notes, fmt.Sprintf("only the first %v names are listed", MaxFound))
	}
	return r
}

func safeDecode(fn Decoder, main []byte, lk Lookup) (nodes []*Node, err error) {
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("decoder crashed: %v", p)
		}
	}()
	return fn(main, lk)
}

func partName(p stingray.DataType) string {
	switch p {
	case stingray.DataMain:
		return "main"
	case stingray.DataStream:
		return "stream"
	case stingray.DataGPU:
		return "gpu"
	}
	return "?"
}

// PartName names a data part ("main", "stream", "gpu").
func PartName(p stingray.DataType) string { return partName(p) }

func sizeText(n int) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.1f KB", float64(n)/(1<<10))
	}
	return fmt.Sprintf("%v bytes", n)
}

func partsNode(sizes [3]int) *Node {
	n := N("Data parts", "")
	for i, s := range sizes {
		v := "none"
		if s > 0 {
			v = sizeText(s)
		}
		n.Add(N(partName(stingray.DataType(i)), v))
	}
	return n
}

// WriteText writes the report as indented plain text.
func (r *Report) WriteText(w io.Writer) error {
	var sb strings.Builder
	fmt.Fprintf(&sb, "%v.%v\n", r.Name, r.Type)
	if r.Decoder != "" {
		fmt.Fprintf(&sb, "read as: %v\n", r.Decoder)
	}
	for _, n := range r.Notes {
		fmt.Fprintf(&sb, "note: %v\n", n)
	}
	var walk func(n *Node, depth int)
	walk = func(n *Node, depth int) {
		sb.WriteString(strings.Repeat("  ", depth))
		sb.WriteString(n.Label)
		if n.Value != "" {
			sb.WriteString(": ")
			sb.WriteString(n.Value)
		}
		if n.Offset >= 0 {
			fmt.Fprintf(&sb, "  @0x%x", n.Offset)
		}
		if n.Note != "" {
			fmt.Fprintf(&sb, "  (%v)", n.Note)
		}
		sb.WriteByte('\n')
		for _, c := range n.Children {
			walk(c, depth+1)
		}
	}
	for _, n := range r.Readable {
		walk(n, 0)
	}
	if len(r.Names) > 0 {
		fmt.Fprintf(&sb, "Names found (%v)\n", len(r.Names))
		for _, f := range r.Names {
			fmt.Fprintf(&sb, "  @0x%x %v: %v\n", f.Offset, f.Kind, f.Text)
		}
	}
	if len(r.Strings) > 0 {
		fmt.Fprintf(&sb, "Text found (%v)\n", len(r.Strings))
		for _, f := range r.Strings {
			fmt.Fprintf(&sb, "  %v@0x%x %q\n", partName(f.Part), f.Offset, f.Text)
		}
	}
	_, err := io.WriteString(w, sb.String())
	return err
}
