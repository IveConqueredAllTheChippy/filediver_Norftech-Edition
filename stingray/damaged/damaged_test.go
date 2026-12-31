// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package damaged_test

import (
	"bytes"
	"encoding/binary"
	"io"
	"runtime"
	"testing"

	"github.com/xypwn/filediver/stingray/animation"
	"github.com/xypwn/filediver/stingray/bones"
	"github.com/xypwn/filediver/stingray/damaged"
	"github.com/xypwn/filediver/stingray/entity"
	"github.com/xypwn/filediver/stingray/level"
	stingray_package "github.com/xypwn/filediver/stingray/package"
	"github.com/xypwn/filediver/stingray/prefab"
	"github.com/xypwn/filediver/stingray/shading_environment"
	"github.com/xypwn/filediver/stingray/speedtree"
	"github.com/xypwn/filediver/stingray/state_machine"
	"github.com/xypwn/filediver/stingray/strings"
	"github.com/xypwn/filediver/stingray/ttf"
	"github.com/xypwn/filediver/stingray/unit"
	geometrygroup "github.com/xypwn/filediver/stingray/unit/geometry_group"
	"github.com/xypwn/filediver/stingray/unit/material"
	"github.com/xypwn/filediver/stingray/xaml"
)

func TestMake(t *testing.T) {
	make8 := func(r io.Reader, n uint32) (got []uint64, err error) {
		defer damaged.Recover(&err)
		return damaged.Make[uint64](r, n), nil
	}
	r := bytes.NewReader(make([]byte, 80000))
	r.Seek(100, io.SeekStart)
	if got, err := make8(r, 10000); err != nil || len(got) != 10000 {
		t.Errorf("a list as large as the file: %d, %v", len(got), err)
	}
	if _, err := make8(r, 10001); err == nil {
		t.Error("a list larger than the file was made")
	}
	if pos, _ := r.Seek(0, io.SeekCurrent); pos != 100 {
		t.Errorf("the reading position moved to %d", pos)
	}
	if _, err := make8(io.MultiReader(), 1<<31); err == nil {
		t.Error("a 16 GB list was made for a file of unknown size")
	}
	index := func(i int) (err error) {
		defer damaged.Recover(&err)
		_ = make([]int, 3)[i]
		return nil
	}
	if index(3) == nil || index(2) != nil {
		t.Error("an index past the end is not an error")
	}
}

// Every reader gets files made of one number only: all the lengths and offsets in them are
// that number. None may take much memory or panic.
func TestReadersOnDamagedFiles(t *testing.T) {
	readers := map[string]func(r *bytes.Reader) error{
		"animation":           func(r *bytes.Reader) error { _, err := animation.LoadAnimation(r); return err },
		"bones":               func(r *bytes.Reader) error { _, err := bones.LoadBones(r); return err },
		"entity":              func(r *bytes.Reader) error { _, err := entity.LoadEntity(r, nil); return err },
		"geometry_group":      func(r *bytes.Reader) error { _, err := geometrygroup.LoadGeometryGroup(r); return err },
		"level":               func(r *bytes.Reader) error { _, err := level.LoadLevel(r, nil); return err },
		"material":            func(r *bytes.Reader) error { _, err := material.LoadMain(r); return err },
		"package":             func(r *bytes.Reader) error { _, err := stingray_package.LoadPackage(r); return err },
		"prefab":              func(r *bytes.Reader) error { _, err := prefab.Load(r); return err },
		"shading_environment": func(r *bytes.Reader) error { _, err := shading_environment.LoadShadingEnvironment(r); return err },
		"speedtree":           func(r *bytes.Reader) error { _, err := speedtree.LoadSpeedTree(r); return err },
		"state_machine":       func(r *bytes.Reader) error { _, err := state_machine.LoadStateMachine(r); return err },
		"strings":             func(r *bytes.Reader) error { _, err := strings.Load(r); return err },
		"ttf":                 func(r *bytes.Reader) error { _, err := ttf.LoadTTF(r); return err },
		"unit":                func(r *bytes.Reader) error { _, err := unit.LoadInfo(r); return err },
		"xaml":                func(r *bytes.Reader) error { _, err := xaml.LoadXAML(r); return err },
	}
	for name, read := range readers {
		for _, b := range []byte{1, 2, 0x10, 0x40, 0x7f, 0xff} {
			var before, after runtime.MemStats
			runtime.ReadMemStats(&before)
			err := read(bytes.NewReader(bytes.Repeat([]byte{b}, 2048)))
			runtime.ReadMemStats(&after)
			if err == nil {
				t.Logf("%v: a file of %#x bytes was read", name, b)
			}
			if mb := (after.TotalAlloc - before.TotalAlloc) >> 20; mb > 64 {
				t.Errorf("%v: a file of %#x bytes took %d MB", name, b, mb)
			}
		}
	}
}

// A material whose last setting claims more numbers than the file holds loads without it.
func TestMaterialWithOneOddSetting(t *testing.T) {
	var b bytes.Buffer
	odd := material.SettingDefinition{Type: material.SettingTypeOther, Count: 1 << 26, Stride: 16}
	for _, v := range []any{material.Header{Kind: material.KindMaterial, NumSettings: 1}, odd, [4]float32{}} {
		if err := binary.Write(&b, binary.LittleEndian, v); err != nil {
			t.Fatal(err)
		}
	}
	mat, err := material.LoadMain(bytes.NewReader(b.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	if v, ok := mat.Settings[odd.Usage]; !ok || len(v) != 0 {
		t.Errorf("the setting is %v, want an empty one", v)
	}
}
