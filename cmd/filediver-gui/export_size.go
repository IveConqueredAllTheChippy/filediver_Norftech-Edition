// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package main

// Export size estimate (fork item 53): every list shows a file's game data
// size (its main + stream + GPU parts) and an estimate of what it takes once
// exported. What an export writes depends on the type and the chosen format
// (a unit becomes a .glb with its textures, a texture a .png, ...), so the
// estimate learns from your own exports: after each exported file, the size
// of what was written is added to its type + format's totals, kept in
// export-sizes.json next to preferences.json. Until a type + format has been
// exported once, its estimate is the game data size (raw exports are exactly
// that), marked with "~" and counted as "not measured yet" in the totals.

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"

	"github.com/AllenDang/cimgui-go/imgui"
	"github.com/xypwn/filediver/app/appconfig"
	fnt "github.com/xypwn/filediver/cmd/filediver-gui/fonts"
	"github.com/xypwn/filediver/cmd/filediver-gui/imutils"
	"github.com/xypwn/filediver/stingray"
)

// exportCal is what exports of one type + format wrote, against their game data size.
type exportCal struct {
	Files int64
	Raw   int64 // game data bytes of the exported files
	Out   int64 // bytes written
}

type exportSizes struct {
	mu    sync.Mutex
	path  string
	cal   map[string]exportCal // "type|format"
	dirty bool

	// formats by type name for the extractor config they were made for
	cfg     appconfig.Config
	formats map[string]string
	have    bool
}

func exportCalKey(typ, format string) string { return typ + "|" + format }

func (e *exportSizes) load(path string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.path = path
	e.cal = map[string]exportCal{}
	b, err := os.ReadFile(path)
	if err != nil {
		return
	}
	_ = json.Unmarshal(b, &e.cal) // a broken file starts the measurements again
	if e.cal == nil {
		e.cal = map[string]exportCal{}
	}
}

// saveIfDirty writes the measurements (main thread, after an export).
func (e *exportSizes) saveIfDirty() error {
	e.mu.Lock()
	if !e.dirty || e.path == "" {
		e.mu.Unlock()
		return nil
	}
	b, err := json.MarshalIndent(e.cal, "", "  ")
	e.dirty = false
	path := e.path
	e.mu.Unlock()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), os.ModePerm); err != nil {
		return err
	}
	return os.WriteFile(path, b, 0666)
}

// record adds one exported file (export goroutine).
func (e *exportSizes) record(typ, format string, raw int64, outPaths []string) {
	var out int64
	for _, p := range outPaths {
		out += pathSize(p)
	}
	if out <= 0 || raw <= 0 {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.cal == nil {
		e.cal = map[string]exportCal{}
	}
	k := exportCalKey(typ, format)
	c := e.cal[k]
	c.Files++
	c.Raw += raw
	c.Out += out
	e.cal[k] = c
	e.dirty = true
}

// pathSize is the size of a file, or of everything in a folder.
func pathSize(p string) int64 {
	st, err := os.Stat(p)
	if err != nil {
		return 0
	}
	if !st.IsDir() {
		return st.Size()
	}
	var n int64
	_ = filepath.WalkDir(p, func(_ string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			if info, err := d.Info(); err == nil {
				n += info.Size()
			}
		}
		return nil
	})
	return n
}

// exportFormatOf is the export format the current extractor config picks for a type ("" = none).
func (a *guiApp) exportFormatOf(typ string) string {
	e := &a.exportSizes
	if !e.have || e.cfg != a.extractorConfig {
		e.cfg, e.formats, e.have = a.extractorConfig, appconfig.GetTypeFormats(a.extractorConfig), true
	}
	return e.formats[typ]
}

// estimateExport estimates the exported size of a file of type typ with raw
// game data bytes. measured is false when the estimate is only the raw size.
func (a *guiApp) estimateExport(typ string, raw int64) (est int64, measured bool) {
	format := a.exportFormatOf(typ)
	if format == "raw" || format == "" {
		return raw, true
	}
	e := &a.exportSizes
	e.mu.Lock()
	c, ok := e.cal[exportCalKey(typ, format)]
	e.mu.Unlock()
	if !ok || c.Raw <= 0 {
		return raw, false
	}
	return int64(float64(raw) * float64(c.Out) / float64(c.Raw)), true
}

// fileParts are a file's main, stream and GPU sizes in a data dir.
func fileParts(dd *stingray.DataDir, id stingray.FileID) [stingray.NumDataType]uint32 {
	if dd == nil {
		return [stingray.NumDataType]uint32{}
	}
	return partSizes(dd.Files[id])
}

// exportTotals sums the selection: count, game data bytes, estimated export bytes,
// and how many of the files have no measured estimate yet.
type exportTotals struct {
	n        int
	raw, est int64
	unmeas   int
}

func (t *exportTotals) add(a *guiApp, typ string, raw int64) {
	est, measured := a.estimateExport(typ, raw)
	t.n++
	t.raw += raw
	t.est += est
	if !measured {
		t.unmeas++
	}
}

// exportTotalsCache keeps a list's export totals (summing them can take a
// pass over a few hundred thousand files): made again when key (the
// selection's and the list's sizes) changes, else at most twice a second.
type exportTotalsCache struct {
	t   exportTotals
	key [2]int
	at  float64
	ok  bool
}

func (c *exportTotalsCache) get(key [2]int, sum func() exportTotals) exportTotals {
	if !c.ok || key != c.key || imgui.Time()-c.at > 0.5 {
		c.t, c.key, c.at, c.ok = sum(), key, imgui.Time(), true
	}
	return c.t
}

// drawExportTotals draws "Items selected: N | Export size: X" for a list.
func drawExportTotals(t exportTotals, what string) {
	est := humanBytes(t.est)
	if t.unmeas > 0 {
		est = "~" + est
	}
	imgui.TextUnformatted(fmt.Sprintf("%v Items selected: %v  |  Export size: %v  |  Game data: %v",
		fnt.I.FileExport, t.n, est, humanBytes(t.raw)))
	tip := "Selected " + what + ".\n" +
		"Export size: estimated from what your earlier exports of each type wrote, with the formats\n" +
		"set in the extractor options. Game data: the files' size in the game archives."
	if t.unmeas > 0 {
		tip += fmt.Sprintf("\n~: %v of them are of a type + format not exported yet, counted at their game data size.\n"+
			"The estimate gets exact for a type after you export one file of it.", t.unmeas)
	}
	imutils.SetItemTooltip(tip)
}

// exportCellText is the text of an export size cell ("~" when not measured yet).
func (a *guiApp) exportCellText(typ string, raw int64) string {
	est, measured := a.estimateExport(typ, raw)
	if !measured {
		return "~" + humanBytes(est)
	}
	return humanBytes(est)
}
