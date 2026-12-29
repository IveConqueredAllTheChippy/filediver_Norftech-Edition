// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package script

import (
	"errors"
	"fmt"
	"math"
	"runtime"
	"strconv"
	"strings"
)

const (
	maxInstructions = 5_000_000
	maxCallDepth    = 100
	maxTextLen      = 1 << 20
)

type (
	native  func(args []any) []any
	closure struct {
		p    *proto
		vars []upvalue
	}
	upvalue struct {
		regs []any
		i    int
	}
)

// Env holds the globals scripts share.
type Env struct {
	Globals *Table
	steps   int
	depth   int
}

func NewEnv() *Env {
	g := NewTable()
	next := native(func(args []any) []any {
		t, ok := arg(args, 0).(*Table)
		if !ok {
			return nil
		}
		keys := t.Keys()
		k := arg(args, 1)
		if k == nil {
			if len(keys) == 0 {
				return nil
			}
			return []any{keys[0], t.Get(keys[0])}
		}
		for i, kk := range keys {
			if kk == k && i+1 < len(keys) {
				return []any{keys[i+1], t.Get(keys[i+1])}
			}
		}
		return nil
	})
	inext := native(func(args []any) []any {
		t, _ := arg(args, 0).(*Table)
		i, _ := arg(args, 1).(float64)
		if v := t.Get(i + 1); v != nil {
			return []any{i + 1, v}
		}
		return nil
	})
	g.Set("next", next)
	g.Set("pairs", native(func(args []any) []any { return []any{next, arg(args, 0), nil} }))
	g.Set("ipairs", native(func(args []any) []any { return []any{inext, arg(args, 0), 0.0} }))
	lib := NewTable()
	lib.Set("insert", native(func(args []any) []any {
		if t, ok := arg(args, 0).(*Table); ok && len(args) == 2 {
			t.Set(float64(t.Len()+1), args[1])
		}
		return nil
	}))
	lib.Set("clone", native(func(args []any) []any { // of the game's own library
		if t, ok := arg(args, 0).(*Table); ok {
			return []any{t.clone()}
		}
		return []any{arg(args, 0)}
	}))
	g.Set("table", lib)
	return &Env{Globals: g}
}

func arg(args []any, i int) any {
	if i < len(args) {
		return args[i]
	}
	return nil
}

// Run evaluates a lua file and returns what it returns (its first value). Globals it sets
// stay in e for later scripts. With an error, what ran up to it still took effect.
func (e *Env) Run(main []byte) (value any, err error) {
	p, err := parse(main)
	if err != nil {
		return nil, err
	}
	// Bytecode isn't verified: a damaged script can jump out of its code or name a register
	// or constant that it doesn't have.
	defer func() {
		if r := recover(); r != nil {
			re, ok := r.(runtime.Error)
			if !ok {
				panic(r)
			}
			value, err = nil, fmt.Errorf("damaged script: %w", re)
		}
	}()
	e.steps, e.depth = 0, 0
	res, err := e.call(&closure{p: p}, nil)
	return arg(res, 0), err
}

func truthy(v any) bool {
	switch v := v.(type) {
	case nil:
		return false
	case bool:
		return v
	case Unknown: // a missing global or engine flag, like IS_PS4
		return false
	}
	return true
}

func index(t, key any) any {
	switch t := t.(type) {
	case *Table:
		return t.Get(key)
	case Unknown:
		if s, ok := key.(string); ok && len(t.Name) < 200 {
			return Unknown{Name: t.Name + "." + s}
		}
		return Unknown{Name: t.Name}
	}
	return Unknown{}
}

func setIndex(t, key, value any) {
	if f, ok := key.(float64); ok && math.IsNaN(f) {
		return
	}
	if t, ok := t.(*Table); ok {
		t.Set(key, value)
	}
}

func number(v any) (float64, bool) {
	switch v := v.(type) {
	case float64:
		return v, true
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
		return f, err == nil
	}
	return 0, false
}

func arith(op int, a, b any) any {
	x, ok1 := number(a)
	y, ok2 := number(b)
	if !ok1 || !ok2 {
		return Unknown{}
	}
	switch op {
	case 0:
		return x + y
	case 1:
		return x - y
	case 2:
		return x * y
	case 3:
		return x / y
	case 4:
		return x - math.Floor(x/y)*y
	}
	return math.Pow(x, y)
}

// less compares two numbers or two texts; ok is false for anything else.
func less(a, b any) (lt, ok bool) {
	switch a := a.(type) {
	case float64:
		if b, ok := b.(float64); ok {
			return a < b, true
		}
	case string:
		if b, ok := b.(string); ok {
			return a < b, true
		}
	}
	return false, false
}

func equal(a, b any) bool {
	switch a.(type) {
	case Unknown, native: // natives can't be compared
		return false
	}
	switch b.(type) {
	case Unknown, native:
		return false
	}
	return a == b
}

func text(v any) (string, bool) {
	switch v := v.(type) {
	case string:
		return v, true
	case float64:
		return strconv.FormatFloat(v, 'g', 14, 64), true
	}
	return "", false
}

func (e *Env) callValue(f any, args []any) ([]any, error) {
	switch f := f.(type) {
	case native:
		return f(args), nil
	case *closure:
		return e.call(f, args)
	case Unknown:
		return []any{Unknown{Name: f.Name + "()"}}, nil
	}
	return []any{Unknown{}}, nil
}

// Numbers of the LuaJIT 2.0 instructions.
const (
	opISLT = iota
	opISGE
	opISLE
	opISGT
	opISEQV
	opISNEV
	opISEQS
	opISNES
	opISEQN
	opISNEN
	opISEQP
	opISNEP
	opISTC
	opISFC
	opIST
	opISF
	opMOV
	opNOT
	opUNM
	opLEN
	opADDVN // SUB, MUL, DIV, MOD follow
	opADDNV = opADDVN + 5
	opADDVV = opADDNV + 5
	opPOW   = opADDVV + 5
)

const (
	opCAT = opPOW + 1 + iota
	opKSTR
	opKCDATA
	opKSHORT
	opKNUM
	opKPRI
	opKNIL
	opUGET
	opUSETV
	opUSETS
	opUSETN
	opUSETP
	opUCLO
	opFNEW
	opTNEW
	opTDUP
	opGGET
	opGSET
	opTGETV
	opTGETS
	opTGETB
	opTSETV
	opTSETS
	opTSETB
	opTSETM
	opCALLM
	opCALL
	opCALLMT
	opCALLT
	opITERC
	opITERN
	opVARG
	opISNEXT
	opRETM
	opRET
	opRET0
	opRET1
	opFORI
	opJFORI
	opFORL
	opIFORL
	opJFORL
	opITERL
	opIITERL
	opJITERL
	opLOOP
	opILOOP
	opJLOOP
	opJMP
)

func (e *Env) call(c *closure, args []any) (ret []any, err error) {
	if e.depth++; e.depth > maxCallDepth {
		return nil, errors.New("calls are nested too deeply")
	}
	defer func() { e.depth-- }()
	p := c.p
	// Bytecode is trusted by the game but not here: any register it names must exist.
	regs := make([]any, 256+256)
	copy(regs[:p.numParams], args)
	var varargs []any
	if p.vararg && len(args) > p.numParams {
		varargs = args[p.numParams:]
	}
	var multi []any // values of the last call or vararg with an open number of results
	pri := func(d int) any { return []any{nil, false, true}[min(d, 2)] }
	konst := func(d int) any {
		if d < len(p.consts) {
			return p.consts[d]
		}
		return nil
	}
	num := func(d int) any {
		if d < len(p.numbers) {
			return p.numbers[d]
		}
		return nil
	}
	store := func(a, b int, res []any) { // b: number of results + 1, 0 = open
		if b == 0 {
			multi = res
			for i, v := range res {
				if a+i < len(regs) {
					regs[a+i] = v
				}
			}
			return
		}
		for i := range b - 1 {
			regs[a+i] = arg(res, i)
		}
	}
	openArgs := func(a, n int) []any { // regs[a:a+n] and the open results after them
		return append(append([]any{}, regs[a:a+n]...), multi...)
	}
	vars := c.vars
	for pc := 0; pc < len(p.code); {
		if e.steps++; e.steps > maxInstructions {
			return nil, errors.New("script runs for too long")
		}
		ins := p.code[pc]
		pc++
		op, a, cc, b, d := int(ins&0xff), int(ins>>8&0xff), int(ins>>16&0xff), int(ins>>24), int(ins>>16)
		jump := func() { pc += d - 0x8000 }
		// A comparison is followed by the jump to take if it is true.
		test := func(yes bool) {
			if !yes {
				pc++
			}
		}
		rd := func() any {
			if d < len(regs) {
				return regs[d]
			}
			return nil
		}
		switch op {
		case opISLT, opISGE, opISLE, opISGT:
			x, y := regs[a], rd()
			lt, ok := less(x, y)
			gt, _ := less(y, x)
			test(ok && map[int]bool{opISLT: lt, opISGE: !lt, opISLE: !gt, opISGT: gt}[op])
		case opISEQV:
			test(equal(regs[a], rd()))
		case opISNEV:
			test(!equal(regs[a], rd()))
		case opISEQS:
			test(equal(regs[a], konst(d)))
		case opISNES:
			test(!equal(regs[a], konst(d)))
		case opISEQN:
			test(equal(regs[a], num(d)))
		case opISNEN:
			test(!equal(regs[a], num(d)))
		case opISEQP:
			test(equal(regs[a], pri(d)))
		case opISNEP:
			test(!equal(regs[a], pri(d)))
		case opISTC, opISFC:
			yes := truthy(rd()) == (op == opISTC)
			if yes {
				regs[a] = rd()
			}
			test(yes)
		case opIST:
			test(truthy(rd()))
		case opISF:
			test(!truthy(rd()))
		case opMOV:
			regs[a] = rd()
		case opNOT:
			regs[a] = !truthy(rd())
		case opUNM:
			regs[a] = arith(1, 0.0, rd())
		case opLEN:
			switch v := rd().(type) {
			case *Table:
				regs[a] = float64(v.Len())
			case string:
				regs[a] = float64(len(v))
			default:
				regs[a] = Unknown{}
			}
		case opADDVN, opADDVN + 1, opADDVN + 2, opADDVN + 3, opADDVN + 4:
			regs[a] = arith(op-opADDVN, regs[b], num(cc))
		case opADDNV, opADDNV + 1, opADDNV + 2, opADDNV + 3, opADDNV + 4:
			regs[a] = arith(op-opADDNV, num(cc), regs[b])
		case opADDVV, opADDVV + 1, opADDVV + 2, opADDVV + 3, opADDVV + 4:
			regs[a] = arith(op-opADDVV, regs[b], regs[cc])
		case opPOW:
			regs[a] = arith(5, regs[b], regs[cc])
		case opCAT:
			var sb strings.Builder
			known := true
			for i := b; i <= cc; i++ {
				s, ok := text(regs[i])
				known = known && ok
				if sb.Len() < maxTextLen {
					sb.WriteString(s)
				}
			}
			if regs[a] = sb.String(); !known {
				regs[a] = Unknown{}
			}
		case opKSTR, opKCDATA:
			regs[a] = konst(d)
		case opKSHORT:
			regs[a] = float64(int16(d))
		case opKNUM:
			regs[a] = num(d)
		case opKPRI:
			regs[a] = pri(d)
		case opKNIL:
			for i := a; i <= d && i < len(regs); i++ {
				regs[i] = nil
			}
		case opUGET:
			regs[a] = nil
			if d < len(vars) {
				regs[a] = vars[d].regs[vars[d].i]
			}
		case opUSETV, opUSETS, opUSETN, opUSETP:
			if a < len(vars) {
				vars[a].regs[vars[a].i] = map[int]func() any{
					opUSETV: rd, opUSETS: func() any { return konst(d) },
					opUSETN: func() any { return num(d) }, opUSETP: func() any { return pri(d) },
				}[op]()
			}
		case opUCLO, opISNEXT, opLOOP, opILOOP, opJMP:
			if op == opUCLO || op == opISNEXT || op == opJMP {
				jump()
			}
		case opFNEW:
			f, ok := konst(d).(*proto)
			if !ok {
				return nil, errors.New("bad function constant")
			}
			nc := &closure{p: f}
			for _, u := range f.upvalues {
				uv := upvalue{regs: make([]any, 1)}
				if u&0x8000 != 0 {
					uv = upvalue{regs: regs, i: int(u & 0xff)}
				} else if int(u) < len(vars) {
					uv = vars[u]
				}
				nc.vars = append(nc.vars, uv)
			}
			regs[a] = nc
		case opTNEW:
			regs[a] = NewTable()
		case opTDUP:
			t, ok := konst(d).(*Table)
			if !ok {
				return nil, errors.New("bad table constant")
			}
			regs[a] = t.clone()
		case opGGET:
			name, _ := konst(d).(string)
			if regs[a] = e.Globals.Get(name); regs[a] == nil {
				regs[a] = Unknown{Name: name}
			}
		case opGSET:
			e.Globals.Set(konst(d), regs[a])
		case opTGETV:
			regs[a] = index(regs[b], regs[cc])
		case opTGETS:
			regs[a] = index(regs[b], konst(cc))
		case opTGETB:
			regs[a] = index(regs[b], float64(cc))
		case opTSETV:
			setIndex(regs[b], regs[cc], regs[a])
		case opTSETS:
			setIndex(regs[b], konst(cc), regs[a])
		case opTSETB:
			setIndex(regs[b], float64(cc), regs[a])
		case opTSETM: // the first index is the low half of a float64 constant
			if n, ok := num(d).(float64); ok && a > 0 {
				first := float64(uint32(math.Float64bits(n)))
				for i, v := range multi {
					setIndex(regs[a-1], first+float64(i), v)
				}
			}
		case opCALLM, opCALL, opCALLMT, opCALLT:
			var in []any
			switch op {
			case opCALLM:
				in = openArgs(a+1, cc)
			case opCALL:
				in = append(in, regs[a+1:a+1+max(cc-1, 0)]...)
			case opCALLMT:
				in = openArgs(a+1, min(d, 255))
			case opCALLT:
				in = append(in, regs[a+1:a+1+min(max(d-1, 0), 255)]...)
			}
			res, err := e.callValue(regs[a], in)
			if err != nil {
				return nil, err
			}
			if op == opCALLMT || op == opCALLT {
				return res, nil
			}
			store(a, b, res)
		case opITERC, opITERN:
			if a < 3 {
				return nil, errors.New("bad loop")
			}
			var res []any
			if _, unknown := regs[a-3].(Unknown); !unknown {
				if res, err = e.callValue(regs[a-3], []any{regs[a-2], regs[a-1]}); err != nil {
					return nil, err
				}
			}
			store(a, b, res)
		case opITERL, opIITERL:
			if a > 0 && regs[a] != nil {
				regs[a-1] = regs[a]
				jump()
			}
		case opFORI, opFORL, opIFORL:
			i, ok1 := regs[a].(float64)
			stop, ok2 := regs[a+1].(float64)
			step, ok3 := regs[a+2].(float64)
			ok := ok1 && ok2 && ok3
			if op != opFORI {
				i += step
			}
			inside := ok && (step >= 0 && i <= stop || step < 0 && i >= stop)
			if inside {
				regs[a], regs[a+3] = i, i
			}
			if inside != (op == opFORI) { // FORI jumps past the loop, FORL back into it
				jump()
			}
		case opVARG:
			store(a, b, varargs)
		case opRETM:
			return openArgs(a, min(d, 255)), nil
		case opRET:
			return append([]any{}, regs[a:a+min(max(d-1, 0), 255)]...), nil
		case opRET0:
			return nil, nil
		case opRET1:
			return []any{regs[a]}, nil
		default:
			return nil, fmt.Errorf("unexpected instruction %v", op)
		}
	}
	return nil, nil
}
