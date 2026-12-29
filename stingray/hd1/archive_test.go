// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package hd1

import (
	"bytes"
	"fmt"
	"math"
	"os"
	"testing"

	"github.com/xypwn/filediver/dds"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/animation"
	"github.com/xypwn/filediver/stingray/bones"
	"github.com/xypwn/filediver/stingray/level"
	stingray_package "github.com/xypwn/filediver/stingray/package"
	"github.com/xypwn/filediver/stingray/shading_environment"
	"github.com/xypwn/filediver/stingray/state_machine"
	stingray_strings "github.com/xypwn/filediver/stingray/strings"
	"github.com/xypwn/filediver/stingray/unit"
	"github.com/xypwn/filediver/stingray/unit/material"
	"github.com/xypwn/filediver/stingray/unit/texture"
)

// TestArchive converts every file of an installed game and reads the result with
// the Helldivers 2 readers: HD1_CONTENTS="...\Helldivers\contents" go test ./stingray/hd1
func TestArchive(t *testing.T) {
	dir := os.Getenv("HD1_CONTENTS")
	if dir == "" {
		t.Skip("HD1_CONTENTS not set")
	}
	d, err := stingray.OpenDataDir(t.Context(), dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !d.IsHD1 {
		t.Fatal("not a Helldivers 1 data directory")
	}
	counts := make(map[string]int)
	fail := make(map[string]int)
	for id := range d.Files {
		name, read := "", func(b []byte) error { return nil }
		switch id.Type {
		case typeUnit:
			name, read = "unit", func(b []byte) error { return checkUnit(t, d, id, b) }
		case typeMaterial:
			name, read = "material", func(b []byte) error {
				m, err := material.LoadMain(bytes.NewReader(b))
				if err != nil {
					return err
				}
				for slot, tex := range m.Textures {
					if tex.Value != 0 && len(d.Files[stingray.FileID{Type: typeTexture, Name: tex}]) == 0 {
						counts["missing texture "+slot.String()]++
					}
				}
				return nil
			}
		case typeTexture:
			name, read = "texture", func(b []byte) error {
				r := bytes.NewReader(b)
				if _, err := texture.DecodeInfo(r); err != nil {
					return err
				}
				_, err := dds.Decode(r, true)
				return err
			}
		case typeAnimation:
			name, read = "animation", func(b []byte) error {
				_, err := animation.LoadAnimation(bytes.NewReader(b))
				return err
			}
		case typeStateMachine:
			name, read = "state_machine", func(b []byte) error {
				sm, err := state_machine.LoadStateMachine(bytes.NewReader(b))
				if err != nil {
					return err
				}
				for _, l := range sm.Layers {
					for _, s := range l.States {
						counts["triggers"] += len(s.Markers)
						if s.BoneParts == 0 {
							counts["states that write nothing"]++
						}
						for _, a := range s.AnimationHashes {
							if a.Value != 0 && len(d.Files[stingray.FileID{Type: typeAnimation, Name: a}]) == 0 {
								t.Errorf("state machine %v: missing animation %v", id.Name, a)
							}
						}
						if s.BlendSetMaskIndex >= int32(len(sm.BlendMaskList)) {
							counts["blend mask out of range"]++
						}
					}
				}
				counts["blend masks"] += len(sm.BlendMaskList)
				return nil
			}
		case typeBones:
			name, read = "bones", func(b []byte) error {
				info, err := bones.LoadBones(bytes.NewReader(b))
				if err != nil {
					return err
				}
				for _, h := range info.Hashes {
					if name := info.NameMap[h]; stingray.Sum(name).Thin() != h {
						return fmt.Errorf("bone %q does not have the hash %v", name, h)
					}
				}
				return nil
			}
		case typeStrings:
			name, read = "strings", func(b []byte) error {
				_, err := stingray_strings.Load(bytes.NewReader(b))
				return err
			}
		case typeLevel:
			name, read = "level", func(b []byte) error {
				l, err := level.LoadLevel(bytes.NewReader(b), nil)
				if err != nil {
					return err
				}
				counts["placed units"] += len(l.Units)
				counts["placed particles"] += len(l.Particles)
				counts["units with script data"] += len(l.Metadata)
				for _, set := range l.Extra.ObjectSets {
					counts["object sets"]++
					counts["units in object sets"] += len(set.Units)
					counts["particles in object sets"] += len(set.Particles)
				}
				counts["level settings"] += len(l.Extra.Settings)
				counts["boxes"] += len(l.Extra.Boxes)
				counts["areas"] += len(l.Extra.Areas)
				counts["routes"] += len(l.Extra.Routes)
				counts["sounds"] += len(l.Extra.Sounds)
				for _, s := range l.Extra.Sounds {
					if m := s.Matrix.Mat3().Det(); m < 0.99 || m > 1.01 {
						t.Errorf("level %v: sound with a turn of %v", id.Name, m)
					}
				}
				for _, u := range l.Units {
					if len(d.Files[stingray.FileID{Type: typeUnit, Name: u.Path()}]) == 0 {
						t.Errorf("level %v: missing unit %v", id.Name, u.Path())
					}
				}
				for _, p := range l.Particles {
					if len(d.Files[stingray.FileID{Type: stingray.Sum("particles"), Name: p.Hash}]) == 0 {
						t.Errorf("level %v: missing particles %v", id.Name, p.Hash)
					}
				}
				return nil
			}
		case typePackage:
			name, read = "package", func(b []byte) error {
				p, err := stingray_package.LoadPackage(bytes.NewReader(b))
				if err != nil {
					return err
				}
				for _, item := range p.Items {
					counts["package items"]++
					if len(d.Files[stingray.FileID{Type: item.Type, Name: item.Name}]) == 0 {
						counts["package items not in the game"]++
					}
				}
				return nil
			}
		case typeShadingEnv:
			name, read = "shading_environment", func(b []byte) error {
				_, err := shading_environment.LoadShadingEnvironment(bytes.NewReader(b))
				return err
			}
		default:
			continue
		}
		counts[name]++
		b, err := d.Read(id, stingray.DataMain)
		if err == nil {
			err = read(b)
		}
		if err != nil {
			if fail[name]++; fail[name] <= 10 {
				t.Errorf("%v.%v: %v", id.Name, name, err)
			}
		}
	}
	t.Logf("%v; failed: %v", counts, fail)
}

func checkUnit(t *testing.T, d *stingray.DataDir, id stingray.FileID, b []byte) error {
	info, err := unit.LoadInfo(bytes.NewReader(b))
	if err != nil {
		return err
	}
	for slot, m := range info.Materials {
		if len(d.Files[stingray.FileID{Type: typeMaterial, Name: m}]) == 0 {
			t.Errorf("unit %v: missing material %v for slot %v", id.Name, m, slot)
		}
	}
	gpu, err := d.Read(id, stingray.DataGPU)
	if err != nil {
		return err
	}
	var ids []uint32
	for i := range info.NumMeshes {
		ids = append(ids, i)
	}
	meshes, err := unit.LoadMeshes(bytes.NewReader(gpu), info, info.MeshInfos, info.MeshLayouts, nil, ids)
	if err != nil {
		return err
	}
	for _, m := range meshes {
		// (some bounding boxes in the game are too small to check against)
		for i, p := range m.Positions {
			for j := range p {
				if !(math.Abs(float64(p[j])) < 1e4) {
					t.Errorf("unit %v: vertex %v is at %v", id.Name, i, p)
					return nil
				}
			}
		}
	}
	return nil
}
