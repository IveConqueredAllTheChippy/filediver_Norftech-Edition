// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

// Package inspect exports files that have no converter of their own: Lua
// bytecode as a plain .luac for outside decompilers, and every other type
// without a converter as its raw data plus a readable report (.txt and .json).
package inspect

import (
	"encoding/json"
	"errors"
	"fmt"

	"github.com/xypwn/filediver/extractor"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/inspect"
)

// Report reads every data part of the context's file and inspects it.
func Report(ctx *extractor.Context, typ string) *inspect.Report {
	var data [3][]byte
	for _, part := range []stingray.DataType{stingray.DataMain, stingray.DataStream, stingray.DataGPU} {
		if ctx.Exists(ctx.FileID(), part) {
			if b, err := ctx.Read(ctx.FileID(), part); err == nil {
				data[part] = b
			}
		}
	}
	hashes, thin := ctx.Hashes(), ctx.ThinHashes()
	lk := inspect.Lookup{
		Hash: func(h stingray.Hash) (string, bool) { s, ok := hashes[h]; return s, ok },
		Thin: func(h stingray.ThinHash) (string, bool) { s, ok := thin[h]; return s, ok },
	}
	return inspect.Inspect(ctx.FileID(), typ, data, lk)
}

// writeReport writes the readable report as text (.TYPE.txt) and, for programs, as JSON
// (.TYPE.json, same content; FORK.md 101).
func writeReport(ctx *extractor.Context, typ string) error {
	r := Report(ctx, typ)
	out, err := ctx.CreateFile("." + typ + ".txt")
	if err != nil {
		return err
	}
	if err := r.WriteText(out); err != nil {
		out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	js, err := ctx.CreateFile("." + typ + ".json")
	if err != nil {
		return err
	}
	enc := json.NewEncoder(js)
	enc.SetIndent("", "  ")
	if err := enc.Encode(r); err != nil {
		js.Close()
		return err
	}
	return js.Close()
}

// ExtractLua writes the Lua 5.1 binary chunk (without the Stingray header) as
// .luac, which unluac or luadec can decompile, and a readable listing as .lua.txt.
func ExtractLua(ctx *extractor.Context) error {
	main, err := ctx.Read(ctx.FileID(), stingray.DataMain)
	if err != nil {
		return err
	}
	start := inspect.LuaChunkStart(main)
	if start < 0 {
		return errors.New("no Lua bytecode signature in this file")
	}
	out, err := ctx.CreateFile(".luac")
	if err != nil {
		return err
	}
	if _, err := out.Write(main[start:]); err != nil {
		out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	return writeReport(ctx, "lua")
}

// ExtractRawWithReport writes the raw data parts as usual plus a readable report.
func ExtractRawWithReport(typ string) extractor.ExtractFunc {
	raw := extractor.ExtractFuncRaw(typ)
	return func(ctx *extractor.Context) error {
		if err := raw(ctx); err != nil {
			return fmt.Errorf("raw data: %w", err)
		}
		return writeReport(ctx, typ)
	}
}

// WithReport runs raw (the raw-data export the settings ask for) and then writes the
// readable report (FORK.md 101).
func WithReport(raw extractor.ExtractFunc, typ string) extractor.ExtractFunc {
	return func(ctx *extractor.Context) error {
		if err := raw(ctx); err != nil {
			return fmt.Errorf("raw data: %w", err)
		}
		return writeReport(ctx, typ)
	}
}
