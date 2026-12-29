// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package inspect

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// The game's lua files are a short Stingray header followed by a standard
// Lua 5.1 binary chunk ("\x1bLuaQ"). This lists every function with its
// constants, locals, upvalues and a disassembly. Decompiling is left to
// outside tools (unluac, luadec): export the file as .luac for them.

func init() {
	register("lua", "Lua 5.1 bytecode", decodeLua)
}

// LuaChunkStart returns where the Lua binary chunk begins inside a lua file's
// main data, or -1.
func LuaChunkStart(main []byte) int {
	start := main[:min(len(main), 256)]
	if i := bytes.Index(start, []byte("\x1bLua")); i >= 0 {
		return i
	}
	return bytes.Index(start, []byte(luaJITSignature)) // Helldivers 1
}

func decodeLua(main []byte, lk Lookup) ([]*Node, error) {
	start := LuaChunkStart(main)
	if start < 0 {
		return nil, errors.New("no Lua chunk signature found")
	}
	var nodes []*Node
	if start > 0 {
		h := NO(0, "Stingray header", fmt.Sprintf("%v bytes before the Lua chunk", start))
		for off := 0; off+4 <= start; off += 4 {
			v := binary.LittleEndian.Uint32(main[off:])
			h.Add(NO(off, fmt.Sprintf("+0x%02x", off), fmt.Sprintf("u32 %v (0x%x)", v, v)))
		}
		nodes = append(nodes, h)
	}
	if bytes.HasPrefix(main[start:], []byte(luaJITSignature)) {
		jit, err := decodeLuaJIT(main, start)
		return append(nodes, jit...), err
	}
	l := &luaReader{b: main, p: start}
	hdr, err := l.header()
	nodes = append(nodes, hdr)
	if err != nil {
		return nodes, err
	}
	fn, err := l.function("main chunk", 0)
	if fn != nil {
		nodes = append(nodes, fn)
	}
	if err == nil && l.p != len(main) {
		nodes = append(nodes, N("Trailing bytes", fmt.Sprint(len(main)-l.p)))
	}
	return nodes, err
}

type luaReader struct {
	b                          []byte
	p                          int
	order                      binary.ByteOrder
	sizeInt, sizeT, sizeNumber int
	integral                   bool
	funcs                      int
}

func (l *luaReader) need(n int) error {
	if n < 0 || l.p+n > len(l.b) {
		return errShort
	}
	return nil
}

func (l *luaReader) byte_() (byte, error) {
	if err := l.need(1); err != nil {
		return 0, err
	}
	l.p++
	return l.b[l.p-1], nil
}

func (l *luaReader) uint(size int) (uint64, error) {
	if err := l.need(size); err != nil {
		return 0, err
	}
	var v uint64
	switch size {
	case 4:
		v = uint64(l.order.Uint32(l.b[l.p:]))
	case 8:
		v = l.order.Uint64(l.b[l.p:])
	default:
		return 0, fmt.Errorf("unsupported integer size %v", size)
	}
	l.p += size
	return v, nil
}

func (l *luaReader) int_() (int, error) {
	v, err := l.uint(l.sizeInt)
	if l.sizeInt == 4 {
		return int(int32(v)), err
	}
	return int(v), err
}

func (l *luaReader) count() (int, error) {
	n, err := l.int_()
	if err != nil {
		return 0, err
	}
	// Every counted item takes at least one byte.
	if n < 0 || n > len(l.b)-l.p {
		return 0, fmt.Errorf("bad count %v at 0x%x", n, l.p-l.sizeInt)
	}
	return n, nil
}

func (l *luaReader) str() (string, bool, error) {
	n, err := l.uint(l.sizeT)
	if err != nil {
		return "", false, err
	}
	if n == 0 {
		return "", false, nil
	}
	if n > uint64(len(l.b)) {
		return "", false, fmt.Errorf("bad string size %v", n)
	}
	if err := l.need(int(n)); err != nil {
		return "", false, err
	}
	s := string(l.b[l.p : l.p+int(n)-1]) // drop the terminating 0
	l.p += int(n)
	return s, true, nil
}

func (l *luaReader) number() (string, error) {
	v, err := l.uint(l.sizeNumber)
	if err != nil {
		return "", err
	}
	if l.integral {
		return fmt.Sprint(int64(v)), nil
	}
	if l.sizeNumber == 4 {
		return strconv.FormatFloat(float64(math.Float32frombits(uint32(v))), 'g', -1, 32), nil
	}
	return strconv.FormatFloat(math.Float64frombits(v), 'g', -1, 64), nil
}

func (l *luaReader) header() (*Node, error) {
	n := NO(l.p, "Lua chunk header", "")
	if err := l.need(12); err != nil {
		return n, err
	}
	h := l.b[l.p : l.p+12]
	l.p += 12
	if h[4] != 0x51 {
		n.Value = fmt.Sprintf("Lua version 0x%02x", h[4])
		return n, fmt.Errorf("only Lua 5.1 (0x51) is read, this is 0x%02x", h[4])
	}
	if h[6] == 1 {
		l.order = binary.LittleEndian
	} else {
		l.order = binary.BigEndian
	}
	l.sizeInt, l.sizeT, l.sizeNumber = int(h[7]), int(h[8]), int(h[10])
	l.integral = h[11] != 0
	n.Value = "Lua 5.1"
	n.Add(
		N("format", fmt.Sprint(h[5])),
		N("byte order", map[bool]string{true: "little endian", false: "big endian"}[h[6] == 1]),
		N("int / size_t / instruction / number sizes", fmt.Sprintf("%v / %v / %v / %v", h[7], h[8], h[9], h[10])),
		N("numbers", map[bool]string{true: "integers", false: "floating point"}[l.integral]),
	)
	if h[9] != 4 || (l.sizeInt != 4 && l.sizeInt != 8) || (l.sizeT != 4 && l.sizeT != 8) || (l.sizeNumber != 4 && l.sizeNumber != 8) {
		return n, errors.New("unusual type sizes")
	}
	return n, nil
}

var luaOpNames = [...]string{
	"MOVE", "LOADK", "LOADBOOL", "LOADNIL", "GETUPVAL", "GETGLOBAL", "GETTABLE", "SETGLOBAL",
	"SETUPVAL", "SETTABLE", "NEWTABLE", "SELF", "ADD", "SUB", "MUL", "DIV", "MOD", "POW", "UNM",
	"NOT", "LEN", "CONCAT", "JMP", "EQ", "LT", "LE", "TEST", "TESTSET", "CALL", "TAILCALL",
	"RETURN", "FORLOOP", "FORPREP", "TFORLOOP", "SETLIST", "CLOSE", "CLOSURE", "VARARG",
}

const maxListedInstructions = 3000

func (l *luaReader) function(label string, depth int) (*Node, error) {
	if depth > 64 {
		return nil, errors.New("functions nested too deep")
	}
	l.funcs++
	n := NO(l.p, label, "")
	source, hasSource, err := l.str()
	if err != nil {
		return n, err
	}
	lineDef, err := l.int_()
	if err != nil {
		return n, err
	}
	lastLine, err := l.int_()
	if err != nil {
		return n, err
	}
	var hdr [4]byte
	for i := range hdr {
		if hdr[i], err = l.byte_(); err != nil {
			return n, err
		}
	}
	nups, nparams, vararg, maxStack := hdr[0], hdr[1], hdr[2], hdr[3]
	desc := fmt.Sprintf("%v parameters", nparams)
	if vararg&2 != 0 || vararg&1 != 0 {
		desc += " + ..."
	}
	if lineDef > 0 {
		desc = fmt.Sprintf("lines %v-%v, ", lineDef, lastLine) + desc
	}
	n.Value = desc
	if hasSource {
		n.Add(N("source", source))
	}
	n.Add(N("upvalues / stack size", fmt.Sprintf("%v / %v", nups, maxStack)))

	// Code
	ncode, err := l.count()
	if err != nil {
		return n, err
	}
	codeOff := l.p
	if err := l.need(ncode * 4); err != nil {
		return n, err
	}
	code := make([]uint32, ncode)
	for i := range code {
		code[i] = l.order.Uint32(l.b[l.p:])
		l.p += 4
	}

	// Constants
	nk, err := l.count()
	if err != nil {
		return n, err
	}
	consts := make([]string, 0, nk)
	kNode := N("Constants", fmt.Sprint(nk))
	for i := 0; i < nk; i++ {
		t, err := l.byte_()
		if err != nil {
			return n, err
		}
		var text string
		switch t {
		case 0:
			text = "nil"
		case 1:
			b, err := l.byte_()
			if err != nil {
				return n, err
			}
			text = fmt.Sprint(b != 0)
		case 3:
			if text, err = l.number(); err != nil {
				return n, err
			}
		case 4:
			s, _, err := l.str()
			if err != nil {
				return n, err
			}
			text = strconv.Quote(s)
		default:
			return n, fmt.Errorf("unknown constant type %v at 0x%x", t, l.p-1)
		}
		consts = append(consts, text)
		kNode.Add(N(fmt.Sprintf("K%v", i), text))
	}

	// Nested functions
	np, err := l.count()
	if err != nil {
		return n, err
	}
	var protos []*Node
	for i := 0; i < np; i++ {
		c, err := l.function(fmt.Sprintf("function %v", i), depth+1)
		if c != nil {
			protos = append(protos, c)
		}
		if err != nil {
			n.Add(protos...)
			return n, err
		}
	}

	// Debug info: line numbers, locals, upvalue names
	nlines, err := l.count()
	if err != nil {
		return n, err
	}
	if err := l.need(nlines * l.sizeInt); err != nil {
		return n, err
	}
	lines := make([]int, nlines)
	for i := range lines {
		if lines[i], err = l.int_(); err != nil {
			return n, err
		}
	}
	nloc, err := l.count()
	if err != nil {
		return n, err
	}
	var locals []string
	for i := 0; i < nloc; i++ {
		s, _, err := l.str()
		if err != nil {
			return n, err
		}
		from, err := l.int_()
		if err != nil {
			return n, err
		}
		to, err := l.int_()
		if err != nil {
			return n, err
		}
		locals = append(locals, fmt.Sprintf("%v (pc %v-%v)", s, from, to))
	}
	nupn, err := l.count()
	if err != nil {
		return n, err
	}
	var upNames []string
	for i := 0; i < nupn; i++ {
		s, _, err := l.str()
		if err != nil {
			return n, err
		}
		upNames = append(upNames, s)
	}

	if len(locals) > 0 {
		ln := N("Locals", fmt.Sprint(len(locals)))
		for _, s := range locals {
			ln.Add(N(s, ""))
		}
		n.Add(ln)
	}
	if len(upNames) > 0 {
		n.Add(N("Upvalue names", strings.Join(upNames, ", ")))
	}
	if nk > 0 {
		n.Add(kNode)
	}
	cNode := NO(codeOff, "Code", fmt.Sprintf("%v instructions", ncode))
	for pc, ins := range code {
		if pc >= maxListedInstructions {
			cNode.Add(N("...", fmt.Sprintf("%v more", ncode-pc)))
			break
		}
		line := ""
		if pc < len(lines) {
			line = fmt.Sprintf("[%v] ", lines[pc])
		}
		cNode.Add(NO(codeOff+4*pc, fmt.Sprintf("%4d %v", pc+1, line), luaDisasm(ins, pc, consts, upNames)))
	}
	n.Add(cNode)
	n.Add(protos...)
	return n, nil
}

func luaDisasm(ins uint32, pc int, k []string, ups []string) string {
	op := ins & 0x3f
	a := int((ins >> 6) & 0xff)
	c := int((ins >> 14) & 0x1ff)
	b := int((ins >> 23) & 0x1ff)
	bx := int(ins >> 14)
	sbx := bx - 131071
	if int(op) >= len(luaOpNames) {
		return fmt.Sprintf("op%v 0x%08x", op, ins)
	}
	name := luaOpNames[op]
	kText := func(i int) string {
		if i >= 0 && i < len(k) {
			return k[i]
		}
		return fmt.Sprintf("K%v?", i)
	}
	rk := func(x int) string {
		if x >= 256 {
			return kText(x - 256)
		}
		return fmt.Sprintf("R%v", x)
	}
	up := func(i int) string {
		if i < len(ups) {
			return ups[i]
		}
		return fmt.Sprintf("U%v", i)
	}
	switch name {
	case "LOADK":
		return fmt.Sprintf("%-9v R%v = %v", name, a, kText(bx))
	case "GETGLOBAL":
		return fmt.Sprintf("%-9v R%v = %v", name, a, unquote(kText(bx)))
	case "SETGLOBAL":
		return fmt.Sprintf("%-9v %v = R%v", name, unquote(kText(bx)), a)
	case "CLOSURE":
		return fmt.Sprintf("%-9v R%v = function %v", name, a, bx)
	case "JMP":
		return fmt.Sprintf("%-9v to %v", name, pc+2+sbx)
	case "FORLOOP", "FORPREP":
		return fmt.Sprintf("%-9v R%v to %v", name, a, pc+2+sbx)
	case "MOVE":
		return fmt.Sprintf("%-9v R%v = R%v", name, a, b)
	case "LOADBOOL":
		return fmt.Sprintf("%-9v R%v = %v", name, a, b != 0)
	case "LOADNIL":
		return fmt.Sprintf("%-9v R%v..R%v = nil", name, a, b)
	case "GETUPVAL":
		return fmt.Sprintf("%-9v R%v = %v", name, a, up(b))
	case "SETUPVAL":
		return fmt.Sprintf("%-9v %v = R%v", name, up(b), a)
	case "GETTABLE":
		return fmt.Sprintf("%-9v R%v = R%v[%v]", name, a, b, rk(c))
	case "SETTABLE":
		return fmt.Sprintf("%-9v R%v[%v] = %v", name, a, rk(b), rk(c))
	case "SELF":
		return fmt.Sprintf("%-9v R%v = R%v:%v", name, a, b, unquote(rk(c)))
	case "ADD", "SUB", "MUL", "DIV", "MOD", "POW":
		sym := map[string]string{"ADD": "+", "SUB": "-", "MUL": "*", "DIV": "/", "MOD": "%", "POW": "^"}[name]
		return fmt.Sprintf("%-9v R%v = %v %v %v", name, a, rk(b), sym, rk(c))
	case "EQ", "LT", "LE":
		sym := map[string]string{"EQ": "==", "LT": "<", "LE": "<="}[name]
		if a == 0 {
			sym = map[string]string{"EQ": "~=", "LT": ">=", "LE": ">"}[name]
		}
		return fmt.Sprintf("%-9v if %v %v %v then skip", name, rk(b), sym, rk(c))
	case "CONCAT":
		return fmt.Sprintf("%-9v R%v = R%v .. ... .. R%v", name, a, b, c)
	case "CALL", "TAILCALL":
		return fmt.Sprintf("%-9v R%v(%v args) -> %v results", name, a, argCount(b), argCount(c))
	case "RETURN":
		return fmt.Sprintf("%-9v %v values from R%v", name, argCount(b), a)
	}
	return fmt.Sprintf("%-9v %v %v %v", name, a, b, c)
}

func argCount(x int) string {
	if x == 0 {
		return "variable"
	}
	return fmt.Sprint(x - 1)
}

func unquote(s string) string {
	if u, err := strconv.Unquote(s); err == nil {
		return u
	}
	return s
}
