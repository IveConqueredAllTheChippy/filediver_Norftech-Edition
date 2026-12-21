//go:build gridharness

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"strings"

	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/state_machine"
)

// smCheck loads every state machine, writes it as JSON (the JSON export) and turns every
// custom blend function into a Blender driver (the glTF export); it prints the ones that
// fail (SMFAIL lines) and a count (FORK.md 116).
func smCheck(ids []stingray.FileID, getResource func(stingray.FileID, stingray.DataType) ([]byte, bool, error), lookupHash func(stingray.Hash) string) {
	total, failed := 0, 0
	for _, id := range ids {
		data, ok, err := getResource(id, stingray.DataMain)
		if err != nil || !ok {
			continue
		}
		total++
		fail := func(stage string, err error) {
			failed++
			fmt.Printf("SMFAIL\t%v\t%v\t%v\n", lookupHash(id.Name), stage, err)
		}
		sm, err := state_machine.LoadStateMachine(bytes.NewReader(data))
		if err != nil {
			fail("load", err)
			continue
		}
		if _, err := json.Marshal(sm); err != nil {
			fail("json", fmt.Errorf("%w (NaN at %v)", err, strings.Join(nanPaths(reflect.ValueOf(sm), "sm", nil), " ")))
			continue
		}
		vars := make([]string, len(sm.AnimationVariableNames))
		for i := range vars {
			vars[i] = fmt.Sprintf("v%d", i)
		}
	layers:
		for _, l := range sm.Layers {
			for _, s := range l.States {
				for _, f := range s.CustomBlendFuncDefinition {
					if _, err := f.ToDriver(vars); err != nil {
						fail("driver", err)
						break layers
					}
				}
			}
		}
	}
	fmt.Printf("SMCHECK\t%d state machines\t%d failed\n", total, failed)
}

// nanPaths lists the fields of v holding a NaN float (at most 5).
func nanPaths(v reflect.Value, path string, out []string) []string {
	if len(out) >= 5 {
		return out
	}
	switch v.Kind() {
	case reflect.Pointer, reflect.Interface:
		if !v.IsNil() {
			out = nanPaths(v.Elem(), path, out)
		}
	case reflect.Struct:
		for i := range v.NumField() {
			if v.Type().Field(i).IsExported() {
				out = nanPaths(v.Field(i), path+"."+v.Type().Field(i).Name, out)
			}
		}
	case reflect.Slice, reflect.Array:
		for i := range v.Len() {
			out = nanPaths(v.Index(i), fmt.Sprintf("%v[%d]", path, i), out)
		}
	case reflect.Float32, reflect.Float64:
		if math.IsNaN(v.Float()) || math.IsInf(v.Float(), 0) {
			out = append(out, path)
		}
	}
	return out
}
