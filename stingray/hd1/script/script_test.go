// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package script

import (
	"encoding/binary"
	"testing"
)

func abc(op, a, b, c int) uint32 { return uint32(op | a<<8 | c<<16 | b<<24) }
func ad(op, a, d int) uint32     { return uint32(op | a<<8 | d<<16) }

func run(t *testing.T, p *proto) (any, error) {
	t.Helper()
	res, err := NewEnv().call(&closure{p: p}, nil)
	return arg(res, 0), err
}

func TestTables(t *testing.T) {
	template := NewTable()
	template.Set("name", "ranger")
	p := &proto{
		consts: []any{template, "unit", "IS_PS4", "path"},
		code: []uint32{
			ad(opTNEW, 0, 0),
			ad(opTDUP, 1, 0),
			ad(opGGET, 2, 2), // a missing global counts as false:
			ad(opISF, 0, 2),
			ad(opJMP, 0, 0x8000+1), // so this skips the next
			ad(opTNEW, 1, 0),
			ad(opKSTR, 3, 3),
			abc(opTSETS, 3, 1, 1),
			abc(opTSETB, 1, 0, 1),
			ad(opRET1, 0, 2),
		},
	}
	for range 2 { // the template must not change between runs
		if template.Get("unit") != nil {
			t.Fatal("the constant table was changed")
		}
		res, err := run(t, p)
		if err != nil {
			t.Fatal(err)
		}
		item := res.(*Table).Table(1.0)
		if item.String("name") != "ranger" || item.String("unit") != "path" || res.(*Table).Len() != 1 {
			t.Fatalf("got %v", item)
		}
	}
}

func TestNumericLoop(t *testing.T) {
	// s = 0; for i = 1, 4 do s = s + i end; return s
	res, err := run(t, &proto{code: []uint32{
		ad(opKSHORT, 0, 0), ad(opKSHORT, 1, 1), ad(opKSHORT, 2, 4), ad(opKSHORT, 3, 1),
		ad(opFORI, 1, 0x8000+2),
		abc(opADDVV, 0, 0, 4),
		ad(opFORL, 1, 0x8000-2),
		ad(opRET1, 0, 2),
	}})
	if err != nil || res != 10.0 {
		t.Fatalf("got %v, %v", res, err)
	}
}

func TestEndlessLoopStops(t *testing.T) {
	if _, err := run(t, &proto{code: []uint32{ad(opJMP, 0, 0x8000-1)}}); err == nil {
		t.Fatal("no error")
	}
}

func TestDamagedScript(t *testing.T) {
	code := binary.LittleEndian.AppendUint32([]byte{0, 0, 1, 0, 0, 0, 1}, ad(opJMP, 0, 1)) // out of its code
	main := append(append([]byte("\x1bLJ\x01\x02"), byte(len(code))), code...)
	if _, err := NewEnv().Run(append(main, 0)); err == nil {
		t.Fatal("no error")
	}
}

func FuzzRun(f *testing.F) {
	body := []byte{0, 0, 2, 0, 0, 0, 2}
	for _, ins := range []uint32{ad(opTNEW, 0, 0), ad(opRET1, 0, 2)} {
		body = binary.LittleEndian.AppendUint32(body, ins)
	}
	seed := append([]byte("\x1bLJ\x01\x02"), byte(len(body)))
	f.Add(append(append(seed, body...), 0))
	f.Fuzz(func(t *testing.T, b []byte) {
		NewEnv().Run(b) // must return, with or without an error
	})
}
