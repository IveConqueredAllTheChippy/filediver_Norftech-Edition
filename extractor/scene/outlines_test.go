// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package scene

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/qmuntal/gltf"

	"github.com/xypwn/filediver/app/appconfig"
	"github.com/xypwn/filediver/extractor"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/level"
)

func TestOutlines(t *testing.T) {
	ctx, _ := extractor.NewContext(context.Background(), stingray.FileID{}, nil, map[stingray.ThinHash]string{{}: "spline"}, nil, nil, nil, nil,
		nil, nil, nil, nil, nil, nil, nil, nil, appconfig.Config{}, "", nil, t.Logf, t.Logf)
	b := &builder{doc: gltf.NewDocument(), ctx: ctx}
	root := b.node("level", nil, nil, nil)
	b.outlines(&level.Level{}, root)
	if _, ok := b.doc.Nodes[root.node].Extras.(map[string]any)["level_outlines"]; ok {
		t.Error("a level without splines has outlines")
	}
	b.outlines(&level.Level{
		Splines:      []level.Spline{{Points: []mgl32.Vec3{{0, 0, 1}, {0, 0, 1}, {4, 0, 1}, {4, 0, 1}}}},
		TriggerBoxes: []level.TriggerBox{{Matrix: mgl32.Ident4(), HalfExtents: mgl32.Vec3{1, 1, 1}, FlowNode: 7}},
	}, root)
	out, err := json.Marshal(b.doc.Nodes[root.node].Extras)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"Splines":[{"name":"spline","lines":[[[0,0,1],`, `"Triggers":[{"name":"trigger 7"`} {
		if !strings.Contains(string(out), want) {
			t.Errorf("%s is missing in %.300s", want, out)
		}
	}
	if p := os.Getenv("OUTLINES_TEST_OUT"); p != "" {
		os.WriteFile(p, out, 0o644)
	}
}
