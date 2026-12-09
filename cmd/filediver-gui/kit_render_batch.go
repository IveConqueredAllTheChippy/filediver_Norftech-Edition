// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package main

// Batch export of kit pictures. Set FILEDIVER_RENDER_KITS=<output folder> and start the program:
// once the game data is loaded it renders every armor, helmet and cape kit to <kit id>.png
// (transparent background), writes manifest.json and exits. Existing files are kept, so an
// interrupted run continues where it stopped.
//   FILEDIVER_RENDER_SIZE   picture width in pixels (default 384; armors and capes are 2:3, helmets 1:1)
//   FILEDIVER_RENDER_ONLY   comma separated kit ids (default: all)
//   FILEDIVER_GAMEDIR       game folder (default: the one in the preferences / auto-detected)

import (
	"encoding/json"
	"fmt"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/go-gl/gl/v4.3-core/gl"
	"github.com/xypwn/filediver/app"
	datalib "github.com/xypwn/filediver/datalibrary"
)

var kitBatchProcessStart = time.Now()
var kitBatchFirstStep bool

// kitBatchOut is the batch export's output folder; batch mode is on when it is set.
var kitBatchOut = os.Getenv("FILEDIVER_RENDER_KITS")

// kitBatchMode is true when the program runs the batch export instead of the normal GUI.
var kitBatchMode = kitBatchOut != ""

// setupKitBatchLoad makes the game data load quick (no file metadata, no cache write)
// and timed in batch mode.
func setupKitBatchLoad() {
	if !kitBatchMode {
		return
	}
	app.Load.Quick = true
	app.Load.Trace = func(step string) {
		fmt.Fprintf(os.Stderr, "[load] %6.1f s  %v\n", time.Since(kitBatchProcessStart).Seconds(), step)
	}
}

type kitBatchEntry struct {
	ID    uint32 `json:"id"`
	Type  string `json:"type"`
	Name  string `json:"name"`
	File  string `json:"file,omitempty"`
	W     int    `json:"w,omitempty"`
	H     int    `json:"h,omitempty"`
	Error string `json:"error,omitempty"`
}

type kitBatch struct {
	started  bool
	kits     []datalib.ArmorSet
	idx      int
	out      string
	size     int
	entries  []kitBatchEntry
	begin    time.Time
	rendered int
	skipped  int
	failed   int
}

func (a *guiApp) kitBatchStep() {
	if !kitBatchFirstStep && kitBatchMode {
		kitBatchFirstStep = true
		fmt.Printf("[kit render] first frame at %.0f s\n", time.Since(kitBatchProcessStart).Seconds())
	}
	out := kitBatchOut
	if out == "" {
		return
	}
	if a.gameData == nil {
		// In batch mode do not wait for the Browser window to pick the loaded data up.
		a.gameDataLoad.Lock()
		if a.gameDataLoad.Done {
			if a.gameDataLoad.Err != nil {
				fmt.Printf("[kit render] loading the game data failed: %v\n", a.gameDataLoad.Err)
				os.Exit(2)
			}
			a.gameData = a.gameDataLoad.Result
			fmt.Printf("[kit render] game data loaded after %.0f s\n", time.Since(kitBatchProcessStart).Seconds())
		}
		a.gameDataLoad.Unlock()
		return
	}
	if a.modelGrid == nil {
		return
	}
	b := &a.kitBatch
	if !b.started {
		b.started = true
		b.out = out
		b.begin = time.Now()
		b.size = 384
		if v, err := strconv.Atoi(os.Getenv("FILEDIVER_RENDER_SIZE")); err == nil && v >= 64 && v <= 2048 {
			b.size = v
		}
		if err := os.MkdirAll(out, 0o755); err != nil {
			fmt.Printf("[kit render] cannot create %v: %v\n", out, err)
			os.Exit(2)
		}
		only := map[uint32]bool{}
		for _, s := range strings.Split(os.Getenv("FILEDIVER_RENDER_ONLY"), ",") {
			if v, err := strconv.ParseUint(strings.TrimSpace(s), 10, 32); err == nil {
				only[uint32(v)] = true
			}
		}
		for _, k := range a.modelGrid.Kits() {
			if len(only) == 0 || only[k.Id.Value] {
				b.kits = append(b.kits, k)
			}
		}
		slices.SortFunc(b.kits, func(x, y datalib.ArmorSet) int {
			if x.Id.Value < y.Id.Value {
				return -1
			} else if x.Id.Value > y.Id.Value {
				return 1
			}
			return 0
		})
		fmt.Printf("[kit render] %v kits -> %v (width %v)\n", len(b.kits), out, b.size)
		fmt.Printf("[kit render] OpenGL: %v | %v\n", gl.GoStr(gl.GetString(gl.RENDERER)), gl.GoStr(gl.GetString(gl.VERSION)))
	}
	// Work for about a quarter of a second per frame so the window stays alive.
	deadline := time.Now().Add(250 * time.Millisecond)
	for b.idx < len(b.kits) && time.Now().Before(deadline) {
		k := b.kits[b.idx]
		b.idx++
		e := kitBatchEntry{ID: k.Id.Value, Type: k.Type.String(), Name: k.Name}
		w, h := b.size, b.size*3/2
		yaw, pitch := float32(math.Pi+0.45), float32(-0.08)
		switch k.Type {
		case datalib.KitHelmet:
			h = b.size
			yaw, pitch = float32(math.Pi+0.5), float32(-0.1)
		case datalib.KitCape:
			yaw, pitch = float32(0.4), float32(-0.05)
		}
		name := fmt.Sprintf("%d.png", k.Id.Value)
		path := filepath.Join(b.out, name)
		if st, err := os.Stat(path); err == nil && st.Size() > 0 {
			e.File, e.W, e.H = name, w, h
			b.skipped++
			b.entries = append(b.entries, e)
			continue
		}
		img, err := a.modelGrid.RenderKit(k.Id.Value, w, h, 2, yaw, pitch, false)
		if err == nil {
			var f *os.File
			if f, err = os.Create(path + ".tmp"); err == nil {
				err = (&png.Encoder{CompressionLevel: png.BestCompression}).Encode(f, img)
				f.Close()
				if err == nil {
					err = os.Rename(path+".tmp", path)
				}
			}
		}
		if err != nil {
			e.Error = err.Error()
			b.failed++
			fmt.Printf("[kit render] %v (%v %q): %v\n", k.Id.Value, e.Type, k.Name, err)
		} else {
			e.File, e.W, e.H = name, w, h
			b.rendered++
		}
		b.entries = append(b.entries, e)
		if (b.rendered+b.failed)%20 == 0 {
			fmt.Printf("[kit render] %v / %v  (%v rendered, %v already there, %v failed, %.0f s)\n",
				b.idx, len(b.kits), b.rendered, b.skipped, b.failed, time.Since(b.begin).Seconds())
		}
	}
	if b.idx >= len(b.kits) {
		data, _ := json.MarshalIndent(map[string]any{
			"game_dir": a.extractorConfig.Gamedir, "width": b.size, "kits": b.entries,
		}, "", " ")
		_ = os.WriteFile(filepath.Join(b.out, "manifest.json"), data, 0o644)
		fmt.Printf("[kit render] done: %v rendered, %v already there, %v failed, %.0f s -> %v\n",
			b.rendered, b.skipped, b.failed, time.Since(b.begin).Seconds(), b.out)
		os.Exit(0)
	}
}
