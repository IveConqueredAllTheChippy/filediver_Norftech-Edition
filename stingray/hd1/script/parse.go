// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

// Package script evaluates the settings scripts of the first Helldivers game.
//
// The game keeps its settings (which units make up an armour, what is mounted on a
// vehicle) in Lua files compiled to LuaJIT 2.0 bytecode, whose only job is to build
// tables. This runs that bytecode in a small sandbox with no access to anything outside
// of it: engine functions do not exist, so calling one gives an unknown value, and a
// script that runs for too long is stopped.
package script

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
)

const signature = "\x1bLJ\x01"

var errShort = errors.New("unexpected end of bytecode")

// proto is a compiled function.
type proto struct {
	numParams int
	stackSize int
	vararg    bool
	code      []uint32
	upvalues  []uint16 // 0x8000 set: register of the enclosing function, else its upvalue
	consts    []any    // string, *Table (copied when used), *proto, or unknown
	numbers   []float64
}

type reader struct {
	b   []byte
	p   int
	err error
}

func (r *reader) bytes(n int) []byte {
	if r.err != nil || n < 0 || n > len(r.b)-r.p {
		if r.err == nil {
			r.err = errShort
		}
		return nil
	}
	r.p += n
	return r.b[r.p-n : r.p]
}

func (r *reader) u8() int {
	if b := r.bytes(1); b != nil {
		return int(b[0])
	}
	return 0
}

// uleb reads a number of up to 32 bits stored 7 bits at a time.
func (r *reader) uleb() int {
	v := uint64(0)
	for shift := 0; shift < 35; shift += 7 {
		b := r.u8()
		v |= uint64(b&0x7f) << shift
		if b < 0x80 {
			break
		}
	}
	return int(uint32(v))
}

// count reads the length of a list whose items take at least a byte each.
func (r *reader) count() int {
	n := r.uleb()
	if r.err == nil && n > len(r.b)-r.p {
		r.err = fmt.Errorf("bad count %v at 0x%x", n, r.p)
	}
	if r.err != nil {
		return 0
	}
	return n
}

func (r *reader) double() float64 {
	lo := uint64(r.uleb())
	return math.Float64frombits(uint64(r.uleb())<<32 | lo)
}

func (r *reader) tableItem() any {
	switch t := r.uleb(); t {
	case 0:
		return nil
	case 1:
		return false
	case 2:
		return true
	case 3:
		return float64(int32(r.uleb()))
	case 4:
		return r.double()
	default:
		return string(r.bytes(t - 5))
	}
}

func (r *reader) table() *Table {
	numArray, numHash := r.count(), r.count()
	t := NewTable()
	for i := 0; i < numArray && r.err == nil; i++ {
		t.Set(float64(i), r.tableItem())
	}
	for i := 0; i < numHash && r.err == nil; i++ {
		k := r.tableItem()
		t.Set(k, r.tableItem())
	}
	return t
}

// parse reads the main function of a lua file: an 8 byte engine header, then the bytecode.
func parse(main []byte) (*proto, error) {
	start := bytes.Index(main[:min(len(main), 64)], []byte(signature))
	if start < 0 {
		return nil, errors.New("not LuaJIT 2.0 bytecode")
	}
	r := &reader{b: main, p: start + len(signature)}
	flags := r.uleb()
	if flags&1 != 0 {
		return nil, errors.New("big endian bytecode")
	}
	stripped := flags&2 != 0
	if !stripped {
		r.bytes(r.count())
	}
	var pending []*proto // functions waiting for the one that defines them
	for r.err == nil {
		size := r.uleb()
		if size == 0 || r.err != nil {
			break
		}
		body := r.bytes(size)
		if r.err != nil {
			break
		}
		f := &reader{b: body}
		pending = append(pending, f.function(stripped, &pending))
		if f.err != nil {
			r.err = f.err
		}
	}
	if r.err != nil {
		return nil, r.err
	}
	if len(pending) != 1 {
		return nil, fmt.Errorf("%v main functions", len(pending))
	}
	return pending[0], nil
}

func (r *reader) function(stripped bool, pending *[]*proto) *proto {
	flags := r.u8()
	p := &proto{vararg: flags&2 != 0, numParams: r.u8(), stackSize: r.u8()}
	numUpvalues := r.u8()
	numConsts, numNumbers, numCode := r.count(), r.count(), r.count()
	if !stripped && r.uleb() > 0 {
		r.uleb()
		r.uleb()
	}
	code := r.bytes(4 * numCode)
	for ; len(code) > 0; code = code[4:] {
		p.code = append(p.code, binary.LittleEndian.Uint32(code))
	}
	ups := r.bytes(2 * numUpvalues)
	for ; len(ups) > 0; ups = ups[2:] {
		p.upvalues = append(p.upvalues, binary.LittleEndian.Uint16(ups))
	}
	p.consts = make([]any, numConsts)
	for i := numConsts - 1; i >= 0 && r.err == nil; i-- { // stored last to first
		switch t := r.uleb(); t {
		case 0:
			n := len(*pending)
			if n == 0 {
				r.err = errors.New("missing inner function")
				return p
			}
			p.consts[i] = (*pending)[n-1]
			*pending = (*pending)[:n-1]
		case 1:
			p.consts[i] = r.table()
		case 2, 3: // 64-bit integers
			r.uleb()
			r.uleb()
			p.consts[i] = Unknown{}
		case 4: // complex
			r.double()
			r.double()
			p.consts[i] = Unknown{}
		default:
			p.consts[i] = string(r.bytes(t - 5))
		}
	}
	p.numbers = make([]float64, numNumbers)
	for i := range p.numbers {
		if r.err != nil {
			break
		}
		// 33 bits: the lowest tells whether a float64's high half follows.
		first := r.u8()
		v := uint64(first&0x7f) >> 1
		if first >= 0x80 {
			v |= uint64(uint32(r.uleb())) << 6
		}
		if first&1 != 0 {
			p.numbers[i] = math.Float64frombits(uint64(r.uleb())<<32 | uint64(uint32(v)))
		} else {
			p.numbers[i] = float64(int32(uint32(v)))
		}
	}
	return p
}
