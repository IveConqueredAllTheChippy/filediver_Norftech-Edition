// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package inspect

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Helldivers 1's lua files hold LuaJIT 2.0 bytecode ("\x1bLJ\x01"), without
// line numbers and local names. This lists every function with its constants and
// a disassembly, like lua.go does for Lua 5.1.

const luaJITSignature = "\x1bLJ"

// Function flags.
const (
	luaJITStripped = 0x02
	luaJITVararg   = 0x02
)

var luaJITOpNames = strings.Fields(`
	ISLT ISGE ISLE ISGT ISEQV ISNEV ISEQS ISNES ISEQN ISNEN ISEQP ISNEP ISTC ISFC IST ISF
	MOV NOT UNM LEN ADDVN SUBVN MULVN DIVVN MODVN ADDNV SUBNV MULNV DIVNV MODNV
	ADDVV SUBVV MULVV DIVVV MODVV POW CAT KSTR KCDATA KSHORT KNUM KPRI KNIL
	UGET USETV USETS USETN USETP UCLO FNEW TNEW TDUP GGET GSET TGETV TGETS TGETB
	TSETV TSETS TSETB TSETM CALLM CALL CALLMT CALLT ITERC ITERN VARG ISNEXT
	RETM RET RET0 RET1 FORI JFORI FORL IFORL JFORL ITERL IITERL JITERL LOOP ILOOP JLOOP JMP`)

type luaJITReader struct {
	b   []byte
	p   int
	err error
}

func (l *luaJITReader) bytes(n int) []byte {
	if l.err != nil || n < 0 || n > len(l.b)-l.p {
		if l.err == nil {
			l.err = errShort
		}
		return nil
	}
	l.p += n
	return l.b[l.p-n : l.p]
}

func (l *luaJITReader) u8() int {
	if b := l.bytes(1); b != nil {
		return int(b[0])
	}
	return 0
}

// uleb reads a number of up to 32 bits stored 7 bits at a time.
func (l *luaJITReader) uleb() int {
	v := uint64(0)
	for shift := 0; shift < 35; shift += 7 {
		b := l.u8()
		v |= uint64(b&0x7f) << shift
		if b < 0x80 {
			break
		}
	}
	return int(uint32(v))
}

// count reads the length of a list whose items take at least a byte each.
func (l *luaJITReader) count() int {
	n := l.uleb()
	if l.err == nil && n > len(l.b)-l.p {
		l.err = fmt.Errorf("bad count %v at 0x%x", n, l.p)
	}
	if l.err != nil {
		return 0
	}
	return n
}

func (l *luaJITReader) double() string {
	lo := uint32(l.uleb())
	return luaJITNumber(lo, uint32(l.uleb()))
}

func luaJITNumber(lo, hi uint32) string {
	return strconv.FormatFloat(math.Float64frombits(uint64(hi)<<32|uint64(lo)), 'g', -1, 64)
}

// tableItem reads a key or value of a constant table.
func (l *luaJITReader) tableItem() string {
	switch t := l.uleb(); t {
	case 0:
		return "nil"
	case 1:
		return "false"
	case 2:
		return "true"
	case 3:
		return fmt.Sprint(int32(l.uleb()))
	case 4:
		return l.double()
	default:
		return strconv.Quote(string(l.bytes(t - 5)))
	}
}

func (l *luaJITReader) table() *Node {
	numArray, numHash := l.count(), l.count()
	n := N("", "table")
	for i := 0; i < numArray && l.err == nil; i++ {
		v := l.tableItem()
		if i > 0 || v != "nil" { // item 0 is always there
			n.Add(N(fmt.Sprintf("[%v]", i), v))
		}
	}
	for i := 0; i < numHash && l.err == nil; i++ {
		k := l.tableItem()
		n.Add(N(unquote(k), l.tableItem()))
	}
	return n
}

func decodeLuaJIT(main []byte, start int) ([]*Node, error) {
	l := &luaJITReader{b: main, p: start + len(luaJITSignature)}
	hdr := NO(start, "Lua chunk header", "LuaJIT")
	nodes := []*Node{hdr}
	if version := l.u8(); version != 1 {
		return nodes, fmt.Errorf("only LuaJIT 2.0 bytecode (version 1) is read, this is version %v", version)
	}
	flags := l.uleb()
	hdr.Value = "LuaJIT 2.0"
	stripped := flags&luaJITStripped != 0
	if flags&1 != 0 {
		return nodes, errors.New("big endian LuaJIT bytecode is not read")
	}
	if !stripped {
		hdr.Add(N("source", string(l.bytes(l.count()))))
	}

	// A function comes after the functions defined in it.
	var pending []*Node
	num := 0
	for l.err == nil {
		size := l.uleb()
		if size == 0 || l.err != nil {
			break
		}
		off := l.p
		body := l.bytes(size)
		if l.err != nil {
			break
		}
		f := &luaJITReader{b: main[:off+len(body)], p: off}
		n, children := f.function(stripped, &pending)
		num++
		n.Offset = int64(off)
		n.Label = fmt.Sprintf("function %v", num)
		n.Add(children...)
		pending = append(pending, n)
		if f.err != nil {
			l.err = fmt.Errorf("function at 0x%x: %w", off, f.err)
		}
	}
	if l.err == nil && len(pending) == 1 {
		pending[0].Label = "main chunk"
	}
	hdr.Add(N("functions", fmt.Sprint(num)))
	return append(nodes, pending...), l.err
}

// function reads one function. The functions defined in it are taken from the end of pending.
func (l *luaJITReader) function(stripped bool, pending *[]*Node) (n *Node, children []*Node) {
	flags, params, stack, numUpvalues := l.u8(), l.u8(), l.u8(), l.u8()
	numConsts, numNumbers, numCode := l.count(), l.count(), l.count()
	if !stripped {
		if l.uleb() > 0 {
			l.uleb() // first line
			l.uleb() // number of lines
		}
	}
	desc := fmt.Sprintf("%v parameters", params)
	if flags&luaJITVararg != 0 {
		desc += " + ..."
	}
	n = N("", desc, N("upvalues / stack size", fmt.Sprintf("%v / %v", numUpvalues, stack)))
	codeOff := l.p
	code := l.bytes(4 * numCode)
	l.bytes(2 * numUpvalues)

	consts := make([]string, numConsts)
	cNode := N("Constants", fmt.Sprint(numConsts+numNumbers))
	for i := numConsts - 1; i >= 0 && l.err == nil; i-- { // stored last to first
		item := N(fmt.Sprintf("K%v", i), "")
		switch t := l.uleb(); t {
		case 0:
			if len(*pending) == 0 {
				l.err = errors.New("missing inner function")
				return n, children
			}
			c := (*pending)[len(*pending)-1]
			*pending = (*pending)[:len(*pending)-1]
			children = append(children, c)
			item.Value = c.Label
		case 1:
			t := l.table()
			item.Value, item.Children = t.Value, t.Children
		case 2, 3:
			lo := uint32(l.uleb())
			v := uint64(uint32(l.uleb()))<<32 | uint64(lo)
			if item.Value = fmt.Sprintf("%vULL", v); t == 2 {
				item.Value = fmt.Sprintf("%vLL", int64(v))
			}
		case 4:
			re := l.double()
			item.Value = fmt.Sprintf("%v + %vi", re, l.double())
		default:
			item.Value = strconv.Quote(string(l.bytes(t - 5)))
		}
		consts[i] = item.Value
		cNode.Add(item)
	}
	numbers := make([]string, numNumbers)
	for i := range numbers {
		if l.err != nil {
			break
		}
		// 33 bits: the lowest tells whether a float64's high half follows.
		first := l.u8()
		v := uint64(first&0x7f) >> 1
		if first >= 0x80 {
			v |= uint64(uint32(l.uleb())) << 6
		}
		if first&1 != 0 {
			numbers[i] = luaJITNumber(uint32(v), uint32(l.uleb()))
		} else {
			numbers[i] = fmt.Sprint(int32(uint32(v)))
		}
		cNode.Add(N(fmt.Sprintf("N%v", i), numbers[i]))
	}
	if len(cNode.Children) > 0 {
		n.Add(cNode)
	}

	list := NO(codeOff, "Code", fmt.Sprintf("%v instructions", numCode))
	for pc := 0; pc < len(code)/4; pc++ {
		if pc >= maxListedInstructions {
			list.Add(N("...", fmt.Sprintf("%v more", numCode-pc)))
			break
		}
		list.Add(NO(codeOff+4*pc, fmt.Sprintf("%4d", pc+1), luaJITDisasm(binary.LittleEndian.Uint32(code[4*pc:]), pc, consts, numbers)))
	}
	n.Add(list)
	return n, children
}

func luaJITDisasm(ins uint32, pc int, consts, numbers []string) string {
	op, a, c, b, d := int(ins&0xff), int(ins>>8&0xff), int(ins>>16&0xff), int(ins>>24), int(ins>>16)
	if op >= len(luaJITOpNames) {
		return fmt.Sprintf("op%v 0x%08x", op, ins)
	}
	name := luaJITOpNames[op]
	pick := func(list []string, prefix string, i int) string {
		if i < len(list) {
			return list[i]
		}
		return fmt.Sprintf("%v%v?", prefix, i)
	}
	str := func(i int) string { return pick(consts, "K", i) }
	num := func(i int) string { return pick(numbers, "N", i) }
	primitive := func(i int) string { return pick([]string{"nil", "false", "true"}, "P", i) }
	jump := pc + 2 + d - 0x8000
	line := func(format string, args ...any) string {
		return fmt.Sprintf("%-6v ", name) + fmt.Sprintf(format, args...)
	}
	switch name {
	case "ISLT", "ISGE", "ISLE", "ISGT", "ISEQV", "ISNEV":
		sym := map[string]string{"ISLT": "<", "ISGE": ">=", "ISLE": "<=", "ISGT": ">", "ISEQV": "==", "ISNEV": "~="}[name]
		return line("if R%v %v R%v", a, sym, d)
	case "ISEQS":
		return line("if R%v == %v", a, str(d))
	case "ISNES":
		return line("if R%v ~= %v", a, str(d))
	case "ISEQN":
		return line("if R%v == %v", a, num(d))
	case "ISNEN":
		return line("if R%v ~= %v", a, num(d))
	case "ISEQP":
		return line("if R%v == %v", a, primitive(d))
	case "ISNEP":
		return line("if R%v ~= %v", a, primitive(d))
	case "ISTC":
		return line("if R%v then R%v = it", d, a)
	case "ISFC":
		return line("if not R%v then R%v = it", d, a)
	case "IST":
		return line("if R%v", d)
	case "ISF":
		return line("if not R%v", d)
	case "MOV":
		return line("R%v = R%v", a, d)
	case "NOT":
		return line("R%v = not R%v", a, d)
	case "UNM":
		return line("R%v = -R%v", a, d)
	case "LEN":
		return line("R%v = #R%v", a, d)
	case "POW":
		return line("R%v = R%v ^ R%v", a, b, c)
	case "CAT":
		return line("R%v = R%v .. ... .. R%v", a, b, c)
	case "KSTR", "KCDATA":
		return line("R%v = %v", a, str(d))
	case "KSHORT":
		return line("R%v = %v", a, int16(d))
	case "KNUM":
		return line("R%v = %v", a, num(d))
	case "KPRI":
		return line("R%v = %v", a, primitive(d))
	case "KNIL":
		return line("R%v..R%v = nil", a, d)
	case "UGET":
		return line("R%v = U%v", a, d)
	case "USETV":
		return line("U%v = R%v", a, d)
	case "USETS":
		return line("U%v = %v", a, str(d))
	case "USETN":
		return line("U%v = %v", a, num(d))
	case "USETP":
		return line("U%v = %v", a, primitive(d))
	case "FNEW":
		return line("R%v = %v", a, str(d))
	case "TNEW":
		return line("R%v = {}", a)
	case "TDUP":
		return line("R%v = K%v (table)", a, d)
	case "GGET":
		return line("R%v = %v", a, unquote(str(d)))
	case "GSET":
		return line("%v = R%v", unquote(str(d)), a)
	case "TGETV":
		return line("R%v = R%v[R%v]", a, b, c)
	case "TGETS":
		return line("R%v = R%v.%v", a, b, unquote(str(c)))
	case "TGETB":
		return line("R%v = R%v[%v]", a, b, c)
	case "TSETV":
		return line("R%v[R%v] = R%v", b, c, a)
	case "TSETS":
		return line("R%v.%v = R%v", b, unquote(str(c)), a)
	case "TSETB":
		return line("R%v[%v] = R%v", b, c, a)
	case "CALL", "ITERC", "ITERN":
		return line("R%v(%v args) -> %v results", a, argCount(c), argCount(b))
	case "CALLM":
		return line("R%v(%v args + ...) -> %v results", a, c, argCount(b))
	case "CALLT":
		return line("return R%v(%v args)", a, argCount(d))
	case "CALLMT":
		return line("return R%v(%v args + ...)", a, d)
	case "VARG":
		return line("R%v = ... (%v values)", a, argCount(b))
	case "RET":
		return line("%v values from R%v", argCount(d), a)
	case "RET0":
		return line("")
	case "RET1":
		return line("R%v", a)
	case "UCLO", "ISNEXT", "FORI", "JFORI", "FORL", "IFORL", "ITERL", "IITERL", "LOOP", "ILOOP", "JMP":
		return line("R%v, to %v", a, jump)
	}
	if len(name) == 5 && op >= 20 && op < 35 { // arithmetic: VN, NV, VV
		sym := map[string]string{"ADD": "+", "SUB": "-", "MUL": "*", "DIV": "/", "MOD": "%"}[name[:3]]
		switch name[3:] {
		case "VN":
			return line("R%v = R%v %v %v", a, b, sym, num(c))
		case "NV":
			return line("R%v = %v %v R%v", a, num(c), sym, b)
		}
		return line("R%v = R%v %v R%v", a, b, sym, c)
	}
	return line("%v %v", a, d)
}
